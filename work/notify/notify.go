// Package notify sends OpenBar's alerts beyond the desktop: to a Telegram
// chat through a bot, and by email over SMTP (Gmail with an app password,
// or any other server).
package notify

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/smtp"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Telegram is a bot and the chat it writes to.
type Telegram struct {
	HTTP  *http.Client
	Token string // from @BotFather: 123456:ABC…
	Chat  string // the chat's id: the user's own, a group's (negative) or @channel
	Base  string // the API's host, "" for Telegram's; for the tests
}

// Ready is whether t has what sending takes.
func (t Telegram) Ready() bool {
	return strings.TrimSpace(t.Token) != "" && strings.TrimSpace(t.Chat) != ""
}

func (t Telegram) url(method string) string {
	base := t.Base
	if base == "" {
		base = "https://api.telegram.org"
	}
	return base + "/bot" + strings.TrimSpace(t.Token) + "/" + method
}

// call asks the Bot API's method with form, out reading its result.
func (t Telegram) call(ctx context.Context, method string, form url.Values, out any) error {
	if strings.TrimSpace(t.Token) == "" {
		return errors.New("Telegram: no bot token")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, t.url(method), strings.NewReader(form.Encode()))
	if err != nil {
		return errors.New("Telegram: bad bot token")
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	c := t.HTTP
	if c == nil {
		c = http.DefaultClient
	}
	res, err := c.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err // the URL holds the token
		}
		return fmt.Errorf("Telegram: %w", err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	var r struct {
		OK          bool            `json:"ok"`
		Description string          `json:"description"`
		Result      json.RawMessage `json:"result"`
	}
	if json.Unmarshal(body, &r) != nil {
		return fmt.Errorf("Telegram: %s", res.Status)
	}
	if !r.OK {
		return fmt.Errorf("Telegram: %s", r.Description)
	}
	if out != nil {
		return json.Unmarshal(r.Result, out)
	}
	return nil
}

// Send writes text to the chat.
func (t Telegram) Send(ctx context.Context, text string) error {
	if !t.Ready() {
		return errors.New("Telegram: set the bot token and the chat id first")
	}
	if len(text) > 4000 { // Telegram takes 4096 characters
		text = text[:4000] + "…"
	}
	return t.call(ctx, "sendMessage", url.Values{"chat_id": {strings.TrimSpace(t.Chat)}, "text": {text}}, nil)
}

// FindChat is the chat of the newest message the bot was sent: the user
// sends the bot any message, and this reads whose chat it came from.
func (t Telegram) FindChat(ctx context.Context) (id, name string, err error) {
	var updates []struct {
		Message *struct {
			Chat struct {
				ID        int64  `json:"id"`
				Title     string `json:"title"`
				Username  string `json:"username"`
				FirstName string `json:"first_name"`
			} `json:"chat"`
		} `json:"message"`
		ChannelPost *struct {
			Chat struct {
				ID    int64  `json:"id"`
				Title string `json:"title"`
			} `json:"chat"`
		} `json:"channel_post"`
	}
	if err := t.call(ctx, "getUpdates", url.Values{"limit": {"100"}}, &updates); err != nil {
		return "", "", err
	}
	for i := len(updates) - 1; i >= 0; i-- {
		u := updates[i]
		switch {
		case u.Message != nil:
			c := u.Message.Chat
			name := c.Title
			if name == "" {
				name = c.FirstName
			}
			if name == "" && c.Username != "" {
				name = "@" + c.Username
			}
			return strconv.FormatInt(c.ID, 10), name, nil
		case u.ChannelPost != nil:
			return strconv.FormatInt(u.ChannelPost.Chat.ID, 10), u.ChannelPost.Chat.Title, nil
		}
	}
	return "", "", errors.New("Telegram: no messages yet; send your bot any message, then try again")
}

// Email is an SMTP account and who its alerts go to.
type Email struct {
	Host string // smtp.gmail.com
	Port int    // 587 STARTTLS, 465 TLS from the start; 0 for 587
	User string // the login, for Gmail the address
	Pass string // for Gmail an app password, not the account's own
	From string // "" for User
	To   string // one or more addresses, by commas
}

// Ready is whether e has what sending takes.
func (e Email) Ready() bool {
	return strings.TrimSpace(e.Host) != "" && strings.TrimSpace(e.To) != "" && strings.TrimSpace(e.from()) != ""
}

func (e Email) from() string { return strings.TrimSpace(cmpOr(e.From, e.User)) }

func cmpOr(a, b string) string {
	if strings.TrimSpace(a) != "" {
		return a
	}
	return b
}

func (e Email) port() int {
	if e.Port == 0 {
		return 587
	}
	return e.Port
}

// recipients are To's addresses.
func (e Email) recipients() []string {
	var out []string
	for _, a := range strings.FieldsFunc(e.To, func(r rune) bool { return r == ',' || r == ';' || r == ' ' }) {
		if a = strings.TrimSpace(a); a != "" {
			out = append(out, a)
		}
	}
	return out
}

// local is whether host is this machine, where SMTP may go without TLS:
// the tests' server.
func local(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// Send mails subject and body to e.To, over TLS: from the start on port
// 465, by STARTTLS on any other.
func (e Email) Send(ctx context.Context, subject, body string) error {
	if !e.Ready() {
		return errors.New("Email: set the server, the sender and the recipient first")
	}
	host := strings.TrimSpace(e.Host)
	addr := net.JoinHostPort(host, strconv.Itoa(e.port()))
	deadline, ok := ctx.Deadline()
	if !ok {
		deadline = time.Now().Add(30 * time.Second)
	}
	d := net.Dialer{Deadline: deadline}
	var conn net.Conn
	var err error
	if e.port() == 465 {
		conn, err = (&tls.Dialer{NetDialer: &d, Config: &tls.Config{ServerName: host}}).DialContext(ctx, "tcp", addr)
	} else {
		conn, err = d.DialContext(ctx, "tcp", addr)
	}
	if err != nil {
		return fmt.Errorf("Email: %w", err)
	}
	conn.SetDeadline(deadline)
	c, err := smtp.NewClient(conn, host)
	if err != nil {
		conn.Close()
		return fmt.Errorf("Email: %w", err)
	}
	defer c.Close()
	if e.port() != 465 {
		if ok, _ := c.Extension("STARTTLS"); ok {
			if err := c.StartTLS(&tls.Config{ServerName: host}); err != nil {
				return fmt.Errorf("Email: %w", err)
			}
		} else if !local(host) {
			return errors.New("Email: the server offers no TLS; refusing to send the password in the clear")
		}
	}
	if e.User != "" {
		if err := c.Auth(smtp.PlainAuth("", e.User, e.Pass, host)); err != nil {
			return fmt.Errorf("Email: %w", err)
		}
	}
	to := e.recipients()
	if err := c.Mail(e.from()); err != nil {
		return fmt.Errorf("Email: %w", err)
	}
	for _, r := range to {
		if err := c.Rcpt(r); err != nil {
			return fmt.Errorf("Email: %s: %w", r, err)
		}
	}
	w, err := c.Data()
	if err != nil {
		return fmt.Errorf("Email: %w", err)
	}
	if _, err := io.WriteString(w, message(e.from(), to, subject, body, time.Now())); err != nil {
		return fmt.Errorf("Email: %w", err)
	}
	if err := w.Close(); err != nil {
		return fmt.Errorf("Email: %w", err)
	}
	return c.Quit()
}

// message is the mail as SMTP's DATA takes it: its headers, then body as
// UTF-8 text, lines ended by CRLF.
func message(from string, to []string, subject, body string, at time.Time) string {
	var b strings.Builder
	header := func(k, v string) { b.WriteString(k + ": " + v + "\r\n") }
	header("From", from)
	header("To", strings.Join(to, ", "))
	header("Subject", mime.QEncoding.Encode("utf-8", strings.ReplaceAll(strings.ReplaceAll(subject, "\r", " "), "\n", " ")))
	header("Date", at.Format(time.RFC1123Z))
	header("MIME-Version", "1.0")
	header("Content-Type", "text/plain; charset=utf-8")
	header("Content-Transfer-Encoding", "8bit")
	b.WriteString("\r\n")
	body = strings.ReplaceAll(body, "\r\n", "\n")
	for _, line := range strings.Split(body, "\n") {
		b.WriteString(line + "\r\n") // smtp's DATA writer doubles a leading dot
	}
	return b.String()
}

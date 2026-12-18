package notify

import (
	"bufio"
	"context"
	"encoding/base64"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestTelegramSendsToTheChat(t *testing.T) {
	var got url.Values
	var path string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		r.ParseForm()
		got = r.PostForm
		io.WriteString(w, `{"ok":true,"result":{}}`)
	}))
	defer srv.Close()
	tg := Telegram{HTTP: srv.Client(), Token: "123:ABC", Chat: "42", Base: srv.URL}
	if err := tg.Send(context.Background(), "XAUUSD crossed 2,400"); err != nil {
		t.Fatal(err)
	}
	if path != "/bot123:ABC/sendMessage" || got.Get("chat_id") != "42" || got.Get("text") != "XAUUSD crossed 2,400" {
		t.Fatalf("%s %v", path, got)
	}
}

func TestTelegramErrorsKeepTheTokenOut(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"ok":false,"description":"Unauthorized"}`)
	}))
	defer srv.Close()
	tg := Telegram{HTTP: srv.Client(), Token: "123:SECRET", Chat: "42", Base: srv.URL}
	err := tg.Send(context.Background(), "x")
	if err == nil || !strings.Contains(err.Error(), "Unauthorized") || strings.Contains(err.Error(), "SECRET") {
		t.Fatalf("%v", err)
	}
	down := Telegram{Token: "123:SECRET", Chat: "42", Base: "http://127.0.0.1:1"}
	if err := down.Send(context.Background(), "x"); err == nil || strings.Contains(err.Error(), "SECRET") {
		t.Fatalf("unreachable: %v", err)
	}
	if err := (Telegram{Token: "t"}).Send(context.Background(), "x"); err == nil {
		t.Fatal("sent with no chat")
	}
}

func TestTelegramFindsTheNewestChat(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"ok":true,"result":[
			{"update_id":1,"message":{"chat":{"id":11,"first_name":"Old"}}},
			{"update_id":2,"message":{"chat":{"id":987654,"first_name":"Spence","username":"spence"}}}]}`)
	}))
	defer srv.Close()
	id, name, err := Telegram{HTTP: srv.Client(), Token: "t", Base: srv.URL}.FindChat(context.Background())
	if err != nil || id != "987654" || name != "Spence" {
		t.Fatalf("%q %q %v", id, name, err)
	}
	empty := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"ok":true,"result":[]}`)
	}))
	defer empty.Close()
	if _, _, err := (Telegram{HTTP: empty.Client(), Token: "t", Base: empty.URL}).FindChat(context.Background()); err == nil {
		t.Fatal("found a chat in no messages")
	}
}

// fakeSMTP is an SMTP server on loopback, no TLS, that keeps what it is
// sent: the login, the envelope and the message.
type fakeSMTP struct {
	ln              net.Listener
	mu              sync.Mutex
	auth, from      string
	to              []string
	data            string
	refuseRecipient bool
}

func startSMTP(t *testing.T) *fakeSMTP {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeSMTP{ln: ln}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go f.serve(c)
		}
	}()
	t.Cleanup(func() { ln.Close() })
	return f
}

func (f *fakeSMTP) port() int { return f.ln.Addr().(*net.TCPAddr).Port }

func (f *fakeSMTP) serve(c net.Conn) {
	defer c.Close()
	r := bufio.NewReader(c)
	say := func(s string) { io.WriteString(c, s+"\r\n") }
	say("220 fake ESMTP")
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimRight(line, "\r\n")
		cmd := strings.ToUpper(line)
		f.mu.Lock()
		switch {
		case strings.HasPrefix(cmd, "EHLO"):
			say("250-fake")
			say("250 AUTH PLAIN")
		case strings.HasPrefix(cmd, "AUTH PLAIN"):
			b, _ := base64.StdEncoding.DecodeString(strings.TrimSpace(line[len("AUTH PLAIN"):]))
			f.auth = string(b)
			say("235 ok")
		case strings.HasPrefix(cmd, "MAIL FROM:"):
			f.from = line[len("MAIL FROM:"):]
			say("250 ok")
		case strings.HasPrefix(cmd, "RCPT TO:"):
			if f.refuseRecipient {
				say("550 no such user")
				break
			}
			f.to = append(f.to, line[len("RCPT TO:"):])
			say("250 ok")
		case cmd == "DATA":
			say("354 go on")
			var b strings.Builder
			for {
				l, err := r.ReadString('\n')
				if err != nil || l == ".\r\n" {
					break
				}
				b.WriteString(l)
			}
			f.data = b.String()
			say("250 queued")
		case cmd == "QUIT":
			say("221 bye")
			f.mu.Unlock()
			return
		default:
			say("250 ok")
		}
		f.mu.Unlock()
	}
}

func TestEmailSendsTheAlert(t *testing.T) {
	f := startSMTP(t)
	e := Email{Host: "127.0.0.1", Port: f.port(), User: "me@gmail.com", Pass: "app-pass", To: "me@gmail.com, desk@example.com"}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := e.Send(ctx, "OpenBar · SMC Pro: Bullish reversal", "XAUUSD 15m\n.a line starting with a dot\nclose 2,401.5"); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.auth != "\x00me@gmail.com\x00app-pass" || f.from != "<me@gmail.com>" || len(f.to) != 2 || f.to[1] != "<desk@example.com>" {
		t.Fatalf("auth %q from %q to %v", f.auth, f.from, f.to)
	}
	for _, want := range []string{"Subject: =?utf-8?q?OpenBar_", "Content-Type: text/plain; charset=utf-8", "XAUUSD 15m\r\n", "\r\n..a line starting with a dot\r\n", "close 2,401.5"} {
		if !strings.Contains(f.data, want) {
			t.Errorf("no %q in\n%s", want, f.data)
		}
	}
}

func TestEmailRefusals(t *testing.T) {
	f := startSMTP(t)
	f.refuseRecipient = true
	e := Email{Host: "127.0.0.1", Port: f.port(), User: "me", Pass: "p", To: "nobody@example.com"}
	if err := e.Send(context.Background(), "s", "b"); err == nil || !strings.Contains(err.Error(), "nobody@example.com") {
		t.Fatalf("a refused recipient: %v", err)
	}
	if err := (Email{Host: "smtp.gmail.com"}).Send(context.Background(), "s", "b"); err == nil {
		t.Fatal("sent with no recipient")
	}
	if (Email{Host: "h", User: "u@x", To: "t@x"}).from() != "u@x" || (Email{}).port() != 587 {
		t.Fatal("defaults")
	}
	if !local("127.0.0.1") || !local("localhost") || local("smtp.gmail.com") {
		t.Fatal("local")
	}
}

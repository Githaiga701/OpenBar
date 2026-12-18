package main

import (
	"context"
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"candle/lang"
	"candle/notify"
)

// channelSettings are where alerts go beyond the desktop: a Telegram bot's
// chat and an email address, and whether the live orders' results go there
// too. The bot token and the mail password live in the system keychain
// (settings_secrets.go); none of it leaves this machine in an export or a
// sync folder (machineOwn).
type channelSettings struct {
	TelegramToken string `json:",omitempty"`
	TelegramChat  string `json:",omitempty"`
	SMTPHost      string `json:",omitempty"` // "" for Gmail's
	SMTPPort      int    `json:",omitempty"` // 0 for 587
	SMTPUser      string `json:",omitempty"`
	SMTPPass      string `json:",omitempty"`
	EmailFrom     string `json:",omitempty"` // "" for SMTPUser
	EmailTo       string `json:",omitempty"`
	TradeTelegram bool   `json:",omitempty"` // each live order's result to Telegram
	TradeEmail    bool   `json:",omitempty"` // and by email
}

const gmailSMTP = "smtp.gmail.com"

func (a *application) telegram() notify.Telegram {
	c := a.set.Channels
	return notify.Telegram{HTTP: a.webhookHTTP, Token: c.TelegramToken, Chat: c.TelegramChat, Base: a.telegramBase}
}

func (a *application) email() notify.Email {
	c := a.set.Channels
	host := strings.TrimSpace(c.SMTPHost)
	if host == "" {
		host = gmailSMTP
	}
	return notify.Email{Host: host, Port: c.SMTPPort, User: strings.TrimSpace(c.SMTPUser), Pass: c.SMTPPass,
		From: strings.TrimSpace(c.EmailFrom), To: c.EmailTo}
}

// sendChannels sends subject and body to Telegram and by email, as tg and
// mail say, in the background; done, when not nil, is told on the main
// thread what failed, "" for nothing.
func (a *application) sendChannels(tg, mail bool, subject, body string, done func(why string)) {
	if !tg && !mail {
		return
	}
	t, e := a.telegram(), a.email()
	a.spawn(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		var failed []string
		if tg {
			if err := t.Send(ctx, subject+"\n"+body); err != nil {
				failed = append(failed, err.Error())
			}
		}
		if mail {
			if err := e.Send(ctx, subject, body); err != nil {
				failed = append(failed, err.Error())
			}
		}
		if done != nil {
			why := strings.Join(failed, "; ")
			a.post(func() { done(why) })
		}
	})
}

// notificationsPage is the settings' 通知: the Telegram bot and chat, the
// email account, a test for each, and whether live orders' results go there.
func (a *application) notificationsPage(t *ui.Theme, k palette) {
	c := &a.set.Channels
	input := func(key, label, placeholder string, value *string, password bool) {
		v := ui.NewSignal(*value)
		ui.TextInput(v).OnChange(func() { *value = v.Peek() }).Password(password).Placeholder(placeholder).Key(key).
			Style(s.Grow(1), s.MinWidth(0), s.Height(32), s.FontSize(13), s.Background(k.field)).Label(lang.T(label))
	}
	status := func(text string) {
		if text != "" {
			ui.Text(text).Style(s.FontSize(12), s.TextColor(t.TextMuted), s.MaxWidth(noteW), s.Padding(4, 0, 0, 0))
		}
	}

	section(t, "Telegram")
	sectionNote(t, "在 Telegram 里找 @BotFather 发 /newbot 建一个机器人，把它给的令牌填在这里；再给你的机器人发一条消息，点「查找聊天 ID」。")
	row("机器人令牌", func() { input("tg-token", "机器人令牌", "123456:ABC…", &c.TelegramToken, true) })
	row("聊天 ID", func() {
		input("tg-chat", "聊天 ID", "123456789", &c.TelegramChat, false)
		ui.Button(lang.T("查找聊天 ID")).Key("tg-find").OnClick(func() {
			tg := a.telegram()
			a.channelStatus[0] = lang.T("正在查找…")
			a.settingsRevision++
			a.publishUI()
			a.spawn(func() {
				ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
				defer cancel()
				id, name, err := tg.FindChat(ctx)
				a.post(func() {
					if err != nil {
						a.channelStatus[0] = err.Error()
					} else {
						a.set.Channels.TelegramChat = id
						a.channelStatus[0] = lang.F("找到了：%s（%s）", name, id)
					}
					a.settingsRevision++
					a.publishUI()
				})
			})
		})
	})
	row("", func() {
		ui.Button(lang.T("发送测试消息")).Key("tg-test").OnClick(func() {
			a.testChannel(0, true, false)
		})
	})
	status(a.channelStatus[0])

	section(t, "邮件")
	sectionNote(t, "Gmail：服务器 smtp.gmail.com，端口 587，用户名是你的邮箱，密码要用 Google 账号的「应用专用密码」（先开两步验证），不是邮箱的登录密码。")
	row("SMTP 服务器", func() {
		input("smtp-host", "SMTP 服务器", gmailSMTP, &c.SMTPHost, false)
		port := ""
		if c.SMTPPort != 0 {
			port = strconv.Itoa(c.SMTPPort)
		}
		pv := ui.NewSignal(port)
		ui.TextInput(pv).OnChange(func() {
			n, err := strconv.Atoi(strings.TrimSpace(pv.Peek()))
			if err != nil || n < 1 || n > 65535 {
				n = 0
			}
			c.SMTPPort = n
		}).Placeholder("587").Key("smtp-port").Style(s.Width(80), s.NoShrink(true), s.Height(32), s.FontSize(13), s.Background(k.field)).Label(lang.T("端口"))
	})
	row("用户名", func() { input("smtp-user", "用户名", "you@gmail.com", &c.SMTPUser, false) })
	row("密码", func() { input("smtp-pass", "密码", lang.T("应用专用密码"), &c.SMTPPass, true) })
	row("发件人", func() { input("mail-from", "发件人", lang.T("留空则用用户名"), &c.EmailFrom, false) })
	row("收件人", func() { input("mail-to", "收件人", "you@gmail.com", &c.EmailTo, false) })
	row("", func() {
		ui.Button(lang.T("发送测试邮件")).Key("mail-test").OnClick(func() {
			a.testChannel(1, false, true)
		})
	})
	status(a.channelStatus[1])

	section(t, "真实交易")
	sectionNote(t, "警报在创建时勾选 Telegram 或邮件；这里决定每笔真实下单的结果是否也发过去。")
	a.checkRow(&c.TradeTelegram, "成交结果发到 Telegram", nil)
	a.checkRow(&c.TradeEmail, "成交结果发到邮箱", nil)
}

// testChannel sends a test to Telegram or by email, its outcome shown under
// the channel's section at slot.
func (a *application) testChannel(slot int, tg, mail bool) {
	a.channelStatus[slot] = lang.T("正在发送…")
	a.settingsRevision++
	a.publishUI()
	a.sendChannels(tg, mail, lang.T("OpenBar 测试"), lang.T("OpenBar 的警报会这样发到这里。"), func(why string) {
		if why != "" {
			a.channelStatus[slot] = why
		} else {
			a.channelStatus[slot] = lang.T("已发送，去看看收到没有。")
		}
		a.settingsRevision++
		a.publishUI()
	})
}

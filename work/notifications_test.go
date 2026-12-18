package main

import (
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"candle/lang"
)

// fakeBot is the Bot API, keeping each message it is sent.
func fakeBot(t *testing.T) (*httptest.Server, func() []url.Values) {
	var mu sync.Mutex
	var sent []url.Values
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		mu.Lock()
		sent = append(sent, r.PostForm)
		mu.Unlock()
		io.WriteString(w, `{"ok":true,"result":{}}`)
	}))
	t.Cleanup(srv.Close)
	return srv, func() []url.Values {
		mu.Lock()
		defer mu.Unlock()
		return append([]url.Values(nil), sent...)
	}
}

// closedPort is a loopback port nothing listens on.
func closedPort(t *testing.T) int {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	return port
}

// An alert ticked for Telegram and email sends to both when it fires; one
// that fails says why on the alert.
func TestAlertGoesToTelegramAndEmail(t *testing.T) {
	a := testApp()
	a.spawn = func(f func()) { f() }
	a.notifyDesktop = func(string, string) {}
	srv, sent := fakeBot(t)
	a.webhookHTTP, a.telegramBase = srv.Client(), srv.URL
	a.set.Channels = channelSettings{TelegramToken: "123:ABC", TelegramChat: "42",
		SMTPHost: "127.0.0.1", SMTPPort: closedPort(t), SMTPUser: "me@gmail.com", EmailTo: "me@gmail.com"}
	a.addAlert(priceAlert{Symbol: "BTCUSDT", Price: 100, Cond: "cross", Note: "{{ticker}} crossed {{price}}", Telegram: true, Email: true})
	al := a.set.Alerts[len(a.set.Alerts)-1]
	a.fireAlert(al, 101, 0, "", time.Now())

	msgs := sent()
	if len(msgs) != 1 || msgs[0].Get("chat_id") != "42" || !strings.Contains(msgs[0].Get("text"), "crossed") {
		t.Fatalf("Telegram got %v", msgs)
	}
	got := a.set.Alerts[len(a.set.Alerts)-1]
	if !strings.Contains(got.SendErr, "Email") || strings.Contains(got.SendErr, "Telegram") {
		t.Fatalf("the email's failure, not Telegram's: %q", got.SendErr)
	}
}

// The form refuses Telegram or email until the settings have them.
func TestAlertChannelsNeedTheSettings(t *testing.T) {
	a := testApp()
	a.openAlerts(100)
	n := len(a.set.Alerts)
	a.af.telegram = true
	a.submitAlert()
	if len(a.set.Alerts) != n || a.af.err != lang.T("先在「设置 › 通知」里填好 Telegram 机器人和聊天 ID") {
		t.Fatalf("alerts %d, error %q", len(a.set.Alerts), a.af.err)
	}
	a.af.telegram, a.af.email = false, true
	a.submitAlert()
	if len(a.set.Alerts) != n || a.af.err != lang.T("先在「设置 › 通知」里填好邮箱") {
		t.Fatalf("alerts %d, error %q", len(a.set.Alerts), a.af.err)
	}
	a.set.Channels = channelSettings{SMTPUser: "me@gmail.com", EmailTo: "me@gmail.com"}
	a.submitAlert()
	if len(a.set.Alerts) != n+1 || !a.set.Alerts[n].Email {
		t.Fatalf("not created: %q %+v", a.af.err, a.set.Alerts)
	}
}

// The 通知 page's test reaches the chat, and 取消 puts the channels back.
func TestNotificationsPage(t *testing.T) {
	a := testApp()
	a.spawn = func(f func()) { f() }
	srv, sent := fakeBot(t)
	a.webhookHTTP, a.telegramBase = srv.Client(), srv.URL
	tt := newTester(a, true)
	openSettings(t, tt, "通知")
	a.set.Channels.TelegramToken, a.set.Channels.TelegramChat = "123:ABC", "42"
	click(t, tt, "发送测试消息")
	if len(sent()) != 1 || a.channelStatus[0] != lang.T("已发送，去看看收到没有。") {
		t.Fatalf("sent %v, status %q", sent(), a.channelStatus[0])
	}
	click(t, tt, "取消")
	if a.set.Channels.TelegramToken != "" {
		t.Fatal("取消 kept the token")
	}
}

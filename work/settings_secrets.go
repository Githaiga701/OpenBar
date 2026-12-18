package main

import (
	"errors"
	"sync"

	"candle/keychain"
)

// The settings' secrets, the 快期 password and the OANDA token, live in the
// system keychain where there is one: settings.json keeps them empty.
// A file from before keeps them as typed until the next save moves them.

const (
	tqPassAccount     = "china-futures-password"
	oandaTokenAccount = "oanda-token"
	telegramAccount   = "telegram-bot-token"
	smtpPassAccount   = "smtp-password"
)

// secretsRead are the accounts whose keychain entry was read, or found
// missing, at load: only those may be deleted when the field is emptied, so
// a keychain that could not be read at start never loses a saved login.
var secretsRead = struct {
	sync.Mutex
	ok map[string]bool
}{ok: map[string]bool{}}

func settingsSecretFields(s *settings) map[string]*string {
	return map[string]*string{tqPassAccount: &s.TqPass, oandaTokenAccount: &s.Oanda.Token,
		telegramAccount: &s.Channels.TelegramToken, smtpPassAccount: &s.Channels.SMTPPass}
}

// secretsFromKeychain fills the fields the file left empty.
func secretsFromKeychain(s *settings, ks keychain.Store) {
	if ks == nil {
		return
	}
	secretsRead.Lock()
	defer secretsRead.Unlock()
	for account, field := range settingsSecretFields(s) {
		if *field != "" {
			secretsRead.ok[account] = true // legacy plaintext: the file's value wins
			continue
		}
		v, err := ks.Get(account)
		switch {
		case err == nil:
			*field = v
			secretsRead.ok[account] = true
		case errors.Is(err, keychain.ErrNotFound):
			secretsRead.ok[account] = true
		}
	}
}

// secretsToKeychain is s as the file keeps it: each secret the keychain
// took is emptied. One it refused stays in the file, as before.
func secretsToKeychain(s settings, ks keychain.Store) settings {
	if ks == nil {
		return s
	}
	secretsRead.Lock()
	defer secretsRead.Unlock()
	for account, field := range settingsSecretFields(&s) {
		if *field == "" {
			if secretsRead.ok[account] {
				_ = ks.Delete(account)
			}
			continue
		}
		if ks.Set(account, *field) == nil {
			*field = ""
			secretsRead.ok[account] = true
		}
	}
	return s
}

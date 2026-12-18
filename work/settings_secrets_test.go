package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"candle/keychain"
)

// TestMain keeps the tests off the real system keychain; the tests below
// hand a memory store to loadSettingsWith and saveSettingsWith.
func TestMain(m *testing.M) {
	keychain.Default = nil
	os.Exit(m.Run())
}

func resetSecretsRead() {
	secretsRead.Lock()
	secretsRead.ok = map[string]bool{}
	secretsRead.Unlock()
}

func TestSettingsSecretsLiveInTheKeychain(t *testing.T) {
	resetSecretsRead()
	ks := keychain.Memory()
	file := filepath.Join(t.TempDir(), "settings.json")
	s := defaultSettings()
	s.TqUser, s.TqPass, s.Oanda.Token = "me", "tq-secret", "oanda-secret"
	if err := saveSettingsWith(file, s, ks); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(file)
	if strings.Contains(string(b), "tq-secret") || strings.Contains(string(b), "oanda-secret") {
		t.Fatalf("file holds a secret:\n%s", b)
	}
	if !strings.Contains(string(b), `"me"`) {
		t.Fatal("the user name is not a secret and stays in the file")
	}
	got := loadSettingsWith(file, ks)
	if got.TqUser != "me" || got.TqPass != "tq-secret" || got.Oanda.Token != "oanda-secret" {
		t.Fatalf("loaded %q %q %q", got.TqUser, got.TqPass, got.Oanda.Token)
	}
}

func TestPlaintextSettingsSecretsMoveOnSave(t *testing.T) {
	resetSecretsRead()
	ks := keychain.Memory()
	file := filepath.Join(t.TempDir(), "settings.json")
	old := defaultSettings()
	old.TqUser, old.TqPass = "me", "typed-before"
	if err := saveSettingsWith(file, old, nil); err != nil { // as before the keychain
		t.Fatal(err)
	}
	s := loadSettingsWith(file, ks)
	if s.TqPass != "typed-before" {
		t.Fatalf("legacy password lost: %q", s.TqPass)
	}
	if err := saveSettingsWith(file, s, ks); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(file); strings.Contains(string(b), "typed-before") {
		t.Fatal("password still in the file after saving")
	}
	if v, _ := ks.Get(tqPassAccount); v != "typed-before" {
		t.Fatalf("keychain has %q", v)
	}
}

func TestClearedSecretLeavesTheKeychain(t *testing.T) {
	resetSecretsRead()
	ks := keychain.Memory()
	ks.Set(oandaTokenAccount, "old-token")
	file := filepath.Join(t.TempDir(), "settings.json")
	s := loadSettingsWith(file, ks)
	if s.Oanda.Token != "old-token" {
		t.Fatalf("token %q", s.Oanda.Token)
	}
	s.Oanda.Token = ""
	if err := saveSettingsWith(file, s, ks); err != nil {
		t.Fatal(err)
	}
	if _, err := ks.Get(oandaTokenAccount); !errors.Is(err, keychain.ErrNotFound) {
		t.Fatal("cleared token is still in the keychain")
	}
}

type brokenStore struct{ keychain.Store }

func (brokenStore) Get(string) (string, error) { return "", errors.New("locked") }
func (brokenStore) Set(string, string) error   { return errors.New("locked") }

func TestUnreadableKeychainKeepsTheLogin(t *testing.T) {
	resetSecretsRead()
	inner := keychain.Memory()
	inner.Set(tqPassAccount, "saved")
	ks := brokenStore{inner}
	file := filepath.Join(t.TempDir(), "settings.json")
	s := loadSettingsWith(file, ks)
	if err := saveSettingsWith(file, s, ks); err != nil {
		t.Fatal(err)
	}
	if v, _ := inner.Get(tqPassAccount); v != "saved" {
		t.Fatal("a keychain that could not be read lost the saved password")
	}
	s.TqPass = "new"
	saveSettingsWith(file, s, ks)
	if b, _ := os.ReadFile(file); !strings.Contains(string(b), `"new"`) {
		t.Fatal("a password the keychain refused must stay in the file")
	}
}

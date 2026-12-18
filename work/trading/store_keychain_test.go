package trading

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"candle/keychain"
)

// TestMain keeps the tests off the real system keychain: LoadConfigs and
// SaveConfigs use plain files, and the tests below a memory store.
func TestMain(m *testing.M) {
	keychain.Default = nil
	os.Exit(m.Run())
}

func TestKeychainKeepsSecretsOutOfTheFile(t *testing.T) {
	ks := keychain.Memory()
	file := filepath.Join(t.TempDir(), "trading", "accounts.json")
	cs := []Config{
		{ID: "personal", Name: "Personal", Exchange: Binance, Market: Perpetual, APIKey: "key-1", Secret: "secret-1"},
		{Exchange: Bitget, Market: Spot, AccountMode: "classic", APIKey: "key-2", Secret: "secret-2", Passphrase: "pass-2"},
	}
	if err := saveConfigs(file, cs, ks); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(file)
	for _, s := range []string{"key-1", "secret-1", "key-2", "secret-2", "pass-2"} {
		if strings.Contains(string(b), s) {
			t.Fatalf("file holds %q:\n%s", s, b)
		}
	}
	got, err := loadConfigs(file, ks)
	if err != nil || len(got) != 2 || got[0] != cs[0] || got[1] != cs[1] {
		t.Fatalf("round trip %+v %v", got, err)
	}
}

func TestPlaintextAccountsMoveToTheKeychain(t *testing.T) {
	ks := keychain.Memory()
	file := filepath.Join(t.TempDir(), "accounts.json")
	old := Config{ID: "personal", Name: "Personal", Exchange: Binance, Market: Spot, APIKey: "old-key", Secret: "old-secret"}
	if err := saveConfigs(file, []Config{old}, nil); err != nil { // as before the keychain
		t.Fatal(err)
	}
	got, err := loadConfigs(file, ks)
	if err != nil || len(got) != 1 || got[0] != old {
		t.Fatalf("legacy load %+v %v", got, err)
	}
	b, _ := os.ReadFile(file)
	if strings.Contains(string(b), "old-secret") || strings.Contains(string(b), "old-key") {
		t.Fatalf("not migrated:\n%s", b)
	}
	if v, err := ks.Get("exchange/personal"); err != nil || !strings.Contains(v, "old-secret") {
		t.Fatalf("keychain %q %v", v, err)
	}
	if got, err = loadConfigs(file, ks); err != nil || got[0] != old {
		t.Fatalf("after migration %+v %v", got, err)
	}
}

func TestRemovedAccountLeavesTheKeychain(t *testing.T) {
	ks := keychain.Memory()
	file := filepath.Join(t.TempDir(), "accounts.json")
	a := Config{ID: "a", Name: "A", Exchange: Binance, Market: Spot, APIKey: "ka", Secret: "sa"}
	b := Config{ID: "b", Name: "B", Exchange: Binance, Market: Spot, APIKey: "kb", Secret: "sb"}
	if err := saveConfigs(file, []Config{a, b}, ks); err != nil {
		t.Fatal(err)
	}
	if err := saveConfigs(file, []Config{a}, ks); err != nil {
		t.Fatal(err)
	}
	if _, err := ks.Get("exchange/b"); !errors.Is(err, keychain.ErrNotFound) {
		t.Fatal("removed account's keys are still in the keychain")
	}
	if _, err := ks.Get("exchange/a"); err != nil {
		t.Fatal("kept account lost its keys:", err)
	}
}

func TestMissingKeychainEntryIsAnError(t *testing.T) {
	ks := keychain.Memory()
	file := filepath.Join(t.TempDir(), "accounts.json")
	c := Config{ID: "a", Name: "Main", Exchange: Binance, Market: Spot, APIKey: "k", Secret: "s"}
	if err := saveConfigs(file, []Config{c}, ks); err != nil {
		t.Fatal(err)
	}
	ks.Delete("exchange/a")
	if _, err := loadConfigs(file, ks); err == nil || !strings.Contains(err.Error(), "Main") {
		t.Fatalf("want an error naming the account, got %v", err)
	}
	if _, err := loadConfigs(file, nil); err == nil {
		t.Fatal("keychain file read without a keychain")
	}
	var records []storedConfig
	b, _ := os.ReadFile(file)
	if json.Unmarshal(b, &records) != nil || len(records) != 1 || !records[0].Keychain {
		t.Fatalf("file %s", b)
	}
}

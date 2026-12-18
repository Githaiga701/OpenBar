package keychain

import (
	"errors"
	"os"
	"testing"
)

type counting struct {
	Store
	gets, sets, deletes int
}

func (c *counting) Get(a string) (string, error) { c.gets++; return c.Store.Get(a) }
func (c *counting) Set(a, s string) error        { c.sets++; return c.Store.Set(a, s) }
func (c *counting) Delete(a string) error        { c.deletes++; return c.Store.Delete(a) }

func TestMemoryRoundTrip(t *testing.T) {
	s := Memory()
	if _, err := s.Get("x"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing: %v", err)
	}
	if err := s.Set("exchange/account-01", "k"); err != nil {
		t.Fatal(err)
	}
	if v, err := s.Get("exchange/account-01"); err != nil || v != "k" {
		t.Fatalf("got %q %v", v, err)
	}
	if err := s.Delete("exchange/account-01"); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete("exchange/account-01"); err != nil {
		t.Fatal("deleting a missing secret:", err)
	}
}

func TestAccountNamesNeedNoQuoting(t *testing.T) {
	for _, bad := range []string{"", "a b", `a"b`, "a\nb", "a;b", "a$b", "密码"} {
		if checkAccount(bad) == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	for _, good := range []string{"tq-password", "exchange/legacy-bitget-spot-classic-false", "exchange/account-0a1b"} {
		if err := checkAccount(good); err != nil {
			t.Errorf("refused %q: %v", good, err)
		}
	}
}

func TestCacheAsksTheStoreOnlyOnChange(t *testing.T) {
	inner := &counting{Store: Memory()}
	c := cached(inner)
	c.Get("a")
	c.Get("a")
	c.Set("a", "1")
	c.Set("a", "1")
	c.Get("a")
	c.Delete("a")
	c.Delete("a")
	if inner.gets != 1 || inner.sets != 1 || inner.deletes != 1 {
		t.Fatalf("gets %d sets %d deletes %d", inner.gets, inner.sets, inner.deletes)
	}
	if _, err := c.Get("a"); !errors.Is(err, ErrNotFound) {
		t.Fatal("deleted secret still read")
	}
}

func TestCachedNilIsNil(t *testing.T) {
	if cached(nil) != nil {
		t.Fatal("a nil store must stay a nil interface")
	}
}

// TestSystemStoreLive writes, reads and deletes one entry in the real
// Credential Manager or keychain: OPENBAR_KEYCHAIN_LIVE=1 go test ./keychain
func TestSystemStoreLive(t *testing.T) {
	if os.Getenv("OPENBAR_KEYCHAIN_LIVE") == "" {
		t.Skip("set OPENBAR_KEYCHAIN_LIVE=1 to touch the system store")
	}
	s := platformStore()
	if s == nil {
		t.Skip("no system store on this platform")
	}
	const account = "test/live-check"
	secret := "line one\nline two — 快期 \"quoted\" $x;"
	if err := s.Set(account, secret); err != nil {
		t.Fatal(err)
	}
	defer s.Delete(account)
	if v, err := s.Get(account); err != nil || v != secret {
		t.Fatalf("got %q %v", v, err)
	}
	if err := s.Set(account, "changed"); err != nil {
		t.Fatal(err)
	}
	if v, _ := s.Get(account); v != "changed" {
		t.Fatalf("overwrite got %q", v)
	}
	if err := s.Delete(account); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(account); !errors.Is(err, ErrNotFound) {
		t.Fatalf("after delete: %v", err)
	}
	if err := s.Delete(account); err != nil {
		t.Fatal("deleting twice:", err)
	}
}

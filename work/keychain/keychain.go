// Package keychain keeps OpenBar's secrets (exchange API keys, data feed
// logins) in the operating system's credential store instead of in plain
// JSON files: Windows Credential Manager and the macOS login keychain.
// Elsewhere Default is nil and callers keep their old files.
package keychain

import (
	"errors"
	"fmt"
	"sync"
)

// service names OpenBar's entries in the system store.
const service = "OpenBar"

// ErrNotFound is returned by Get for an account the store does not hold.
var ErrNotFound = errors.New("keychain: no such secret")

// Store keeps short secrets by account name.
type Store interface {
	Get(account string) (string, error)
	Set(account, secret string) error
	Delete(account string) error // deleting what is not there is no error
}

// Default is the system store, nil where OpenBar has none. Tests set it to
// nil so they never touch the real store.
var Default = cached(platformStore())

// checkAccount allows names that need no quoting in any store's syntax.
func checkAccount(account string) error {
	if account == "" || len(account) > 200 {
		return fmt.Errorf("keychain: bad account name %q", account)
	}
	for _, r := range account {
		ok := r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '.' || r == '_' || r == '-' || r == '/'
		if !ok {
			return fmt.Errorf("keychain: bad account name %q", account)
		}
	}
	return nil
}

// Memory is a store that lives as long as the process, for tests.
func Memory() Store { return &memory{m: map[string]string{}} }

type memory struct {
	mu sync.Mutex
	m  map[string]string
}

func (s *memory) Get(account string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.m[account]
	if !ok {
		return "", ErrNotFound
	}
	return v, nil
}

func (s *memory) Set(account, secret string) error {
	if err := checkAccount(account); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.m[account] = secret
	return nil
}

func (s *memory) Delete(account string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.m, account)
	return nil
}

// cached remembers what the inner store holds, so that saving settings
// that did not change asks the system store nothing.
func cached(inner Store) Store {
	if inner == nil {
		return nil
	}
	return &cache{inner: inner, known: map[string]entry{}}
}

type entry struct {
	value   string
	present bool
}

type cache struct {
	inner Store
	mu    sync.Mutex
	known map[string]entry
}

func (c *cache) Get(account string) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if e, ok := c.known[account]; ok {
		if !e.present {
			return "", ErrNotFound
		}
		return e.value, nil
	}
	v, err := c.inner.Get(account)
	switch {
	case err == nil:
		c.known[account] = entry{v, true}
	case errors.Is(err, ErrNotFound):
		c.known[account] = entry{}
	}
	return v, err
}

func (c *cache) Set(account, secret string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if e, ok := c.known[account]; ok && e.present && e.value == secret {
		return nil
	}
	delete(c.known, account)
	if err := c.inner.Set(account, secret); err != nil {
		return err
	}
	c.known[account] = entry{secret, true}
	return nil
}

func (c *cache) Delete(account string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if e, ok := c.known[account]; ok && !e.present {
		return nil
	}
	delete(c.known, account)
	if err := c.inner.Delete(account); err != nil {
		return err
	}
	c.known[account] = entry{}
	return nil
}

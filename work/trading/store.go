package trading

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"candle/keychain"
)

type storedConfig struct {
	ID, Name                   string
	Default                    bool
	Exchange                   Exchange
	Market                     Market
	AccountMode                string
	APIKey, Secret, Passphrase string `json:",omitempty"`
	Demo                       bool
	// Keychain: the key, secret and passphrase are in the system keychain
	// under secretAccount, not in this file.
	Keychain bool `json:",omitempty"`
}

// storedSecrets is what one account keeps in the keychain.
type storedSecrets struct {
	APIKey, Secret, Passphrase string `json:",omitempty"`
}

// secretAccount names an account's entry in the keychain.
func secretAccount(c Config) string { return "exchange/" + ProfileID(c) }

// LoadConfigs reads the accounts, their secrets from the system keychain
// where it has them. Secrets still in the file, as saved before OpenBar
// used the keychain, move to it: the file is saved again without them.
func LoadConfigs(path string) ([]Config, error) { return loadConfigs(path, keychain.Default) }

// SaveConfigs saves the accounts, their secrets in the system keychain
// when there is one and in the file otherwise.
func SaveConfigs(path string, configs []Config) error {
	return saveConfigs(path, configs, keychain.Default)
}

func loadConfigs(path string, ks keychain.Store) ([]Config, error) {
	info, e := os.Lstat(path)
	if errors.Is(e, os.ErrNotExist) {
		return nil, nil
	}
	if e != nil {
		return nil, errors.New("Cannot read exchange credentials")
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("Exchange credentials must be a regular file")
	}
	b, e := os.ReadFile(path)
	if e != nil {
		return nil, errors.New("Cannot read exchange credentials")
	}
	if len(b) > 1024*1024 {
		return nil, errors.New("Exchange credentials file is too large")
	}
	var records []storedConfig
	if json.Unmarshal(b, &records) != nil {
		return nil, errors.New("Invalid exchange credentials file")
	}
	var out []Config
	plain := false
	for _, r := range records {
		cfg := Config{ID: r.ID, Name: r.Name, Default: r.Default, Exchange: r.Exchange, Market: r.Market, AccountMode: r.AccountMode, APIKey: r.APIKey, Secret: r.Secret, Passphrase: r.Passphrase, Demo: r.Demo}
		if r.Keychain {
			if ks == nil {
				return nil, errors.New("Exchange credentials are in a system keychain this system does not have")
			}
			v, e := ks.Get(secretAccount(cfg))
			if errors.Is(e, keychain.ErrNotFound) {
				return nil, fmt.Errorf("The keys of exchange account %q are missing from the system keychain: add the account again", cfg.Name)
			}
			if e != nil {
				return nil, errors.New("Cannot read exchange credentials from the system keychain")
			}
			var sec storedSecrets
			if json.Unmarshal([]byte(v), &sec) != nil {
				return nil, errors.New("Invalid exchange credentials in the system keychain")
			}
			cfg.APIKey, cfg.Secret, cfg.Passphrase = sec.APIKey, sec.Secret, sec.Passphrase
		} else if r.APIKey != "" || r.Secret != "" || r.Passphrase != "" {
			plain = true
		}
		if e := cfg.Validate(); e != nil {
			return nil, e
		}
		out = append(out, cfg)
	}
	if e := validateProfiles(out); e != nil {
		return nil, e
	}
	if plain && ks != nil {
		// Best effort: if it fails, the file keeps working as it was.
		_ = saveConfigs(path, out, ks)
	}
	return out, nil
}

func validateProfiles(configs []Config) error {
	seen := map[string]bool{}
	defaults := 0
	for _, c := range configs {
		id := ProfileID(c)
		if seen[id] {
			return errors.New("Duplicate exchange account")
		}
		seen[id] = true
		if c.Default {
			defaults++
		}
		if len(c.ID) > 128 || len(c.Name) > 120 {
			return errors.New("Exchange account name or ID is too long")
		}
	}
	if defaults > 1 {
		return errors.New("Only one default exchange account is allowed")
	}
	return nil
}

// saveConfigs atomically replaces a private credential file. Use a dedicated directory outside settings sync.
func saveConfigs(path string, configs []Config, ks keychain.Store) error {
	var records []storedConfig
	if e := validateProfiles(configs); e != nil {
		return e
	}
	for _, c := range configs {
		if e := c.Validate(); e != nil {
			return e
		}
	}
	keep := map[string]bool{}
	for _, c := range configs {
		r := storedConfig{ID: c.ID, Name: c.Name, Default: c.Default, Exchange: c.Exchange, Market: c.Market, AccountMode: c.AccountMode, APIKey: c.APIKey, Secret: c.Secret, Passphrase: c.Passphrase, Demo: c.Demo}
		if ks != nil {
			sec, e := json.Marshal(storedSecrets{c.APIKey, c.Secret, c.Passphrase})
			if e != nil {
				return e
			}
			if e = ks.Set(secretAccount(c), string(sec)); e != nil {
				return errors.New("Cannot save exchange credentials to the system keychain")
			}
			keep[secretAccount(c)] = true
			r.APIKey, r.Secret, r.Passphrase, r.Keychain = "", "", "", true
		}
		records = append(records, r)
	}
	stale := keychainAccounts(path)
	b, e := json.MarshalIndent(records, "", "  ")
	if e != nil {
		return e
	}
	dir := filepath.Dir(path)
	if e = os.MkdirAll(dir, 0o700); e != nil {
		return errors.New("Cannot create exchange credentials directory")
	}
	info, e := os.Lstat(dir)
	if e != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return errors.New("Exchange credentials directory must be a real directory")
	}
	if e = os.Chmod(dir, 0o700); e != nil {
		return e
	}
	if info, e = os.Lstat(path); e == nil && !info.Mode().IsRegular() {
		return errors.New("Exchange credentials must be a regular file")
	}
	f, e := os.CreateTemp(dir, ".accounts-*")
	if e != nil {
		return e
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if e = f.Chmod(0o600); e == nil {
		_, e = f.Write(b)
	}
	if e == nil {
		e = f.Sync()
	}
	closeErr := f.Close()
	if e == nil {
		e = closeErr
	}
	if e != nil {
		return errors.New("Cannot save exchange credentials")
	}
	if e = os.Rename(tmp, path); e != nil {
		return errors.New("Cannot replace exchange credentials")
	}
	if ks != nil {
		for _, a := range stale {
			if !keep[a] {
				_ = ks.Delete(a) // an account removed: its keys go too
			}
		}
	}
	return nil
}

// keychainAccounts are the keychain entries of the accounts the file at
// path has now, so that saving can remove those of accounts deleted.
func keychainAccounts(path string) []string {
	b, e := os.ReadFile(path)
	if e != nil {
		return nil
	}
	var records []storedConfig
	if json.Unmarshal(b, &records) != nil {
		return nil
	}
	var out []string
	for _, r := range records {
		if r.Keychain {
			out = append(out, secretAccount(Config{ID: r.ID, Exchange: r.Exchange, Market: r.Market, AccountMode: r.AccountMode, Demo: r.Demo}))
		}
	}
	return out
}

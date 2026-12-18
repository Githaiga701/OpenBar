//go:build !windows && !darwin

package keychain

// platformStore is nil where OpenBar knows no system store: secrets stay in
// their files, as before.
func platformStore() Store { return nil }

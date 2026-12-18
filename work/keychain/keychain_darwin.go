package keychain

import (
	"bytes"
	"encoding/hex"
	"errors"
	"fmt"
	"os/exec"
	"strings"
)

// macOS keeps the secrets in the login keychain as generic passwords of the
// service OpenBar, through /usr/bin/security. The password is the secret in
// hex, so any bytes survive security's printing, and Set hands it over on
// security's standard input, never in its arguments, where ps would show
// it. Entries made by security need no prompt when OpenBar is rebuilt.

const securityBin = "/usr/bin/security"

// errSecItemNotFound is security's exit status for a missing item.
const errSecItemNotFound = 44

type macKeychain struct{}

func platformStore() Store { return macKeychain{} }

func notFound(err error) bool {
	var exit *exec.ExitError
	return errors.As(err, &exit) && exit.ExitCode() == errSecItemNotFound
}

func (macKeychain) Get(account string) (string, error) {
	if err := checkAccount(account); err != nil {
		return "", err
	}
	out, err := exec.Command(securityBin, "find-generic-password", "-s", service, "-a", account, "-w").Output()
	if notFound(err) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("keychain: find-generic-password: %w", err)
	}
	b, err := hex.DecodeString(strings.TrimSpace(string(out)))
	if err != nil {
		return "", errors.New("keychain: entry was not written by OpenBar")
	}
	return string(b), nil
}

func (k macKeychain) Set(account, secret string) error {
	if err := checkAccount(account); err != nil {
		return err
	}
	cmd := exec.Command(securityBin, "-i")
	cmd.Stdin = strings.NewReader(fmt.Sprintf("add-generic-password -U -s %s -a %s -w %s\n", service, account, hex.EncodeToString([]byte(secret))))
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("keychain: add-generic-password: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	// security -i can exit 0 after a failed command: read it back.
	got, err := k.Get(account)
	if err != nil {
		return err
	}
	if got != secret {
		return errors.New("keychain: secret did not save")
	}
	return nil
}

func (macKeychain) Delete(account string) error {
	if err := checkAccount(account); err != nil {
		return err
	}
	err := exec.Command(securityBin, "delete-generic-password", "-s", service, "-a", account).Run()
	if err != nil && !notFound(err) {
		return fmt.Errorf("keychain: delete-generic-password: %w", err)
	}
	return nil
}

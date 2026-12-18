package keychain

import (
	"errors"
	"fmt"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Windows keeps the secrets in Credential Manager (Control Panel ›
// Credential Manager › Windows Credentials), as generic credentials named
// OpenBar/<account>, encrypted with the user's logon by DPAPI.

var (
	advapi32   = windows.NewLazySystemDLL("advapi32.dll")
	credWriteW = advapi32.NewProc("CredWriteW")
	credReadW  = advapi32.NewProc("CredReadW")
	credDelete = advapi32.NewProc("CredDeleteW")
	credFree   = advapi32.NewProc("CredFree")
)

const (
	credTypeGeneric         = 1
	credPersistLocalMachine = 2
	credMaxBlob             = 5 * 512 // CRED_MAX_CREDENTIAL_BLOB_SIZE
)

// credential is CREDENTIALW.
type credential struct {
	Flags              uint32
	Type               uint32
	TargetName         *uint16
	Comment            *uint16
	LastWritten        windows.Filetime
	CredentialBlobSize uint32
	CredentialBlob     *byte
	Persist            uint32
	AttributeCount     uint32
	Attributes         uintptr
	TargetAlias        *uint16
	UserName           *uint16
}

type credStore struct{}

func platformStore() Store { return credStore{} }

func target(account string) (*uint16, error) {
	if err := checkAccount(account); err != nil {
		return nil, err
	}
	return windows.UTF16PtrFromString(service + "/" + account)
}

func (credStore) Get(account string) (string, error) {
	t, err := target(account)
	if err != nil {
		return "", err
	}
	var c *credential
	r, _, e := credReadW.Call(uintptr(unsafe.Pointer(t)), credTypeGeneric, 0, uintptr(unsafe.Pointer(&c)))
	if r == 0 {
		if errors.Is(e, windows.ERROR_NOT_FOUND) {
			return "", ErrNotFound
		}
		return "", fmt.Errorf("keychain: CredRead: %w", e)
	}
	defer credFree.Call(uintptr(unsafe.Pointer(c)))
	return string(unsafe.Slice(c.CredentialBlob, c.CredentialBlobSize)), nil
}

func (credStore) Set(account, secret string) error {
	t, err := target(account)
	if err != nil {
		return err
	}
	if len(secret) > credMaxBlob {
		return errors.New("keychain: secret is too long for Credential Manager")
	}
	user, err := windows.UTF16PtrFromString(service)
	if err != nil {
		return err
	}
	blob := []byte(secret)
	c := credential{Type: credTypeGeneric, TargetName: t, UserName: user, Persist: credPersistLocalMachine, CredentialBlobSize: uint32(len(blob))}
	if len(blob) > 0 {
		c.CredentialBlob = &blob[0]
	}
	r, _, e := credWriteW.Call(uintptr(unsafe.Pointer(&c)), 0)
	runtime.KeepAlive(blob)
	if r == 0 {
		return fmt.Errorf("keychain: CredWrite: %w", e)
	}
	return nil
}

func (credStore) Delete(account string) error {
	t, err := target(account)
	if err != nil {
		return err
	}
	r, _, e := credDelete.Call(uintptr(unsafe.Pointer(t)), credTypeGeneric, 0)
	if r == 0 && !errors.Is(e, windows.ERROR_NOT_FOUND) {
		return fmt.Errorf("keychain: CredDelete: %w", e)
	}
	return nil
}

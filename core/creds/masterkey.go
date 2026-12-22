package creds

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
)

func msgMasterKeyBad(where string) string {
	return fmt.Sprintf("%s 里的主密钥损坏了", where)
}

// MasterKey seals every client's password (spec 2026-12-22 §5.6). One is made
// per installation and kept in the keychain on macOS.
type MasterKey [32]byte

// MasterKeyFile is where the master key is kept where there is no keychain:
// obfuscation only.
const MasterKeyFile = "master.key"

// masterKeyAccount is the keychain account the key is kept under, in
// KeychainService.
const masterKeyAccount = "master-key"

func newMasterKey() (MasterKey, error) {
	var k MasterKey
	_, err := rand.Read(k[:])
	return k, err
}

func decodeKey(s, where string) (MasterKey, error) {
	var k MasterKey
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil || len(b) != len(k) {
		return k, errors.New(msgMasterKeyBad(where))
	}
	copy(k[:], b)
	return k, nil
}

// keyFromKeychain reads the key from kc, making one only when kc says it has
// none: a keychain that cannot be read is an error, never a reason to make a
// new key and lose every sealed password.
func keyFromKeychain(kc interface {
	Store
	Writer
}) (MasterKey, error) {
	c, err := kc.Resolve(masterKeyAccount)
	if err == nil {
		return decodeKey(c.Password, "钥匙串")
	}
	if !errors.Is(err, ErrMiss) {
		return MasterKey{}, err
	}
	k, err := newMasterKey()
	if err != nil {
		return k, err
	}
	if err := kc.Set(masterKeyAccount, Credential{Password: base64.StdEncoding.EncodeToString(k[:])}); err != nil {
		return MasterKey{}, err
	}
	return k, nil
}

// keyFromFile reads the key from path, making it (0600) when there is none.
func keyFromFile(path string) (MasterKey, error) {
	data, err := os.ReadFile(path)
	if err == nil {
		return decodeKey(string(data), path)
	}
	if !errors.Is(err, os.ErrNotExist) {
		return MasterKey{}, err
	}
	k, err := newMasterKey()
	if err != nil {
		return k, err
	}
	if err := os.WriteFile(path, []byte(base64.StdEncoding.EncodeToString(k[:])), 0o600); err != nil {
		return MasterKey{}, err
	}
	return k, nil
}

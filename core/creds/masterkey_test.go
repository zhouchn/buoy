package creds

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

type lockedKeychain struct {
	m       map[string]Credential
	readErr error
}

func (s *lockedKeychain) Resolve(a string) (Credential, error) {
	if s.readErr != nil {
		return Credential{}, s.readErr
	}
	c, ok := s.m[a]
	if !ok {
		return Credential{}, ErrMiss
	}
	return c, nil
}
func (s *lockedKeychain) Set(a string, c Credential) error { s.m[a] = c; return nil }
func (s *lockedKeychain) Delete(a string) error            { delete(s.m, a); return nil }

func TestMasterKeyKeychainCreatesOnce(t *testing.T) {
	kc := &lockedKeychain{m: map[string]Credential{}}
	a, err := keyFromKeychain(kc)
	if err != nil {
		t.Fatal(err)
	}
	b, err := keyFromKeychain(kc)
	if err != nil || a != b {
		t.Errorf("第二次应读回同一把钥匙: %v", err)
	}
	if a == (MasterKey{}) {
		t.Errorf("钥匙全零")
	}
}

func TestMasterKeyKeychainReadErrorDoesNotOverwrite(t *testing.T) {
	kc := &lockedKeychain{m: map[string]Credential{}, readErr: errors.New("locked")}
	if _, err := keyFromKeychain(kc); err == nil {
		t.Fatal("读钥匙串出错应报错，不能生成新钥匙")
	}
	if len(kc.m) != 0 {
		t.Errorf("读出错时写了钥匙串")
	}
}

func TestMasterKeyFileFallback(t *testing.T) {
	path := filepath.Join(t.TempDir(), "master.key")
	a, err := keyFromFile(path)
	if err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(path)
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("权限 = %v, %v", fi.Mode().Perm(), err)
	}
	b, err := keyFromFile(path)
	if err != nil || a != b {
		t.Errorf("第二次应读回同一把钥匙: %v", err)
	}
}

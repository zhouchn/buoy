//go:build darwin

package creds

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"os/exec"
	"testing"
)

var testService string

func TestMain(m *testing.M) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	testService = "buoy-test-" + hex.EncodeToString(b)

	code := m.Run()

	// Safety net: remove any leftover test keychain entries.
	for {
		if exec.Command("/usr/bin/security",
			"delete-generic-password", "-s", testService,
		).Run() != nil {
			break
		}
	}

	os.Exit(code)
}

// TestKeychainRoundTrip: Set 后 Get 拿回同一份 Credential
func TestKeychainRoundTrip(t *testing.T) {
	s := NewKeychainStore(testService)
	w := s.(Writer)

	alias := "rt-test"
	t.Cleanup(func() { _ = w.Delete(alias) })

	cred := Credential{Username: "alice", Password: "s3cret"}
	if err := w.Set(alias, cred); err != nil {
		t.Fatalf("Set: %v", err)
	}

	got, err := s.Resolve(alias)
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if got.Username != cred.Username {
		t.Errorf("Username = %q, want %q", got.Username, cred.Username)
	}
	if got.Password != cred.Password {
		t.Errorf("Password = %q, want %q", got.Password, cred.Password)
	}
}

// TestKeychainNotFound: 未写入的别名返回 NotFoundError
func TestKeychainNotFound(t *testing.T) {
	s := NewKeychainStore(testService)
	_, err := s.Resolve("nonexistent-alias")
	if err == nil {
		t.Fatal("expected error for missing alias")
	}
	if !errors.Is(err, ErrMiss) {
		t.Errorf("expected ErrMiss in chain, got: %v", err)
	}
}

// TestKeychainOverwrite: 同别名二次 Set 覆盖而非报错
func TestKeychainOverwrite(t *testing.T) {
	s := NewKeychainStore(testService)
	w := s.(Writer)

	alias := "ow-test"
	t.Cleanup(func() { _ = w.Delete(alias) })

	first := Credential{Username: "alice", Password: "first-pass"}
	second := Credential{Username: "bob", Password: "second-pass"}

	if err := w.Set(alias, first); err != nil {
		t.Fatalf("Set first: %v", err)
	}
	if err := w.Set(alias, second); err != nil {
		t.Fatalf("Set second: %v", err)
	}

	got, err := s.Resolve(alias)
	if err != nil {
		t.Fatalf("Resolve after overwrite: %v", err)
	}
	if got.Username != second.Username {
		t.Errorf("Username = %q, want %q", got.Username, second.Username)
	}
	if got.Password != second.Password {
		t.Errorf("Password = %q, want %q", got.Password, second.Password)
	}
}

// TestKeychainDelete: Delete 后 Get 返回 NotFoundError
func TestKeychainDelete(t *testing.T) {
	s := NewKeychainStore(testService)
	w := s.(Writer)

	alias := "del-test"
	cred := Credential{Username: "alice", Password: "s3cret"}

	if err := w.Set(alias, cred); err != nil {
		t.Fatalf("Set: %v", err)
	}
	if err := w.Delete(alias); err != nil {
		t.Fatalf("Delete: %v", err)
	}

	_, err := s.Resolve(alias)
	if err == nil {
		t.Fatal("expected error after Delete")
	}
	if !errors.Is(err, ErrMiss) {
		t.Errorf("expected ErrMiss after Delete, got: %v", err)
	}
}

// TestKeychainSpecialChars: 密码含空格、引号、反斜杠、中文，round-trip 后一致。
// shell 转义错误会让密码静默变样，连不上还查不出原因。
func TestKeychainSpecialChars(t *testing.T) {
	s := NewKeychainStore(testService)
	w := s.(Writer)

	alias := "special-test"
	t.Cleanup(func() { _ = w.Delete(alias) })

	cred := Credential{
		Username: "user with spaces",
		Password: "p@ss \"word'\\中文测试",
	}

	if err := w.Set(alias, cred); err != nil {
		t.Fatalf("Set: %v", err)
	}

	got, err := s.Resolve(alias)
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if got.Username != cred.Username {
		t.Errorf("Username = %q, want %q", got.Username, cred.Username)
	}
	if got.Password != cred.Password {
		t.Errorf("Password = %q, want %q", got.Password, cred.Password)
	}
}

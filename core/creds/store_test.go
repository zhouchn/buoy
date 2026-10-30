package creds

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEnvStoreResolves(t *testing.T) {
	t.Setenv("BUOY_CRED_TGT_A_USERNAME", "alice")
	t.Setenv("BUOY_CRED_TGT_A_PASSWORD", "s3cret")

	s := NewEnvStore("BUOY_CRED")
	cred, err := s.Resolve("tgt-a")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cred.Username != "alice" {
		t.Errorf("Username mismatch: got %q, want %q", cred.Username, "alice")
	}
	if cred.Password != "s3cret" {
		t.Error("Password mismatch")
	}
}

func TestEnvStoreNotFound(t *testing.T) {
	s := NewEnvStore("BUOY_CRED")
	_, err := s.Resolve("nonexistent")
	if err == nil {
		t.Fatal("expected error for missing env vars")
	}
}

func TestEnvStorePartialVars(t *testing.T) {
	t.Run("only username set", func(t *testing.T) {
		t.Setenv("PARTIAL_TEST_FOO_USERNAME", "alice")
		s := NewEnvStore("PARTIAL_TEST")
		_, err := s.Resolve("foo")
		if err == nil {
			t.Fatal("expected error when only USERNAME is set")
		}
		msg := err.Error()
		if !strings.Contains(msg, "PARTIAL_TEST_FOO_PASSWORD") {
			t.Errorf("error should name missing var, got: %v", err)
		}
	})

	t.Run("only password set", func(t *testing.T) {
		t.Setenv("PARTIAL_TEST_BAR_PASSWORD", "secret")
		s := NewEnvStore("PARTIAL_TEST")
		_, err := s.Resolve("bar")
		if err == nil {
			t.Fatal("expected error when only PASSWORD is set")
		}
		msg := err.Error()
		if !strings.Contains(msg, "PARTIAL_TEST_BAR_USERNAME") {
			t.Errorf("error should name missing var, got: %v", err)
		}
	})
}

func TestFileStoreResolves(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "creds.yaml")
	content := `
staging:
  username: bob
  password: hunter2
`
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}

	s, err := NewFileStore(p)
	if err != nil {
		t.Fatalf("NewFileStore: %v", err)
	}
	cred, err := s.Resolve("staging")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cred.Username != "bob" {
		t.Errorf("Username mismatch: got %q, want %q", cred.Username, "bob")
	}
	if cred.Password != "hunter2" {
		t.Error("Password mismatch")
	}
}

func TestFileStoreNotFound(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "creds.yaml")
	content := `
staging:
  username: bob
  password: hunter2
`
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}

	s, err := NewFileStore(p)
	if err != nil {
		t.Fatalf("NewFileStore: %v", err)
	}
	_, err = s.Resolve("missing")
	if err == nil {
		t.Fatal("expected error for missing alias in file store")
	}
}

func TestChainFallsThrough(t *testing.T) {
	// First store: env store with no matching vars set -> miss
	env := NewEnvStore("CHAIN_TEST_EMPTY")

	// Second store: file store with the alias -> hit
	dir := t.TempDir()
	p := filepath.Join(dir, "creds.yaml")
	content := `
prod:
  username: carol
  password: p4ssw0rd
`
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	file, err := NewFileStore(p)
	if err != nil {
		t.Fatalf("NewFileStore: %v", err)
	}

	chain := Chain{env, file}
	cred, err := chain.Resolve("prod")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cred.Username != "carol" {
		t.Errorf("Username mismatch: got %q, want %q", cred.Username, "carol")
	}
	if cred.Password != "p4ssw0rd" {
		t.Error("Password mismatch")
	}
}

func TestNotFoundNamesAlias(t *testing.T) {
	// Empty chain: every resolve must fail
	chain := Chain{}
	_, err := chain.Resolve("missing-alias")
	if err == nil {
		t.Fatal("expected error from empty chain")
	}

	var nfe *NotFoundError
	if !errors.As(err, &nfe) {
		t.Fatalf("error type = %T, want *NotFoundError", err)
	}
	if nfe.Alias != "missing-alias" {
		t.Errorf("Alias = %q, want %q", nfe.Alias, "missing-alias")
	}

	msg := err.Error()
	if !strings.Contains(msg, "missing-alias") {
		t.Errorf("error message %q does not contain alias", msg)
	}

	// Now test with actual backends so their names appear
	env := NewEnvStore("NF_TEST")
	dir := t.TempDir()
	p := filepath.Join(dir, "creds.yaml")
	if err := os.WriteFile(p, []byte("x:\n  username: u\n  password: p\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	file, err2 := NewFileStore(p)
	if err2 != nil {
		t.Fatal(err2)
	}

	chain2 := Chain{env, file}
	_, err = chain2.Resolve("missing-alias")
	if err == nil {
		t.Fatal("expected error")
	}
	if !errors.As(err, &nfe) {
		t.Fatalf("error type = %T, want *NotFoundError", err)
	}

	msg = err.Error()
	if !strings.Contains(msg, "missing-alias") {
		t.Errorf("error message %q does not contain alias", msg)
	}
	// Must mention the backend names that were tried
	if !strings.Contains(msg, "env") {
		t.Errorf("error message %q does not mention env backend", msg)
	}
	if !strings.Contains(msg, "file") {
		t.Errorf("error message %q does not mention file backend", msg)
	}
}

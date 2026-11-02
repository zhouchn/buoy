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

// ---------------------------------------------------------------------------
// Minor + Gap 6: Chain 不能把「半截凭证」这种精确错误替换成 NotFoundError
//
// CI 里 env 就是那个后端，打错一个 ..._PASSWORD 会被说成「别名未找到」，
// 把人指向错误的文件去排查。后面还有一个能解析出同名别名的后端时，
// 这个有用的消息被毁得最彻底——而且还会悄悄用上另一套凭证。
// ---------------------------------------------------------------------------

func TestChainSurfacesHalfSetEnvCredential(t *testing.T) {
	t.Setenv("BUOY_CRED_TGT_A_USERNAME", "alice")
	// 故意不设置 BUOY_CRED_TGT_A_PASSWORD

	later := stubStore{creds: map[string]Credential{"tgt-a": {Username: "bob", Password: "s3cret"}}}
	chain := Chain{NewEnvStore("BUOY_CRED"), later}

	cred, err := chain.Resolve("tgt-a")
	if err == nil {
		t.Fatalf("期望报出环境变量只设了一半，实际解析成功（用的是 %q 那一套）", cred.Username)
	}
	var nf *NotFoundError
	if errors.As(err, &nf) {
		t.Errorf("不该退化成「别名未找到」: %v", err)
	}
	if !strings.Contains(err.Error(), "BUOY_CRED_TGT_A_PASSWORD") {
		t.Errorf("错误里应当点名没设置的那个环境变量: %v", err)
	}
	if strings.Contains(err.Error(), "s3cret") {
		t.Error("错误信息里绝不能出现密码")
	}
}

// 单纯的 miss 仍然继续往下找。
func TestChainFallsThroughOnPlainMiss(t *testing.T) {
	later := stubStore{creds: map[string]Credential{"tgt-a": {Username: "bob", Password: "pw"}}}
	chain := Chain{NewEnvStore("BUOY_CRED_NOTHING_SET"), later}

	cred, err := chain.Resolve("tgt-a")
	if err != nil {
		t.Fatalf("期望回落到后一个后端，实际: %v", err)
	}
	if cred.Username != "bob" {
		t.Errorf("Username = %q，期望 bob", cred.Username)
	}
}

// stubStore 是一个只在测试里用的内存后端。
type stubStore struct {
	creds map[string]Credential
}

func (s stubStore) Name() string { return "stub" }

func (s stubStore) Resolve(alias string) (Credential, error) {
	c, ok := s.creds[alias]
	if !ok {
		return Credential{}, ErrMiss
	}
	return c, nil
}

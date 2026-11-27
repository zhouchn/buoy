package creds

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// memKeychain is a keychain kept in memory.
type memKeychain map[string]Credential

func (m memKeychain) Resolve(a string) (Credential, error) {
	c, ok := m[a]
	if !ok {
		return Credential{}, ErrMiss
	}
	return c, nil
}
func (m memKeychain) Set(a string, c Credential) error { m[a] = c; return nil }
func (m memKeychain) Delete(a string) error            { delete(m, a); return nil }

func newPasswords(t *testing.T) (Passwords, memKeychain) {
	kc := memKeychain{}
	return Passwords{File: filepath.Join(t.TempDir(), "credentials.yaml"), Keychain: kc}, kc
}

func TestPasswordsFileRoundTripIsPrivate(t *testing.T) {
	p, kc := newPasswords(t)
	if err := p.Set("set/s/us", "pw1", false); err != nil {
		t.Fatal(err)
	}
	if got, err := p.Get("set/s/us"); err != nil || got != "pw1" {
		t.Fatalf("Get = %q, %v", got, err)
	}
	if len(kc) != 0 {
		t.Error("不受保护的密码不该进钥匙串")
	}
	fi, err := os.Stat(p.File)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Errorf("credentials.yaml 权限应是 0600，得到 %v", fi.Mode().Perm())
	}
}

// 受保护环境的密码只进钥匙串，文件里不出现；原来在文件里的一并删掉。
func TestPasswordsKeychainOnly(t *testing.T) {
	p, kc := newPasswords(t)
	_ = p.Set("env/prod", "old", false)
	if err := p.Set("env/prod", "secret", true); err != nil {
		t.Fatal(err)
	}
	if kc["env/prod"].Password != "secret" {
		t.Fatalf("应写进钥匙串, got %+v", kc)
	}
	data, _ := os.ReadFile(p.File)
	if len(data) > 0 && (strings.Contains(string(data), "secret") || strings.Contains(string(data), "env/prod")) {
		t.Errorf("文件里不该有受保护环境的密码:\n%s", data)
	}
	if got, _ := p.Get("env/prod"); got != "secret" {
		t.Errorf("Get = %q", got)
	}
}

// 读的顺序：环境变量 → 文件 → 钥匙串。
func TestPasswordsLookupOrder(t *testing.T) {
	p, kc := newPasswords(t)
	kc["set/s"] = Credential{Password: "from-keychain"}
	if got, _ := p.Get("set/s"); got != "from-keychain" {
		t.Errorf("只有钥匙串时 = %q", got)
	}
	_ = p.Set("set/s", "from-file", false)
	if got, _ := p.Get("set/s"); got != "from-file" {
		t.Errorf("文件应先于钥匙串, got %q", got)
	}
	t.Setenv("BUOY_PASSWORD_SET_S", "from-env")
	if got, _ := p.Get("set/s"); got != "from-env" {
		t.Errorf("环境变量应最先, got %q", got)
	}
}

func TestPasswordsMissAndDelete(t *testing.T) {
	p, kc := newPasswords(t)
	if _, err := p.Get("env/us"); !errors.Is(err, ErrMiss) {
		t.Fatalf("没有时应是 ErrMiss, got %v", err)
	}
	_ = p.Set("env/us", "a", false)
	kc["env/us"] = Credential{Password: "b"}
	if err := p.Delete("env/us"); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Get("env/us"); !errors.Is(err, ErrMiss) {
		t.Errorf("删了之后文件和钥匙串都不该还有, got %v", err)
	}
}

func TestPasswordEnvName(t *testing.T) {
	if got := PasswordEnvName("set/fw-21/us-staging"); got != "BUOY_PASSWORD_SET_FW_21_US_STAGING" {
		t.Errorf("got %q", got)
	}
}

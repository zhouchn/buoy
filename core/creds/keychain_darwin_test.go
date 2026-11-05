//go:build darwin

package creds

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os/exec"
	"strings"
	"sync"
	"testing"
)

var (
	testService     string
	testServiceOnce sync.Once
)

// keychainSetup initialises a random service name for the test run and
// registers a cleanup that removes all keychain entries under that name.
// It is safe to call from every test; sync.Once ensures the service name
// is generated exactly once.
func keychainSetup(t *testing.T) {
	t.Helper()
	testServiceOnce.Do(func() {
		b := make([]byte, 16)
		if _, err := rand.Read(b); err != nil {
			panic(err)
		}
		testService = "buoy-test-" + hex.EncodeToString(b)
	})

	// Each test registers its own cleanup via t.Cleanup in the test body.
	// This top-level cleanup is the safety net that runs after the entire
	// test binary finishes (the last t.Cleanup registered on the
	// top-level *testing.T runs last).
	t.Cleanup(func() {
		for {
			if exec.Command("/usr/bin/security",
				"delete-generic-password", "-s", testService,
			).Run() != nil {
				break
			}
		}
	})
}

// TestKeychainRoundTrip: Set 后 Get 拿回同一份 Credential
func TestKeychainRoundTrip(t *testing.T) {
	keychainSetup(t)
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
	keychainSetup(t)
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
	keychainSetup(t)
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
	keychainSetup(t)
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
//
// 子用例还覆盖了 hex/JSON 解码的边界：纯 ASCII 的合法偶数长度十六进制字符串
// 和合法 JSON 字面量都必须原样存取，不得被错误地二次解码。
func TestKeychainSpecialChars(t *testing.T) {
	keychainSetup(t)

	cases := []struct {
		name string
		cred Credential
	}{
		{
			name: "space_quote_backslash_chinese",
			cred: Credential{
				Username: "user with spaces",
				Password: "p@ss \"word'\\中文测试",
			},
		},
		{
			// 密码本身是合法的偶数长度十六进制字符串。
			// 如果 Resolve 把它当作 security(1) 的 hex 输出来解码，
			// 取回的密码就不再是 "deadbeef0123456789abcdef"。
			name: "password_looks_like_hex",
			cred: Credential{
				Username: "hexuser",
				Password: "deadbeef0123456789abcdef",
			},
		},
		{
			// 密码本身是合法 JSON。Resolve 的第一步 json.Unmarshal
			// 作用于整个信封，不会因嵌套 JSON 而误读字段。
			name: "password_is_valid_json",
			cred: Credential{
				Username: "jsonuser",
				Password: `{"a":1}`,
			},
		},
		{
			// 另一个合法 JSON 字面量。
			name: "password_is_json_null",
			cred: Credential{
				Username: "nulluser",
				Password: "null",
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := NewKeychainStore(testService)
			w := s.(Writer)

			alias := "special-" + tc.name
			t.Cleanup(func() { _ = w.Delete(alias) })

			if err := w.Set(alias, tc.cred); err != nil {
				t.Fatalf("Set: %v", err)
			}

			got, err := s.Resolve(alias)
			if err != nil {
				t.Fatalf("Resolve: %v", err)
			}
			if got.Username != tc.cred.Username {
				t.Errorf("Username = %q, want %q", got.Username, tc.cred.Username)
			}
			if got.Password != tc.cred.Password {
				t.Errorf("Password = %q, want %q", got.Password, tc.cred.Password)
			}
		})
	}
}

// I6：写入失败时不得毁掉已有凭证。
//
// 旧实现是「先无条件删除，再新增」，于是任何一次新增失败都会让用户在
// 「保存失败」之后连旧凭证也一起丢掉。这里用一个必定被 security(1) 拒绝的
// 超长账户名制造失败，然后检查原有凭证是否还在。
func TestKeychainFailedSetKeepsExistingCredential(t *testing.T) {
	keychainSetup(t)
	s := NewKeychainStore(testService)
	w := s.(Writer)

	alias := "survive-test"
	t.Cleanup(func() { _ = w.Delete(alias) })

	original := Credential{Username: "alice", Password: "original-pass"}
	if err := w.Set(alias, original); err != nil {
		t.Fatalf("Set original: %v", err)
	}

	// 4096 个字节的密码会让 security(1) 失败（钥匙串条目有长度上限）。
	huge := Credential{Username: "alice", Password: strings.Repeat("x", 1<<20)}
	if err := w.Set(alias, huge); err == nil {
		t.Skip("这台机器上的 security(1) 接受了超长密码，无法制造写入失败")
	}

	got, err := s.Resolve(alias)
	if err != nil {
		t.Fatalf("写入失败之后原有凭证不见了: %v", err)
	}
	if got.Password != original.Password {
		t.Errorf("Password = %q, want %q（写入失败不该改动已有凭证）",
			got.Password, original.Password)
	}
}

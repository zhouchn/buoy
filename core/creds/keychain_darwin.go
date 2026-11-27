//go:build darwin

package creds

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strings"
)

// ---------------------------------------------------------------------------
// User-facing message templates
// ---------------------------------------------------------------------------

func msgKeychainNotFound(alias string) string {
	return fmt.Sprintf("钥匙串里没有别名 %q 的凭证", alias)
}

func msgKeychainFailed(op string) string {
	return fmt.Sprintf("钥匙串操作 %s 失败", op)
}

// ---------------------------------------------------------------------------
// keychainStore — 纯 Go 实现，通过 /usr/bin/security 操作 macOS 钥匙串
// ---------------------------------------------------------------------------

// keychainPayload is the JSON envelope stored in the keychain password field
// so that both username and password survive a round trip through a single
// generic-password entry.
type keychainPayload struct {
	U string `json:"u"`
	P string `json:"p"`
}

type keychainStore struct {
	service string
}

// NewKeychainStore 返回读写 macOS 登录钥匙串的 Store。
// service 是钥匙串条目的服务名，别名作为账户名。
func NewKeychainStore(service string) Store {
	return &keychainStore{service: service}
}

func (s *keychainStore) Name() string { return "keychain" }

func (s *keychainStore) Resolve(alias string) (Credential, error) {
	out, err := exec.Command("/usr/bin/security",
		"find-generic-password",
		"-s", s.service,
		"-a", alias,
		"-w",
	).Output()
	if err != nil {
		if isKeychainItemNotFound(err) {
			return Credential{}, fmt.Errorf("%s: %w", msgKeychainNotFound(alias), ErrMiss)
		}
		return Credential{}, fmt.Errorf("%s: %w", msgKeychainFailed("find-generic-password"), err)
	}

	raw := strings.TrimSuffix(string(out), "\n")

	// security(1) -w returns hex when the value contains non-ASCII bytes.
	// Try JSON first; on failure try hex-decode then JSON.
	var p keychainPayload
	if err := json.Unmarshal([]byte(raw), &p); err != nil {
		decoded, hexErr := hex.DecodeString(raw)
		if hexErr != nil {
			return Credential{}, fmt.Errorf("%s: %w", msgKeychainFailed("解析凭证"), err)
		}
		if err2 := json.Unmarshal(decoded, &p); err2 != nil {
			return Credential{}, fmt.Errorf("%s: %w", msgKeychainFailed("解析凭证"), err2)
		}
	}
	return Credential{Username: p.U, Password: p.P}, nil
}

func (s *keychainStore) Set(alias string, c Credential) error {
	payload, err := json.Marshal(keychainPayload{U: c.Username, P: c.Password})
	if err != nil {
		return fmt.Errorf("%s: %w", msgKeychainFailed("编码凭证"), err)
	}

	// -U 原地更新已有条目，不存在则新建。
	//
	// 此前是「先无条件删除，再新增」：一旦新增失败（钥匙串锁定、用户在弹窗里
	// 拒绝访问、security 不可用），之前能用的凭证已经没了，而用户看到的只有
	// 「保存凭证 X 失败」——他从此跑不了这个环境，也不知道旧凭证是被毁了，
	// 而不仅仅是没被替换。
	if err := exec.Command("/usr/bin/security",
		"add-generic-password",
		"-U",
		"-s", s.service,
		"-a", alias,
		"-w", string(payload),
	).Run(); err != nil {
		return fmt.Errorf("%s: %w", msgKeychainFailed("add-generic-password"), err)
	}
	return nil
}

func (s *keychainStore) Delete(alias string) error {
	if err := exec.Command("/usr/bin/security",
		"delete-generic-password",
		"-s", s.service,
		"-a", alias,
	).Run(); err != nil {
		return fmt.Errorf("%s: %w", msgKeychainFailed("delete-generic-password"), err)
	}
	return nil
}

// isKeychainItemNotFound reports whether the error from a security(1)
// subcommand is the "item not found" exit code (44 = errSecItemNotFound).
func isKeychainItemNotFound(err error) bool {
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return exitErr.ExitCode() == 44
	}
	return false
}

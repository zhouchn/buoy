//go:build !darwin

package creds

import "fmt"

// ---------------------------------------------------------------------------
// User-facing message templates
// ---------------------------------------------------------------------------

func msgKeychainUnsupported() string {
	return "当前平台不支持钥匙串"
}

// ---------------------------------------------------------------------------
// Writer — 桌面端保存/删除凭证的写入接口（与 darwin 版定义一致）
// ---------------------------------------------------------------------------

// Writer provides write access to a credential backend.
// The desktop UI calls Set when the user fills in a missing credential,
// and Delete when they clear one.
type Writer interface {
	Set(alias string, c Credential) error
	Delete(alias string) error
}

// ---------------------------------------------------------------------------
// keychainStore — 非 darwin 平台的占位实现
// ---------------------------------------------------------------------------

type keychainStore struct{}

// NewKeychainStore 返回读写 macOS 登录钥匙串的 Store。
// 非 darwin 平台返回一个所有操作都报"当前平台不支持"的 Store。
func NewKeychainStore(_ string) Store {
	return &keychainStore{}
}

func (s *keychainStore) Name() string { return "keychain" }

func (s *keychainStore) Resolve(_ string) (Credential, error) {
	return Credential{}, fmt.Errorf("%s: %w", msgKeychainUnsupported(), ErrMiss)
}

func (s *keychainStore) Set(_ string, _ Credential) error {
	return fmt.Errorf("%s", msgKeychainUnsupported())
}

func (s *keychainStore) Delete(_ string) error {
	return fmt.Errorf("%s", msgKeychainUnsupported())
}

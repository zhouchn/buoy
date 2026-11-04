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

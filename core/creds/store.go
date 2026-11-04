// Package creds provides a pluggable credential resolution layer.
// YAML configs reference credentials by alias; this package resolves
// aliases to actual username/password pairs via one or more backends.
package creds

import (
	"errors"
	"fmt"
	"strings"
)

// Credential holds a resolved username and password pair.
type Credential struct {
	Username string
	Password string
}

// Store resolves a credential alias to a Credential.
type Store interface {
	Resolve(alias string) (Credential, error)
}

// Writer provides write access to a credential backend.
// The desktop UI calls Set when the user fills in a missing credential,
// and Delete when they clear one.
type Writer interface {
	Set(alias string, c Credential) error
	Delete(alias string) error
}

// namer is optionally implemented by a Store to provide a human-readable
// backend name for error reporting. If not implemented, "unknown" is used.
type namer interface {
	Name() string
}

func storeName(s Store) string {
	if n, ok := s.(namer); ok {
		return n.Name()
	}
	return "unknown"
}

// ErrMiss 表示「这个后端里没有这个别名」——一次单纯的未命中，Chain 应当
// 继续问下一个后端。任何别的错误（比如环境变量只设了一半）都是配置问题，
// Chain 必须原样抛出：把它替换成「别名未找到」会把人指向错误的文件，
// 而继续往下找还会悄悄用上另一套凭证。
var ErrMiss = errors.New("凭证别名未命中")

// NotFoundError is returned when no backend in a Chain can resolve an alias.
type NotFoundError struct {
	Alias    string
	Backends []string
}

func (e *NotFoundError) Error() string {
	if len(e.Backends) == 0 {
		return fmt.Sprintf("凭证别名 %q 未找到（未配置任何凭证后端）", e.Alias)
	}
	return fmt.Sprintf("凭证别名 %q 未找到（已尝试: %s）", e.Alias, strings.Join(e.Backends, ", "))
}

// Chain is an ordered list of Stores. Resolve tries each in order and
// returns the first successful result. If all fail, it returns a
// *NotFoundError listing the alias and every backend that was tried.
type Chain []Store

// Resolve tries each Store in order. The first hit wins.
// If every Store misses, a *NotFoundError is returned.
func (c Chain) Resolve(alias string) (Credential, error) {
	var tried []string
	for _, s := range c {
		cred, err := s.Resolve(alias)
		if err == nil {
			return cred, nil
		}
		if !errors.Is(err, ErrMiss) {
			// 不是未命中，而是这个后端自己配错了：原样抛出。
			return Credential{}, fmt.Errorf("%s: %w", msgBackendFailed(storeName(s), alias), err)
		}
		tried = append(tried, storeName(s))
	}
	return Credential{}, &NotFoundError{Alias: alias, Backends: tried}
}

func msgBackendFailed(backend, alias string) string {
	return fmt.Sprintf("凭证后端 %s 解析别名 %q 失败", backend, alias)
}

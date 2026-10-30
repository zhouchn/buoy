// Package creds provides a pluggable credential resolution layer.
// YAML configs reference credentials by alias; this package resolves
// aliases to actual username/password pairs via one or more backends.
package creds

import (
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
		tried = append(tried, storeName(s))
	}
	return Credential{}, &NotFoundError{Alias: alias, Backends: tried}
}

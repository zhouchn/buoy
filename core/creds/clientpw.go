package creds

import (
	"fmt"
	"os"
	"strings"
	"unicode"

	"github.com/morn/buoy/core/config"
)

func msgClientNoPassword(name string) string {
	return fmt.Sprintf("客户端 %s 没有设置密码", name)
}

// ClientPasswords gives a client's password: the process environment first
// (BUOY_PASSWORD_<ID>, for CI, which has no master key), then the sealed
// value in clients.yaml.
type ClientPasswords struct {
	Key MasterKey
}

// Get is c's password. None set is an error wrapping ErrMiss; one that
// cannot be opened wraps ErrUndecryptable.
func (p ClientPasswords) Get(c config.Client) (string, error) {
	if v, ok := os.LookupEnv(PasswordEnvName(c.ID)); ok {
		return v, nil
	}
	if c.Password == "" {
		return "", fmt.Errorf("%s: %w", msgClientNoPassword(c.DisplayName()), ErrMiss)
	}
	plain, err := Open(p.Key, c.Password)
	if err != nil {
		return "", fmt.Errorf("%s: %w", c.DisplayName(), err)
	}
	return plain, nil
}

// Seal is plain sealed with p's key, to store as Client.Password.
func (p ClientPasswords) Seal(plain string) (string, error) {
	return Seal(p.Key, plain)
}

// PasswordEnvName is the environment variable that gives a password by
// key — a client ID: BUOY_PASSWORD_ and the key upper-cased, everything but
// letters and digits turned into _.
func PasswordEnvName(key string) string {
	return "BUOY_PASSWORD_" + strings.Map(func(r rune) rune {
		if r < unicode.MaxASCII && (unicode.IsLetter(r) || unicode.IsDigit(r)) {
			return unicode.ToUpper(r)
		}
		return '_'
	}, key)
}

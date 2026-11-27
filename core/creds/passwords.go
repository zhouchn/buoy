package creds

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"unicode"

	goyaml "github.com/goccy/go-yaml"

	"github.com/morn/buoy/core/fsutil"
)

func msgPasswordNotSet(key string) string {
	return fmt.Sprintf("密码 %s 未设置", key)
}

func msgPasswordsFile(path string, err error) string {
	return fmt.Sprintf("密码文件 %s: %v", path, err)
}

func msgNoKeychain() string { return "没有可写的钥匙串，受保护环境的密码无处可存" }

func msgKeychainStillHas(key string) string {
	return fmt.Sprintf("钥匙串里的密码 %s 没能删掉", key)
}

// KeychainService is the keychain service Buoy's entries are kept under,
// the same for the desktop app and the command line.
const KeychainService = "com.buoy.desktop"

// Passwords keeps the passwords that go with a user name, by key (spec
// §7.12): the key names the layer that gave the user name, such as
// "set/fw21/us-staging". A password is never in a file that is shown or
// shared — only in File, kept private, or in the keychain.
//
// Get looks in the process environment first (BUOY_PASSWORD_…, for CI), then
// File, then Keychain.
type Passwords struct {
	// File is credentials.yaml in the data directory; "" for none.
	File string
	// Keychain is the login keychain, nil for none. Set and Delete need it
	// to be a Writer as well.
	Keychain Store
}

// passwordsFile is credentials.yaml's shape.
type passwordsFile struct {
	Passwords map[string]string `yaml:"passwords"`
}

// PasswordEnvName is the environment variable that gives key's password:
// BUOY_PASSWORD_ and the key upper-cased, everything but letters and digits
// turned into _.
func PasswordEnvName(key string) string {
	return "BUOY_PASSWORD_" + strings.Map(func(r rune) rune {
		if r < unicode.MaxASCII && (unicode.IsLetter(r) || unicode.IsDigit(r)) {
			return unicode.ToUpper(r)
		}
		return '_'
	}, key)
}

// Get is key's password. A key no source has is an error wrapping ErrMiss;
// a source that cannot be read is any other error.
func (p Passwords) Get(key string) (string, error) {
	if v, ok := os.LookupEnv(PasswordEnvName(key)); ok {
		return v, nil
	}
	m, err := p.read()
	if err != nil {
		return "", err
	}
	if v, ok := m[key]; ok {
		return v, nil
	}
	if p.Keychain != nil {
		c, err := p.Keychain.Resolve(key)
		if err == nil {
			return c.Password, nil
		}
		if !errors.Is(err, ErrMiss) {
			return "", err
		}
	}
	return "", fmt.Errorf("%s: %w", msgPasswordNotSet(key), ErrMiss)
}

// Has reports whether key has a password anywhere Get looks.
func (p Passwords) Has(key string) bool {
	_, err := p.Get(key)
	return err == nil
}

// Set keeps password as key's. keychainOnly — a protected environment's —
// puts it in the keychain and takes it out of File; otherwise it goes in
// File and an older one in the keychain goes, so the two never disagree.
func (p Passwords) Set(key, password string, keychainOnly bool) error {
	if keychainOnly {
		w, ok := p.Keychain.(Writer)
		if !ok {
			return errors.New(msgNoKeychain())
		}
		if err := w.Set(key, Credential{Password: password}); err != nil {
			return err
		}
		return p.edit(func(m map[string]string) { delete(m, key) })
	}
	if err := p.edit(func(m map[string]string) { m[key] = password }); err != nil {
		return err
	}
	p.forgetInKeychain(key)
	return nil
}

// Delete forgets key's password in File and the keychain. The process
// environment is not Buoy's to change.
func (p Passwords) Delete(key string) error {
	if err := p.edit(func(m map[string]string) { delete(m, key) }); err != nil {
		return err
	}
	p.forgetInKeychain(key)
	if p.Keychain != nil {
		if _, err := p.Keychain.Resolve(key); err == nil {
			return errors.New(msgKeychainStillHas(key))
		}
	}
	return nil
}

// forgetInKeychain removes key from the keychain if it is there; a keychain
// that cannot be written or has nothing under key is no error.
func (p Passwords) forgetInKeychain(key string) {
	if w, ok := p.Keychain.(Writer); ok {
		if _, err := p.Keychain.Resolve(key); err == nil {
			_ = w.Delete(key)
		}
	}
}

// read is File's passwords; a missing file has none.
func (p Passwords) read() (map[string]string, error) {
	if p.File == "" {
		return nil, nil
	}
	data, err := os.ReadFile(p.File)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, errors.New(msgPasswordsFile(p.File, err))
	}
	var f passwordsFile
	if err := goyaml.Unmarshal(data, &f); err != nil {
		return nil, errors.New(msgPasswordsFile(p.File, err))
	}
	return f.Passwords, nil
}

// edit changes File's passwords and writes it back, readable by its owner
// only. A file that could not be read is never written over: that would
// lose every password in it.
func (p Passwords) edit(change func(map[string]string)) error {
	if p.File == "" {
		return errors.New(msgPasswordsFile("", errors.New("没有密码文件")))
	}
	m, err := p.read()
	if err != nil {
		return err
	}
	if m == nil {
		m = map[string]string{}
	}
	change(m)
	data, err := goyaml.Marshal(passwordsFile{Passwords: m})
	if err != nil {
		return errors.New(msgPasswordsFile(p.File, err))
	}
	// 0600 在改名前就设好：密码从没有一刻对别人可读。
	if err := fsutil.WriteAtomic(p.File, data, 0o600); err != nil {
		return errors.New(msgPasswordsFile(p.File, err))
	}
	return nil
}

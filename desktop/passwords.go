package main

import (
	"path/filepath"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/creds"
)

// passwords is where the library's passwords are kept (spec §7.12): its
// credentials.yaml, and the keychain for protected environments.
func (a *app) passwords() creds.Passwords {
	p := creds.Passwords{}
	if a.lib != nil && a.lib.Dir != "" {
		p.File = filepath.Join(a.lib.Dir, config.CredentialsFile)
	}
	if a.api != nil && a.api.keychain != nil {
		p.Keychain = a.api.keychain
	}
	return p
}

// hasPassword reports whether key has a password, asked once per load: the
// table asks every frame, and asking the keychain runs a command.
func (a *app) hasPassword(key string) bool {
	if has, ok := a.pwKnown[key]; ok {
		return has
	}
	has := a.passwords().Has(key)
	if a.pwKnown == nil {
		a.pwKnown = map[string]bool{}
	}
	a.pwKnown[key] = has
	return has
}

// setPassword keeps pw as key's; keychainOnly for a protected environment's.
func (a *app) setPassword(key, pw string, keychainOnly bool) error {
	delete(a.pwKnown, key)
	return a.passwords().Set(key, pw, keychainOnly)
}

// deletePassword forgets key's password. One that is not there is no error.
func (a *app) deletePassword(key string) error {
	delete(a.pwKnown, key)
	return a.passwords().Delete(key)
}

// copyPassword gives to the password from has, if it has one.
func (a *app) copyPassword(from, to string, keychainOnly bool) error {
	pw, err := a.passwords().Get(from)
	if err != nil {
		return nil // 没有就不抄
	}
	return a.setPassword(to, pw, keychainOnly)
}

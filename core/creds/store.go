// Package creds keeps passwords: the master key, clients' passwords sealed
// with it, and the login keychain the key lives in.
package creds

import "errors"

// KeychainService is the keychain service Buoy's entries are kept under,
// the same for the desktop app and the command line.
const KeychainService = "com.buoy.desktop"

// Credential is a user name and password kept together, as a keychain entry
// holds them.
type Credential struct {
	Username string
	Password string
}

// Store reads entries by name.
type Store interface {
	Resolve(alias string) (Credential, error)
}

// Writer writes and deletes entries.
type Writer interface {
	Set(alias string, c Credential) error
	Delete(alias string) error
}

// ErrMiss is a plain miss: nothing is kept under that name. Any other error
// is a store that could not be read.
var ErrMiss = errors.New("没有找到")

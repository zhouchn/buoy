//go:build !darwin

package creds

import "path/filepath"

// LoadOrCreateMasterKey is this installation's master key. Only macOS has a
// keychain this round: elsewhere it is dataDir/master.key, and protected is
// false — the passwords are only obfuscated.
func LoadOrCreateMasterKey(dataDir string) (k MasterKey, protected bool, err error) {
	k, err = keyFromFile(filepath.Join(dataDir, MasterKeyFile))
	return k, false, err
}

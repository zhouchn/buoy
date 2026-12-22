//go:build darwin

package creds

// LoadOrCreateMasterKey is this installation's master key, from the login
// keychain; protected is true: the key is not in the data directory.
func LoadOrCreateMasterKey(dataDir string) (k MasterKey, protected bool, err error) {
	k, err = keyFromKeychain(NewKeychainStore(KeychainService).(*keychainStore))
	return k, true, err
}

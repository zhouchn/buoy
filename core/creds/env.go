package creds

import (
	"fmt"
	"os"
	"strings"
)

// envStore resolves credentials from environment variables.
// For alias "tgt-a" with prefix "BUOY_CRED", it reads:
//
//	BUOY_CRED_TGT_A_USERNAME
//	BUOY_CRED_TGT_A_PASSWORD
//
// The alias is upper-cased and hyphens are replaced with underscores.
type envStore struct {
	prefix string
}

// NewEnvStore returns a Store that resolves credentials from environment
// variables with the given prefix.
func NewEnvStore(prefix string) Store {
	return &envStore{prefix: prefix}
}

func (s *envStore) Name() string { return "env" }

func (s *envStore) Resolve(alias string) (Credential, error) {
	key := strings.ToUpper(strings.ReplaceAll(alias, "-", "_"))
	uEnv := fmt.Sprintf("%s_%s_USERNAME", s.prefix, key)
	pEnv := fmt.Sprintf("%s_%s_PASSWORD", s.prefix, key)

	u, uSet := os.LookupEnv(uEnv)
	p, pSet := os.LookupEnv(pEnv)

	if !uSet && !pSet {
		return Credential{}, fmt.Errorf("env: alias %q not found", alias)
	}
	if !uSet {
		return Credential{}, fmt.Errorf("env: 别名 %q 的 %s 未设置", alias, uEnv)
	}
	if !pSet {
		return Credential{}, fmt.Errorf("env: 别名 %q 的 %s 未设置", alias, pEnv)
	}

	return Credential{Username: u, Password: p}, nil
}

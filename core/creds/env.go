package creds

import (
	"errors"
	"fmt"
	"os"
	"strings"
)

// ---------------------------------------------------------------------------
// User-facing message templates (centralized for future i18n)
// ---------------------------------------------------------------------------

func msgEnvNotSet(alias string) string {
	return fmt.Sprintf("环境变量里没有别名 %q 的凭证", alias)
}

func msgEnvHalfSet(alias, env string) string {
	return fmt.Sprintf("别名 %q 的环境变量 %s 未设置（用户名和密码必须成对设置）", alias, env)
}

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

	// 两个都没设 = 这个后端里没有这个别名，交给 Chain 继续往下找。
	if !uSet && !pSet {
		return Credential{}, fmt.Errorf("%s: %w", msgEnvNotSet(alias), ErrMiss)
	}
	// 只设了一半 = 多半是打错了变量名，这是配置错误，不是未命中。
	if !uSet {
		return Credential{}, errors.New(msgEnvHalfSet(alias, uEnv))
	}
	if !pSet {
		return Credential{}, errors.New(msgEnvHalfSet(alias, pEnv))
	}

	return Credential{Username: u, Password: p}, nil
}

package paramset

import (
	"errors"
	"strings"
	"testing"

	"github.com/morn/buoy/core/config"
)

type cred struct{ u, p string }

func resolver(m map[string]cred) func(string) (string, string, error) {
	return func(alias string) (string, string, error) {
		c, ok := m[alias]
		if !ok {
			return "", "", errors.New("没有 " + alias)
		}
		return c.u, c.p, nil
	}
}

// 固定的别名：整个搬到环境这一层。
func TestMoveLegacyFixedAlias(t *testing.T) {
	e := config.Environment{ID: "us", Connect: config.ConnectParams{CredentialRef: "shared"}}
	m, err := MoveLegacyCredential(e, nil, resolver(map[string]cred{"shared": {"ops", "pw"}}))
	if err != nil {
		t.Fatal(err)
	}
	if m.EnvUsername != "ops" || m.Passwords["env/us"] != "pw" || len(m.SetUsernames) != 0 {
		t.Errorf("got %+v", m)
	}
}

// 别名随参数集不同：每个参数集按环境给自己的用户名、密码；只跑别处的参数集不动。
func TestMoveLegacyPerSet(t *testing.T) {
	e := config.Environment{ID: "us", Connect: config.ConnectParams{CredentialRef: "{{params.account}}"}}
	sets := []Set{
		{ID: "a", Params: map[string]string{"account": "dev-a"}},
		{ID: "b", Environments: map[string]map[string]string{"us": {"account": "dev-b"}}},
		{ID: "c", Environments: map[string]map[string]string{"eu": {"account": "x"}}},
	}
	m, err := MoveLegacyCredential(e, sets, resolver(map[string]cred{"dev-a": {"ua", "pa"}, "dev-b": {"ub", "pb"}}))
	if err != nil {
		t.Fatal(err)
	}
	if m.EnvUsername != "" || m.SetUsernames["a"] != "ua" || m.SetUsernames["b"] != "ub" || len(m.SetUsernames) != 2 {
		t.Errorf("usernames = %+v", m)
	}
	if m.Passwords["set/a/us"] != "pa" || m.Passwords["set/b/us"] != "pb" {
		t.Errorf("passwords = %+v", m.Passwords)
	}
}

// 各参数集解析出同一份凭据：放环境这一层，不重复写进每个参数集。
func TestMoveLegacySameForAllGoesToEnv(t *testing.T) {
	e := config.Environment{ID: "us", Params: map[string]string{"account": "dev"},
		Connect: config.ConnectParams{CredentialRef: "{{params.account}}"}}
	sets := []Set{{ID: "a"}, {ID: "b"}}
	m, err := MoveLegacyCredential(e, sets, resolver(map[string]cred{"dev": {"u", "p"}}))
	if err != nil {
		t.Fatal(err)
	}
	if m.EnvUsername != "u" || m.Passwords["env/us"] != "p" || len(m.SetUsernames) != 0 {
		t.Errorf("got %+v", m)
	}
}

// 有一个解析不出来：整个不搬，说清是哪个参数集、哪个别名。
func TestMoveLegacyFailsWhole(t *testing.T) {
	e := config.Environment{ID: "us", Connect: config.ConnectParams{CredentialRef: "{{params.account}}"}}
	sets := []Set{{ID: "a", Params: map[string]string{"account": "dev-a"}}, {ID: "b", Name: "固件", Params: map[string]string{"account": "nope"}}}
	_, err := MoveLegacyCredential(e, sets, resolver(map[string]cred{"dev-a": {"ua", "pa"}}))
	if err == nil || !strings.Contains(err.Error(), "固件") || !strings.Contains(err.Error(), "nope") {
		t.Errorf("err = %v", err)
	}
}

package migrate

// 旧形态（2026-12 之前）的读取逻辑，只为一次性转换保留：环境自带 connect、
// 参数集按层给身份、密码按层存键、凭据别名。转换之外的代码不再认识这些。

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	goyaml "github.com/goccy/go-yaml"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/creds"
	"github.com/morn/buoy/core/vars"
)

func msgOldRead(path string, err error) string { return fmt.Sprintf("读取 %s 失败: %v", path, err) }
func msgAliasHalfSet(alias, name string) string {
	return fmt.Sprintf("凭据别名 %s 只设了一半：缺环境变量 %s", alias, name)
}
func msgAliasNotFound(alias, key string) string {
	return fmt.Sprintf("凭据别名 %s 在哪里都找不到：设好 BUOY_CRED_%s_USERNAME 和 BUOY_CRED_%s_PASSWORD 再打开，"+
		"或在终端运行 buoy migrate --creds <凭据文件>", alias, key, key)
}
func msgAliasRender(alias string) string {
	return fmt.Sprintf("凭据别名 %s 渲染不出来", alias)
}

// oldEnv is an environment as it was: its own connection params, labels and
// protected flag.
type oldEnv struct {
	ID        string               `yaml:"id"`
	Name      string               `yaml:"name,omitempty"`
	Labels    map[string]string    `yaml:"labels,omitempty"`
	Params    map[string]string    `yaml:"params,omitempty"`
	Connect   config.ConnectParams `yaml:"connect"`
	Protected bool                 `yaml:"protected,omitempty"`
	TimeoutMS *int                 `yaml:"timeoutMs,omitempty"`
	// credRef is connect.credentialRef, the old credential alias: no longer
	// a field of ConnectParams, read on its own (readOld).
	credRef string
}

func (e oldEnv) displayName() string {
	if e.Name != "" {
		return e.Name
	}
	return e.ID
}

// oldIdentity is one layer of a parameter set's identity.
type oldIdentity struct {
	ClientID string `yaml:"clientId,omitempty"`
	Username string `yaml:"username,omitempty"`
}

// oldSet is a parameter set as it was.
type oldSet struct {
	ID           string                       `yaml:"id"`
	Name         string                       `yaml:"name,omitempty"`
	Params       map[string]string            `yaml:"params,omitempty"`
	Environments map[string]map[string]string `yaml:"environments,omitempty"`
	Connect      oldIdentity                  `yaml:"connect,omitempty"`
	ConnectByEnv map[string]oldIdentity       `yaml:"connect_by_env,omitempty"`
}

func (s oldSet) displayName() string {
	if s.Name != "" {
		return s.Name
	}
	return s.ID
}

func (s oldSet) applies(envID string) bool {
	if len(s.Environments) == 0 {
		return true
	}
	_, ok := s.Environments[envID]
	return ok
}

// oldConn is a connection saved on the 连接 page as it was.
type oldConn struct {
	ID            string                `yaml:"id"`
	Name          string                `yaml:"name,omitempty"`
	Protected     bool                  `yaml:"protected,omitempty"`
	AutoReconnect bool                  `yaml:"autoReconnect,omitempty"`
	Connect       config.ConnectParams  `yaml:"connect"`
	Subscriptions []config.Subscription `yaml:"subscriptions,omitempty"`
}

func (c oldConn) displayName() string {
	if c.Name != "" {
		return c.Name
	}
	return c.ID
}

// old is everything in an old-shape data directory.
type old struct {
	cfg      config.Config // workspace settings; Environments unused
	envs     []oldEnv
	sets     []oldSet
	hasSets  bool
	conns    []oldConn
	hasConns bool
	// passwords is credentials.yaml's, by old key.
	passwords map[string]string
}

const (
	connectionsFile = "connections.yaml"
	paramSetsFile   = "paramsets.yaml"
)

func readOld(dir string) (old, error) {
	var o old
	read := func(name string, into any) (bool, error) {
		path := filepath.Join(dir, name)
		data, err := os.ReadFile(path)
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		if err == nil {
			err = goyaml.Unmarshal(data, into)
		}
		if err != nil {
			return false, errors.New(msgOldRead(path, err))
		}
		return true, nil
	}
	var envFile struct {
		Environments []oldEnv `yaml:"environments"`
	}
	if _, err := read(config.EnvironmentsFile, &envFile); err != nil {
		return o, err
	}
	if _, err := read(config.EnvironmentsFile, &o.cfg); err != nil {
		return o, err
	}
	o.cfg.Environments = nil
	o.envs = envFile.Environments
	var aliases struct {
		Environments []struct {
			Connect struct {
				CredentialRef string `yaml:"credentialRef"`
			} `yaml:"connect"`
		} `yaml:"environments"`
	}
	if _, err := read(config.EnvironmentsFile, &aliases); err != nil {
		return o, err
	}
	for i := range o.envs {
		if i < len(aliases.Environments) {
			o.envs[i].credRef = aliases.Environments[i].Connect.CredentialRef
		}
	}

	var setFile struct {
		ParamSets []oldSet `yaml:"param_sets"`
	}
	ok, err := read(paramSetsFile, &setFile)
	if err != nil {
		return o, err
	}
	o.sets, o.hasSets = setFile.ParamSets, ok

	var connFile struct {
		Connections []oldConn `yaml:"connections"`
	}
	ok, err = read(connectionsFile, &connFile)
	if err != nil {
		return o, err
	}
	o.conns, o.hasConns = connFile.Connections, ok

	var pwFile struct {
		Passwords map[string]string `yaml:"passwords"`
	}
	if _, err := read(config.CredentialsFile, &pwFile); err != nil {
		return o, err
	}
	o.passwords = pwFile.Passwords
	return o, nil
}

// Old password keys: the layer that gave the user name.
func envPasswordKey(envID string) string       { return "env/" + envID }
func setPasswordKey(setID string) string       { return "set/" + setID }
func setEnvPasswordKey(s, envID string) string { return "set/" + s + "/" + envID }
func connPasswordKey(connID string) string     { return "conn/" + connID }

// who is the identity a cell connected as before its templates were
// rendered: each field from the highest layer that gave it, and the key of
// the password kept with the layer that gave the user name.
type who struct {
	clientID, username, passwordKey string
}

// identify is the old paramset.Identify: environment, then the set on every
// environment (not on a protected one), then the set on e.
func identify(e oldEnv, s oldSet) who {
	var w who
	take := func(id oldIdentity, key string) {
		if id.ClientID != "" {
			w.clientID = id.ClientID
		}
		if id.Username != "" {
			w.username, w.passwordKey = id.Username, key
		}
	}
	take(oldIdentity{e.Connect.ClientID, e.Connect.Username}, envPasswordKey(e.ID))
	if !e.Protected && s.ID != "" {
		take(s.Connect, setPasswordKey(s.ID))
	}
	if s.ID != "" {
		take(s.ConnectByEnv[e.ID], setEnvPasswordKey(s.ID, e.ID))
	}
	return w
}

// password is the password kept under an old key: the process environment
// (BUOY_PASSWORD_…), then credentials.yaml, then the keychain. A key none has
// is an error wrapping creds.ErrMiss.
func (m *migration) password(key string) (string, error) {
	if v, ok := m.src.Getenv(creds.PasswordEnvName(key)); ok {
		return v, nil
	}
	if v, ok := m.old.passwords[key]; ok {
		return v, nil
	}
	if m.src.Keychain != nil {
		c, err := m.src.Keychain.Resolve(key)
		if err == nil {
			m.keychainKeys = append(m.keychainKeys, key)
			return c.Password, nil
		}
		if !errors.Is(err, creds.ErrMiss) {
			return "", err
		}
	}
	return "", creds.ErrMiss
}

// resolveAlias is the old credential chain: BUOY_CRED_<ALIAS>_USERNAME and
// _PASSWORD, then the alias file the command line was given, then the
// keychain.
func (m *migration) resolveAlias(alias string) (creds.Credential, error) {
	key := strings.ToUpper(strings.ReplaceAll(alias, "-", "_"))
	uName, pName := "BUOY_CRED_"+key+"_USERNAME", "BUOY_CRED_"+key+"_PASSWORD"
	u, uSet := m.src.Getenv(uName)
	p, pSet := m.src.Getenv(pName)
	switch {
	case uSet && pSet:
		return creds.Credential{Username: u, Password: p}, nil
	case uSet:
		return creds.Credential{}, errors.New(msgAliasHalfSet(alias, pName))
	case pSet:
		return creds.Credential{}, errors.New(msgAliasHalfSet(alias, uName))
	}
	if m.src.AliasFile != "" {
		data, err := os.ReadFile(m.src.AliasFile)
		if err != nil {
			return creds.Credential{}, errors.New(msgOldRead(m.src.AliasFile, err))
		}
		var raw map[string]struct {
			Username string `yaml:"username"`
			Password string `yaml:"password"`
		}
		if err := goyaml.Unmarshal(data, &raw); err != nil {
			return creds.Credential{}, errors.New(msgOldRead(m.src.AliasFile, err))
		}
		if c, ok := raw[alias]; ok {
			return creds.Credential{Username: c.Username, Password: c.Password}, nil
		}
	}
	if m.src.Keychain != nil {
		c, err := m.src.Keychain.Resolve(alias)
		if err == nil {
			return c, nil
		}
		if !errors.Is(err, creds.ErrMiss) {
			return creds.Credential{}, err
		}
	}
	return creds.Credential{}, errors.New(msgAliasNotFound(alias, key))
}

// renderAlias renders an old credentialRef the way the runner did; "" with
// blocked true when a parameter it reads has no value.
func renderAlias(tmpl string, scope vars.Scope) (string, bool) {
	for _, k := range vars.ParamRefs(tmpl) {
		if scope.Params[k] == "" {
			return "", false
		}
	}
	out, err := vars.Render(tmpl, scope)
	if err != nil || out == "" {
		return "", false
	}
	return out, true
}

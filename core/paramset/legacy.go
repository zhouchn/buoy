package paramset

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/vars"
)

func msgLegacyNoAlias(set string) string {
	return fmt.Sprintf("参数集 %s 在这个环境上给不出凭据别名", set)
}

func msgLegacyResolve(set, alias string, err error) string {
	return fmt.Sprintf("参数集 %s 的凭据别名 %s 解析失败: %v", set, alias, err)
}

// LegacyMove is what replacing an environment's old credentialRef with user
// names and passwords takes (spec §7.12「旧的 credentialRef」).
type LegacyMove struct {
	// EnvUsername is the environment's user name, when every set comes to
	// the same credential; "" otherwise.
	EnvUsername string
	// SetUsernames is each set's user name on the environment, by set ID,
	// when they differ.
	SetUsernames map[string]string
	// Passwords is the passwords to keep, by key.
	Passwords map[string]string
}

// MoveLegacyCredential works out the move for environment e's credentialRef:
// for each set that runs on e, the alias it renders to, resolved to a user
// name and password. All the same → the environment's layer; otherwise each
// set's layer on e. With no set the alias is rendered from e's own
// parameters.
//
// 一个解析不出来就整个不搬：搬一半，剩下的参数集就从「被阻塞」变成匿名连上去，
// 那正是凭据别名渲染为空就阻塞要防的事。
func MoveLegacyCredential(e config.Environment, sets []Set, resolve func(alias string) (username, password string, err error)) (LegacyMove, error) {
	var on []Set
	for _, s := range sets {
		if s.Applies(e.ID) {
			on = append(on, s)
		}
	}
	if len(on) == 0 {
		on = []Set{{}}
	}
	sysenv := map[string]string{}
	for _, kv := range os.Environ() {
		if k, v, ok := strings.Cut(kv, "="); ok {
			sysenv[k] = v
		}
	}
	type got struct{ u, p string }
	creds := map[string]got{}
	var errs []error
	for _, s := range on {
		name := s.Name
		if name == "" {
			name = s.ID
		}
		params := map[string]string{}
		for k, v := range e.Params {
			params[k] = v
		}
		for k, v := range s.For(e.ID) {
			params[k] = v
		}
		alias, err := vars.Render(e.Connect.CredentialRef, vars.Scope{Params: params, SysEnv: sysenv})
		if err != nil || alias == "" {
			errs = append(errs, errors.New(msgLegacyNoAlias(name)))
			continue
		}
		u, p, err := resolve(alias)
		if err != nil {
			errs = append(errs, errors.New(msgLegacyResolve(name, alias, err)))
			continue
		}
		creds[s.ID] = got{u, p}
	}
	if len(errs) > 0 {
		return LegacyMove{}, errors.Join(errs...)
	}

	same := true
	first := creds[on[0].ID]
	for _, c := range creds {
		same = same && c == first
	}
	if same {
		return LegacyMove{EnvUsername: first.u, Passwords: map[string]string{EnvPasswordKey(e.ID): first.p}}, nil
	}
	m := LegacyMove{SetUsernames: map[string]string{}, Passwords: map[string]string{}}
	for id, c := range creds {
		m.SetUsernames[id] = c.u
		m.Passwords[SetEnvPasswordKey(id, e.ID)] = c.p
	}
	return m, nil
}

package paramset

import (
	"errors"
	"fmt"
	"path/filepath"
	"strconv"

	"gopkg.in/yaml.v3"

	"github.com/morn/buoy/core/fsutil"
)

// ---------------------------------------------------------------------------
// User-facing message templates (centralized for future i18n)
// ---------------------------------------------------------------------------

func msgKeyExists(key string) string { return fmt.Sprintf("已经有参数 %s 了", key) }
func msgSaveFailed(err error) string { return fmt.Sprintf("保存参数集失败: %v", err) }

// ---------------------------------------------------------------------------
// Editing
//
// 每个改动都返回一份新的 Set，原来的不动：界面拿着原来那份画这一帧，改完
// 整份换掉；共享底层 map 会让「改一格」悄悄改到别的引用上。
//
// envs 是全部环境的 ID，按界面上的列序。参数集不写 Environments 表示「适用
// 全部」；一旦要在某个环境上单独给值、或者关掉某一列，就先把它展开成显式
// 列出全部环境——否则只给 A 环境填一个值，其余环境会一下子全变成不适用。
// 改完再收回去：全部列出且都没有值，等于没写。
// ---------------------------------------------------------------------------

// NewID is an ID no set in sets has. IDs are what plans, reports and the run
// remember a set by, so a set keeps its ID for life; renaming changes Name.
func NewID(sets []Set) string {
	taken := make(map[string]bool, len(sets))
	for _, s := range sets {
		taken[s.ID] = true
	}
	for n := len(sets) + 1; ; n++ {
		id := "set-" + strconv.Itoa(n)
		if !taken[id] {
			return id
		}
	}
}

// HasKey reports whether the set gives key anywhere, shared or on some
// environment.
func (s Set) HasKey(key string) bool {
	if _, ok := s.Params[key]; ok {
		return true
	}
	for _, vals := range s.Environments {
		if _, ok := vals[key]; ok {
			return true
		}
	}
	return false
}

// IsShared reports whether key is one of the set's shared values.
func (s Set) IsShared(key string) bool {
	_, ok := s.Params[key]
	return ok
}

// WithShared sets key's shared value. A key given per environment becomes
// shared: its per-environment values go.
func (s Set) WithShared(key, value string, envs []string) Set {
	s = s.clone()
	for _, vals := range s.Environments {
		delete(vals, key)
	}
	if s.Params == nil {
		s.Params = map[string]string{}
	}
	s.Params[key] = value
	return s.normalized(envs)
}

// WithEnvValue sets key's value on envID, which must be an environment the
// set applies to.
func (s Set) WithEnvValue(key, envID, value string, envs []string) Set {
	s = s.clone().explicit(envs)
	if s.Environments[envID] == nil {
		s.Environments[envID] = map[string]string{}
	}
	s.Environments[envID][key] = value
	return s.normalized(envs)
}

// WithoutEnvValue removes key's value on envID. Once no environment gives
// key any more, the set no longer has the key.
func (s Set) WithoutEnvValue(key, envID string, envs []string) Set {
	s = s.clone()
	delete(s.Environments[envID], key)
	return s.normalized(envs)
}

// WithoutKey removes key everywhere in the set.
func (s Set) WithoutKey(key string, envs []string) Set {
	s = s.clone()
	delete(s.Params, key)
	for _, vals := range s.Environments {
		delete(vals, key)
	}
	return s.normalized(envs)
}

// WithKeyRenamed renames key to to, keeping every value it has. It fails
// when the set already has to.
func (s Set) WithKeyRenamed(key, to string) (Set, error) {
	if key == to {
		return s, nil
	}
	if s.HasKey(to) {
		return s, errors.New(msgKeyExists(to))
	}
	s = s.clone()
	if v, ok := s.Params[key]; ok {
		delete(s.Params, key)
		s.Params[to] = v
	}
	for _, vals := range s.Environments {
		if v, ok := vals[key]; ok {
			delete(vals, key)
			vals[to] = v
		}
	}
	return s, nil
}

// PerEnv turns shared key into one value per environment the set applies
// to, each starting as the shared value.
func (s Set) PerEnv(key string, envs []string) Set {
	v, ok := s.Params[key]
	if !ok {
		return s
	}
	s = s.clone().explicit(envs)
	delete(s.Params, key)
	for _, e := range envs {
		if vals, ok := s.Environments[e]; ok {
			if vals == nil {
				vals = map[string]string{}
				s.Environments[e] = vals
			}
			vals[key] = v
		}
	}
	return s.normalized(envs)
}

// SharedValue is the one value key has on every environment that gives it,
// for turning it into a shared value without losing anything. ok is false
// when environments give different values — then making it shared would
// throw some of them away, and the caller should not offer it.
func (s Set) SharedValue(key string) (v string, ok bool) {
	if v, ok := s.Params[key]; ok {
		return v, true
	}
	found := false
	for _, vals := range s.Environments {
		x, has := vals[key]
		if !has {
			continue
		}
		if found && x != v {
			return "", false
		}
		v, found = x, true
	}
	return v, found
}

// WithApplies makes the set run on envID, or not. Turning an environment off
// drops the values the set gives there. The last environment cannot be
// turned off: a set listing none would read as one that applies to all.
func (s Set) WithApplies(envID string, on bool, envs []string) Set {
	if s.Applies(envID) == on {
		return s
	}
	s = s.clone().explicit(envs)
	if on {
		s.Environments[envID] = map[string]string{}
	} else {
		if len(s.Environments) <= 1 {
			return s.normalized(envs)
		}
		delete(s.Environments, envID)
	}
	return s.normalized(envs)
}

// Copy is the set with every value it has, under id: the copy and s share
// nothing, so changing one leaves the other alone.
func (s Set) Copy(id string) Set {
	cp := s.clone()
	cp.ID = id
	return cp
}

// WithoutEnv forgets environment envID, which no longer exists: the set's
// values there go. A set that runs on envID only would be left listing no
// environment, which reads as all of them — the caller must not delete such
// an environment, and WithoutEnv leaves that set as it is.
func (s Set) WithoutEnv(envID string) Set {
	if len(s.Environments) == 1 {
		if _, ok := s.Environments[envID]; ok {
			return s
		}
	}
	s = s.clone()
	delete(s.Environments, envID)
	delete(s.ConnectByEnv, envID)
	if len(s.ConnectByEnv) == 0 {
		s.ConnectByEnv = nil
	}
	return s
}

// clone copies the set deep enough that changing the copy leaves s alone.
func (s Set) clone() Set {
	out := Set{ID: s.ID, Name: s.Name}
	if s.Params != nil {
		out.Params = make(map[string]string, len(s.Params))
		for k, v := range s.Params {
			out.Params[k] = v
		}
	}
	if s.Environments != nil {
		out.Environments = make(map[string]map[string]string, len(s.Environments))
		for e, vals := range s.Environments {
			cp := make(map[string]string, len(vals))
			for k, v := range vals {
				cp[k] = v
			}
			out.Environments[e] = cp
		}
	}
	out.Connect = s.Connect
	if s.ConnectByEnv != nil {
		out.ConnectByEnv = make(map[string]Identity, len(s.ConnectByEnv))
		for e, id := range s.ConnectByEnv {
			out.ConnectByEnv[e] = id
		}
	}
	return out
}

// explicit lists every environment when the set lists none, so that giving
// one environment a value does not turn the others off.
func (s Set) explicit(envs []string) Set {
	if len(s.Environments) > 0 {
		return s
	}
	s.Environments = make(map[string]map[string]string, len(envs))
	for _, e := range envs {
		s.Environments[e] = map[string]string{}
	}
	return s
}

// normalized undoes explicit when nothing came of it: every environment
// listed, none of them with a value, is the same as listing none.
func (s Set) normalized(envs []string) Set {
	if len(s.Environments) != len(envs) {
		return s
	}
	for _, e := range envs {
		vals, ok := s.Environments[e]
		if !ok || len(vals) > 0 {
			return s
		}
	}
	s.Environments = nil
	return s
}

// ---------------------------------------------------------------------------
// Saving
// ---------------------------------------------------------------------------

// Save writes sets to dir/paramsets.yaml, replacing it whole. The file is
// the app's storage, not something people edit, so nothing in it is kept
// but the sets.
//
// 先写同目录下的临时文件再改名：写到一半崩了，原来的文件还是完整的。
func Save(dir string, sets []Set) error {
	data, err := yaml.Marshal(paramSetsFile{ParamSets: sets})
	if err != nil {
		return errors.New(msgSaveFailed(err))
	}
	if err := fsutil.WriteAtomic(filepath.Join(dir, "paramsets.yaml"), data, 0o644); err != nil {
		return errors.New(msgSaveFailed(err))
	}
	return nil
}

// IdentityField is one field of an Identity, for editing it by name.
type IdentityField int

const (
	ClientIDField IdentityField = iota
	UsernameField
)

func (id Identity) get(f IdentityField) string {
	if f == UsernameField {
		return id.Username
	}
	return id.ClientID
}

func (id Identity) with(f IdentityField, v string) Identity {
	if f == UsernameField {
		id.Username = v
	} else {
		id.ClientID = v
	}
	return id
}

// IdentityValue is what the set itself gives field f on envID, or on every
// environment when envID is "": "" when it gives nothing there.
func (s Set) IdentityValue(f IdentityField, envID string) string {
	if envID == "" {
		return s.Connect.get(f)
	}
	return s.ConnectByEnv[envID].get(f)
}

// WithIdentity gives field f the value v on envID, or on every environment
// when envID is "". An empty v gives nothing there; an environment left
// giving nothing at all is dropped rather than kept as {}.
func (s Set) WithIdentity(f IdentityField, envID, v string) Set {
	s = s.clone()
	if envID == "" {
		s.Connect = s.Connect.with(f, v)
		return s
	}
	id := s.ConnectByEnv[envID].with(f, v)
	if id == (Identity{}) {
		delete(s.ConnectByEnv, envID)
		if len(s.ConnectByEnv) == 0 {
			s.ConnectByEnv = nil
		}
		return s
	}
	if s.ConnectByEnv == nil {
		s.ConnectByEnv = map[string]Identity{}
	}
	s.ConnectByEnv[envID] = id
	return s
}

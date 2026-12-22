package paramset

import "github.com/morn/buoy/core/config"

// Layer is where the client a cell connects as came from.
type Layer int

const (
	FromNone   Layer = iota // nothing gave one: the built-in anonymous default
	FromEnv                 // the environment's default client
	FromSet                 // the set, on every environment
	FromSetEnv              // the set, on this environment
)

// Pick is the client a cell connects as, by ID, and the layer that gave it.
type Pick struct {
	ClientID string
	From     Layer
}

// Identify is the client s connects as on e: the highest layer that names
// one — the environment's default, then the set on every environment, then
// the set on e. 整个客户端取一层，不再按字段逐层合并：密码跟着客户端走，
// 不会出现「A 的用户名配 B 的密码」。
//
// 受保护环境不吃「所有环境」那一层：生产身份必须在环境上或按环境点名给，不能
// 被一个顺手选的「所有环境」客户端带过去。
func Identify(cfg *config.Config, e config.Environment, s Set) Pick {
	p := Pick{}
	if e.Client != "" {
		p = Pick{e.Client, FromEnv}
	}
	if s.Client != "" && !cfg.Protected(e) {
		p = Pick{s.Client, FromSet}
	}
	if id := s.ClientsByEnv[e.ID]; id != "" {
		p = Pick{id, FromSetEnv}
	}
	return p
}

// Refs is what s refers to, for config's reference checks and queries.
func (s Set) Refs() config.SetRefs {
	r := config.SetRefs{ID: s.ID, Name: s.Name, Client: s.Client, ByEnv: s.ClientsByEnv}
	if len(s.Environments) > 0 {
		r.Envs = sortedKeys(s.Environments)
	}
	return r
}

// WithClient picks clientID on envID, or on every environment when envID is
// "". An empty clientID picks nothing there.
func (s Set) WithClient(envID, clientID string) Set {
	s = s.clone()
	if envID == "" {
		s.Client = clientID
		return s
	}
	if clientID == "" {
		delete(s.ClientsByEnv, envID)
		if len(s.ClientsByEnv) == 0 {
			s.ClientsByEnv = nil
		}
		return s
	}
	if s.ClientsByEnv == nil {
		s.ClientsByEnv = map[string]string{}
	}
	s.ClientsByEnv[envID] = clientID
	return s
}

package config

import (
	"errors"
	"fmt"
	"slices"
	"sort"
)

func msgWhereSetEnv(set, env string) string {
	return fmt.Sprintf("参数集 %s 在环境 %s 上", set, env)
}
func msgUnknownSetClient(set, id string) string {
	return fmt.Sprintf("参数集 %s 选的客户端 %s 不存在", set, id)
}

// SetRefs is what a parameter set refers to, as config needs it: paramset
// builds it (Set.Refs) so that config does not depend on paramset.
type SetRefs struct {
	ID, Name string
	// Envs are the environments the set runs on; nil is all of them.
	Envs []string
	// Client is the set's client on every environment, ByEnv on one.
	Client string
	ByEnv  map[string]string
}

func (s SetRefs) displayName() string {
	if s.Name != "" {
		return s.Name
	}
	return s.ID
}

func (s SetRefs) applies(envID string) bool {
	return s.Envs == nil || slices.Contains(s.Envs, envID)
}

// Users is who refers to an endpoint or a client, by display name. They are
// worked out from the references every time, never stored: the endpoint and
// the client know nothing about who uses them.
type Users struct {
	Clients []string
	Envs    []string
	// SetEnvs are parameter set × environment pairs; the environment is ""
	// for the set's every-environment client.
	SetEnvs   [][2]string
	Workbench []string
}

// Empty reports whether nobody refers to it.
func (u Users) Empty() bool {
	return len(u.Clients) == 0 && len(u.Envs) == 0 && len(u.SetEnvs) == 0 && len(u.Workbench) == 0
}

// UsersOfEndpoint is who refers to endpoint id.
func (c *Config) UsersOfEndpoint(id string, sets []SetRefs, wb []WorkbenchConn) Users {
	var u Users
	for _, cl := range c.Clients {
		if cl.Allows(id) {
			u.Clients = append(u.Clients, cl.DisplayName())
		}
	}
	for _, e := range c.Environments {
		if e.Endpoint == id {
			u.Envs = append(u.Envs, e.DisplayName())
		}
	}
	for _, w := range wb {
		if w.Endpoint == id {
			u.Workbench = append(u.Workbench, w.Title(c))
		}
	}
	return u
}

// UsersOfClient is who refers to client id.
func (c *Config) UsersOfClient(id string, sets []SetRefs, wb []WorkbenchConn) Users {
	var u Users
	for _, e := range c.Environments {
		if e.Client == id {
			u.Envs = append(u.Envs, e.DisplayName())
		}
	}
	for _, s := range sets {
		if s.Client == id {
			u.SetEnvs = append(u.SetEnvs, [2]string{s.displayName(), ""})
		}
		for _, envID := range sortedKeys(s.ByEnv) {
			if s.ByEnv[envID] == id {
				name := envID
				if e, ok := c.Environment(envID); ok {
					name = e.DisplayName()
				}
				u.SetEnvs = append(u.SetEnvs, [2]string{s.displayName(), name})
			}
		}
	}
	for _, w := range wb {
		if w.Client == id {
			u.Workbench = append(u.Workbench, w.Title(c))
		}
	}
	return u
}

// TagCount is how many endpoints have one value of a tag; Value "" counts
// those without the tag.
type TagCount struct {
	Value     string
	Endpoints int
}

// TagValues counts the endpoints by their value of tag key: values sorted,
// the endpoints without it last.
func (c *Config) TagValues(key string) []TagCount {
	counts := map[string]int{}
	for _, e := range c.Endpoints {
		counts[e.Tags[key]]++
	}
	var out []TagCount
	for v, n := range counts {
		if v != "" {
			out = append(out, TagCount{v, n})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Value < out[j].Value })
	if n := counts[""]; n > 0 {
		out = append(out, TagCount{"", n})
	}
	return out
}

// TagKeys are every tag key the endpoints use, sorted.
func (c *Config) TagKeys() []string {
	seen := map[string]bool{}
	for _, e := range c.Endpoints {
		for k := range e.Tags {
			seen[k] = true
		}
	}
	return sortedKeys(seen)
}

// ValidateRefs checks what refers into c from outside environments.yaml:
// the clients the parameter sets pick — each exists and allows the endpoint
// of every environment it is picked for — and the workbench connections'
// client and endpoint. A set's every-environment client is not checked on a
// protected environment (it does not apply there) or where the set names
// one for that environment.
func (c *Config) ValidateRefs(sets []SetRefs, wb []WorkbenchConn) error {
	if err := checkWorkbench(wb, c); err != nil {
		return err
	}
	for _, s := range sets {
		check := func(clientID string, e Environment) error {
			cl, ok := c.Client(clientID)
			if !ok {
				return errors.New(msgUnknownSetClient(s.displayName(), clientID))
			}
			if ep := c.EnvEndpoint(e); !cl.Allows(ep.ID) {
				return errors.New(msgClientNotAllowed(cl.DisplayName(), ep.DisplayName(), msgWhereSetEnv(s.displayName(), e.DisplayName())))
			}
			return nil
		}
		for _, e := range c.Environments {
			if !s.applies(e.ID) {
				continue
			}
			if id := s.ByEnv[e.ID]; id != "" {
				if err := check(id, e); err != nil {
					return err
				}
				continue
			}
			if s.Client != "" && !c.Protected(e) {
				if err := check(s.Client, e); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

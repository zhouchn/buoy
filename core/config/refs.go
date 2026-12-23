package config

import (
	"slices"
	"sort"
)

// Users is who refers to an endpoint or a client, by display name. They are
// worked out from the references every time, never stored: the endpoint and
// the client know nothing about who uses them.
type Users struct {
	Clients   []string
	Envs      []string
	Workbench []string
}

// Empty reports whether nobody refers to it.
func (u Users) Empty() bool {
	return len(u.Clients) == 0 && len(u.Envs) == 0 && len(u.Workbench) == 0
}

// UsersOfEndpoint is who refers to endpoint id.
func (c *Config) UsersOfEndpoint(id string, wb []WorkbenchConn) Users {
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
func (c *Config) UsersOfClient(id string, wb []WorkbenchConn) Users {
	var u Users
	for _, e := range c.Environments {
		if slices.Contains(e.Clients, id) {
			u.Envs = append(u.Envs, e.DisplayName())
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

// Roles are every role the clients have, sorted.
func (c *Config) Roles() []string {
	seen := map[string]bool{}
	for _, cl := range c.Clients {
		if cl.Role != "" {
			seen[cl.Role] = true
		}
	}
	return sortedKeys(seen)
}

// ValidateRefs checks what refers into c from outside it: the workbench
// connections' client and endpoint.
func (c *Config) ValidateRefs(wb []WorkbenchConn) error {
	return checkWorkbench(wb, c)
}

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

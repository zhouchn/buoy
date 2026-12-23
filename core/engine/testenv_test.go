package engine

import (
	"context"
	"errors"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/creds"
	"github.com/morn/buoy/core/suite"
)

// tenv is how the tests describe an environment: address, identity, labels
// and protection in one place, as an environment had them before the split
// into endpoints and clients. add turns one into an endpoint ep-<id>, a
// client cl-<id> and an environment referring to both.
type tenv struct {
	ID, Name  string
	Labels    map[string]string
	Params    map[string]string
	Connect   config.ConnectParams
	Protected bool
	TimeoutMS *int
}

// add puts e into cfg — replacing what cfg has under the same ID — and
// returns the environment.
func add(cfg *config.Config, e tenv) config.Environment {
	p := e.Connect
	ep := config.Endpoint{ID: "ep-" + e.ID, Name: "ep-" + e.ID, Transport: p.Transport, Host: p.Host, Port: p.Port,
		Path: p.Path, Protected: e.Protected, Tags: config.Tags(e.Labels)}
	cl := config.Client{ID: "cl-" + e.ID, Name: "cl-" + e.ID, Protocol: p.Protocol, ClientID: p.ClientID, Username: p.Username,
		Session: p.Session, Will: p.Will, V5: p.V5, Endpoints: []string{ep.ID}}
	if cl.Protocol == "" {
		cl.Protocol = "5"
	}
	if t := p.TLS; t != nil {
		if t.CAFile != "" || t.Insecure {
			ep.TLS = &config.ServerTLS{CAFile: t.CAFile, Insecure: t.Insecure}
		}
		if t.CertFile != "" || t.KeyFile != "" {
			cl.TLS = &config.ClientTLS{CertFile: t.CertFile, KeyFile: t.KeyFile}
		}
	}
	env := config.Environment{ID: e.ID, Name: e.Name, Endpoint: ep.ID, Clients: []string{cl.ID}, Params: e.Params, TimeoutMS: e.TimeoutMS}
	cfg.Endpoints = upsert(cfg.Endpoints, ep, func(x config.Endpoint) bool { return x.ID == ep.ID })
	cfg.Clients = upsert(cfg.Clients, cl, func(x config.Client) bool { return x.ID == cl.ID })
	cfg.Environments = upsert(cfg.Environments, env, func(x config.Environment) bool { return x.ID == env.ID })
	return env
}

func upsert[T any](xs []T, x T, same func(T) bool) []T {
	for i := range xs {
		if same(xs[i]) {
			xs[i] = x
			return xs
		}
	}
	return append(xs, x)
}

// brokenPasswords fails to read any password, with an error that is not a
// miss.
type brokenPasswords struct{}

func (brokenPasswords) Get(config.Client) (string, error) {
	return "", errors.New("钥匙串读不了")
}

// panicPasswords panics on reading a password.
type panicPasswords struct{}

func (panicPasswords) Get(config.Client) (string, error) { panic("boom") }

// tcfg is base with envs added.
func tcfg(base config.Config, envs ...tenv) *config.Config {
	cfg := &base
	for _, e := range envs {
		add(cfg, e)
	}
	return cfg
}

// memPasswords gives passwords by client ID.
type memPasswords map[string]string

func (m memPasswords) Get(c config.Client) (string, error) {
	if v, ok := m[c.ID]; ok {
		return v, nil
	}
	return "", creds.ErrMiss
}

// runCell runs c on t as t's first client (anonymous when it has none),
// with params as that client's own params when given.
func runCell(r *Runner, ctx context.Context, t config.Environment, c suite.Case, params map[string]string) CaseRun {
	id := ""
	if len(t.Clients) > 0 {
		id = t.Clients[0]
	}
	if params != nil {
		for i := range r.Cfg.Clients {
			if r.Cfg.Clients[i].ID == id {
				r.Cfg.Clients[i].Params = params
			}
		}
	}
	return r.RunCase(ctx, t, c, id)
}

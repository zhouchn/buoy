package engine

import (
	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/vars"
)

// Compose is the connection params for connecting to ep as cl: the address
// from the endpoint, the identity and session from the client, its
// templates rendered against scope. It is the one place the two are put
// together — running a case, the health check and the 工作台 all call it
// (spec 2026-12-22 §5.4).
//
// cl nil is the built-in default: MQTT 3.1.1, anonymous, default session.
// An empty ClientID is left for the caller to generate. blocked is the note
// for a connection that must not be made: a template reads a parameter that
// has no value, or renders to "" — 那会匿名连上去、或悄悄换成自动生成的
// clientId，让一个本该带身份的用例报绿。where names the environment or
// session in that note.
func Compose(ep config.Endpoint, cl *config.Client, scope vars.Scope, where string) (config.ConnectParams, string) {
	p := config.ConnectParams{Transport: ep.Transport, Host: ep.Host, Port: ep.Port, Path: ep.Path, Protocol: "3.1.1"}
	var tls config.TLSParams
	if ep.TLS != nil {
		tls.CAFile, tls.Insecure = ep.TLS.CAFile, ep.TLS.Insecure
	}
	if cl == nil {
		if ep.TLS != nil {
			p.TLS = &tls
		}
		return p, ""
	}
	if cl.TLS != nil {
		tls.CertFile, tls.KeyFile = cl.TLS.CertFile, cl.TLS.KeyFile
	}
	if ep.TLS != nil || cl.TLS != nil {
		p.TLS = &tls
	}
	p.Protocol, p.Session, p.V5 = cl.Protocol, cl.Session, cl.V5

	render := func(tmpl string) (string, string) {
		for _, k := range vars.ParamRefs(tmpl) {
			if scope.Params[k] == "" {
				return "", msgConnectParam(where, k)
			}
		}
		out, err := vars.Render(tmpl, scope)
		if err != nil {
			return "", msgConnectRender(where) + ": " + err.Error()
		}
		if tmpl != "" && out == "" {
			return "", msgConnectEmpty(where, tmpl)
		}
		return out, ""
	}
	var blocked string
	if p.ClientID, blocked = render(cl.ClientID); blocked != "" {
		return config.ConnectParams{}, blocked
	}
	if p.Username, blocked = render(cl.Username); blocked != "" {
		return config.ConnectParams{}, blocked
	}
	// 遗嘱常带设备 SN：引用的参数缺了同样阻塞，不能不带遗嘱就连上去报绿。
	if cl.Will != nil {
		w := *cl.Will
		if w.Topic, blocked = render(w.Topic); blocked != "" {
			return config.ConnectParams{}, blocked
		}
		if w.Payload, blocked = render(w.Payload); blocked != "" {
			return config.ConnectParams{}, blocked
		}
		p.Will = &w
	}
	return p, ""
}

package engine

import (
	"github.com/morn/buoy/core/config"
)

// Compose is the connection params for connecting to ep as cl: the address
// from the endpoint, the identity and session from the client. It is the
// one place the two are put together — running a case, the health check and
// the 工作台 all call it.
//
// cl nil is the built-in default: MQTT 3.1.1, anonymous, default session.
// An empty ClientID is left for the caller to generate. A client's fields
// are plain values (config rejects {{…}} in them), so nothing is rendered.
func Compose(ep config.Endpoint, cl *config.Client) config.ConnectParams {
	p := config.ConnectParams{Transport: ep.Transport, Host: ep.Host, Port: ep.Port, Path: ep.Path, Protocol: "3.1.1"}
	var tls config.TLSParams
	if ep.TLS != nil {
		tls.CAFile, tls.Insecure = ep.TLS.CAFile, ep.TLS.Insecure
	}
	if cl == nil {
		if ep.TLS != nil {
			p.TLS = &tls
		}
		return p
	}
	if cl.TLS != nil {
		tls.CertFile, tls.KeyFile = cl.TLS.CertFile, cl.TLS.KeyFile
	}
	if ep.TLS != nil || cl.TLS != nil {
		p.TLS = &tls
	}
	p.Protocol, p.Session, p.V5 = cl.Protocol, cl.Session, cl.V5
	p.ClientID, p.Username = cl.ClientID, cl.Username
	if cl.Will != nil {
		w := *cl.Will
		p.Will = &w
	}
	return p
}

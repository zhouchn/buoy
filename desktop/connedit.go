package main

import (
	"errors"
	"fmt"
	"maps"
	"net"
	"slices"
	"strings"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/creds"
	"github.com/morn/buoy/core/engine"
)

// ---------------------------------------------------------------------------
// connedit.go —— 工作台表单里「填的内容」：spec 2026-12-23。
//
// 一条连接记着两个来源（接入点、客户端的引用），外加表单上和来源不一样的
// 内容。没改过就只有引用，跟着原条目变；改过的、手填的只在内存里，不动原
// 条目。连接、标题、受保护都按表单上最后显示的算；保存时才把填的内容存成
// 新条目（buildParts），连接换回纯引用——workbench.yaml 里永远没有地址和
// 身份。
// ---------------------------------------------------------------------------

func msgEditedName(name string) string { return name + "（已改动）" }
func msgEndpointGone() string          { return "这个接入点已经不在了" }
func msgCertNeedsTLS() string {
	return "客户端带了证书，要用加密的传输（mqtts 或 wss）才用得上"
}
func msgPasswordNeedsUser() string              { return "填了密码，用户名也要填" }
func msgNumberedName(base string, n int) string { return fmt.Sprintf("%s %d", base, n) }

// epEdit is the endpoint's fields as the form shows them, when they are not
// its source's: typed from scratch, or a saved endpoint's changed. The zero
// value is 「和来源一样」, so connParams stays comparable.
type epEdit struct {
	on bool
	d  connDraft
	// protected is kept from a source deleted since (detachSources).
	protected bool
}

// clEdit is the same for the client. With no source client the zero value
// is a blank form: anonymous, the built-in default.
type clEdit struct {
	on bool
	d  connDraft
	// pwTyped is a password typed over the source's: pw, "" for none.
	// 只在内存里，保存时加密进客户端。
	pwTyped bool
	pw      string
}

// partNames is what the entries made on saving are to be called; "" takes
// the default. open is the form's 保存连接 panel asking for them.
type partNames struct {
	open   bool
	ep, cl string
}

// wbCfg is the library's config, an empty one while there is none.
func (a *app) wbCfg() *config.Config {
	if a.lib == nil || a.lib.Cfg == nil {
		return &config.Config{}
	}
	return a.lib.Cfg
}

// epBase is the endpoint form as cn's source fills it: a blank one without.
func (a *app) epBase(cn connParams) connDraft {
	ep, _ := a.wbCfg().Endpoint(cn.Endpoint)
	return draftOfEndpoint(ep)
}

// epDraft is the endpoint form as it shows for cn.
func (a *app) epDraft(cn connParams) connDraft {
	if cn.ep.on {
		return cn.ep.d
	}
	return a.epBase(cn)
}

// setEpDraft makes d what cn's endpoint form shows; d equal to the source
// is no edit.
func (a *app) setEpDraft(cn *connParams, d connDraft) {
	was := cn.ep.protected
	cn.ep = epEdit{}
	if d != a.epBase(*cn) {
		cn.ep = epEdit{on: true, d: d, protected: was}
	}
}

// clBase is the client form as cn's source fills it: without one, what
// connecting with no client uses.
func (a *app) clBase(cn connParams) connDraft {
	cl, ok := a.wbCfg().Client(cn.Client)
	if !ok {
		// 从 Compose 取，不另写一份默认协议：表单显示的必须就是连接用的。
		cl = config.Client{Protocol: engine.Compose(config.Endpoint{}, nil).Protocol}
	}
	return draftOfClient(cl)
}

// clDraft is the client form as it shows for cn.
func (a *app) clDraft(cn connParams) connDraft {
	if cn.cl.on {
		return cn.cl.d
	}
	return a.clBase(cn)
}

// setClDraft makes d what cn's client form shows, the password aside; d
// equal to the source, or to a blank form without one, is no edit.
func (a *app) setClDraft(cn *connParams, d connDraft) {
	cn.cl.on, cn.cl.d = false, connDraft{}
	if d != a.clBase(*cn) {
		cn.cl.on, cn.cl.d = true, d
	}
}

// clientEdited reports whether cn's client is not simply a saved one or
// anonymous.
func (cn connParams) clientEdited() bool { return cn.cl.on || cn.cl.pwTyped }

// endpointEdited reports whether cn's endpoint is not simply a saved one.
func (cn connParams) endpointEdited() bool { return cn.Endpoint == "" || cn.ep.on }

// partsEdited reports whether cn has anything of its own besides references.
func (a *app) partsEdited(cn connParams) bool { return cn.endpointEdited() || cn.clientEdited() }

// connEndpoint is the endpoint cn connects to, as the form shows it: the
// saved one, or one with what was typed (no ID of its own then), or a
// fieldError naming what cannot be taken.
func (a *app) connEndpoint(cn connParams) (config.Endpoint, error) {
	src, ok := a.wbCfg().Endpoint(cn.Endpoint)
	if cn.Endpoint != "" && !ok {
		return config.Endpoint{}, errors.New(msgEndpointGone())
	}
	if !cn.endpointEdited() {
		return src, nil
	}
	ep, err := a.epDraft(cn).endpoint(src)
	if err != nil {
		return config.Endpoint{}, err
	}
	ep.ID, ep.Name = "", ""
	ep.Tags = maps.Clone(src.Tags)
	ep.Protected = src.Protected || cn.ep.protected || a.protectedHost(ep.Host)
	return ep, nil
}

// connClient is who cn connects as, as the form shows it; nil anonymously.
// Its Password is the source's: connPassword knows the one typed.
func (a *app) connClient(cn connParams) (*config.Client, error) {
	src, ok := a.wbCfg().Client(cn.Client)
	if cn.Client != "" && !ok {
		return nil, errors.New(msgClientGone())
	}
	if !cn.clientEdited() {
		if cn.Client == "" {
			return nil, nil
		}
		return &src, nil
	}
	cl, _, err := a.clDraft(cn).client(src)
	if err != nil {
		return nil, err
	}
	return &cl, nil
}

// connTarget is both, checked together: what dialing and saving start from.
func (a *app) connTarget(cn connParams) (config.Endpoint, *config.Client, error) {
	ep, err := a.connEndpoint(cn)
	if err != nil {
		return ep, nil, err
	}
	cl, err := a.connClient(cn)
	if err != nil {
		return ep, nil, err
	}
	// 密码跟着用户名走：没有用户名就不会发，不能悄悄丢掉刚填的。
	if cl != nil && cl.Username == "" && cn.cl.pwTyped && cn.cl.pw != "" {
		return ep, nil, fieldError{"username", msgPasswordNeedsUser()}
	}
	// 证书只在 TLS 上用得上：明文传输会把它悄悄丢掉、匿名连上去。
	if cl != nil && cl.TLS != nil && !engine.Compose(ep, cl).Secure() {
		return ep, nil, errors.New(msgCertNeedsTLS())
	}
	return ep, cl, nil
}

// connPassword is the password cn connects with as cl: the one typed, else
// the saved client's. A client without one connects without: MQTT 允许只有
// 用户名，保存前能连的，保存后也要能连。
func (a *app) connPassword(cn connParams, cl *config.Client) (string, error) {
	switch {
	case cl == nil || cl.Username == "":
		return "", nil
	case cn.cl.pwTyped:
		return cn.cl.pw, nil
	case cn.Client == "":
		return "", nil
	}
	src, _ := a.wbCfg().Client(cn.Client)
	pw, err := a.lib.Passwords.Get(src)
	if errors.Is(err, creds.ErrMiss) {
		return "", nil
	}
	if err != nil {
		return "", errors.New(msgClientPasswordProblem(src.DisplayName(), err))
	}
	return pw, nil
}

// protectedHost reports whether host is a protected endpoint's, whatever
// the port: 同一主机的另一个端口通常还是那个生产 broker。
func (a *app) protectedHost(host string) bool {
	return slices.ContainsFunc(a.wbCfg().Endpoints, func(e config.Endpoint) bool {
		return e.Protected && strings.EqualFold(strings.TrimSpace(e.Host), strings.TrimSpace(host))
	})
}

// connProtected reports whether cn connects to a protected endpoint:
// publishing then needs the 本轮解锁. 说不清连的是哪儿的，当受保护的。
func (a *app) connProtected(cn connParams) bool {
	ep, err := a.connEndpoint(cn)
	return err != nil || ep.Protected
}

// liveLocked reports whether s must be unlocked before publishing: what it
// connected to was protected then, or is known to be now. 连着的时候保存、
// 删来源、重载，都不能把锁去掉；换了数据目录、来源查不到了，按连上时的算。
func (a *app) liveLocked(s *connSession) bool {
	ep, err := a.connEndpoint(s.liveForm)
	return (s.liveProtected || (err == nil && ep.Protected)) && !s.unlocked
}

// address is where ep is, transport://host:port/path, the host in lower
// case: the same broker however it was typed.
func address(ep config.Endpoint) string {
	ep.Host = strings.ToLower(ep.Host)
	return envAddress(ep)
}

// connAddr is where cn goes, "" while that cannot be told: what decides
// whether a reconnect carries on with the stream. Keep Alive、遗嘱这些变了
// 还是同一个 broker；地址变了就是另一个。
func (a *app) connAddr(cn connParams) string {
	ep, err := a.connEndpoint(cn)
	if err != nil {
		return ""
	}
	return address(ep)
}

// connTitleOf is what cn is called: its name, or 客户端 @ 接入点 as the form
// shows them.
func (a *app) connTitleOf(cn connParams) string {
	if cn.Name != "" {
		return cn.Name
	}
	cfg := a.wbCfg()
	cl, ep := msgAnonymous(), cn.Endpoint
	switch src, ok := cfg.Client(cn.Client); {
	case ok && cn.clientEdited():
		cl = msgEditedName(src.DisplayName())
	case ok:
		cl = src.DisplayName()
	case cn.Client != "":
		cl = cn.Client
	case strings.TrimSpace(cn.cl.d.username) != "":
		cl = strings.TrimSpace(cn.cl.d.username)
	}
	switch src, ok := cfg.Endpoint(cn.Endpoint); {
	case ok && cn.ep.on:
		ep = msgEditedName(src.DisplayName())
	case ok:
		ep = src.DisplayName()
	case cn.Endpoint == "":
		ep = hostPort(a.epDraft(cn))
	}
	return cl + " @ " + ep
}

func hostPort(d connDraft) string {
	return net.JoinHostPort(strings.TrimSpace(d.host), strings.TrimSpace(d.port))
}

// sameAddress is the saved endpoint at ep's address, a protected one first;
// withTLS asks for the same TLS settings too.
func (a *app) sameAddress(ep config.Endpoint, withTLS bool) (config.Endpoint, bool) {
	tls := func(e config.Endpoint) config.ServerTLS {
		if e.TLS == nil {
			return config.ServerTLS{}
		}
		return *e.TLS
	}
	var found config.Endpoint
	ok := false
	for _, e := range a.wbCfg().Endpoints {
		if address(e) != address(ep) || (withTLS && tls(e) != tls(ep)) {
			continue
		}
		if !ok || (e.Protected && !found.Protected) {
			found, ok = e, true
		}
	}
	return found, ok
}

// reusable is the saved endpoint saving ep refers to instead of making
// another. 受保护的不换成同一地址上没保护的那个：存一下就把锁去掉了。
func (a *app) reusable(ep config.Endpoint) (config.Endpoint, bool) {
	same, ok := a.sameAddress(ep, true)
	return same, ok && (same.Protected || !ep.Protected)
}

// newParts reports which entries saving cn would make: an endpoint unless a
// saved one is the same, a client when it is typed or changed. Both false
// while the form cannot be taken.
func (a *app) newParts(cn connParams) (ep, cl bool) {
	e, _, err := a.connTarget(cn)
	if err != nil {
		return false, false
	}
	if cn.endpointEdited() {
		_, same := a.reusable(e)
		ep = !same
	}
	return ep, cn.clientEdited()
}

// freeName is base, or base with the first number from 2 not taken.
func freeName(base string, taken func(string) bool) string {
	name := base
	for n := 2; taken(name); n++ {
		name = msgNumberedName(base, n)
	}
	return name
}

// newEndpointName is what the endpoint saving cn makes is called by default.
func (a *app) newEndpointName(cn connParams) string {
	cfg := a.wbCfg()
	base := hostPort(a.epDraft(cn))
	if src, ok := cfg.Endpoint(cn.Endpoint); ok {
		base = msgCopyName(src.DisplayName())
	}
	return freeName(base, func(n string) bool {
		return slices.ContainsFunc(cfg.Endpoints, func(e config.Endpoint) bool { return e.DisplayName() == n })
	})
}

// newClientName is the same for the client.
func (a *app) newClientName(cn connParams) string {
	cfg := a.wbCfg()
	d := a.clDraft(cn)
	base := strings.TrimSpace(d.username)
	if base == "" {
		base = strings.TrimSpace(d.clientID)
	}
	if base == "" {
		base = msgNewClientName()
	}
	if src, ok := cfg.Client(cn.Client); ok {
		base = msgCopyName(src.DisplayName())
	}
	return freeName(base, func(n string) bool {
		return slices.ContainsFunc(cfg.Clients, func(c config.Client) bool { return c.DisplayName() == n })
	})
}

// willAllow is the saved client saving cn lets connect to an endpoint it
// may not connect to yet, "" when there is none.
func (a *app) willAllow(cn connParams) string {
	src, ok := a.wbCfg().Client(cn.Client)
	if !ok || cn.clientEdited() || !cn.endpointEdited() {
		return ""
	}
	ep, err := a.connEndpoint(cn)
	if err != nil {
		return ""
	}
	if same, ok := a.reusable(ep); ok && src.Allows(same.ID) {
		return ""
	}
	return src.DisplayName()
}

// buildParts is the config with what cn has typed as entries of their own,
// and cn as references to them. Nothing is written, the library's config
// is not touched; with nothing to add cfg is the library's own.
func (a *app) buildParts(cn connParams, names partNames) (cfg *config.Config, refs connParams, err error) {
	cfg, refs = a.wbCfg(), cn
	ep, cl, err := a.connTarget(cn)
	if err != nil {
		return nil, cn, err
	}
	refs.ep, refs.cl = epEdit{}, clEdit{}
	if !a.partsEdited(cn) {
		return cfg, refs, nil
	}
	cfg = cfg.Clone()
	pick := func(typed, def string) string {
		if n := strings.TrimSpace(typed); n != "" {
			return n
		}
		return def
	}
	if cn.endpointEdited() {
		if same, ok := a.reusable(ep); ok {
			ep = same
		} else {
			ep.ID = config.NewEndpointID(func(id string) bool { _, ok := cfg.Endpoint(id); return ok })
			ep.Name = pick(names.ep, a.newEndpointName(cn))
			cfg.Endpoints = append(cfg.Endpoints, ep)
		}
		refs.Endpoint = ep.ID
	}
	switch {
	case cn.clientEdited():
		n := *cl
		n.Name = pick(names.cl, a.newClientName(cn))
		n.ID = config.NewClientID(n.Name, func(id string) bool { _, ok := cfg.Client(id); return ok })
		n.Endpoints = []string{ep.ID}
		n.Params, n.Tags = maps.Clone(n.Params), maps.Clone(n.Tags)
		if cn.cl.pwTyped || n.Password == "" {
			// 没存着的（环境变量给的）也带上：环境变量按 ID 认，新客户端用不到。
			pw, err := a.connPassword(cn, cl)
			if err != nil {
				return nil, cn, err
			}
			n.Password = ""
			if pw != "" {
				if n.Password, err = a.lib.Passwords.Seal(pw); err != nil {
					return nil, cn, err
				}
			}
		}
		cfg.Clients = append(cfg.Clients, n)
		refs.Client = n.ID
	case cl != nil && !cl.Allows(ep.ID):
		i := slices.IndexFunc(cfg.Clients, func(x config.Client) bool { return x.ID == cl.ID })
		cfg.Clients[i].Endpoints = append(slices.Clone(cl.Endpoints), ep.ID)
	}
	return cfg, refs, nil
}

// storeParts writes the config buildParts made of cn, if it is a new one,
// and turns what of s is cn's to refs. 连着的会话不动：连的还是同一个地方。
func (a *app) storeParts(s *connSession, cn connParams, cfg *config.Config, refs connParams) error {
	if cfg != a.wbCfg() {
		if err := a.saveEnvs(cfg); err != nil {
			return err
		}
	}
	for _, f := range []*connParams{&s.form, &s.liveForm} {
		if f.Endpoint == cn.Endpoint && f.ep == cn.ep {
			f.Endpoint, f.ep = refs.Endpoint, epEdit{}
		}
		if f.Client == cn.Client && f.cl == cn.cl {
			f.Client, f.cl = refs.Client, clEdit{}
		}
	}
	s.parts = partNames{}
	return nil
}

// detachSources makes what the unsaved forms took from endpoint epID or
// client clID (either may be "") their own, for when it is deleted: the
// fields, the password and the protection stay as shown. It reads the
// entries now; the func it returns applies it once they are gone.
func (a *app) detachSources(epID, clID string) func() {
	var apply []func()
	for _, s := range a.conn.sessions {
		for _, f := range []*connParams{&s.form, &s.liveForm} {
			n := *f
			if epID != "" && n.Endpoint == epID {
				n.Endpoint, n.ep = "", epEdit{on: true, d: a.epDraft(*f), protected: a.connProtected(*f)}
			}
			if clID != "" && n.Client == clID {
				src, _ := a.wbCfg().Client(clID)
				d, pw := a.clDraft(*f), f.cl.pw
				if !f.cl.pwTyped {
					pw, _ = a.lib.Passwords.Get(src) // 读不出来的本来也用不了
				}
				if strings.TrimSpace(d.username) == "" {
					pw = ""
				}
				n.Client, n.cl = "", clEdit{pwTyped: pw != "", pw: pw}
				a.setClDraft(&n, d)
			}
			if n != *f {
				apply = append(apply, func() { *f = n })
			}
		}
	}
	return func() {
		for _, f := range apply {
			f()
		}
	}
}

// --- 选来源 ---------------------------------------------------------------

// stash keeps what is typed from scratch before a saved entry takes its
// place, so that 临时填写 finds it again.
func (s *connSession) stash() {
	if s.form.Endpoint == "" {
		s.typedEp = s.form.ep
	}
	if s.form.Client == "" {
		s.typedCl = s.form.cl
	}
}

// pickClient picks client id, its form as it is saved:
// a saved endpoint it may not connect to is dropped.
func (a *app) pickClient(s *connSession, id string) {
	s.stash()
	f := &s.form
	f.Client, f.cl = id, clEdit{}
	cl, ok := a.wbCfg().Client(id)
	if !ok {
		return
	}
	if f.Endpoint != "" && !f.ep.on && !cl.Allows(f.Endpoint) {
		a.typeEndpoint(s)
	}
	// 只允许一个、地址又还没填：不用再选。
	if f.Endpoint == "" && !f.ep.on && len(cl.Endpoints) == 1 {
		f.Endpoint = cl.Endpoints[0]
	}
}

// typeClient turns the client to 临时填写, as last left.
func (a *app) typeClient(s *connSession) {
	s.stash()
	s.form.Client, s.form.cl = "", s.typedCl
}

// restoreClient takes back the changes to the saved client.
func (a *app) restoreClient(s *connSession) { s.form.cl, a.pwView = clEdit{}, pwView{} }

// pickEndpoint picks endpoint id, its form as it is saved.
func (a *app) pickEndpoint(s *connSession, id string) {
	s.stash()
	s.form.Endpoint, s.form.ep = id, epEdit{}
}

// typeEndpoint turns the endpoint to 临时填写, as last left.
func (a *app) typeEndpoint(s *connSession) {
	s.stash()
	s.form.Endpoint, s.form.ep = "", s.typedEp
}

// restoreEndpoint takes back the changes to the saved endpoint.
func (a *app) restoreEndpoint(s *connSession) { s.form.ep = epEdit{} }

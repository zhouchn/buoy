// Package migrate turns a data directory in the old shape — environments
// with their own connection params, identities by layer, passwords by layer
// key — into endpoints and clients, once (spec 2026-12-22 §5.9).
package migrate

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strings"

	goyaml "github.com/goccy/go-yaml"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/creds"
	"github.com/morn/buoy/core/engine"
	"github.com/morn/buoy/core/paramset"
	"github.com/morn/buoy/core/vars"
)

func msgNotNeeded() string { return "这个目录已是新格式，不需要转换" }
func msgAliasFailed(where []string) string {
	return "凭据别名解析失败，转换没有进行: " + strings.Join(where, "；")
}
func msgSelfCheck(where, what string) string {
	return fmt.Sprintf("转换自检失败（%s）：%s 与转换前不一致，转换没有进行", where, what)
}
func msgWrite(err error) string {
	return fmt.Sprintf("写入转换结果失败，旧文件未动: %v", err)
}
func msgPasswordRead(where string, err error) string {
	return fmt.Sprintf("%s 的密码读取失败: %v", where, err)
}
func msgWhereEnv(e string) string         { return "环境 " + e }
func msgWhereSet(s, e string) string      { return "参数集 " + s + " · 环境 " + e }
func msgWhereConn(c string) string        { return "连接 " + c }
func msgSetClientName(s, e string) string { return s + " · " + e }

// BackupSuffix is added to each old file the conversion replaces.
const BackupSuffix = ".pre-2026-12.bak"

// Sources are where the old passwords and credential aliases are read from.
type Sources struct {
	// Keychain is the login keychain, nil for none. Old entries are deleted
	// from it after the conversion when it is a creds.Writer as well.
	Keychain creds.Store
	// Getenv looks up the process environment; nil is os.LookupEnv.
	Getenv func(string) (string, bool)
	// AliasFile is the credential file the command line was given
	// (--creds), "" for none.
	AliasFile string
}

// Needed reports whether dir is in the old shape.
func Needed(dir string) bool { return config.NeedsMigration(dir) }

// cell is one thing that connected before: an environment on its own, a
// parameter set on an environment, or a saved connection.
type cell struct {
	where string
	env   *oldEnv
	set   *oldSet
	conn  *oldConn
	// params is what it connected with, templates unrendered, its identity
	// merged from the layers and its credential alias resolved.
	params      config.ConnectParams
	password    string
	passwordKey string // the old key the password was kept under; ""
	scope       vars.Scope
	protected   bool
	// exempt: its alias reads a parameter only a set gives, so on its own it
	// never connected; it is converted anonymous and not self-checked.
	exempt bool

	endpoint, client string // IDs, once assigned
}

type migration struct {
	dir          string
	key          creds.MasterKey
	src          Sources
	old          old
	sysenv       map[string]string
	keychainKeys []string
	report       Report
}

// Run converts dir. Nothing is written unless every step succeeds and every
// cell connects after exactly as before.
func Run(dir string, key creds.MasterKey, src Sources) (Report, error) {
	if !Needed(dir) {
		return Report{}, errors.New(msgNotNeeded())
	}
	if src.Getenv == nil {
		src.Getenv = os.LookupEnv
	}
	m := &migration{dir: dir, key: key, src: src, sysenv: map[string]string{}}
	for _, kv := range os.Environ() {
		if k, v, ok := strings.Cut(kv, "="); ok {
			m.sysenv[k] = v
		}
	}
	var err error
	if m.old, err = readOld(dir); err != nil {
		return Report{}, err
	}
	cells, err := m.cells()
	if err != nil {
		return Report{}, err
	}
	cfg, err := m.build(cells)
	if err != nil {
		return Report{}, err
	}
	sets := m.sets(cfg, cells)
	wb := m.workbench(cells)
	if err := m.commit(cfg, sets, wb, cells); err != nil {
		return Report{}, err
	}
	return m.report, nil
}

// cells merges every cell's identity the old way.
func (m *migration) cells() ([]*cell, error) {
	var out []*cell
	var aliasErrs []string
	for i := range m.old.envs {
		e := &m.old.envs[i]
		var on []*oldSet
		for j := range m.old.sets {
			if m.old.sets[j].applies(e.ID) {
				on = append(on, &m.old.sets[j])
			}
		}
		own, err := m.cell(e, nil, len(on) > 0)
		if err != nil {
			aliasErrs = append(aliasErrs, err.Error())
		} else {
			out = append(out, own)
		}
		for _, s := range on {
			c, err := m.cell(e, s, false)
			if err != nil {
				aliasErrs = append(aliasErrs, err.Error())
				continue
			}
			out = append(out, c)
		}
	}
	if len(aliasErrs) > 0 {
		return nil, errors.New(msgAliasFailed(aliasErrs))
	}
	for i := range m.old.conns {
		c := &m.old.conns[i]
		p := c.Connect
		x := &cell{where: msgWhereConn(c.displayName()), conn: c, protected: c.Protected, scope: vars.Scope{SysEnv: m.sysenv}}
		if p.Username != "" {
			x.passwordKey = connPasswordKey(c.ID)
		}
		x.params = normalize(p)
		if err := m.fillPassword(x); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, nil
}

// cell is e under s (nil for e on its own). setsOn says some set runs on e,
// so an alias only a set can render makes e's own cell exempt, not an error.
func (m *migration) cell(e *oldEnv, s *oldSet, setsOn bool) (*cell, error) {
	set := oldSet{}
	where := msgWhereEnv(e.displayName())
	if s != nil {
		set = *s
		where = msgWhereSet(s.displayName(), e.displayName())
	}
	params := map[string]string{}
	for k, v := range e.Params {
		params[k] = v
	}
	for k, v := range set.Params {
		params[k] = v
	}
	for k, v := range set.Environments[e.ID] {
		params[k] = v
	}
	c := &cell{where: where, env: e, set: s, protected: e.Protected, scope: vars.Scope{Params: params, SysEnv: m.sysenv}}
	w := identify(*e, set)
	p := e.Connect
	p.ClientID, p.Username, p.CredentialRef = w.clientID, w.username, ""
	c.passwordKey = w.passwordKey
	if w.username == "" && e.Connect.CredentialRef != "" {
		alias, ok := renderAlias(e.Connect.CredentialRef, c.scope)
		if !ok && s == nil && setsOn {
			c.exempt = true
			c.params = normalize(p)
			return c, nil
		}
		if !ok {
			return nil, fmt.Errorf("%s: %s", where, msgAliasRender(e.Connect.CredentialRef))
		}
		cred, err := m.resolveAlias(alias)
		if err != nil {
			return nil, fmt.Errorf("%s: %v", where, err)
		}
		p.Username, c.password = cred.Username, cred.Password
	}
	c.params = normalize(p)
	if err := m.fillPassword(c); err != nil {
		return nil, err
	}
	return c, nil
}

func (m *migration) fillPassword(c *cell) error {
	if c.passwordKey == "" {
		return nil
	}
	pw, err := m.password(c.passwordKey)
	if errors.Is(err, creds.ErrMiss) {
		return nil
	}
	if err != nil {
		return errors.New(msgPasswordRead(c.where, err))
	}
	c.password = pw
	return nil
}

// normalize drops what makes no difference to a connection but would to a
// comparison: an empty TLS block.
func normalize(p config.ConnectParams) config.ConnectParams {
	if p.TLS != nil && *p.TLS == (config.TLSParams{}) {
		p.TLS = nil
	}
	return p
}

// split is p as an endpoint and a client — the client nil when p is the
// built-in default (3.1.1, anonymous, nothing else).
func split(p config.ConnectParams, protected bool, password string) (config.Endpoint, *config.Client) {
	ep := config.Endpoint{Transport: p.Transport, Host: p.Host, Port: p.Port, Path: p.Path, Protected: protected}
	cl := config.Client{Protocol: p.Protocol, ClientID: p.ClientID, Username: p.Username, Password: password,
		Session: p.Session, Will: p.Will, V5: p.V5}
	if t := p.TLS; t != nil {
		if t.CAFile != "" || t.Insecure {
			ep.TLS = &config.ServerTLS{CAFile: t.CAFile, Insecure: t.Insecure}
		}
		if t.CertFile != "" || t.KeyFile != "" {
			cl.TLS = &config.ClientTLS{CertFile: t.CertFile, KeyFile: t.KeyFile}
		}
	}
	if reflect.DeepEqual(cl, config.Client{Protocol: "3.1.1"}) {
		return ep, nil
	}
	return ep, &cl
}

// join is split undone, to prove split lost nothing.
func join(ep config.Endpoint, cl *config.Client) config.ConnectParams {
	p := config.ConnectParams{Transport: ep.Transport, Host: ep.Host, Port: ep.Port, Path: ep.Path, Protocol: "3.1.1"}
	var tls config.TLSParams
	if ep.TLS != nil {
		tls.CAFile, tls.Insecure = ep.TLS.CAFile, ep.TLS.Insecure
	}
	if cl != nil {
		p.Protocol, p.ClientID, p.Username = cl.Protocol, cl.ClientID, cl.Username
		p.Session, p.Will, p.V5 = cl.Session, cl.Will, cl.V5
		if cl.TLS != nil {
			tls.CertFile, tls.KeyFile = cl.TLS.CertFile, cl.TLS.KeyFile
		}
	}
	if tls != (config.TLSParams{}) {
		p.TLS = &tls
	}
	return p
}

func endpointKey(ep config.Endpoint) string {
	ep.Name, ep.Tags = "", nil
	b, _ := goyaml.Marshal(ep)
	return string(b)
}

func clientKey(cl config.Client) string {
	cl.Name, cl.Endpoints, cl.Tags = "", nil, nil
	b, _ := goyaml.Marshal(cl)
	return string(b)
}

// build makes the endpoints, clients and environments, and points every
// cell at its endpoint and client.
func (m *migration) build(cells []*cell) (*config.Config, error) {
	cfg := m.old.cfg
	cfg.Environments = nil
	epByKey := map[string]int{}
	epUsers := map[int][]string{}
	epTagsFrom := map[int]string{}
	clByKey := map[string]int{}
	var clKeys []string // old password key each client's password came from
	epNames, clNames := map[string]bool{}, map[string]bool{}

	sourceName := func(c *cell) string {
		switch {
		case c.conn != nil:
			return c.conn.displayName()
		case c.set != nil:
			return msgSetClientName(c.set.displayName(), c.env.displayName())
		}
		return c.env.displayName()
	}
	for _, c := range cells {
		p := c.params
		if c.conn != nil {
			p.ClientID = "" // 连接固定的 Client ID 记在工作台连接上，客户端可以共用
		}
		if c.exempt {
			p.Username = ""
		}
		ep, cl := split(p, c.protected, c.password)

		// Endpoint.
		k := endpointKey(ep)
		i, seen := epByKey[k]
		user := c.where
		if c.env != nil {
			user = msgWhereEnv(c.env.displayName())
		}
		if !seen {
			name := uniqueName(c.envOrConnName(), epNames)
			ep.Name = name
			ep.ID = config.NewEndpointID(func(id string) bool {
				return slices.ContainsFunc(cfg.Endpoints, func(x config.Endpoint) bool { return x.ID == id })
			})
			cfg.Endpoints = append(cfg.Endpoints, ep)
			i = len(cfg.Endpoints) - 1
			epByKey[k] = i
		}
		if !slices.Contains(epUsers[i], user) {
			epUsers[i] = append(epUsers[i], user)
		}
		if c.env != nil && c.set == nil && len(c.env.Labels) > 0 {
			tags := sanitizeTags(c.env.Labels)
			if from, ok := epTagsFrom[i]; !ok {
				cfg.Endpoints[i].Tags, epTagsFrom[i] = tags, c.env.displayName()
			} else if !reflect.DeepEqual(cfg.Endpoints[i].Tags, tags) {
				m.report.TagConflicts = append(m.report.TagConflicts,
					fmt.Sprintf("接入点 %s：环境 %s 的标签 %v 与 %s 的 %v 不同，取后者", cfg.Endpoints[i].Name, c.env.displayName(), tags, from, cfg.Endpoints[i].Tags))
			}
		}
		c.endpoint = cfg.Endpoints[i].ID

		// Client.
		if cl == nil {
			continue
		}
		ck := clientKey(*cl)
		j, seen := clByKey[ck]
		if !seen {
			cl.Name = uniqueName(sourceName(c), clNames)
			cl.ID = config.NewClientID(cl.Name, func(id string) bool {
				return slices.ContainsFunc(cfg.Clients, func(x config.Client) bool { return x.ID == id })
			})
			cfg.Clients = append(cfg.Clients, *cl)
			j = len(cfg.Clients) - 1
			clByKey[ck] = j
			clKeys = append(clKeys, "")
		}
		x := &cfg.Clients[j]
		if !slices.Contains(x.Endpoints, c.endpoint) {
			x.Endpoints = append(x.Endpoints, c.endpoint)
		}
		if c.passwordKey != "" && cl.Username != "" {
			pair := [2]string{creds.PasswordEnvName(c.passwordKey), creds.PasswordEnvName(x.ID)}
			if !slices.Contains(m.report.EnvVars, pair) {
				m.report.EnvVars = append(m.report.EnvVars, pair)
			}
			if clKeys[j] == "" {
				clKeys[j] = c.passwordKey
			}
		}
		c.client = x.ID
	}

	for i, users := range epUsers {
		if len(users) > 1 {
			m.report.Merged = append(m.report.Merged, fmt.Sprintf("接入点 %s ← %s", cfg.Endpoints[i].Name, strings.Join(users, "、")))
		}
	}
	sort.Strings(m.report.Merged)
	m.report.SplitProtected = splitProtected(cfg.Endpoints)

	for j := range cfg.Clients {
		cl := &cfg.Clients[j]
		if cl.Username != "" && cl.Password == "" {
			miss := "客户端 " + cl.Name
			if clKeys[j] != "" {
				miss += "（原密码键 " + clKeys[j] + "）"
			}
			m.report.MissingPasswords = append(m.report.MissingPasswords, miss)
			continue
		}
		if cl.Password != "" {
			sealed, err := creds.Seal(m.key, cl.Password)
			if err != nil {
				return nil, err
			}
			cl.Password = sealed
		}
	}

	for i := range m.old.envs {
		e := m.old.envs[i]
		ne := config.Environment{ID: e.ID, Name: e.Name, Params: e.Params, TimeoutMS: e.TimeoutMS}
		for _, c := range cells {
			if c.env != nil && c.env.ID == e.ID && c.set == nil {
				ne.Endpoint, ne.Client = c.endpoint, c.client
			}
		}
		cfg.Environments = append(cfg.Environments, ne)
	}
	m.report.Endpoints, m.report.Clients = len(cfg.Endpoints), len(cfg.Clients)
	return &cfg, nil
}

func (c *cell) envOrConnName() string {
	if c.conn != nil {
		return c.conn.displayName()
	}
	return c.env.displayName()
}

// uniqueName is name, or name (2), (3) … when taken; it is then taken.
func uniqueName(name string, taken map[string]bool) string {
	out := name
	for n := 2; taken[out]; n++ {
		out = fmt.Sprintf("%s (%d)", name, n)
	}
	taken[out] = true
	return out
}

// sanitizeTags makes old labels valid tags: keys lower-cased with anything
// else but letters, digits, - and _ turned into -, empty values dropped.
func sanitizeTags(labels map[string]string) config.Tags {
	out := config.Tags{}
	for k, v := range labels {
		if v == "" {
			continue
		}
		key := strings.Map(func(r rune) rune {
			switch {
			case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '-', r == '_':
				return r
			case r >= 'A' && r <= 'Z':
				return r + 'a' - 'A'
			}
			return '-'
		}, k)
		key = strings.TrimLeft(key, "-_")
		if key != "" {
			out[key] = v
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// splitProtected names the addresses that became two endpoints, one
// protected and one not.
func splitProtected(eps []config.Endpoint) []string {
	addr := func(ep config.Endpoint) string {
		ep.ID, ep.Name, ep.Tags, ep.Protected = "", "", nil, false
		return endpointKey(ep)
	}
	byAddr := map[string][]string{}
	var order []string
	for _, ep := range eps {
		a := addr(ep)
		if _, ok := byAddr[a]; !ok {
			order = append(order, a)
		}
		byAddr[a] = append(byAddr[a], ep.Name)
	}
	var out []string
	for _, a := range order {
		if names := byAddr[a]; len(names) > 1 {
			out = append(out, "同一地址拆成受保护与不受保护两个接入点: "+strings.Join(names, "、"))
		}
	}
	return out
}

// sets writes each set's clients: per environment, compressed to every
// environment when all its unprotected environments come to one client.
func (m *migration) sets(cfg *config.Config, cells []*cell) []paramset.Set {
	var out []paramset.Set
	for i := range m.old.sets {
		prev := m.old.sets[i]
		s := paramset.Set{ID: prev.ID, Name: prev.Name, Params: prev.Params, Environments: prev.Environments}
		type on struct {
			env       config.Environment
			client    string
			protected bool
		}
		var ons []on
		for _, c := range cells {
			if c.set != nil && c.set.ID == prev.ID {
				e, _ := cfg.Environment(c.env.ID)
				ons = append(ons, on{e, c.client, c.protected})
			}
		}
		common, n := "", 0
		for _, o := range ons {
			if o.protected {
				continue
			}
			if n == 0 {
				common = o.client
			} else if o.client != common {
				common = ""
			}
			n++
		}
		s.Client = common
		for _, o := range ons {
			base := o.env.Client
			if s.Client != "" && !o.protected {
				base = s.Client
			}
			if o.client != base {
				s = s.WithClient(o.env.ID, o.client)
			}
		}
		out = append(out, s)
	}
	return out
}

// workbench is each saved connection as a 工作台 connection, keeping its ID
// and its fixed client ID.
func (m *migration) workbench(cells []*cell) []config.WorkbenchConn {
	var out []config.WorkbenchConn
	for _, c := range cells {
		if c.conn == nil {
			continue
		}
		out = append(out, config.WorkbenchConn{
			ID: c.conn.ID, Name: c.conn.Name, Client: c.client, Endpoint: c.endpoint,
			ClientID: c.conn.Connect.ClientID, AutoReconnect: c.conn.AutoReconnect,
			Subscriptions: c.conn.Subscriptions,
		})
	}
	return out
}

// selfCheck proves every cell connects after the conversion — read back
// from the files just written, through the new code — exactly as before.
func (m *migration) selfCheck(dir string, cells []*cell) error {
	cfg, err := config.LoadDir(dir)
	if err != nil {
		return err
	}
	sets, _, err := paramset.Load(dir)
	if err != nil {
		return err
	}
	refs := make([]config.SetRefs, len(sets))
	for i, s := range sets {
		refs[i] = s.Refs()
	}
	wb, err := config.LoadWorkbench(dir, cfg)
	if err != nil {
		return err
	}
	if err := cfg.ValidateRefs(refs, wb); err != nil {
		return err
	}
	for _, c := range cells {
		if c.exempt {
			continue
		}
		// Before: the old params, through the same assembly.
		ep, cl := split(c.params, c.protected, c.password)
		if !reflect.DeepEqual(join(ep, cl), c.params) {
			return errors.New(msgSelfCheck(c.where, "连接参数拆分"))
		}
		want, wantBlocked := engine.Compose(ep, cl, c.scope, c.where)
		wantPW := c.password

		// After.
		var got config.ConnectParams
		var gotBlocked, gotPW string
		var ncl *config.Client
		if c.conn != nil {
			i := slices.IndexFunc(wb, func(w config.WorkbenchConn) bool { return w.ID == c.conn.ID })
			if i < 0 {
				return errors.New(msgSelfCheck(c.where, "工作台连接"))
			}
			nep, _ := cfg.Endpoint(wb[i].Endpoint)
			if x, ok := cfg.Client(wb[i].Client); ok {
				ncl = &x
			}
			got, gotBlocked = engine.Compose(nep, ncl, c.scope, c.where)
			if got.ClientID == "" {
				got.ClientID = wb[i].ClientID
			}
		} else {
			e, _ := cfg.Environment(c.env.ID)
			var s paramset.Set
			if c.set != nil {
				s = sets[slices.IndexFunc(sets, func(x paramset.Set) bool { return x.ID == c.set.ID })]
			}
			pick := paramset.Identify(cfg, e, s)
			if pick.ClientID != "" {
				x, _ := cfg.Client(pick.ClientID)
				if !x.Allows(e.Endpoint) {
					return errors.New(msgSelfCheck(c.where, "允许的接入点"))
				}
				ncl = &x
			}
			got, gotBlocked = engine.Compose(cfg.EnvEndpoint(e), ncl, c.scope, c.where)
		}
		if ncl != nil && ncl.Password != "" {
			if gotPW, err = creds.Open(m.key, ncl.Password); err != nil {
				return errors.New(msgSelfCheck(c.where, "密码"))
			}
		}
		if (wantBlocked == "") != (gotBlocked == "") || !reflect.DeepEqual(want, got) {
			return errors.New(msgSelfCheck(c.where, "连接参数"))
		}
		if want.Username != "" && wantPW != gotPW {
			return errors.New(msgSelfCheck(c.where, "密码"))
		}
	}
	return nil
}

// commit writes the new files to a scratch directory, self-checks them from
// there, then moves them in and the old ones aside. A failure before the
// move leaves dir untouched; one during it puts back what was moved.
func (m *migration) commit(cfg *config.Config, sets []paramset.Set, wb []config.WorkbenchConn, cells []*cell) error {
	tmp, err := os.MkdirTemp(m.dir, ".migrate-")
	if err != nil {
		return errors.New(msgWrite(err))
	}
	defer os.RemoveAll(tmp)
	if err := config.Save(tmp, cfg); err != nil {
		return errors.New(msgWrite(err))
	}
	newFiles := []string{config.EndpointsFile, config.ClientsFile, config.EnvironmentsFile}
	if m.old.hasSets {
		if err := paramset.Save(tmp, sets); err != nil {
			return errors.New(msgWrite(err))
		}
		newFiles = append(newFiles, paramSetsFile)
	}
	if len(wb) > 0 {
		if err := config.SaveWorkbench(tmp, cfg, wb); err != nil {
			return errors.New(msgWrite(err))
		}
		newFiles = append(newFiles, config.WorkbenchFile)
	}
	if err := m.selfCheck(tmp, cells); err != nil {
		return err
	}

	type move struct{ from, to string }
	var done []move
	undo := func() {
		for i := len(done) - 1; i >= 0; i-- {
			_ = os.Rename(done[i].to, done[i].from)
		}
	}
	mv := func(from, to string) error {
		if err := os.Rename(from, to); err != nil {
			return err
		}
		done = append(done, move{from, to})
		return nil
	}
	for _, f := range []string{config.EnvironmentsFile, paramSetsFile, connectionsFile} {
		path := filepath.Join(m.dir, f)
		if _, err := os.Stat(path); err != nil {
			continue
		}
		if err := mv(path, path+BackupSuffix); err != nil {
			undo()
			return errors.New(msgWrite(err))
		}
	}
	for _, f := range newFiles {
		if err := mv(filepath.Join(tmp, f), filepath.Join(m.dir, f)); err != nil {
			undo()
			return errors.New(msgWrite(err))
		}
	}

	// 新文件已就位，密码都已加密进 clients.yaml：旧的密码存处不再需要。
	_ = os.Remove(filepath.Join(m.dir, config.CredentialsFile))
	if w, ok := m.src.Keychain.(creds.Writer); ok {
		for _, k := range m.keychainKeys {
			_ = w.Delete(k)
		}
	}
	return nil
}

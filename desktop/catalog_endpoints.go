package main

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/engine"
	"github.com/morn/buoy/desktop/widget"
)

func msgNewEndpoint() string     { return "新建接入点" }
func msgNewEndpointName() string { return "新接入点" }
func msgEndpointName() string    { return "名称" }
func msgEndpointProtected() string {
	return "受保护（生产 broker：跑用例、发布之前要解锁）"
}
func msgTags() string           { return "标签" }
func msgAddTag() string         { return "+ 添加" }
func msgTagKey() string         { return "键" }
func msgTagValue() string       { return "值" }
func msgSaveEndpoint() string   { return "保存接入点" }
func msgDeleteEndpoint() string { return "删除接入点" }
func msgProbeEndpoint() string  { return "巡检" }
func msgProbing() string        { return "巡检中…" }
func msgProbeOK(d time.Duration) string {
	return fmt.Sprintf("连得上（%d ms）", d.Milliseconds())
}
func msgProbeAs(client string) string      { return "用客户端 " + client + " 连" }
func msgProbeAnon() string                 { return "匿名连" }
func msgUserClient() string                { return "客户端" }
func msgUserEnv() string                   { return "环境" }
func msgUserWorkbench() string             { return "工作台连接" }
func msgEditEndpoint() string              { return "编辑" }
func msgEditEndpointOf(name string) string { return "编辑接入点 " + name }
func msgNoAllowedEndpoints() string {
	return "还没有选接入点，至少要选一个"
}
func msgAllowMore() string                     { return "+ 添加接入点" }
func msgOtherEndpoints() string                { return "可选的接入点" }
func msgFoldEndpoints() string                 { return "收起" }
func msgAllowEndpoint() string                 { return "选用" }
func msgAllowEndpointOf(name string) string    { return "选用接入点 " + name }
func msgDisallowEndpoint() string              { return "移除" }
func msgDisallowEndpointOf(name string) string { return "移除接入点 " + name }
func msgEndpointShared() string {
	return "接入点是共用的，保存后对下面这些也生效："
}
func msgDeleteEndpointBlocked(u config.Users) string {
	return "还在被使用，不能删：" + usersText(u)
}
func msgDeleteEndpointAsk(name string) string { return "删除接入点 " + name + "？" }
func msgDeleteEndpointDetail() string         { return "删除后不能撤销。" }

func itoa(n int) string { return strconv.Itoa(n) }

// usersText lists u in one line, for a tooltip.
func usersText(u config.Users) string {
	var parts []string
	for _, n := range u.Clients {
		parts = append(parts, msgUserClient()+" "+n)
	}
	for _, n := range u.Envs {
		parts = append(parts, msgUserEnv()+" "+n)
	}
	for _, n := range u.Workbench {
		parts = append(parts, msgUserWorkbench()+" "+n)
	}
	return strings.Join(parts, "、")
}

// tagRow is one tag in the editor, as typed.
type tagRow struct{ key, value string }

// endpointEditing is the endpoint form: which endpoint it is of ("" for a
// new one), and its fields as typed.
type endpointEditing struct {
	open      bool
	of        string
	name      string
	d         connDraft
	group     connGroup
	protected bool
	tags      []tagRow
	err       string
	errField  string
	// orig is the fields as opened or last saved (keepOrig).
	orig *endpointEditing
}

// keepOrig makes the fields as they are now what changed compares to.
func (e *endpointEditing) keepOrig() {
	o := *e
	o.orig, o.tags = nil, slices.Clone(e.tags) // 行在原地改，要另存一份
	e.orig = &o
}

// changed reports whether the form holds edits not saved.
func (e *endpointEditing) changed() bool {
	o := e.orig
	return e.open && o != nil &&
		(e.name != o.name || e.d != o.d || e.protected != o.protected || !slices.Equal(e.tags, o.tags))
}

// editEndpoint opens e as the endpoint form inside the client form. 换了表单，
// 还没回来的巡检结果就不是它的了，不再等。
func (a *app) editEndpoint(e endpointEditing) {
	a.catalog.ep, a.catalog.revealEP = e, e.open
	a.catalog.probe, a.catalog.probeCh = "", nil
}

// openEndpoint loads endpoint id into the form.
func (a *app) openEndpoint(id string) {
	ep, ok := a.lib.Cfg.Endpoint(id)
	if !ok {
		a.editEndpoint(endpointEditing{})
		return
	}
	e := endpointEditing{open: true, of: ep.ID, name: ep.Name, d: draftOfEndpoint(ep), protected: ep.Protected}
	for _, k := range ep.Tags.Keys() {
		e.tags = append(e.tags, tagRow{k, ep.Tags[k]})
	}
	e.keepOrig()
	a.editEndpoint(e)
}

// newEndpoint opens the form of a new endpoint; saved, the client shown may
// connect to it.
func (a *app) newEndpoint() {
	taken := map[string]bool{}
	for _, ep := range a.lib.Cfg.Endpoints {
		taken[ep.DisplayName()] = true
	}
	name := msgNewEndpointName()
	for n := 2; taken[name]; n++ {
		name = fmt.Sprintf("%s %d", msgNewEndpointName(), n)
	}
	e := endpointEditing{open: true, name: name, d: draftOfEndpoint(config.Endpoint{})}
	e.keepOrig()
	a.editEndpoint(e)
}

// endpointMatches reports whether ep's name, address or a tag value has q,
// in lower case, in it.
func endpointMatches(ep config.Endpoint, q string) bool {
	if strings.Contains(strings.ToLower(ep.DisplayName()+"\n"+envAddress(ep)), q) {
		return true
	}
	for _, v := range ep.Tags {
		if strings.Contains(strings.ToLower(v), q) {
			return true
		}
	}
	return false
}

// splitEndpoints is every endpoint, by name: those the client form allows,
// and the others.
func (a *app) splitEndpoints() (allowed, others []config.Endpoint) {
	for _, ep := range sortedEndpoints(a.lib.Cfg) {
		if a.catalog.cl.allowed[ep.ID] {
			allowed = append(allowed, ep)
		} else {
			others = append(others, ep)
		}
	}
	return allowed, others
}

// showsOthers reports whether the endpoints the client may not connect to
// are listed: 点开了，或者正在新建、正在改的就是其中一个——收着就看不见表单。
func (a *app) showsOthers() bool {
	cl, e := &a.catalog.cl, &a.catalog.ep
	return cl.adding || e.open && !cl.allowed[e.of]
}

// endpointRows is the client form's endpoints: those it may connect to, and,
// behind 添加接入点, all the others. 平时只列允许的，这张卡片说的是这个客户端；
// 其余的点开就全在：没人用的接入点只有那里看得到、删得掉。
func (a *app) endpointRows(c *ui.Context, key string, cl *clientEditing) {
	allowed, others := a.splitEndpoints()
	if len(allowed) == 0 {
		ui.Row(c).MinHeight(32).AlignItems(ui.Center).Children(func() {
			ui.Text(c, msgNoAllowedEndpoints()).TextColor(c.Theme().TextMuted).Wrap()
		})
	}
	for _, ep := range allowed {
		a.endpointRow(c, key, ep, msgDisallowEndpoint(), msgDisallowEndpointOf(ep.DisplayName()), func() { cl.allow(ep.ID, false) })
	}
	switch {
	case a.showsOthers():
		a.otherEndpoints(c, key, cl, others)
	case len(others) == 0: // 没有可选的，只能新建
		a.newEndpointLink(c, key)
	case a.linkButton(c.Key(key+"-epadd"), msgAllowMore()).AlignSelf(ui.Start).Clicked():
		cl.adding = true
	}
}

// otherEndpoints lists others to pick from, edit or delete, with a search
// box when they are many, and makes new ones.
func (a *app) otherEndpoints(c *ui.Context, key string, cl *clientEditing, others []config.Endpoint) {
	t := c.Theme()
	e := &a.catalog.ep
	ui.Divider(c)
	ui.Row(c).Gap(8).AlignItems(ui.Center).MinHeight(32).Children(func() {
		ui.Text(c, msgOtherEndpoints()).FontSize(a.t().Text.Meta).TextColor(t.TextMuted).Grow(1).SingleLine()
		if widget.TextButton(c.Key(key+"-epfold"), a.t(), msgFoldEndpoints()).Clicked() {
			fold := func() { cl.adding, cl.search = false, "" }
			if e.open && !cl.allowed[e.of] { // 表单也一起收起
				a.leaveEndpoint(func() { a.editEndpoint(endpointEditing{}); fold() })
			} else {
				fold()
			}
		}
	})
	if len(others) > searchOver || cl.search != "" {
		widget.TextInput(c.Key(key+"-epsearch"), a.t(), &cl.search).Placeholder(msgSearchEndpoints()).Label(msgSearchEndpoints()).FillWidth()
	}
	q := strings.ToLower(strings.TrimSpace(cl.search))
	for _, ep := range others {
		if endpointMatches(ep, q) || e.open && e.of == ep.ID { // 正在改的筛不掉
			a.endpointRow(c, key, ep, msgAllowEndpoint(), msgAllowEndpointOf(ep.DisplayName()), func() { cl.allow(ep.ID, true) })
		}
	}
	if e.open && e.of == "" {
		a.endpointEditor(c)
		return
	}
	a.newEndpointLink(c, key)
}

// newEndpointLink is + 新建接入点.
func (a *app) newEndpointLink(c *ui.Context, key string) {
	if a.linkButton(c.Key(key+"-newep"), msgNewEndpointInline()).AlignSelf(ui.Start).Clicked() {
		a.leaveEndpoint(a.newEndpoint)
	}
}

// endpointRow is one endpoint: its name, where it is, 编辑, and the button
// that moves it to the other list (named full for assistive technology); its
// form opens under it.
func (a *app) endpointRow(c *ui.Context, key string, ep config.Endpoint, action, full string, do func()) {
	editing := a.catalog.ep.open && a.catalog.ep.of == ep.ID
	ui.Row(c).Gap(8).AlignItems(ui.Center).MinHeight(32).Children(func() {
		ui.Text(c, ep.DisplayName()).Shrink(1).MinWidth(0).SingleLine() // 名字再长也留着右边的按钮
		info := []string{envAddress(ep)}
		for _, k := range ep.Tags.Keys() {
			info = append(info, ep.Tags[k])
		}
		ui.Text(c, strings.Join(info, " · ")).FontSize(a.t().Text.Meta).TextColor(c.Theme().TextMuted).Grow(1).MinWidth(0).SingleLine()
		if !editing && widget.TextButton(c.Key(key+"-epedit-"+ep.ID), a.t(), msgEditEndpoint()).Label(msgEditEndpointOf(ep.DisplayName())).Clicked() {
			a.leaveEndpoint(func() { a.openEndpoint(ep.ID) })
		}
		if widget.TextButton(c.Key(key+"-epmove-"+ep.ID), a.t(), action).Label(full).Clicked() {
			do()
		}
	})
	if editing {
		a.endpointEditor(c)
	}
}

// endpointEditor is the endpoint form as it opens in the list: its fields,
// who else it changes for, its buttons.
func (a *app) endpointEditor(c *ui.Context) {
	t := c.Theme()
	e := &a.catalog.ep
	box := ui.Column(c.Key("ep-form")).Gap(8).Padding(12).Radius(a.t().Radius.Inner).Background(a.t().Fill.Well)
	if a.catalog.revealEP {
		a.catalog.revealEP = false
		box.ScrollIntoView()
	}
	box.Children(func() {
		a.endpointForm(c, "ep", e)
		if users := a.otherEndpointUsers(e.of); len(users) > 0 {
			ui.Text(c, msgEndpointShared()).FontSize(a.t().Text.Meta).TextColor(t.TextMuted).Wrap()
			a.userLinks(c, "ep", users)
		}
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			save := widget.PrimaryButton(c.Key("ep-save"), a.t(), msgSaveEndpoint()).Disabled(e.of != "" && !e.changed()).Clicked()
			cancel := widget.Button(c.Key("ep-cancel"), a.t(), msgCancel()).Clicked()
			if e.of != "" {
				label := msgProbeEndpoint()
				if a.catalog.probe == msgProbing() {
					label = msgProbing()
				}
				if widget.Button(c.Key("ep-probe"), a.t(), label).Disabled(a.catalog.probe == msgProbing()).Clicked() {
					a.probeEndpoint(e.of)
				}
				ui.Spacer(c) // 删除离保存远一点
				u := a.lib.Cfg.UsersOfEndpoint(e.of, a.lib.Workbench)
				del := widget.Button(c.Key("ep-del"), a.t(), msgDeleteEndpoint()).TextColor(t.Danger).Disabled(!u.Empty())
				if !u.Empty() {
					del.Tooltip(msgDeleteEndpointBlocked(u))
				}
				if del.Clicked() && u.Empty() {
					id, name := e.of, e.name
					a.askDelete(msgDeleteEndpointAsk(name), msgDeleteEndpointDetail(), func() { a.deleteEndpoint(id) })
				}
			}
			switch {
			case save:
				a.saveEndpoint()
			case cancel:
				a.editEndpoint(endpointEditing{})
			}
		})
		if e.err != "" {
			ui.Text(c, e.err).FontSize(a.t().Text.Meta).TextColor(t.Danger).Wrap()
		}
		if a.catalog.probe != "" && a.catalog.probe != msgProbing() {
			ui.Text(c, a.catalog.probe).FontSize(a.t().Text.Meta).TextColor(t.TextMuted).Wrap()
		}
	})
}

// endpointForm draws e's fields: name, address, protected, tags.
func (a *app) endpointForm(c *ui.Context, key string, e *endpointEditing) {
	t := c.Theme()
	a.connRow(c, msgEndpointName(), func() {
		in := widget.TextInput(c.Key(key+"-name"), a.t(), &e.name).Grow(1).MinWidth(0).Label(msgEndpointName())
		if errOn(e.errField, "name") {
			in.Border(1, t.Danger)
		}
	})
	a.connectForm(c, key, &e.d, &e.group, false, e.errField).address()
	a.connRow(c, "", func() {
		ui.Checkbox(c.Key(key+"-protected"), &e.protected, msgEndpointProtected())
	})
	a.tagRows(c, key, &e.tags)
}

// endpointOf is e as an endpoint, checked on its own.
func (a *app) endpointOf(e *endpointEditing) (config.Endpoint, error) {
	ep := config.Endpoint{ID: e.of, Name: strings.TrimSpace(e.name), Protected: e.protected}
	for _, r := range e.tags {
		k, v := strings.TrimSpace(r.key), strings.TrimSpace(r.value)
		if k == "" && v == "" {
			continue
		}
		if ep.Tags == nil {
			ep.Tags = config.Tags{}
		}
		ep.Tags[k] = v
	}
	ep, err := e.d.endpoint(ep)
	if err != nil {
		return ep, err
	}
	if ep.ID == "" {
		ep.ID = config.NewEndpointID(func(id string) bool { _, ok := a.lib.Cfg.Endpoint(id); return ok })
	}
	return ep, ep.Validate()
}

// saveEndpoint saves the endpoint form to buoy.yaml and closes it; a new
// endpoint is allowed for the client shown. False, with the reason on the
// form, when it cannot.
func (a *app) saveEndpoint() bool {
	e := &a.catalog.ep
	e.err, e.errField = "", ""
	ep, err := a.endpointOf(e)
	if err != nil {
		var fe fieldError
		if errors.As(err, &fe) {
			e.errField = fe.field
			e.group.reveal(fe.field)
		}
		e.err = err.Error()
		return false
	}
	cfg := a.lib.Cfg.Clone()
	if i := slices.IndexFunc(cfg.Endpoints, func(x config.Endpoint) bool { return x.ID == ep.ID }); i >= 0 {
		cfg.Endpoints[i] = ep
	} else {
		cfg.Endpoints = append(cfg.Endpoints, ep)
	}
	if err := a.saveEnvs(cfg); err != nil {
		e.err = err.Error()
		return false
	}
	if cl := &a.catalog.cl; e.of == "" && cl.open {
		cl.allow(ep.ID, true)
		cl.adding, cl.search = false, "" // 要的就是它，不用再挑
	}
	a.editEndpoint(endpointEditing{})
	return true
}

// deleteEndpoint removes endpoint id; one still in use stays.
func (a *app) deleteEndpoint(id string) {
	if !a.lib.Cfg.UsersOfEndpoint(id, a.lib.Workbench).Empty() {
		return
	}
	cfg := a.lib.Cfg.Clone()
	cfg.Endpoints = slices.DeleteFunc(cfg.Endpoints, func(x config.Endpoint) bool { return x.ID == id })
	detach := a.detachSources(id, "")
	if err := a.saveEnvs(cfg); err != nil {
		a.catalog.ep.err = err.Error()
		return
	}
	detach()
	delete(a.catalog.cl.allowed, id) // 刚选用、还没存的
	a.editEndpoint(endpointEditing{})
}

// otherEndpointUsers is who uses endpoint id besides the client shown, each
// with where clicking goes.
func (a *app) otherEndpointUsers(id string) []catalogUser {
	cfg := a.lib.Cfg
	var out []catalogUser
	for _, cl := range cfg.Clients {
		if cl.Allows(id) && cl.ID != a.catalog.cl.of {
			clID := cl.ID
			out = append(out, catalogUser{msgUserClient(), cl.DisplayName(), func() { a.showClient(clID) }})
		}
	}
	for _, e := range cfg.Environments {
		if e.Endpoint == id {
			envID := e.ID
			out = append(out, catalogUser{msgUserEnv(), e.DisplayName(), func() { a.showEnv(envID) }})
		}
	}
	for _, w := range a.lib.Workbench {
		if w.Endpoint == id {
			wID := w.ID
			out = append(out, catalogUser{msgUserWorkbench(), w.Title(cfg), func() { a.showWorkbench(wID) }})
		}
	}
	return out
}

// showClient goes to client id on the 客户端 page.
func (a *app) showClient(id string) {
	if e := &a.catalog.cl; e.open && e.of == id && a.catalogDirty() {
		a.section = "catalog" // 正在改的就是它：回去接着改
		return
	}
	a.leaveClient(func() { a.section = "catalog"; a.openClient(id) })
}

// showEndpoint goes to endpoint id on the 客户端 page, open for editing
// inside a client that may connect to it: the one shown when it may, or the
// first that may. 谁都不允许它时留在当前客户端里打开，其余的接入点会跟着展开。
func (a *app) showEndpoint(id string) {
	cfg := a.lib.Cfg
	if e := &a.catalog.ep; e.changed() && e.of == id {
		a.section = "catalog" // 正在改的就是它：回去接着改
		return
	}
	target := a.catalog.selClient
	if cl, ok := cfg.Client(target); !ok || !cl.Allows(id) {
		if first := probeClient(cfg, "", id); first != nil {
			target = first.ID
		}
	}
	if a.catalog.cl.open && target == a.catalog.selClient {
		a.leaveEndpoint(func() { a.section = "catalog"; a.openEndpoint(id) })
		return
	}
	a.leaveClient(func() {
		a.section = "catalog"
		a.catalog.selClient, a.catalog.cl = target, clientEditing{}
		a.catalogShow()
		if !a.catalog.cl.open { // 一个客户端都没有
			a.newClient()
		}
		a.openEndpoint(id)
	})
}

// showEnv goes to environment id: the matrix, its drawer open.
func (a *app) showEnv(id string) {
	a.section, a.drawerEnv = "reports", id
}

// showWorkbench goes to workbench connection id on the 工作台.
func (a *app) showWorkbench(id string) {
	a.section = "connect"
	a.conn.selectSaved(id)
}

// probeClient is the client the endpoint's check connects as: prefer when it
// allows the endpoint, or the first that does; nil for anonymous.
func probeClient(cfg *config.Config, prefer, id string) *config.Client {
	if cl, ok := cfg.Client(prefer); ok && cl.Allows(id) {
		return &cl
	}
	for _, cl := range cfg.Clients {
		if cl.Allows(id) {
			cl := cl
			return &cl
		}
	}
	return nil
}

// probeEndpoint checks endpoint id in the background: connects and
// disconnects, as the matrix's 巡检 does.
func (a *app) probeEndpoint(id string) {
	cfg := a.lib.Cfg.Clone()
	ep, ok := cfg.Endpoint(id)
	if !ok {
		return
	}
	cl := probeClient(cfg, a.catalog.cl.of, id)
	as := msgProbeAnon()
	probe := config.Environment{ID: "probe-" + id, Name: ep.DisplayName(), Endpoint: id}
	if cl != nil {
		probe.Clients, as = []string{cl.ID}, msgProbeAs(cl.DisplayName())
	}
	cfg.Environments = append(cfg.Environments, probe)
	a.catalog.probe = msgProbing()
	r := &engine.Runner{Cfg: cfg, Passwords: a.lib.Passwords}
	svc := a.services
	done := make(chan string, 1)
	go func() {
		res := r.Check(context.Background(), []string{probe.ID})
		msg := as + "："
		switch {
		case len(res) == 0:
			msg += "没有结果"
		case res[0].Status == engine.Pass:
			msg += msgProbeOK(res[0].Elapsed)
		default:
			msg += res[0].Error
		}
		done <- msg
		svc.Invalidate() // 零值 Services 什么都不做（测试里没有窗口）
	}()
	a.catalog.probeCh = done
}

// drainProbe takes in the endpoint check's result, if it is back.
func (a *app) drainProbe() {
	if a.catalog.probeCh == nil {
		return
	}
	select {
	case msg := <-a.catalog.probeCh:
		a.catalog.probe, a.catalog.probeCh = msg, nil
	default:
	}
}

// sortedEndpoints is cfg's endpoints by name.
func sortedEndpoints(cfg *config.Config) []config.Endpoint {
	out := slices.Clone(cfg.Endpoints)
	sort.SliceStable(out, func(i, j int) bool { return out[i].DisplayName() < out[j].DisplayName() })
	return out
}

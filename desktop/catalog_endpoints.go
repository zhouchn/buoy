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

func msgGrouping() string              { return "分组方式" }
func msgGroupingNow(how string) string { return msgGrouping() + "：" + how }
func msgNoGrouping() string            { return "不分组" }
func msgNoTag() string                 { return "未分组" }
func msgGroupTitle(v string, n int) string {
	if v == "" {
		v = msgNoTag()
	}
	return fmt.Sprintf("%s (%d)", v, n)
}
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
func msgProbeEndpoint() string  { return "巡检这个接入点" }
func msgProbing() string        { return "巡检中…" }
func msgProbeOK(d time.Duration) string {
	return fmt.Sprintf("连得上（%d ms）", d.Milliseconds())
}
func msgProbeAs(client string) string { return "用客户端 " + client + " 连" }
func msgProbeAnon() string            { return "匿名连" }
func msgFilterHint() string           { return "筛选名字或标签" }
func msgUserClient() string           { return "客户端" }
func msgUserEnv() string              { return "环境" }
func msgUserWorkbench() string        { return "工作台连接" }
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
	// onSaved, when set, is told about the endpoint once saved: the client
	// form that asked for a new one adds it to its allowed list.
	onSaved func(config.Endpoint)
	// orig is the fields as opened or last saved (keepOrig).
	orig *endpointEditing
	// saved is whether it was just saved, not edited since.
	saved bool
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

// groupKey is the tag the endpoint list is grouped by: the one chosen, or
// the workspace's. 选过的标签可能已经没人用了（上次记下的、换了数据），那就
// 回到默认的，不让列表莫名其妙地不分组。
func (a *app) groupKey() string {
	if slices.Contains(a.lib.Cfg.TagKeys(), a.catalog.groupKey) {
		return a.catalog.groupKey
	}
	return a.lib.Cfg.GroupBy()
}

// endpointMatches reports whether ep passes the list's filter.
func (a *app) endpointMatches(ep config.Endpoint) bool {
	f := strings.TrimSpace(a.catalog.filter)
	if f == "" {
		return true
	}
	if k, v, ok := strings.Cut(f, ":"); ok {
		return ep.Tags[strings.TrimSpace(k)] == strings.TrimSpace(v)
	}
	f = strings.ToLower(f)
	if strings.Contains(strings.ToLower(ep.DisplayName()), f) || strings.Contains(strings.ToLower(ep.Host), f) {
		return true
	}
	for _, v := range ep.Tags {
		if strings.Contains(strings.ToLower(v), f) {
			return true
		}
	}
	return false
}

// searchOver is how many entries a list has before it is worth a search
// box: 再少一眼就看完了，框只是占地方。
const searchOver = 6

// showsFilter reports whether the endpoint list has its filter box: with
// many endpoints, or while something is still typed in it.
func (a *app) showsFilter() bool {
	return len(a.lib.Cfg.Endpoints) > searchOver || a.catalog.filter != ""
}

// grouped reports whether the endpoint list is split by tag: not when 不分组
// is chosen, nor when no endpoint has the tag — 全在「未分组」里就是没分。
func (a *app) grouped() bool {
	return !a.catalog.flat && slices.Contains(a.lib.Cfg.TagKeys(), a.groupKey())
}

// groupMenu is the icon choosing how the endpoint list is grouped: by one of
// the tags in use, or not at all. 一个标签都没有时没得选，不显示。
func (a *app) groupMenu(c *ui.Context) {
	keys := a.lib.Cfg.TagKeys()
	if len(keys) == 0 {
		return
	}
	now := msgNoGrouping()
	if a.grouped() {
		now = a.groupKey()
	}
	var items []widget.MenuItem
	for _, k := range keys {
		items = append(items, widget.MenuItem{Key: "tag-" + k, Label: k, Checked: a.grouped() && k == a.groupKey(),
			Do: func() { a.catalog.groupKey, a.catalog.flat = k, false }})
	}
	items[0].Heading = msgGrouping()
	items = append(items, widget.MenuItem{Key: "none", Label: msgNoGrouping(), SepAbove: true, Checked: !a.grouped(),
		Do: func() { a.catalog.flat = true }})
	b := widget.IconButton(c.Key("cat-group"), a.t(), msgGroupingNow(now), widget.ListIcon)
	widget.MenuButton(c, a.t(), &a.catalog.menu, "cat-group", b, widget.MenuSpec{Title: msgGrouping(), KeyPrefix: "cat-group-item-", Items: items, AlignEnd: true})
}

// endpointGroup is one group of the endpoint list: its title, the tag value a
// new endpoint in it gets (nil when the list is not grouped), its endpoints.
type endpointGroup struct {
	title string
	tag   *config.TagCount
	eps   []config.Endpoint
}

// endpointGroups is the endpoint list as shown: by tag value, those without
// the tag last, or one plain group; only what passes the filter. 筛选时不留空
// 的组。
func (a *app) endpointGroups() []endpointGroup {
	cfg := a.lib.Cfg
	if !a.grouped() {
		g := endpointGroup{title: msgCatalogEndpoints()}
		for _, ep := range cfg.Endpoints {
			if a.endpointMatches(ep) {
				g.eps = append(g.eps, ep)
			}
		}
		return []endpointGroup{g}
	}
	key := a.groupKey()
	var out []endpointGroup
	for _, v := range cfg.TagValues(key) {
		g := endpointGroup{tag: &v}
		for _, ep := range cfg.Endpoints {
			if ep.Tags[key] == v.Value && a.endpointMatches(ep) {
				g.eps = append(g.eps, ep)
			}
		}
		if len(g.eps) > 0 {
			g.title = msgGroupTitle(v.Value, len(g.eps))
			out = append(out, g)
		}
	}
	return out
}

// endpointList is the endpoints, grouped as chosen. + on a group starts a
// new endpoint carrying that group's tag.
func (a *app) endpointList(c *ui.Context) {
	sel := a.catalog.sel
	a.listSidebar(c, &sel, func() {
		for _, g := range a.endpointGroups() {
			if a.listGroup(c, g.title, msgNewEndpoint(), func() {
				for _, ep := range g.eps {
					ui.SidebarItem(c, ep.ID, nil, ep.DisplayName())
				}
			}) {
				a.leaveEndpoint(func() { a.newEndpoint(g.tag) })
			}
		}
	})
	if sel != a.catalog.sel {
		a.leaveEndpoint(func() { a.openEndpoint(sel) })
	}
}

// openEndpoint loads endpoint id into the form.
func (a *app) openEndpoint(id string) {
	ep, ok := a.lib.Cfg.Endpoint(id)
	if !ok {
		a.catalog.ep = endpointEditing{}
		return
	}
	e := endpointEditing{open: true, of: ep.ID, name: ep.Name, d: draftOfEndpoint(ep), protected: ep.Protected}
	for _, k := range ep.Tags.Keys() {
		e.tags = append(e.tags, tagRow{k, ep.Tags[k]})
	}
	e.keepOrig()
	a.catalog.sel, a.catalog.ep, a.catalog.probe = id, e, ""
}

// newEndpoint opens the form of a new endpoint; in group g of the list, it
// carries that group's tag.
func (a *app) newEndpoint(g *config.TagCount) {
	a.catalog.sel, a.catalog.ep, a.catalog.probe = "", a.newEndpointForm(g), ""
}

// newEndpointForm is the form newEndpoint opens.
func (a *app) newEndpointForm(g *config.TagCount) endpointEditing {
	taken := map[string]bool{}
	for _, ep := range a.lib.Cfg.Endpoints {
		taken[ep.DisplayName()] = true
	}
	name := msgNewEndpointName()
	for n := 2; taken[name]; n++ {
		name = fmt.Sprintf("%s %d", msgNewEndpointName(), n)
	}
	e := endpointEditing{open: true, name: name, d: draftOfEndpoint(config.Endpoint{})}
	if g != nil && g.Value != "" {
		e.tags = []tagRow{{a.groupKey(), g.Value}}
	}
	e.keepOrig()
	return e
}

// endpointPage is the endpoint form, its buttons, who uses it.
func (a *app) endpointPage(c *ui.Context) {
	e := &a.catalog.ep
	if !e.open {
		title, hint := msgNoEndpoints(), msgNoEndpointsHint()
		if len(a.lib.Cfg.Endpoints) > 0 {
			title, hint = msgNoEndpointMatch(), msgNoMatchHint()
		}
		a.catalogEmpty(c, "ep-first", title, hint, msgNewEndpoint(), func() { a.newEndpoint(nil) })
		return
	}
	t := c.Theme()
	ui.Scroll(c).Fill().Children(func() {
		ui.Column(c).Gap(12).MaxWidth(connFormW).Children(func() {
			a.formCard(c, func() { a.endpointForm(c, "ep", e) })
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				save, discard := a.saveButtons(c, "ep", msgSaveEndpoint(), e.of == "", e.changed(), e.changed(), &e.saved)
				switch {
				case save:
					a.saveEndpoint()
				case discard:
					a.openEndpoint(e.of)
				}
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
			})
			if e.err != "" {
				ui.Text(c, e.err).FontSize(a.t().Text.Meta).TextColor(t.Danger).Wrap()
			}
			if a.catalog.probe != "" && a.catalog.probe != msgProbing() {
				ui.Text(c, a.catalog.probe).FontSize(a.t().Text.Meta).TextColor(t.TextMuted).Wrap()
			}
			if e.of != "" {
				a.usedByList(c, "ep", a.endpointUsers(e.of))
			}
		})
	})
}

// endpointForm draws e's fields: name, address, protected, tags. The
// client form opens the same form for a new endpoint.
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

// saveEndpoint saves the form to buoy.yaml; false, with the reason on
// the form, when it cannot.
func (a *app) saveEndpoint() bool {
	e := &a.catalog.ep
	ok := a.commitEndpoint(e)
	if ok {
		a.catalog.sel = e.of
	}
	return ok
}

// commitEndpoint saves e, new or edited, and tells e.onSaved.
func (a *app) commitEndpoint(e *endpointEditing) bool {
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
	e.of = ep.ID
	e.keepOrig()
	e.saved = true
	if e.onSaved != nil {
		e.onSaved(ep)
	}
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
	a.catalog.sel, a.catalog.ep = "", endpointEditing{}
}

// endpointUsers is who uses endpoint id, each with where clicking goes.
func (a *app) endpointUsers(id string) []catalogUser {
	cfg := a.lib.Cfg
	var out []catalogUser
	for _, cl := range cfg.Clients {
		if cl.Allows(id) {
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

// showClient goes to client id on the 客户端 tab.
func (a *app) showClient(id string) {
	show := func() { a.section, a.catalog.tab = "catalog", catClients }
	if e := &a.catalog.cl; e.changed() && e.of == id {
		show() // 正在改的就是它：回去接着改
		return
	}
	a.leaveClient(func() { show(); a.openClient(id) })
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

// probeClient is the client the endpoint's check connects as: the first
// that allows it; nil for anonymous.
func probeClient(cfg *config.Config, id string) *config.Client {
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
	cl := probeClient(cfg, id)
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

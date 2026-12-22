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

func msgGroupBy(key string) string { return "按 " + key + " 分组" }
func msgNoTag() string             { return "未打此 tag" }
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
func msgFilterHint() string           { return "筛选：region:us 或名字" }
func msgUserClient() string           { return "客户端" }
func msgUserEnv() string              { return "环境" }
func msgUserWorkbench() string        { return "工作台连接" }
func msgUserSet() string              { return "参数集" }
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
	for _, se := range u.SetEnvs {
		n := se[0]
		if se[1] != "" {
			n += " · " + se[1]
		}
		parts = append(parts, msgUserSet()+" "+n)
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
	groups    connGroups
	protected bool
	tags      []tagRow
	err       string
	errField  string
	// onSaved, when set, is told about the endpoint once saved: the client
	// form that asked for a new one adds it to its allowed list.
	onSaved func(config.Endpoint)
}

// groupKey is the tag the endpoint list is grouped by.
func (a *app) groupKey() string {
	if a.catalog.groupKey != "" {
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
	return strings.Contains(strings.ToLower(ep.DisplayName()), f) || strings.Contains(strings.ToLower(ep.Host), f)
}

// endpointList is the endpoints grouped by the chosen tag: one group per
// value with its count, those without the tag last. + on a group starts a
// new endpoint carrying that group's tag.
func (a *app) endpointList(c *ui.Context) {
	t := c.Theme()
	cfg := a.lib.Cfg
	key := a.groupKey()
	ui.Column(c).PaddingX(t.Space(2)).Gap(t.Space(1.5)).Shrink(0).Children(func() {
		keys := cfg.TagKeys()
		if !slices.Contains(keys, key) {
			keys = append([]string{key}, keys...)
		}
		var items []widget.MenuItem
		for _, k := range keys {
			k := k
			items = append(items, widget.MenuItem{Key: k, Label: k, Checked: k == key, Do: func() { a.catalog.groupKey = k }})
		}
		widget.Dropdown(c, a.t(), &a.catalog.menu, "cat-group", msgGroupBy(key), items)
		widget.TextInput(c.Key("cat-filter"), a.t(), &a.catalog.filter).Placeholder(msgFilterHint()).Label(msgFilterHint()).FillWidth()
	})
	sel := a.catalog.sel
	a.listSidebar(c, &a.catalog.sel, func() {
		for _, g := range cfg.TagValues(key) {
			g := g
			title := msgGroupTitle(g.Value, g.Endpoints)
			if a.listGroup(c, title, msgNewEndpoint(), func() {
				for _, ep := range cfg.Endpoints {
					if ep.Tags[key] == g.Value && a.endpointMatches(ep) {
						ui.SidebarItem(c, ep.ID, nil, ep.DisplayName())
					}
				}
			}) {
				a.newEndpoint(&g)
			}
		}
		if len(cfg.Endpoints) == 0 && a.listGroup(c, msgCatalogEndpoints(), msgNewEndpoint(), func() {}) {
			a.newEndpoint(nil)
		}
	})
	if a.catalog.sel != sel {
		a.openEndpoint(a.catalog.sel)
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
	a.catalog.sel, a.catalog.ep, a.catalog.probe = id, e, ""
}

// newEndpoint opens the form of a new endpoint; in group g of the list, it
// carries that group's tag.
func (a *app) newEndpoint(g *config.TagCount) {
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
	a.catalog.sel, a.catalog.ep, a.catalog.probe = "", e, ""
}

// endpointPage is the endpoint form, its buttons, who uses it.
func (a *app) endpointPage(c *ui.Context) {
	e := &a.catalog.ep
	if !e.open {
		a.catalogEmpty(c)
		return
	}
	t := c.Theme()
	ui.Scroll(c).Fill().Children(func() {
		ui.Column(c).Gap(t.Space(1.5)).MaxWidth(720).Children(func() {
			a.endpointForm(c, "ep", e)
			ui.Row(c).Gap(t.Space(2)).Margin(t.Space(2), 0, 0, 0).AlignItems(ui.Center).Children(func() {
				if widget.PrimaryButton(c.Key("ep-save"), a.t(), msgSaveEndpoint()).Clicked() {
					a.saveEndpoint()
				}
				if e.of != "" {
					u := a.lib.Cfg.UsersOfEndpoint(e.of, a.setRefs(), a.lib.Workbench)
					del := widget.Button(c.Key("ep-del"), a.t(), msgDeleteEndpoint()).TextColor(t.Danger).Disabled(!u.Empty())
					if !u.Empty() {
						del.Tooltip(msgDeleteEndpointBlocked(u))
					}
					if del.Clicked() && u.Empty() {
						id, name := e.of, e.name
						a.askDelete(msgDeleteEndpointAsk(name), msgDeleteEndpointDetail(), func() { a.deleteEndpoint(id) })
					}
					label := msgProbeEndpoint()
					if a.catalog.probe == msgProbing() {
						label = msgProbing()
					}
					if widget.Button(c.Key("ep-probe"), a.t(), label).Disabled(a.catalog.probe == msgProbing()).Clicked() {
						a.probeEndpoint(e.of)
					}
				}
			})
			if e.err != "" {
				ui.Text(c, e.err).TextColor(t.Danger).Wrap()
			}
			if a.catalog.probe != "" && a.catalog.probe != msgProbing() {
				ui.Text(c, a.catalog.probe).TextColor(t.TextMuted).Wrap()
			}
			if e.of != "" {
				a.usedByList(c, "ep", a.endpointUsers(e.of))
			}
		})
	})
}

// endpointForm draws e's fields: name, address, protected, tags. The
// client form and the 工作台 open the same form for a new endpoint.
func (a *app) endpointForm(c *ui.Context, key string, e *endpointEditing) {
	t := c.Theme()
	a.connRow(c, msgEndpointName(), func() {
		in := widget.TextInput(c.Key(key+"-name"), a.t(), &e.name).Grow(1).MinWidth(0).Label(msgEndpointName())
		if errOn(e.errField, "name") {
			in.Border(1, t.Danger)
		}
	})
	a.connectForm(c, key, &e.d, &e.groups, formConcrete, false, e.errField).address()
	a.connRow(c, "", func() {
		ui.Checkbox(c.Key(key+"-protected"), &e.protected, msgEndpointProtected())
	})
	a.connRow(c, msgTags(), func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(t.Space(1)).Children(func() {
			for i := range e.tags {
				i := i
				ui.Row(c).Gap(t.Space(1)).AlignItems(ui.Center).Children(func() {
					widget.TextInput(c.Key(key+"-tagk-"+itoa(i)), a.t(), &e.tags[i].key).Width(140).Placeholder(msgTagKey()).Label(msgTagKey())
					widget.TextInput(c.Key(key+"-tagv-"+itoa(i)), a.t(), &e.tags[i].value).Grow(1).MinWidth(0).Placeholder(msgTagValue()).Label(msgTagValue())
					if widget.QuietButton(c.Key(key+"-tagdel-"+itoa(i)), a.t(), "×").Label("删除标签").Clicked() {
						e.tags = slices.Delete(e.tags, i, i+1)
					}
				})
			}
			if widget.QuietButton(c.Key(key+"-tagadd"), a.t(), msgAddTag()).Clicked() {
				e.tags = append(e.tags, tagRow{})
			}
		})
	})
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

// saveEndpoint saves the form to endpoints.yaml; false, with the reason on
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
			e.groups.reveal(fe.field)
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
	if e.onSaved != nil {
		e.onSaved(ep)
	}
	return true
}

// deleteEndpoint removes endpoint id; one still in use stays.
func (a *app) deleteEndpoint(id string) {
	if !a.lib.Cfg.UsersOfEndpoint(id, a.setRefs(), a.lib.Workbench).Empty() {
		return
	}
	cfg := a.lib.Cfg.Clone()
	cfg.Endpoints = slices.DeleteFunc(cfg.Endpoints, func(x config.Endpoint) bool { return x.ID == id })
	if err := a.saveEnvs(cfg); err != nil {
		a.catalog.ep.err = err.Error()
		return
	}
	a.catalog.sel, a.catalog.ep = "", endpointEditing{}
}

// setRefs is what the parameter sets refer to.
func (a *app) setRefs() []config.SetRefs {
	out := make([]config.SetRefs, len(a.lib.ParamSets))
	for i, s := range a.lib.ParamSets {
		out[i] = s.Refs()
	}
	return out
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
	a.section, a.catalog.tab = "catalog", catClients
	a.openClient(id)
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
// that allows it and reads no parameter; nil for anonymous.
func probeClient(cfg *config.Config, id string) *config.Client {
	for _, cl := range cfg.Clients {
		if cl.Allows(id) && !strings.Contains(cl.ClientID+cl.Username, "{{") {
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
		probe.Client, as = cl.ID, msgProbeAs(cl.DisplayName())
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

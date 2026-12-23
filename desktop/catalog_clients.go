package main

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/desktop/widget"
)

func msgNewClient() string     { return "新建客户端" }
func msgNewClientName() string { return "新客户端" }
func msgClientName() string    { return "名称" }
func msgClientIDLabel() string { return "ID" }
func msgClientIDNote() string {
	return "CI 里用 BUOY_PASSWORD_<ID> 给密码；保存后不能改"
}
func msgClientRole() string       { return "测试角色" }
func msgClientRoleEmpty() string  { return "不设置，只和自己比" }
func msgClientRoleNote() string   { return "各环境里角色相同的客户端会放在一起对比" }
func msgPickRole() string         { return "选已有的角色" }
func msgPassword() string         { return "密码" }
func msgPasswordKeep() string     { return "留空则不改" }
func msgPasswordClear() string    { return "清除密码" }
func msgAllowedEndpoints() string { return "允许的接入点" }
func msgSearchEndpoints() string  { return "搜索接入点" }
func msgNewEndpointInline() string {
	return "+ 新建接入点"
}
func msgCancel() string       { return "取消" }
func msgSaveClient() string   { return "保存客户端" }
func msgDeleteClient() string { return "删除客户端" }
func msgClientUsage(envs, wb int) string {
	return fmt.Sprintf("被 %d 个环境、%d 个工作台连接使用", envs, wb)
}
func msgDeleteClientAsk(name string) string { return "删除客户端 " + name + "？" }
func msgClientIDRequired() string           { return "ID 必填" }
func msgClientIDTaken(id string) string     { return "ID " + id + " 已被别的客户端用了" }
func msgClientParams() string               { return "参数" }
func msgClientParamsHint() string {
	return "这台设备自己的数据（SN、账号……）给用例用，盖过环境的同名参数"
}

// clientEditing is the client form: which client it is of ("" for a new
// one), and its fields as typed.
type clientEditing struct {
	open bool
	of   string
	name string
	// id is the new client's ID: made from the name until typed in
	// (idEdited), fixed once saved.
	id       string
	idEdited bool
	// role is its test role as typed, "" for none.
	role string
	// autoID is the ID made from autoFor, the name it was made from.
	autoID, autoFor string
	d               connDraft
	group           connGroup
	// pw is a new password typed in; "" keeps the one there. clearPW
	// takes the one there away.
	pw      string
	clearPW bool
	// allowed is the endpoints it may connect to, by ID; search narrows the
	// list shown.
	allowed map[string]bool
	search  string
	tags    []tagRow
	// params is the client's own parameters, as typed.
	params []paramDraft
	// newEP is the endpoint being made from this form; saved, it is allowed.
	newEP    endpointEditing
	err      string
	errField string
	// sealed is the saved password, kept as it is unless pw or clearPW.
	sealed string
	// orig is the fields as opened or last saved (keepOrig).
	orig *clientEditing
	// saved is whether it was just saved, not edited since.
	saved bool
}

// keepOrig makes the fields as they are now what changed compares to.
func (e *clientEditing) keepOrig() {
	o := *e
	o.orig = nil
	o.allowed, o.tags, o.params = maps.Clone(e.allowed), slices.Clone(e.tags), slices.Clone(e.params)
	e.orig = &o
}

// takeAllowed ticks the endpoints cl was let onto since the form was opened:
// 工作台保存连接会放宽允许名单，表单还是旧的话，再存就等于把它们去掉。
// 表单以外只有这一样会变；使用者自己去掉的在 orig 里有，不会补回来。
func (e *clientEditing) takeAllowed(cl config.Client) {
	if e.orig == nil {
		return
	}
	for _, id := range cl.Endpoints {
		if !e.orig.allowed[id] {
			e.orig.allowed[id], e.allowed[id] = true, true
		}
	}
}

// changed reports whether the form holds edits not saved, an endpoint being
// made inside it included.
func (e *clientEditing) changed() bool { return e.edited() || e.open && e.newEP.changed() }

// edited reports whether the client's own fields hold edits not saved: what
// 保存客户端 would save. 里面正在新建的接入点有自己的保存按钮，不算在内。
func (e *clientEditing) edited() bool {
	o := e.orig
	if !e.open || o == nil {
		return false
	}
	// 勾上又去掉的在 allowed 里留着 false，和没有是一回事。
	allows := func(m map[string]bool) map[string]bool {
		m = maps.Clone(m)
		maps.DeleteFunc(m, func(_ string, on bool) bool { return !on })
		return m
	}
	return e.name != o.name || e.role != o.role || (e.of == "" && e.idEdited) || e.d != o.d || e.pw != "" || e.clearPW ||
		!maps.Equal(allows(e.allowed), allows(o.allowed)) ||
		!slices.Equal(e.tags, o.tags) || !slices.Equal(e.params, o.params)
}

// clientList is the clients, by name. + starts a new one.
func (a *app) clientList(c *ui.Context) {
	cfg := a.lib.Cfg
	sel := a.catalog.selClient
	a.listSidebar(c, &sel, func() {
		if a.listGroup(c, msgCatalogClients(), msgNewClient(), func() {
			for _, cl := range cfg.Clients {
				ui.SidebarItem(c, cl.ID, nil, cl.DisplayName())
			}
		}) {
			a.leaveClient(a.newClient)
		}
	})
	if sel != a.catalog.selClient {
		a.leaveClient(func() { a.openClient(sel) })
	}
}

// openClient loads client id into the form.
func (a *app) openClient(id string) {
	cl, ok := a.lib.Cfg.Client(id)
	if !ok {
		a.catalog.cl = clientEditing{}
		return
	}
	e := clientEditing{open: true, of: cl.ID, id: cl.ID, name: cl.Name, role: cl.Role, d: draftOfClient(cl),
		allowed: map[string]bool{}, sealed: cl.Password, params: paramDrafts(cl.Params)}
	for _, ep := range cl.Endpoints {
		e.allowed[ep] = true
	}
	for _, k := range cl.Tags.Keys() {
		e.tags = append(e.tags, tagRow{k, cl.Tags[k]})
	}
	e.keepOrig()
	a.catalog.selClient, a.catalog.cl = id, e
}

// newClient opens the form of a new client. With no endpoint yet there is
// nothing it could connect to: the endpoint form opens first.
func (a *app) newClient() {
	taken := map[string]bool{}
	for _, cl := range a.lib.Cfg.Clients {
		taken[cl.DisplayName()] = true
	}
	name := msgNewClientName()
	for n := 2; taken[name]; n++ {
		name = fmt.Sprintf("%s %d", msgNewClientName(), n)
	}
	a.catalog.selClient = ""
	a.catalog.cl = clientEditing{open: true, name: name, d: draftOfClient(config.Client{Protocol: "5"}), allowed: map[string]bool{}}
	a.catalog.cl.keepOrig()
	if len(a.lib.Cfg.Endpoints) == 0 {
		a.clientNewEndpoint()
	}
}

// clientNewEndpoint opens the endpoint form inside the client form; the
// endpoint, once saved, is allowed.
func (a *app) clientNewEndpoint() {
	e := a.newEndpointForm(nil)
	e.onSaved = func(ep config.Endpoint) {
		if a.catalog.cl.allowed == nil {
			a.catalog.cl.allowed = map[string]bool{}
		}
		a.catalog.cl.allowed[ep.ID] = true
		a.catalog.cl.newEP = endpointEditing{}
	}
	a.catalog.cl.newEP = e
}

// clientID is the ID the form's client has or will have.
func (a *app) clientID() string {
	e := &a.catalog.cl
	if e.of != "" || e.idEdited {
		return e.id
	}
	// 名字没变就用上次算的：中文名得到的是随机 ID，每帧重算就每帧一个样，
	// 存下的也不是显示的那个（review I1）。
	if e.autoID == "" || e.autoFor != e.name {
		e.autoID = config.NewClientID(e.name, func(id string) bool { _, ok := a.lib.Cfg.Client(id); return ok })
		e.autoFor = e.name
	}
	return e.autoID
}

// clientPage is the client form, its buttons, who uses it.
func (a *app) clientPage(c *ui.Context) {
	e := &a.catalog.cl
	if !e.open {
		a.catalogEmpty(c, "cl-first", msgNoClients(), msgNoClientsHint(), msgNewClient(), a.newClient)
		return
	}
	t := c.Theme()
	ui.Scroll(c).Fill().Children(func() {
		ui.Column(c).Gap(12).MaxWidth(connFormW).Children(func() {
			var u config.Users
			if e.of != "" {
				u = a.lib.Cfg.UsersOfClient(e.of, a.lib.Workbench)
				ui.Text(c, msgClientUsage(len(u.Envs), len(u.Workbench))).FontSize(a.t().Text.Meta).TextColor(t.TextMuted)
			}
			a.clientForm(c, "cl", e)
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				save, discard := a.saveButtons(c, "cl", msgSaveClient(), e.of == "", e.edited(), e.changed(), &e.saved)
				switch {
				case save:
					a.saveClient()
				case discard:
					a.openClient(e.of)
				}
				if e.of != "" {
					ui.Spacer(c) // 删除离保存远一点
					del := widget.Button(c.Key("cl-del"), a.t(), msgDeleteClient()).TextColor(t.Danger).Disabled(!u.Empty())
					if !u.Empty() {
						del.Tooltip(msgDeleteEndpointBlocked(u))
					}
					if del.Clicked() && u.Empty() {
						id := e.of
						a.askDelete(msgDeleteClientAsk(e.name), msgDeleteEndpointDetail(), func() { a.deleteClient(id) })
					}
				}
			})
			if e.err != "" {
				ui.Text(c, e.err).FontSize(a.t().Text.Meta).TextColor(t.Danger).Wrap()
			}
			if e.of != "" {
				a.usedByList(c, "cl", a.clientUsers(e.of))
			}
		})
	})
}

// clientForm draws e's fields in three cards: 它是谁（名称、ID、测试角色），怎么登录
// （和工作台的客户端卡片一样），能连哪里、带什么参数和标签。
func (a *app) clientForm(c *ui.Context, key string, e *clientEditing) {
	t := c.Theme()
	a.formCard(c, func() {
		a.connRow(c, msgClientName(), func() {
			widget.TextInput(c.Key(key+"-name"), a.t(), &e.name).Grow(1).MinWidth(0).Label(msgClientName())
		})
		a.connRow(c, msgClientIDLabel(), func() {
			if e.of != "" {
				ui.Text(c, e.of).Font("monospace")
				return
			}
			if !e.idEdited {
				e.id = a.clientID()
			}
			before := e.id
			in := widget.TextInput(c.Key(key+"-id"), a.t(), &e.id).Grow(1).MinWidth(0).Font("monospace").Label(msgClientIDLabel())
			if errOn(e.errField, "id") {
				in.Border(1, t.Danger)
			}
			if e.id != before {
				e.idEdited = true
			}
		})
		if e.of == "" {
			formRows{a: a, c: c}.note(msgClientIDNote())
		}
		a.connRow(c, msgClientRole(), func() {
			widget.TextInput(c.Key(key+"-role"), a.t(), &e.role).Grow(1).MinWidth(0).Placeholder(msgClientRoleEmpty()).Label(msgClientRole())
			a.rolePicker(c, key+"-role-pick", &e.role)
		})
		formRows{a: a, c: c}.note(msgClientRoleNote())
	})
	a.formCard(c, func() {
		f := a.connectForm(c, key, &e.d, &e.group, false, e.errField)
		f.identity()
		a.connRow(c, msgPassword(), func() {
			ph := ""
			if e.of != "" {
				cl, _ := a.lib.Cfg.Client(e.of)
				ph = a.passwordState(cl).String()
				if ph != pwNone.String() {
					ph += "，" + msgPasswordKeep()
				}
			}
			widget.TextInput(c.Key(key+"-pw"), a.t(), &e.pw).Password().Grow(1).MinWidth(0).Placeholder(ph).Label(msgPassword()).Disabled(e.clearPW)
			if e.sealed != "" {
				ui.Checkbox(c.Key(key+"-pwclear"), &e.clearPW, msgPasswordClear())
			}
		})
		f.advanced()
	})
	a.formCard(c, func() {
		a.labeledRow(c, msgAllowedEndpoints(), "", func() {
			if len(a.lib.Cfg.Endpoints) > searchOver {
				widget.TextInput(c.Key(key+"-epsearch"), a.t(), &e.search).Placeholder(msgSearchEndpoints()).Label(msgSearchEndpoints()).FillWidth()
			}
			q := strings.ToLower(strings.TrimSpace(e.search))
			ui.Column(c).Gap(8).PaddingY(6).Children(func() {
				for _, ep := range sortedEndpoints(a.lib.Cfg) {
					label := ep.DisplayName() + "  " + ep.Host
					if q != "" && !strings.Contains(strings.ToLower(label), q) && !e.allowed[ep.ID] {
						continue
					}
					on := e.allowed[ep.ID]
					ui.Checkbox(c.Key(key+"-ep-"+ep.ID), &on, label)
					if on != e.allowed[ep.ID] {
						if e.allowed == nil {
							e.allowed = map[string]bool{}
						}
						e.allowed[ep.ID] = on
					}
				}
			})
			if !e.newEP.open {
				if a.linkButton(c.Key(key+"-newep"), msgNewEndpointInline()).AlignSelf(ui.Start).Clicked() {
					a.clientNewEndpoint()
				}
				return
			}
			ui.Column(c).Gap(8).Padding(12).Radius(a.t().Radius.Inner).Background(a.t().Fill.Well).Children(func() {
				a.endpointForm(c, key+"-newep", &e.newEP)
				ui.Row(c).Gap(t.Space(2)).Children(func() {
					if widget.PrimaryButton(c.Key(key+"-newep-save"), a.t(), msgSaveEndpoint()).Clicked() {
						a.commitEndpoint(&e.newEP)
					}
					if widget.Button(c.Key(key+"-newep-cancel"), a.t(), msgCancel()).Clicked() {
						e.newEP = endpointEditing{}
					}
				})
				if e.newEP.err != "" {
					ui.Text(c, e.newEP.err).TextColor(t.Danger).Wrap()
				}
			})
		})
		a.labeledRow(c, msgClientParams(), msgClientParamsHint(), func() {
			a.paramRows(c, key+"-p", &e.params, true, e.errField == "params")
		})
		a.tagRows(c, key, &e.tags)
	})
}

// rolePicker is the button beside the role input that lists the roles
// clients already have; nothing while there are none. 选而不是再打一遍：差一个
// 字就是另一个角色，悄悄不比了。
func (a *app) rolePicker(c *ui.Context, key string, role *string) {
	var items []widget.MenuItem
	for _, r := range a.lib.Cfg.Roles() {
		items = append(items, widget.MenuItem{Key: r, Label: r, Checked: r == strings.TrimSpace(*role), Do: func() { *role = r }})
	}
	if len(items) == 0 {
		return
	}
	b := widget.IconButton(c.Key(key), a.t(), msgPickRole(), widget.ChevronIcon)
	widget.MenuButton(c, a.t(), &a.dropdownState, key, b, widget.MenuSpec{Title: msgPickRole(), KeyPrefix: key + "-item-", Items: items})
}

// clientOf is e as a client, checked on its own; the password sealed.
func (a *app) clientOf(e *clientEditing) (config.Client, error) {
	cl := config.Client{ID: e.of, Name: strings.TrimSpace(e.name), Role: strings.TrimSpace(e.role), Password: e.sealed}
	if cl.ID == "" {
		cl.ID = strings.TrimSpace(a.clientID())
		if cl.ID == "" {
			return cl, fieldError{"id", msgClientIDRequired()}
		}
		if _, ok := a.lib.Cfg.Client(cl.ID); ok {
			return cl, fieldError{"id", msgClientIDTaken(cl.ID)}
		}
	}
	for _, ep := range a.lib.Cfg.Endpoints {
		if e.allowed[ep.ID] {
			cl.Endpoints = append(cl.Endpoints, ep.ID)
		}
	}
	params, err := paramsOf(e.params)
	if err != nil {
		return cl, err
	}
	cl.Params = params
	for _, r := range e.tags {
		k, v := strings.TrimSpace(r.key), strings.TrimSpace(r.value)
		if k == "" && v == "" {
			continue
		}
		if cl.Tags == nil {
			cl.Tags = config.Tags{}
		}
		cl.Tags[k] = v
	}
	cl, _, err = e.d.client(cl)
	if err != nil {
		return cl, err
	}
	switch {
	case e.clearPW:
		cl.Password = ""
	case e.pw != "":
		sealed, err := a.lib.Passwords.Seal(e.pw)
		if err != nil {
			return cl, err
		}
		cl.Password = sealed
	}
	return cl, cl.Validate(a.lib.Cfg.Endpoints)
}

// saveClient saves the form to buoy.yaml; false, with the reason on the
// form, when it cannot — an endpoint taken off the allowed list that an
// environment or workbench connection still connects to through this client
// among them, said as the check says it.
func (a *app) saveClient() bool {
	e := &a.catalog.cl
	e.err, e.errField = "", ""
	cl, err := a.clientOf(e)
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
	if i := slices.IndexFunc(cfg.Clients, func(x config.Client) bool { return x.ID == cl.ID }); i >= 0 {
		cfg.Clients[i] = cl
	} else {
		cfg.Clients = append(cfg.Clients, cl)
	}
	if err := a.saveEnvs(cfg); err != nil {
		e.err = err.Error()
		return false
	}
	e.of, e.id, e.role, e.sealed, e.pw, e.clearPW = cl.ID, cl.ID, cl.Role, cl.Password, "", false
	e.keepOrig()
	e.saved = true
	a.catalog.selClient = cl.ID
	return true
}

// deleteClient removes client id; one still in use stays.
func (a *app) deleteClient(id string) {
	if !a.lib.Cfg.UsersOfClient(id, a.lib.Workbench).Empty() {
		return
	}
	cfg := a.lib.Cfg.Clone()
	cfg.Clients = slices.DeleteFunc(cfg.Clients, func(x config.Client) bool { return x.ID == id })
	detach := a.detachSources("", id)
	if err := a.saveEnvs(cfg); err != nil {
		a.catalog.cl.err = err.Error()
		return
	}
	detach()
	a.catalog.selClient, a.catalog.cl = "", clientEditing{}
}

// clientUsers is who uses client id, each with where clicking goes.
func (a *app) clientUsers(id string) []catalogUser {
	cfg := a.lib.Cfg
	var out []catalogUser
	for _, e := range cfg.Environments {
		if slices.Contains(e.Clients, id) {
			envID := e.ID
			out = append(out, catalogUser{msgUserEnv(), e.DisplayName(), func() { a.showEnv(envID) }})
		}
	}
	for _, w := range a.lib.Workbench {
		if w.Client == id {
			wID := w.ID
			out = append(out, catalogUser{msgUserWorkbench(), w.Title(cfg), func() { a.showWorkbench(wID) }})
		}
	}
	return out
}

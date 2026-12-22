package main

import (
	"errors"
	"fmt"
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
func msgNoClients() string                  { return "还没有客户端" }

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
	// autoID is the ID made from autoFor, the name it was made from.
	autoID, autoFor string
	d               connDraft
	groups          connGroups
	// pw is a new password typed in; "" keeps the one there. clearPW
	// takes the one there away.
	pw      string
	clearPW bool
	// allowed is the endpoints it may connect to, by ID; search narrows the
	// list shown.
	allowed map[string]bool
	search  string
	tags    []tagRow
	// newEP is the endpoint being made from this form; saved, it is allowed.
	newEP    endpointEditing
	err      string
	errField string
	// sealed is the saved password, kept as it is unless pw or clearPW.
	sealed string
}

// clientList is the clients, by name. + starts a new one.
func (a *app) clientList(c *ui.Context) {
	cfg := a.lib.Cfg
	sel := a.catalog.selClient
	a.listSidebar(c, &a.catalog.selClient, func() {
		if a.listGroup(c, msgCatalogClients(), msgNewClient(), func() {
			for _, cl := range cfg.Clients {
				ui.SidebarItem(c, cl.ID, nil, cl.DisplayName())
			}
		}) {
			a.newClient()
		}
	})
	if a.catalog.selClient != sel {
		a.openClient(a.catalog.selClient)
	}
}

// openClient loads client id into the form.
func (a *app) openClient(id string) {
	cl, ok := a.lib.Cfg.Client(id)
	if !ok {
		a.catalog.cl = clientEditing{}
		return
	}
	e := clientEditing{open: true, of: cl.ID, id: cl.ID, name: cl.Name, d: draftOfClient(cl),
		allowed: map[string]bool{}, sealed: cl.Password}
	for _, ep := range cl.Endpoints {
		e.allowed[ep] = true
	}
	for _, k := range cl.Tags.Keys() {
		e.tags = append(e.tags, tagRow{k, cl.Tags[k]})
	}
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
	if len(a.lib.Cfg.Endpoints) == 0 {
		a.clientNewEndpoint()
	}
}

// clientNewEndpoint opens the endpoint form inside the client form; the
// endpoint, once saved, is allowed.
func (a *app) clientNewEndpoint() {
	saved := a.catalog.sel
	a.newEndpoint(nil)
	e := a.catalog.ep
	a.catalog.sel, a.catalog.ep = saved, endpointEditing{}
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
		a.catalogEmpty(c)
		return
	}
	t := c.Theme()
	ui.Scroll(c).Fill().Children(func() {
		ui.Column(c).Gap(t.Space(1.5)).MaxWidth(720).Children(func() {
			var u config.Users
			if e.of != "" {
				u = a.lib.Cfg.UsersOfClient(e.of, a.setRefs(), a.lib.Workbench)
				ui.Text(c, msgClientUsage(len(u.Envs), len(u.Workbench))).TextColor(t.TextMuted)
			}
			a.clientForm(c, "cl", e)
			ui.Row(c).Gap(t.Space(2)).Margin(t.Space(2), 0, 0, 0).Children(func() {
				if widget.PrimaryButton(c.Key("cl-save"), a.t(), msgSaveClient()).Clicked() {
					a.saveClient()
				}
				if e.of != "" {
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
				ui.Text(c, e.err).TextColor(t.Danger).Wrap()
			}
			if e.of != "" {
				a.usedByList(c, "cl", a.clientUsers(e.of))
			}
		})
	})
}

// clientForm draws e's fields: name, ID, identity, password, the folded
// groups, allowed endpoints and tags. The 工作台 opens it for a new client.
func (a *app) clientForm(c *ui.Context, key string, e *clientEditing) {
	t := c.Theme()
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
	f := a.connectForm(c, key, &e.d, &e.groups, formTemplates, false, e.errField)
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
	a.connRow(c, msgAllowedEndpoints(), func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(t.Space(1)).Children(func() {
			if len(a.lib.Cfg.Endpoints) > 6 {
				widget.TextInput(c.Key(key+"-epsearch"), a.t(), &e.search).Placeholder(msgSearchEndpoints()).Label(msgSearchEndpoints()).FillWidth()
			}
			q := strings.ToLower(strings.TrimSpace(e.search))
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
			if !e.newEP.open {
				if widget.QuietButton(c.Key(key+"-newep"), a.t(), msgNewEndpointInline()).Clicked() {
					a.clientNewEndpoint()
				}
				return
			}
			ui.Column(c).Gap(t.Space(1)).Padding(t.Space(2)).Radius(a.t().Radius.Inner).Background(a.t().Fill.Well).Children(func() {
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
	})
	a.connRow(c, msgTags(), func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(t.Space(1)).Children(func() {
			for i := range e.tags {
				i := i
				ui.Row(c).Gap(t.Space(1)).Children(func() {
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

// clientOf is e as a client, checked on its own; the password sealed.
func (a *app) clientOf(e *clientEditing) (config.Client, error) {
	cl := config.Client{ID: e.of, Name: strings.TrimSpace(e.name), Password: e.sealed}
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
	cl, _, err := e.d.client(cl)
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

// saveClient saves the form to clients.yaml; false, with the reason on the
// form, when it cannot — an endpoint taken off the allowed list that an
// environment or parameter set still connects to through this client among
// them, said as the check says it.
func (a *app) saveClient() bool {
	e := &a.catalog.cl
	e.err, e.errField = "", ""
	cl, err := a.clientOf(e)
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
	if i := slices.IndexFunc(cfg.Clients, func(x config.Client) bool { return x.ID == cl.ID }); i >= 0 {
		cfg.Clients[i] = cl
	} else {
		cfg.Clients = append(cfg.Clients, cl)
	}
	if err := a.saveEnvs(cfg); err != nil {
		e.err = err.Error()
		return false
	}
	e.of, e.id, e.sealed, e.pw, e.clearPW = cl.ID, cl.ID, cl.Password, "", false
	a.catalog.selClient = cl.ID
	return true
}

// deleteClient removes client id; one still in use stays.
func (a *app) deleteClient(id string) {
	if !a.lib.Cfg.UsersOfClient(id, a.setRefs(), a.lib.Workbench).Empty() {
		return
	}
	cfg := a.lib.Cfg.Clone()
	cfg.Clients = slices.DeleteFunc(cfg.Clients, func(x config.Client) bool { return x.ID == id })
	if err := a.saveEnvs(cfg); err != nil {
		a.catalog.cl.err = err.Error()
		return
	}
	a.catalog.selClient, a.catalog.cl = "", clientEditing{}
}

// clientUsers is who uses client id, each with where clicking goes.
func (a *app) clientUsers(id string) []catalogUser {
	cfg := a.lib.Cfg
	var out []catalogUser
	for _, e := range cfg.Environments {
		if e.Client == id {
			envID := e.ID
			out = append(out, catalogUser{msgUserEnv(), e.DisplayName(), func() { a.showEnv(envID) }})
		}
	}
	for _, s := range a.lib.ParamSets {
		uses := s.Client == id
		for _, c := range s.ClientsByEnv {
			uses = uses || c == id
		}
		if uses {
			setID := s.ID
			name := s.Name
			if name == "" {
				name = s.ID
			}
			out = append(out, catalogUser{msgUserSet(), name, func() { a.showSet(setID) }})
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

// showSet goes to parameter set id in the matrix's 参数 view.
func (a *app) showSet(id string) {
	a.section, a.matrixMode, a.paramSetSel = "reports", modeParams, id
}

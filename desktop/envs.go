package main

import (
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/desktop/widget"
)

// ---------------------------------------------------------------------------
// 环境抽屉：每个环境是一个接入点，加上轮流拿来测它的客户端——连哪里、以谁
// 的身份、受不受保护。
//
// 环境改完要点「保存修改」才生效：每条用例都在它上面跑，改错了影响面大，多一
// 步确认是刻意的。
// ---------------------------------------------------------------------------

// ---------------------------------------------------------------------------
// User-facing message templates (centralized for future i18n)
// ---------------------------------------------------------------------------

func msgNewEnv() string        { return "新建环境" }
func msgNewEnvItem() string    { return "新环境（未保存）" }
func msgUnlockThisRun() string { return "本轮解锁" }
func msgUnlockHint() string    { return "受保护的环境要显式解锁，解锁不跨轮保留" }
func msgEnvName() string       { return "环境名" }
func msgRenameEnv() string     { return "重命名环境" }
func msgNewEnvName() string    { return "新环境" }
func msgEnvProtocol() string   { return "协议版本" }
func msgEnvHost() string       { return "地址" }
func msgEnvPort() string       { return "端口" }
func msgEnvClientID() string   { return "Client ID" }
func msgEnvUsername() string   { return "用户名" }
func msgEnvEndpoint() string   { return "接入点" }
func msgEnvClients() string    { return "客户端" }
func msgEnvNoClients() string  { return "无，匿名跑一遍" }
func msgEnvClientsHint() string {
	return "每条用例按这里的客户端轮流各跑一遍；第一个是默认，巡检和在工作台打开用它"
}
func msgEnvDefaultClient() string { return "默认" }
func msgMakeDefault() string      { return "设为默认" }
func msgAddEnvClient() string     { return "+ 添加客户端" }
func msgAddEnvClientHint() string { return "只列允许这个接入点、还没加上的客户端" }
func msgClientRoleTaken(name, role string) string {
	return name + "（角色「" + role + "」已有）"
}
func msgRemoveEnvClient(name string) string {
	return "从这个环境去掉 " + name
}
func msgPickEndpoint() string      { return "选一个接入点" }
func msgEditInCatalog() string     { return "编辑" }
func msgEditInCatalogHint() string { return "在连接信息页打开" }
func msgEndpointRequired() string  { return "要选一个接入点" }
func msgEnvProtectedByEndpoint() string {
	return "受保护跟着接入点走：在连接信息页改"
}
func msgEnvTimeout() string { return "超时（毫秒）" }
func msgEnvParams() string  { return "环境参数" }
func msgEnvParamsHint() string {
	return "这个环境上所有客户端都一样的值，客户端自己的参数会盖过它"
}
func msgDefaultTimeout(ms int) string { return msgDefault(strconv.Itoa(ms)) }
func msgParamKey() string             { return "参数名" }
func msgParamValue() string           { return "值" }
func msgRemoveParam() string          { return "删掉这个参数" }
func msgAddParam() string             { return "+ 添加" }
func msgBadParamKey() string {
	return "参数名只能用字母、数字和下划线，且不以数字开头"
}
func msgNoValue() string             { return "—" }
func msgCopyName(name string) string { return name + " 副本" }
func msgCannotUndo() string          { return "删了不能恢复" }
func msgSaveEnv() string             { return "保存修改" }
func msgDiscardEnv() string          { return "放弃修改" }
func msgSaveNewEnv() string          { return "保存环境" }
func msgCancelNewEnv() string        { return "取消" }
func msgBadPort() string             { return "端口要是 1–65535 之间的整数" }
func msgHostRequired() string        { return "连接地址必填" }
func msgRequired() string            { return "必填" }
func msgBadTimeout() string          { return "超时要是正整数（毫秒），或者留空" }
func msgParamDup(k string) string {
	return fmt.Sprintf("参数 %s 写了两遍", k)
}
func msgDeleteEnvAsk(name string, plans []string) (title, detail string) {
	detail = msgCannotUndo()
	if len(plans) > 0 {
		detail += fmt.Sprintf("；计划 %s 列出了它，删后那些计划里不再有这个环境", strings.Join(plans, "、"))
	}
	return fmt.Sprintf("删除环境「%s」？", name), detail
}
func msgDeleteProtectedEnvAsk(name string) string {
	return fmt.Sprintf("删除受保护的环境「%s」？", name)
}
func msgProtectedDeleteDetail() string {
	return "它连的是受保护的接入点（多半是生产）。"
}
func msgNoDeleteWhileRunning() string { return "正在跑一轮，跑完再删环境" }

// envProtocols are the protocol versions an environment can use, in the
// order the form's segmented control shows them.
var envProtocols = []string{"3.1.1", "5"}

// ---------------------------------------------------------------------------
// State
// ---------------------------------------------------------------------------

// envDraft is an environment's form: every field as typed, so a half-typed
// port is kept as it is until saving says what is wrong with it. name is
// typed in the page's title, not in the form.
type envDraft struct {
	name string
	// endpoint is what it connects to and clients who as, in turn, the
	// first the default: IDs from the 连接信息 page. None runs anonymously.
	endpoint string
	clients  []string
	timeout  string
	params   []paramDraft
}

// envEditing is what the environment drawer is in the middle of.
type envEditing struct {
	// id is the environment the draft was loaded from, "" while isNew;
	// orig is that load, to tell whether anything changed.
	id          string
	draft, orig envDraft
	// isNew is set while the form is an environment being created: nothing
	// is saved until 保存环境 goes through. copiedFrom names the one it
	// was copied from, if any.
	isNew bool
	// naming is set while the page's title is an input for the name
	// (editableTitle); nameDraft is what it holds. A new environment opens
	// with it, so the name is the first thing typed.
	naming    bool
	nameDraft string
	nameEdit  inPlaceEdit
	// err is why the draft could not be saved, or the delete refused;
	// errField is the field it is about ("name", "host", …), outlined red.
	err      string
	errField string
	// menu is the endpoint and 添加客户端 dropdowns'.
	menu widget.MenuState
}

// draftOf is the form for e.
func draftOf(e config.Environment) envDraft {
	d := envDraft{name: e.DisplayName(), endpoint: e.Endpoint, clients: slices.Clone(e.Clients),
		params: paramDrafts(e.Params)}
	if e.TimeoutMS != nil {
		d.timeout = strconv.Itoa(*e.TimeoutMS)
	}
	return d
}

// changed reports whether d differs from o. An emptied list is the same as
// none.
func (d envDraft) changed(o envDraft) bool {
	if !slices.Equal(d.params, o.params) || !slices.Equal(d.clients, o.clients) {
		return true
	}
	d.params, o.params, d.clients, o.clients = nil, nil, nil, nil
	return !reflect.DeepEqual(d, o)
}

// fieldError is a draft that cannot be taken because of one field.
type fieldError struct{ field, msg string }

func (e fieldError) Error() string { return e.msg }

// apply writes d over e, or says what in d cannot be taken. The ID is not
// d's to change; the name is checked against the others by the caller, the
// endpoint and clients against the file by saving.
func (d envDraft) apply(e config.Environment) (config.Environment, error) {
	if d.endpoint == "" {
		return e, fieldError{"endpoint", msgEndpointRequired()}
	}
	var timeout *int
	if s := strings.TrimSpace(d.timeout); s != "" {
		ms, err := strconv.Atoi(s)
		if err != nil || ms <= 0 {
			return e, fieldError{"timeout", msgBadTimeout()}
		}
		timeout = &ms
	}
	params, err := paramsOf(d.params)
	if err != nil {
		return e, err
	}
	e.Name = strings.TrimSpace(d.name)
	e.Endpoint = d.endpoint
	e.Clients = nil
	if len(d.clients) > 0 {
		e.Clients = slices.Clone(d.clients)
	}
	e.Params, e.TimeoutMS = params, timeout
	return e, nil
}

// paramDraft is one parameter row of a form: an environment's shared
// parameters, a client's own.
type paramDraft struct{ key, value string }

// paramDrafts is m as form rows, by key.
func paramDrafts(m map[string]string) []paramDraft {
	var out []paramDraft
	for _, k := range sortedMapKeys(m) {
		out = append(out, paramDraft{k, m[k]})
	}
	return out
}

var paramKeyRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// paramsOf is rows as a map, nil when there are none, or the field error
// for a bad or doubled name. A row without a name is not written.
func paramsOf(rows []paramDraft) (map[string]string, error) {
	params := map[string]string{}
	for _, p := range rows {
		k := strings.TrimSpace(p.key)
		if k == "" {
			continue // 名字没填的一行当没写
		}
		if !paramKeyRe.MatchString(k) {
			return nil, fieldError{"params", msgBadParamKey()}
		}
		if _, dup := params[k]; dup {
			return nil, fieldError{"params", msgParamDup(k)}
		}
		params[k] = p.value
	}
	return nilIfEmpty(params), nil
}

func nilIfEmpty(m map[string]string) map[string]string {
	if len(m) == 0 {
		return nil
	}
	return m
}

func sortedMapKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// ---------------------------------------------------------------------------
// Saving
// ---------------------------------------------------------------------------

// envsWritable reports whether environments can be changed: buoy.yaml
// loaded (a library whose environments failed to load has no Cfg, and saving
// would replace the file it could not read).
func (a *app) envsWritable() bool {
	return a.lib != nil && a.lib.Cfg != nil
}

// saveEnvs writes cfg and, once it is on disk, makes it the library's.
//
// 换一份新的 *Config，不改原来那份：正在跑的那一轮手里拿着原来那份。
func (a *app) saveEnvs(cfg *config.Config) error {
	// 工作台连接也引用客户端与接入点：改了允许名单、删了东西，它们不能悄悄
	// 指向不存在或不被允许的地方。
	if err := cfg.ValidateRefs(a.lib.Workbench); err != nil {
		return err
	}
	// 工作台文件读不出来：它的引用看不见，上面的检查放过的删除和允许名单
	// 收窄可能留下悬空引用。这类改动等文件修好再做（review I3）。
	if err := a.refsUnknown(); err != nil && dropsRefs(a.lib.Cfg, cfg) {
		return errors.New(msgRefsUnknown(err))
	}
	if err := config.Save(a.lib.Dir, cfg); err != nil {
		return err
	}
	// 连接参数变了的环境，上一次巡检说的是旧地址：作废，在途的也作废。
	changed := connectChanged(a.lib.Cfg, cfg)
	a.lib.Cfg = cfg
	a.forgetHealth(changed...)
	if autoHealthCheckEnabled && len(changed) > 0 {
		a.startHealthCheck(changed, time.Now())
	}
	return nil
}

// newEnvironment is a new environment's defaults: nothing picked yet.
func newEnvironment() config.Environment {
	return config.Environment{}
}

// startNewEnv opens the form of a new environment, from a new broker's
// defaults or a copy of from, with the title open for its name — 新环境, or
// 「原名 副本」 for a copy, numbered past any taken. Nothing is saved until
// 保存环境; the ID is made then, and never shown.
func (a *app) startNewEnv(from *config.Environment) {
	src, base := newEnvironment(), msgNewEnvName()
	if from != nil {
		src, base = *from, msgCopyName(from.DisplayName())
	}
	d := draftOf(src)
	d.name = a.freeEnvName(base)
	a.envEdit = envEditing{isNew: true, draft: d, orig: d, naming: true}
}

// freeEnvName is base, or base followed by the first number from 2 that no
// environment is named yet.
func (a *app) freeEnvName(base string) string {
	name := base
	for i := 2; a.lib.Cfg.CheckEnvName(name, "") != nil; i++ {
		name = fmt.Sprintf("%s %d", base, i)
	}
	return name
}

// cancelNewEnv drops the form of an environment being created.
func (a *app) cancelNewEnv() {
	a.envEdit = envEditing{}
}

// saveEnvDraft writes the form over its environment, or adds the new one.
func (a *app) saveEnvDraft() {
	ed := &a.envEdit
	cfg := a.lib.Cfg.Clone()
	fail := func(err error) {
		ed.err, ed.errField = err.Error(), ""
		var fe fieldError
		if errors.As(err, &fe) {
			ed.errField = fe.field
		}
	}
	if ed.isNew {
		if err := cfg.CheckEnvName(ed.draft.name, ""); err != nil {
			fail(fieldError{"name", err.Error()})
			return
		}
		next, err := ed.draft.apply(newEnvironment())
		if err != nil {
			fail(err)
			return
		}
		id := config.NewEnvID(func(id string) bool { _, ok := cfg.Environment(id); return ok })
		next.ID = id
		cfg.Environments = append(cfg.Environments, next)
		if err := a.saveEnvs(cfg); err != nil {
			fail(err)
			return
		}
		e, _ := cfg.Environment(id)
		a.envEdit = envEditing{id: id, draft: draftOf(e), orig: draftOf(e)}
		return
	}
	for i, e := range cfg.Environments {
		if e.ID != ed.id {
			continue
		}
		next, err := ed.draft.apply(e)
		if err != nil {
			fail(err)
			return
		}
		cfg.Environments[i] = next
	}
	if err := a.saveEnvs(cfg); err != nil {
		fail(err)
		return
	}
	// 换到不受保护的接入点：不该还挂着本轮解锁。
	if e, ok := cfg.Environment(ed.id); ok && !cfg.Protected(e) {
		delete(a.unlocked, ed.id)
	}
	ed.err, ed.errField = "", ""
	ed.orig = ed.draft
	ed.orig.params = slices.Clone(ed.draft.params)
	ed.orig.clients = slices.Clone(ed.draft.clients)
}

// askDeleteEnv asks for the yes to delete id, or says why it cannot be.
func (a *app) askDeleteEnv(id string) {
	// 跑着的那一轮打的就是这些环境：删了它，结果落在一个不存在的列上。
	if a.running {
		a.envEdit.err, a.envEdit.errField = msgNoDeleteWhileRunning(), ""
		return
	}
	a.envEdit.err = ""
	name, protected := id, false
	if e, ok := a.lib.Cfg.Environment(id); ok {
		name, protected = e.DisplayName(), a.lib.Cfg.Protected(e)
	}
	title, detail := msgDeleteEnvAsk(name, a.plansListing(id))
	// 受保护的环境多走一步才能跑，删它也不该和删一个测试环境同一句话。
	if protected {
		title, detail = msgDeleteProtectedEnvAsk(name), msgProtectedDeleteDetail()+detail
	}
	a.askDelete(title, detail, func() {
		if err := a.deleteEnv(id); err != nil {
			a.envEdit.err = err.Error()
		}
	})
}

// plansListing is the plans that name env id.
func (a *app) plansListing(id string) []string {
	var out []string
	for _, p := range a.lib.Plans {
		if p.IncludesEnv(id) && len(p.Envs) > 0 {
			out = append(out, p.Label())
		}
	}
	return out
}

// deleteEnv removes environment id.
func (a *app) deleteEnv(id string) error {
	cfg := a.lib.Cfg.Clone()
	envs := cfg.Environments[:0]
	for _, e := range cfg.Environments {
		if e.ID != id {
			envs = append(envs, e)
		}
	}
	cfg.Environments = envs
	if err := a.saveEnvs(cfg); err != nil {
		return err
	}
	delete(a.unlocked, id)
	a.envEdit = envEditing{}
	return nil
}

// ---------------------------------------------------------------------------
// Sidebar
// ---------------------------------------------------------------------------

// ---------------------------------------------------------------------------
// Page
// ---------------------------------------------------------------------------

// timeoutHint is the timeout field's placeholder: what leaving it empty
// means, with the number — 只写「默认」等于让人去翻文件。
func (a *app) timeoutHint() string {
	return msgDefaultTimeout(int(a.lib.Cfg.DefaultTimeout().Milliseconds()))
}

// envEditFor is the drawer's editing state for e, started afresh when it
// was about another environment. A new environment's is its own.
func (a *app) envEditFor(e config.Environment) *envEditing {
	ed := &a.envEdit
	if !ed.isNew && ed.id != e.ID {
		*ed = envEditing{id: e.ID, draft: draftOf(e), orig: draftOf(e)}
	}
	return ed
}

// envTitle is the drawer's title: the environment's name, renamed where
// it stands (editableTitle).
//
// 新环境的名字进草稿，跟着「保存环境」一起存；已有的环境改名当场存，和连接
// 一样——名字就是侧栏里那一项，标题改了侧栏还是旧名，读起来像没改成。id
// 不变，计划、报告的引用都不断。留空就是不改；和别的环境重名不行。
func (a *app) envTitle(c *ui.Context, e config.Environment) {
	ed := a.envEditFor(e)
	title := ed.draft.name
	res, start := a.editableTitle(c, "env-title", title, msgRenameEnv(), msgEnvName(),
		ed.naming, &ed.nameDraft, &ed.nameEdit)
	if start {
		ed.naming, ed.nameDraft, ed.nameEdit = true, title, inPlaceEdit{}
	}
	switch res {
	case editCancel, editEmpty:
		ed.naming = false
	case editCommit:
		name := strings.TrimSpace(ed.nameDraft)
		if ed.isNew {
			ed.draft.name, ed.naming = name, false
			return
		}
		cfg := a.lib.Cfg.Clone()
		if err := cfg.CheckEnvName(name, e.ID); err != nil {
			ed.nameEdit.err = err.Error()
			return
		}
		for i := range cfg.Environments {
			if cfg.Environments[i].ID == e.ID {
				cfg.Environments[i].Name = name
			}
		}
		if err := a.saveEnvs(cfg); err != nil {
			ed.nameEdit.err = err.Error()
			return
		}
		ed.draft.name, ed.orig.name, ed.naming = name, name, false
	}
}

// envForm is an environment's form — endpoint, clients, timeout and shared
// parameters — with its buttons, and for a protected one the 本轮解锁
// switch. 解锁放在这里而不是报告矩阵上：要多走一步、到配置这一侧来，这一步
// 就是刻意的阻力（spec §7.9）。
func (a *app) envForm(c *ui.Context, e config.Environment) {
	t := c.Theme()
	ed := a.envEditFor(e)
	writable := a.envsWritable()
	d := &ed.draft
	cfg := a.lib.Cfg
	outline := func(in ui.Element, field string) ui.Element {
		if errOn(ed.errField, field) {
			in.Border(1, t.Danger)
		}
		return in
	}
	ui.Column(c).FillWidth().MaxWidth(560).Gap(8).Children(func() {
		// 名字在顶栏的标题里改（envTitle）；id 是内部的，界面上不出现。
		a.connRow(c, msgEnvEndpoint(), func() {
			label := msgPickEndpoint()
			if ep, ok := cfg.Endpoint(d.endpoint); ok {
				label = ep.DisplayName() + "  " + envAddress(ep)
			}
			var items []widget.MenuItem
			for _, ep := range sortedEndpoints(cfg) {
				id := ep.ID
				items = append(items, widget.MenuItem{Key: id, Label: ep.DisplayName() + "  " + ep.Host, Checked: id == d.endpoint, Do: func() {
					d.endpoint = id
					// 不允许新接入点的客户端：去掉，别存一个必然报错的组合。
					d.clients = slices.DeleteFunc(slices.Clone(d.clients), func(cid string) bool {
						cl, ok := cfg.Client(cid)
						return ok && !cl.Allows(id)
					})
				}})
			}
			dd := widget.Dropdown(c, a.t(), &ed.menu, "env-ep-"+e.ID, label, items).Grow(1).MinWidth(0).Disabled(!writable)
			outline(dd, "endpoint")
			if d.endpoint != "" {
				id := d.endpoint
				if widget.TextButton(c.Key("env-ep-edit-"+e.ID), a.t(), msgEditInCatalog()).Tooltip(msgEditInCatalogHint()).Clicked() {
					a.showEndpoint(id)
				}
			}
		})
		a.envClientRows(c, e.ID, writable)
		// 接入点的 tag 原样列出：区域、阶段这些不再是环境自己的字段。
		if ep, ok := cfg.Endpoint(d.endpoint); ok && (len(ep.Tags) > 0 || ep.Protected) {
			a.connRow(c, msgTags(), func() {
				var parts []string
				for _, k := range ep.Tags.Keys() {
					parts = append(parts, k+": "+ep.Tags[k])
				}
				if ep.Protected {
					parts = append([]string{"🔒"}, parts...)
				}
				ui.Text(c, strings.Join(parts, "  ")).TextColor(t.TextMuted).Wrap().Tooltip(msgEnvProtectedByEndpoint())
			})
		}
		a.connRow(c, msgEnvTimeout(), func() {
			outline(widget.DigitsInput(c.Key("env-timeout-"+e.ID), a.t(), &d.timeout).Width(140).
				Placeholder(a.timeoutHint()).Label(msgEnvTimeout()).Disabled(!writable), "timeout")
		})
		a.labeledRow(c, msgEnvParams(), msgEnvParamsHint(), func() {
			a.paramRows(c, "env-p-"+e.ID, &d.params, writable, ed.errField == "params")
		})

		if ed.err != "" {
			ui.Text(c, ed.err).FontSize(a.t().Text.Meta).TextColor(t.Danger).Wrap()
		}
		if writable {
			a.envButtons(c, e)
		}

		// 解锁跟着已保存的接入点走，不跟表单：换成受保护的接入点还没保存时，
		// 这个环境还不受保护，没有什么可解锁的。
		if cfg.Protected(e) && !ed.isNew {
			ui.Divider(c)
			ui.Text(c, msgUnlockHint()).FontSize(a.t().Text.Meta).TextColor(t.TextMuted)
			on := a.unlocked[e.ID]
			ui.Checkbox(c.Key("unlock-"+e.ID), &on, msgUnlockThisRun())
			if on != a.unlocked[e.ID] {
				if a.unlocked == nil {
					a.unlocked = map[string]bool{}
				}
				if on {
					a.unlocked[e.ID] = true
				} else {
					delete(a.unlocked, e.ID)
				}
			}
		}
	})
}

// showEndpoint goes to endpoint id on the 接入点 tab of the 连接信息 page.
func (a *app) showEndpoint(id string) {
	show := func() { a.section, a.catalog.tab = "catalog", catEndpoints }
	if e := &a.catalog.ep; e.changed() && e.of == id {
		show() // 正在改的就是它：回去接着改
		return
	}
	a.leaveEndpoint(func() { show(); a.openEndpoint(id) })
}

// envButtons is the form's row of buttons: 保存环境 / 取消 for a new one,
// 保存修改 / 放弃修改 for a saved one; deleting is on the sidebar row menu.
func (a *app) envButtons(c *ui.Context, e config.Environment) {
	ed := &a.envEdit
	ui.Row(c).Gap(8).AlignItems(ui.Center).Margin(4, 0, 0, 0).FillWidth().Children(func() {
		if ed.isNew {
			if widget.PrimaryButton(c.Key("env-save-new"), a.t(), msgSaveNewEnv()).Clicked() {
				a.saveEnvDraft()
			}
			if widget.Button(c.Key("env-cancel-new"), a.t(), msgCancelNewEnv()).Clicked() {
				a.cancelNewEnv()
			}
			return
		}
		changed := ed.draft.changed(ed.orig)
		if widget.PrimaryButton(c.Key("env-save-"+e.ID), a.t(), msgSaveEnv()).Disabled(!changed).Clicked() {
			a.saveEnvDraft()
		}
		if widget.Button(c.Key("env-discard-"+e.ID), a.t(), msgDiscardEnv()).Disabled(!changed).Clicked() {
			ed.draft, ed.err, ed.errField = draftOf(e), "", ""
		}
	})
}

// envClientRows is the form's clients, in the order they run: each with 编辑
// and ×, the first marked 默认 and the others 设为默认 to move them first;
// then 添加客户端 with the clients allowed on the endpoint not listed yet.
func (a *app) envClientRows(c *ui.Context, envID string, writable bool) {
	t := c.Theme()
	cfg := a.lib.Cfg
	ed := &a.envEdit
	d := &ed.draft
	a.labeledRow(c, msgEnvClients(), msgEnvClientsHint(), func() {
		if len(d.clients) == 0 {
			ui.Text(c, msgEnvNoClients()).TextColor(t.TextMuted).MinHeight(32)
		}
		roles := map[string]bool{} // 这个环境已有的角色
		drop, first := -1, -1
		for i, id := range d.clients {
			name := clientName(cfg, id)
			cl, _ := cfg.Client(id)
			roles[cl.Role] = true
			ui.Row(c).Gap(6).AlignItems(ui.Center).MinHeight(32).Children(func() {
				ui.Text(c, name).SingleLine().Shrink(1).MinWidth(0)
				if cl.Role != "" {
					ui.Text(c, cl.Role).SingleLine().FontSize(a.t().Text.Meta).TextColor(t.TextMuted)
				}
				if i == 0 {
					ui.Text(c, msgEnvDefaultClient()).FontSize(a.t().Text.Meta).TextColor(t.TextMuted)
				}
				ui.Spacer(c)
				if writable && i > 0 && widget.TextButton(c.Key(fmt.Sprintf("env-cl-first-%s-%s", envID, id)), a.t(), msgMakeDefault()).Clicked() {
					first = i
				}
				if widget.TextButton(c.Key(fmt.Sprintf("env-cl-edit-%s-%s", envID, id)), a.t(), msgEditInCatalog()).Tooltip(msgEditInCatalogHint()).Clicked() {
					a.showClient(id)
				}
				if writable && widget.IconButton(c.Key(fmt.Sprintf("env-cl-x-%s-%s", envID, id)), a.t(), msgRemoveEnvClient(name), widget.CloseIcon).Clicked() {
					drop = i
				}
			})
		}
		switch {
		case drop >= 0:
			d.clients = slices.Delete(slices.Clone(d.clients), drop, drop+1)
		case first > 0:
			id := d.clients[first]
			d.clients = append([]string{id}, slices.Delete(slices.Clone(d.clients), first, first+1)...)
		}
		if !writable {
			return
		}
		var items []widget.MenuItem
		for _, cl := range cfg.Clients {
			if d.endpoint == "" || !cl.Allows(d.endpoint) || slices.Contains(d.clients, cl.ID) {
				continue
			}
			id := cl.ID
			item := widget.MenuItem{Key: id, Label: cl.DisplayName(), Do: func() {
				d.clients = append(slices.Clone(d.clients), id)
			}}
			// 加上了也存不进去（同一环境里角色不能重复），先在这里说清楚。
			if cl.Role != "" && roles[cl.Role] {
				item.Label, item.Disabled = msgClientRoleTaken(cl.DisplayName(), cl.Role), true
			}
			items = append(items, item)
		}
		dd := widget.Dropdown(c, a.t(), &ed.menu, "env-cl-add-"+envID, msgAddEnvClient(), items).
			AlignSelf(ui.Start).Disabled(len(items) == 0).Tooltip(msgAddEnvClientHint())
		if errOn(ed.errField, "clients") {
			dd.Border(1, t.Danger)
		}
	})
}

// labeledRow is a form row whose content is several lines: the label, with
// hint on hover, beside a column fn fills.
func (a *app) labeledRow(c *ui.Context, label, hint string, fn func()) {
	t := c.Theme()
	ui.Row(c).Gap(8).AlignItems(ui.Start).Children(func() {
		ui.Column(c).Width(connLabelW).Shrink(0).MinHeight(32).Justify(ui.Center).Children(func() {
			ui.Text(c, label).FontSize(a.t().Text.Body).TextColor(t.TextMuted).Tooltip(hint)
		})
		ui.Column(c).Grow(1).MinWidth(0).Gap(6).Children(fn)
	})
}

// linkButton is a text button in the inputs' column (加一行、去看某一条).
// 字和上面输入框的左缘对齐，不是按钮的边。
func (a *app) linkButton(kc *ui.Context, label string) ui.Element {
	return widget.TextButton(kc, a.t(), label).MarginStart(-a.t().Control.Quiet.X)
}

// addRow is the linkButton under a list of n rows that adds one. 一行都没有时
// 它就是第一行，和左边的标签对齐同一条中线。
func (a *app) addRow(c *ui.Context, key, label string, n int) (clicked bool) {
	h := float32(0)
	if n == 0 {
		h = 32
	}
	ui.Row(c).MinHeight(h).AlignItems(ui.Center).Children(func() {
		clicked = a.linkButton(c.Key(key), label).Clicked()
	})
	return clicked
}

// paramRows edits rows: one key and value per row, a × to drop it, and 添加
// for another. key prefixes the inputs' keys; bad outlines the names.
func (a *app) paramRows(c *ui.Context, key string, rows *[]paramDraft, writable, bad bool) {
	t := c.Theme()
	drop := -1
	for i := range *rows {
		p := &(*rows)[i]
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			k := widget.TextInput(c.Key(fmt.Sprintf("%s-k-%d", key, i)), a.t(), &p.key).Width(140).
				Placeholder(msgParamKey()).Label(msgParamKey()).Disabled(!writable)
			if bad {
				k.Border(1, t.Danger)
			}
			widget.TextInput(c.Key(fmt.Sprintf("%s-v-%d", key, i)), a.t(), &p.value).Grow(1).MinWidth(0).
				Placeholder(msgParamValue()).Label(msgParamValue()).Disabled(!writable)
			if writable && widget.IconButton(c.Key(fmt.Sprintf("%s-x-%d", key, i)), a.t(), msgRemoveParam(), widget.CloseIcon).Clicked() {
				drop = i
			}
		})
	}
	if drop >= 0 {
		*rows = append((*rows)[:drop:drop], (*rows)[drop+1:]...)
	}
	if writable {
		if a.addRow(c, key+"-add", msgAddParam(), len(*rows)) {
			*rows = append(*rows, paramDraft{})
		}
	} else if len(*rows) == 0 {
		ui.Text(c, msgNoValue()).TextColor(t.TextMuted).MinHeight(32)
	}
}

func msgRefsUnknown(err error) string {
	return "工作台连接的文件读不出来，看不全谁在用它们，先不删、不收窄允许名单：" + err.Error()
}

// refsUnknown is why some references into the config cannot be seen: the
// workbench's file failed to load.
func (a *app) refsUnknown() error {
	return a.lib.WorkbenchErr
}

// dropsRefs reports whether next takes away something old has that
// something outside it could refer to: an endpoint, a client, or an
// endpoint from a client's allowed list.
func dropsRefs(old, next *config.Config) bool {
	for _, ep := range old.Endpoints {
		if _, ok := next.Endpoint(ep.ID); !ok {
			return true
		}
	}
	for _, cl := range old.Clients {
		n, ok := next.Client(cl.ID)
		if !ok {
			return true
		}
		for _, id := range cl.Endpoints {
			if !n.Allows(id) {
				return true
			}
		}
	}
	return false
}

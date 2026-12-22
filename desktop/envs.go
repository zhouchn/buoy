package main

import (
	"errors"
	"fmt"
	"reflect"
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
// 「环境」页：每个环境是一台 broker——连哪里、怎么连、受不受保护。侧栏列出全部
// 环境，内容区是选中那个的表单。
//
// 原先环境不单独成项，画成参数集表格的列，点列头在表格下面展开它的表单。用起
// 来读不懂〔2026-11-24 使用者反馈〕：页标题是「固件 2.1」，下面的表单却不属于
// 固件 2.1，只好贴一行「共享的环境配置，改动影响所有参数集」来解释。要靠一行
// 警告解释的界面就是放错了地方。现在环境自己一页，参数集表格的列头只是跳过来
// 的链接。
//
// 和参数集的格子不同，环境改完要点「保存修改」才生效：环境是所有参数集共用的，
// 改错了影响面大，多一步确认是刻意的。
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
func msgEnvClient() string     { return "默认客户端" }
func msgEnvNoClient() string   { return "无（匿名）" }
func msgEnvClientHint() string {
	return "参数集没点名客户端时用它连；只列允许这个接入点的客户端"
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
	return "这个环境上所有参数集都一样的值，参数集里的值会盖过它"
}
func msgAutoClientID() string         { return msgDefault("自动生成") + "，可写 {{params.sn}}-buoy" }
func msgAnonymous() string            { return msgDefault("匿名") + "，可写 {{params.account}}" }
func msgDefaultTimeout(ms int) string { return msgDefault(strconv.Itoa(ms)) }
func msgEnvParamKey() string          { return "参数名" }
func msgEnvParamValue() string        { return "值" }
func msgRemoveEnvParam() string       { return "删掉这个参数" }
func msgAddEnvParam() string          { return "+ 添加" }
func msgSaveEnv() string              { return "保存修改" }
func msgDiscardEnv() string           { return "放弃修改" }
func msgSaveNewEnv() string           { return "保存环境" }
func msgCancelNewEnv() string         { return "取消" }
func msgBadPort() string              { return "端口要是 1–65535 之间的整数" }
func msgHostRequired() string         { return "连接地址必填" }
func msgRequired() string             { return "必填" }
func msgBadTimeout() string           { return "超时要是正整数（毫秒），或者留空" }
func msgEnvParamDup(k string) string {
	return fmt.Sprintf("环境参数 %s 写了两遍", k)
}
func msgDeleteEnvAsk(name string, plans []string) (title, detail string) {
	detail = "所有参数集里它那一列的值会一起删掉，删了不能恢复"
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
func msgDeleteEnvBlocked(sets []string) string {
	return fmt.Sprintf("参数集 %s 只在这个环境上跑，先给它勾上别的环境再删", strings.Join(sets, "、"))
}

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
	// endpoint and client are what it connects to and, by default, as:
	// IDs from the 连接信息 page. client "" connects anonymously.
	endpoint string
	client   string
	timeout  string
	params   []envParamDraft
}

// envParamDraft is one shared parameter row of the form.
type envParamDraft struct{ key, value string }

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
	// menu is the endpoint and client dropdowns'.
	menu widget.MenuState
}

// draftOf is the form for e.
func draftOf(e config.Environment) envDraft {
	d := envDraft{name: e.DisplayName(), endpoint: e.Endpoint, client: e.Client}
	if e.TimeoutMS != nil {
		d.timeout = strconv.Itoa(*e.TimeoutMS)
	}
	for _, k := range sortedMapKeys(e.Params) {
		d.params = append(d.params, envParamDraft{k, e.Params[k]})
	}
	return d
}

// changed reports whether d differs from o. An emptied parameter list is
// the same as none.
func (d envDraft) changed(o envDraft) bool {
	if !slices.Equal(d.params, o.params) {
		return true
	}
	d.params, o.params = nil, nil
	return !reflect.DeepEqual(d, o)
}

// fieldError is a draft that cannot be taken because of one field.
type fieldError struct{ field, msg string }

func (e fieldError) Error() string { return e.msg }

// apply writes d over e, or says what in d cannot be taken. The ID is not
// d's to change; the name is checked against the others by the caller, the
// endpoint and client against the file by saving.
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
	params := map[string]string{}
	for _, p := range d.params {
		k := strings.TrimSpace(p.key)
		if k == "" {
			continue // 名字没填的一行当没写
		}
		if !paramKeyRe.MatchString(k) {
			return e, fieldError{"params", msgBadParamKey()}
		}
		if _, dup := params[k]; dup {
			return e, fieldError{"params", msgEnvParamDup(k)}
		}
		params[k] = p.value
	}
	e.Name = strings.TrimSpace(d.name)
	e.Endpoint, e.Client = d.endpoint, d.client
	e.Params, e.TimeoutMS = nilIfEmpty(params), timeout
	return e, nil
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

// envsWritable reports whether environments can be changed: environments.yaml
// loaded (a library whose environments failed to load has no Cfg, and saving
// would replace the file it could not read).
func (a *app) envsWritable() bool {
	return a.lib != nil && a.lib.Cfg != nil
}

// saveEnvs writes cfg and, once it is on disk, makes it the library's.
//
// 换一份新的 *Config，不改原来那份：正在跑的那一轮手里拿着原来那份。
func (a *app) saveEnvs(cfg *config.Config) error {
	// 参数集和工作台连接也引用客户端与接入点：改了允许名单、删了东西，它们
	// 不能悄悄指向不存在或不被允许的地方。
	if err := cfg.ValidateRefs(a.setRefs(), a.lib.Workbench); err != nil {
		return err
	}
	// 参数集或工作台文件读不出来：它们的引用看不见，上面的检查放过的删除和
	// 允许名单收窄可能留下悬空引用。这类改动等文件修好再做（review I3）。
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
	ed.orig.params = append([]envParamDraft(nil), ed.draft.params...)
}

// envDeleteBlockers is the sets that run on id only: deleting id would leave
// them listing no environment, which reads as all of them.
func (a *app) envDeleteBlockers(id string) []string {
	var out []string
	for _, s := range a.lib.ParamSets {
		if len(s.Environments) == 1 && s.Applies(id) {
			out = append(out, paramSetLabel(s))
		}
	}
	return out
}

// askDeleteEnv asks for the yes to delete id, or says why it cannot be.
func (a *app) askDeleteEnv(id string) {
	// 跑着的那一轮打的就是这些环境：删了它，结果落在一个不存在的列上。
	if a.running {
		a.envEdit.err, a.envEdit.errField = msgNoDeleteWhileRunning(), ""
		return
	}
	if blockers := a.envDeleteBlockers(id); len(blockers) > 0 {
		a.envEdit.err, a.envEdit.errField = msgDeleteEnvBlocked(blockers), ""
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

// deleteEnv removes environment id and its column from every set.
//
// 先存环境、再存参数集：环境存不上就什么都没变；参数集存不上，留下的只是
// 「参数集列出的环境不存在」的警告，值还在，不会丢。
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

	if !a.paramSetsWritable() {
		return nil
	}
	sets := slicesClone(a.lib.ParamSets)
	touched := false
	for i, s := range sets {
		_, listed := s.Environments[id]
		_, named := s.ClientsByEnv[id]
		if listed || named {
			sets[i] = s.WithoutEnv(id)
			touched = true
		}
	}
	if touched {
		a.saveParamSets(sets)
	}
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
// 不变，参数集、计划、报告的引用都不断。留空就是不改；和别的环境重名不行。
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

// envForm is an environment's form — endpoint, default client, timeout and
// shared parameters — with its buttons, and for a protected one the 本轮解锁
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
					// 默认客户端不允许新接入点：清掉，别存一个必然报错的组合。
					if cl, ok := cfg.Client(d.client); ok && !cl.Allows(id) {
						d.client = ""
					}
				}})
			}
			dd := widget.Dropdown(c, a.t(), &ed.menu, "env-ep-"+e.ID, label, items).Grow(1).MinWidth(0).Disabled(!writable)
			outline(dd, "endpoint")
			if d.endpoint != "" {
				id := d.endpoint
				if widget.QuietButton(c.Key("env-ep-edit-"+e.ID), a.t(), msgEditInCatalog()).Tooltip(msgEditInCatalogHint()).Clicked() {
					a.showEndpoint(id)
				}
			}
		})
		a.connRow(c, msgEnvClient(), func() {
			label := msgEnvNoClient()
			if cl, ok := cfg.Client(d.client); ok {
				label = cl.DisplayName()
			}
			items := []widget.MenuItem{{Key: "none", Label: msgEnvNoClient(), Checked: d.client == "", Do: func() { d.client = "" }}}
			for _, cl := range cfg.Clients {
				if d.endpoint == "" || !cl.Allows(d.endpoint) {
					continue
				}
				id := cl.ID
				items = append(items, widget.MenuItem{Key: id, Label: cl.DisplayName(), Checked: id == d.client, Do: func() { d.client = id }})
			}
			dd := widget.Dropdown(c, a.t(), &ed.menu, "env-cl-"+e.ID, label, items).Grow(1).MinWidth(0).Disabled(!writable).Tooltip(msgEnvClientHint())
			outline(dd, "client")
			if d.client != "" {
				id := d.client
				if widget.QuietButton(c.Key("env-cl-edit-"+e.ID), a.t(), msgEditInCatalog()).Tooltip(msgEditInCatalogHint()).Clicked() {
					a.showClient(id)
				}
			}
		})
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
		a.envParamsRows(c, e.ID, writable)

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
	a.section, a.catalog.tab = "catalog", catEndpoints
	a.openEndpoint(id)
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

// envParamsRows is the form's shared parameters: one key and value per row,
// a × to drop it, and 添加 for another.
func (a *app) envParamsRows(c *ui.Context, envID string, writable bool) {
	t := c.Theme()
	d := &a.envEdit.draft
	ui.Row(c).Gap(8).AlignItems(ui.Start).Children(func() {
		ui.Column(c).Width(112).Shrink(0).MinHeight(32).Justify(ui.Center).Children(func() {
			ui.Text(c, msgEnvParams()).FontSize(a.t().Text.Body).TextColor(t.TextMuted).
				Tooltip(msgEnvParamsHint())
		})
		ui.Column(c).Grow(1).MinWidth(0).Gap(6).Children(func() {
			drop := -1
			for i := range d.params {
				p := &d.params[i]
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					outline := widget.TextInput(c.Key(fmt.Sprintf("env-pk-%s-%d", envID, i)), a.t(), &p.key).Width(140).
						Placeholder(msgEnvParamKey()).Label(msgEnvParamKey()).Disabled(!writable)
					if a.envEdit.errField == "params" {
						outline.Border(1, t.Danger)
					}
					widget.TextInput(c.Key(fmt.Sprintf("env-pv-%s-%d", envID, i)), a.t(), &p.value).Grow(1).MinWidth(0).
						Placeholder(msgEnvParamValue()).Label(msgEnvParamValue()).Disabled(!writable)
					if writable && widget.IconButton(c.Key(fmt.Sprintf("env-px-%s-%d", envID, i)), a.t(), msgRemoveEnvParam(), widget.CloseIcon).Clicked() {
						drop = i
					}
				})
			}
			if drop >= 0 {
				d.params = append(d.params[:drop:drop], d.params[drop+1:]...)
			}
			if writable {
				b := widget.QuietButton(c.Key("env-padd-"+envID), a.t(), msgAddEnvParam()).
					AlignSelf(ui.Start) // 靠左，不被拉成居中的一条
				b.Children(func() { ui.Text(c, msgAddEnvParam()).TextColor(t.TextMuted) })
				if b.Clicked() {
					d.params = append(d.params, envParamDraft{})
				}
			} else if len(d.params) == 0 {
				ui.Text(c, msgNoValue()).TextColor(t.TextMuted).MinHeight(32)
			}
		})
	})
}

func msgRefsUnknown(err error) string {
	return "参数集或工作台连接的文件读不出来，看不全谁在用它们，先不删、不收窄允许名单：" + err.Error()
}

// refsUnknown is why some references into the config cannot be seen: the
// parameter sets' or the workbench's file failed to load.
func (a *app) refsUnknown() error {
	if a.lib.ParamSetsErr != nil {
		return a.lib.ParamSetsErr
	}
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

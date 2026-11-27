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
	"github.com/morn/buoy/core/paramset"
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
func msgSharedSessionNote() string {
	return "关掉了 clean：同一环境的用例会共享会话，上一条留下的订阅可能把消息带进下一条"
}
func msgEnvCred() string     { return "凭据别名（已废弃）" }
func msgEnvUsername() string { return "用户名" }
func msgMigrateCred() string { return "迁移成用户名和密码" }
func msgMigrateCredHint() string {
	return "按每个参数集解析出别名对应的用户名和密码，写进对应的层，然后删掉别名"
}
func msgMigrateNeedsSave() string { return "先保存或放弃表单里的修改" }
func msgEnvPassword() string      { return "密码" }
func msgPasswordKept() string     { return "已设置，输入以替换" }
func msgPasswordUnset() string    { return "未设置" }
func msgNoUserNoPassword() string {
	return "没有用户名就是匿名连接，不用密码"
}
func msgEnvRegion() string    { return "区域" }
func msgEnvStage() string     { return "阶段" }
func msgEnvTimeout() string   { return "超时（毫秒）" }
func msgEnvProtected() string { return "受保护" }
func msgEnvParams() string    { return "环境参数" }
func msgEnvParamsHint() string {
	return "这个环境上所有参数集都一样的值，参数集里的值会盖过它"
}
func msgAutoClientID() string         { return "留空自动生成，可写 {{params.sn}}-buoy" }
func msgAnonymous() string            { return "留空为匿名，可写 {{params.account}}" }
func msgDefaultTimeout(ms int) string { return fmt.Sprintf("留空用默认 %d", ms) }
func msgProtectedHint() string        { return "跑之前要在这里显式解锁" }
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
func msgEnvNoHost() string            { return "还没填连接地址，这个环境连不上" }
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
	return "它是受保护的环境（多半是生产），它在钥匙串里的密码一起删掉。"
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
	// connDraft is the connect params, edited with the form the 连接 page
	// uses too (connectForm).
	connDraft
	// password is a new password as typed, "" to keep the one kept (spec
	// §7.12: it is never read back into the form).
	password  string
	region    string
	stage     string
	timeout   string
	protected bool
	params    []envParamDraft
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
	// note is what the last save did that the user did not ask for in so
	// many words: MQTT 5 fields dropped on switching to 3.1.1.
	note string
	// groups is which folded groups of the connect form are open.
	groups connGroups
}

// draftOf is the form for e.
func draftOf(e config.Environment) envDraft {
	d := envDraft{
		name:      e.DisplayName(),
		connDraft: draftOfConnect(e.Connect),
		region:    e.Labels["region"],
		stage:     e.Labels["env"],
		protected: e.Protected,
	}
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

// apply writes d over e, or says what in d cannot be taken. Labels other
// than region and env are kept as they are: the form does not show them.
// The ID is not d's to change; the name is checked against the others by
// the caller.
//
// cleared is how many MQTT 5 fields were dropped because the protocol is
// 3.1.1 (see connDraft.apply).
func (d envDraft) apply(e config.Environment) (_ config.Environment, cleared int, _ error) {
	// 地址和端口是连上 broker 的最低要求：没有它们，存下来的环境跑起来每一格
	// 都是连接失败（connDraft.apply 先查这两项）。
	conn, cleared, err := d.connDraft.apply(formTemplates)
	if err != nil {
		return e, 0, err
	}
	var timeout *int
	if s := strings.TrimSpace(d.timeout); s != "" {
		ms, err := strconv.Atoi(s)
		if err != nil || ms <= 0 {
			return e, 0, fieldError{"timeout", msgBadTimeout()}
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
			return e, 0, fieldError{"params", msgBadParamKey()}
		}
		if _, dup := params[k]; dup {
			return e, 0, fieldError{"params", msgEnvParamDup(k)}
		}
		params[k] = p.value
	}

	labels := map[string]string{}
	for k, v := range e.Labels {
		labels[k] = v
	}
	setLabel := func(k, v string) {
		if v = strings.TrimSpace(v); v == "" {
			delete(labels, k)
		} else {
			labels[k] = v
		}
	}
	setLabel("region", d.region)
	setLabel("env", d.stage)

	e.Connect = conn
	e.Name = strings.TrimSpace(d.name)
	e.Labels, e.Params = nilIfEmpty(labels), nilIfEmpty(params)
	e.Protected, e.TimeoutMS = d.protected, timeout
	return e, cleared, nil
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

// newEnvironment is a new broker's defaults.
func newEnvironment() config.Environment {
	return config.Environment{Connect: config.ConnectParams{Port: 1883, Protocol: "5"}}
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
			ed.groups.reveal(fe.field)
		}
	}
	if ed.isNew {
		if err := cfg.CheckEnvName(ed.draft.name, ""); err != nil {
			fail(fieldError{"name", err.Error()})
			return
		}
		next, cleared, err := ed.draft.apply(newEnvironment())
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
		pwErr := a.saveEnvPassword(e, ed.draft.password)
		a.envEdit = envEditing{id: id, draft: draftOf(e), orig: draftOf(e), note: clearedNote(cleared)}
		if pwErr != nil {
			a.envEdit.err = pwErr.Error()
		}
		return
	}
	cleared := 0
	for i, e := range cfg.Environments {
		if e.ID != ed.id {
			continue
		}
		next, n, err := ed.draft.apply(e)
		if err != nil {
			fail(err)
			return
		}
		cfg.Environments[i], cleared = next, n
	}
	if err := a.saveEnvs(cfg); err != nil {
		fail(err)
		return
	}
	// 不再受保护的环境不该还挂着本轮解锁。
	if !ed.draft.protected {
		delete(a.unlocked, ed.id)
	}
	ed.err, ed.errField = "", ""
	if e, ok := cfg.Environment(ed.id); ok {
		if err := a.saveEnvPassword(e, ed.draft.password); err != nil {
			ed.err = err.Error()
		}
	}
	// 草稿按存下来的重载：切到 3.1.1 被清掉的字段不该还藏在表单里。
	if e, ok := cfg.Environment(ed.id); ok {
		ed.draft = draftOf(e)
	}
	ed.draft.password = ""
	ed.orig = ed.draft
	ed.orig.params = append([]envParamDraft(nil), ed.draft.params...)
	ed.note = clearedNote(cleared)
}

// clearedNote is the note after a save that dropped n MQTT 5 fields.
func clearedNote(n int) string {
	if n == 0 {
		return ""
	}
	return msgClearedV5(n)
}

// migrateLegacyCred replaces environment id's old credentialRef with user
// names and passwords (paramset.MoveLegacyCredential): passwords first, then
// the sets, then the environment — so no user name is ever saved without
// its password, and a failure part way leaves the alias in place to retry.
// 参数集里原来放别名的键（如 account）迁移后没人引用，会被标成「没用到」，
// 删不删由人定。
func (a *app) migrateLegacyCred(id string) {
	ed := &a.envEdit
	e, ok := a.lib.Cfg.Environment(id)
	if !ok {
		return
	}
	move, err := paramset.MoveLegacyCredential(e, a.lib.ParamSets, func(alias string) (string, string, error) {
		c, err := a.api.creds.Resolve(alias)
		return c.Username, c.Password, err
	})
	if err != nil {
		ed.err = err.Error()
		return
	}
	for key, pw := range move.Passwords {
		if err := a.setPassword(key, pw, e.Protected); err != nil {
			ed.err = err.Error()
			return
		}
	}
	if len(move.SetUsernames) > 0 {
		sets := slicesClone(a.lib.ParamSets)
		for i, s := range sets {
			if u, ok := move.SetUsernames[s.ID]; ok {
				sets[i] = s.WithIdentity(paramset.UsernameField, id, u)
			}
		}
		if !a.saveParamSets(sets) {
			ed.err = a.paramSets.saveErr
			return
		}
	}
	cfg := a.lib.Cfg.Clone()
	for i := range cfg.Environments {
		if cfg.Environments[i].ID == id {
			if move.EnvUsername != "" {
				cfg.Environments[i].Connect.Username = move.EnvUsername
			}
			cfg.Environments[i].Connect.CredentialRef = ""
		}
	}
	if err := a.saveEnvs(cfg); err != nil {
		ed.err = err.Error()
		return
	}
	saved, _ := cfg.Environment(id)
	a.envEdit = envEditing{id: id, draft: draftOf(saved), orig: draftOf(saved)}
}

// saveEnvPassword keeps the password that goes with e's user name, as saved:
// typed is a new one, "" to keep the one there. No user name, no password —
// an old one goes. A protected environment's is kept in the keychain only,
// and one kept in the file before it was protected moves there.
func (a *app) saveEnvPassword(e config.Environment, typed string) error {
	key := paramset.EnvPasswordKey(e.ID)
	switch {
	case e.Connect.Username == "":
		return a.deletePassword(key)
	case typed != "":
		return a.setPassword(key, typed, e.Protected)
	default:
		// 受保护与否变了：密码换个地方存（文件 ⇄ 钥匙串）。
		return a.copyPassword(key, key, e.Protected)
	}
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
	for _, e := range a.lib.Cfg.Environments {
		if e.ID == id {
			name, protected = e.DisplayName(), e.Protected
		}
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

	// 它名下的密码一起删：环境自己的，和每个参数集在它上面的。
	a.reportErr(a.deletePassword(paramset.EnvPasswordKey(id)))
	for _, s := range a.lib.ParamSets {
		a.reportErr(a.deletePassword(paramset.SetEnvPasswordKey(s.ID, id)))
	}

	if !a.paramSetsWritable() {
		return nil
	}
	sets := slicesClone(a.lib.ParamSets)
	touched := false
	for i, s := range sets {
		_, listed := s.Environments[id]
		_, named := s.ConnectByEnv[id]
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

// digitsInput is a text input that keeps only the digits typed into *s: a
// port, a timeout in milliseconds. 不用 ui.NumberInput：它编辑的是一个数，
// 表达不了「留空用默认」。
func digitsInput(c *ui.Context, s *string) ui.Element {
	in := ui.TextInput(c, s)
	if in.Changed() {
		*s = strings.Map(func(r rune) rune {
			if r >= '0' && r <= '9' {
				return r
			}
			return -1
		}, *s)
	}
	return in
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

// envForm is an environment's form — connection, labels, protection,
// timeout and shared parameters — with its buttons, and for a protected one
// the 本轮解锁 switch. 解锁放在这里而不是报告矩阵上：要多走一步、到配置这一
// 侧来，这一步就是刻意的阻力（spec §7.9）。
func (a *app) envForm(c *ui.Context, e config.Environment) {
	t := c.Theme()
	ed := a.envEditFor(e)
	writable := a.envsWritable()
	d := &ed.draft
	// outline marks the input the error is about.
	outline := func(in ui.Element, field string) ui.Element {
		if errOn(ed.errField, field) {
			in.Border(1, t.Danger)
		}
		return in
	}
	ui.Column(c).FillWidth().MaxWidth(560).Gap(8).Children(func() {
		// 名字在顶栏的标题里改（envTitle）；id 是内部的，界面上不出现。
		ui.Column(c).Gap(8).Children(func() {
			a.connectForm(c, "env-"+e.ID, &d.connDraft, &ed.groups, formTemplates, !writable, ed.errField)
			a.connRow(c, msgEnvPassword(), func() {
				// 存过的密码从不读回框里：占位字说有没有，输了就是换一个。
				hint := msgPasswordUnset()
				if !ed.isNew && a.hasPassword(paramset.EnvPasswordKey(e.ID)) {
					hint = msgPasswordKept()
				}
				noUser := strings.TrimSpace(d.username) == ""
				if noUser {
					hint = msgNoUserNoPassword()
				}
				outline(ui.TextInput(c.Key("env-pass-"+e.ID), &d.password).Grow(1).MinWidth(0).Password().
					Placeholder(hint).Label(msgEnvPassword()).Disabled(!writable || noUser), "password")
			})
			if ed.orig.cred != "" {
				a.connRow(c, msgEnvCred(), func() {
					ui.TextInput(c.Key("env-cred-"+e.ID), &d.cred).Grow(1).MinWidth(0).
						Label(msgEnvCred()).Disabled(!writable)
					// 迁移直接改文件：表单里还有没存的修改时不做，免得两边打架。
					dirty := ed.draft.changed(ed.orig)
					hint := msgMigrateCredHint()
					if dirty {
						hint = msgMigrateNeedsSave()
					}
					b := ui.Button(c.Key("env-migrate-"+e.ID), msgMigrateCred()).
						Disabled(!writable || dirty || a.api == nil || a.api.creds == nil).Tooltip(hint)
					if b.Clicked() {
						a.migrateLegacyCred(e.ID)
					}
				})
			}
			a.connRow(c, msgEnvRegion(), func() {
				ui.TextInput(c.Key("env-region-"+e.ID), &d.region).Grow(1).MinWidth(0).
					Placeholder("如 us").Label(msgEnvRegion()).Disabled(!writable)
				ui.Text(c, msgEnvStage()).TextColor(t.TextMuted)
				ui.TextInput(c.Key("env-stage-"+e.ID), &d.stage).Grow(1).MinWidth(0).
					Placeholder("如 staging").Label(msgEnvStage()).Disabled(!writable)
			})
			a.connRow(c, msgEnvTimeout(), func() {
				outline(digitsInput(c.Key("env-timeout-"+e.ID), &d.timeout).Width(140).
					Placeholder(a.timeoutHint()).Label(msgEnvTimeout()).Disabled(!writable), "timeout")
			})
			a.connRow(c, msgEnvProtected(), func() {
				ui.Checkbox(c.Key("env-protected-"+e.ID), &d.protected, msgProtectedHint()).Disabled(!writable)
			})
			a.envParamsRows(c, e.ID, writable)
		})

		if !d.clean {
			ui.Text(c, msgSharedSessionNote()).FontSize(a.t().Text.Meta).TextColor(t.TextMuted).Wrap()
		}
		if ed.err != "" {
			ui.Text(c, ed.err).FontSize(a.t().Text.Meta).TextColor(t.Danger).Wrap()
		}
		if ed.note != "" {
			ui.Text(c, ed.note).FontSize(a.t().Text.Meta).TextColor(t.TextMuted).Wrap()
		}
		if writable {
			a.envButtons(c, e)
		}

		// 解锁跟着已保存的保护标记走，不跟表单：勾上「受保护」还没保存时，
		// 这个环境还不受保护，没有什么可解锁的。
		if e.Protected && !ed.isNew {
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

// envButtons is the form's row of buttons: 保存环境 / 取消 for a new one,
// 保存修改 / 放弃修改 for a saved one; deleting is on the sidebar row menu.
func (a *app) envButtons(c *ui.Context, e config.Environment) {
	ed := &a.envEdit
	ui.Row(c).Gap(8).AlignItems(ui.Center).Margin(4, 0, 0, 0).FillWidth().Children(func() {
		if ed.isNew {
			if ui.PrimaryButton(c.Key("env-save-new"), msgSaveNewEnv()).Clicked() {
				a.saveEnvDraft()
			}
			if ui.Button(c.Key("env-cancel-new"), msgCancelNewEnv()).Clicked() {
				a.cancelNewEnv()
			}
			return
		}
		changed := ed.draft.changed(ed.orig)
		if ui.PrimaryButton(c.Key("env-save-"+e.ID), msgSaveEnv()).Disabled(!changed).Clicked() {
			a.saveEnvDraft()
		}
		if ui.Button(c.Key("env-discard-"+e.ID), msgDiscardEnv()).Disabled(!changed).Clicked() {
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
					outline := ui.TextInput(c.Key(fmt.Sprintf("env-pk-%s-%d", envID, i)), &p.key).Width(140).
						Placeholder(msgEnvParamKey()).Label(msgEnvParamKey()).Disabled(!writable)
					if a.envEdit.errField == "params" {
						outline.Border(1, t.Danger)
					}
					ui.TextInput(c.Key(fmt.Sprintf("env-pv-%s-%d", envID, i)), &p.value).Grow(1).MinWidth(0).
						Placeholder(msgEnvParamValue()).Label(msgEnvParamValue()).Disabled(!writable)
					if writable && ui.Button(c.Key(fmt.Sprintf("env-px-%s-%d", envID, i)), "×").
						Label(msgRemoveEnvParam()).Clicked() {
						drop = i
					}
				})
			}
			if drop >= 0 {
				d.params = append(d.params[:drop:drop], d.params[drop+1:]...)
			}
			if writable {
				b := ui.ButtonBase(c.Key("env-padd-" + envID)).PaddingX(a.t().Control.Quiet.X).PaddingY(a.t().Control.Quiet.Y).Radius(t.Radius).
					Label(msgAddEnvParam()).AlignSelf(ui.Start) // 靠左，不被拉成居中的一条
				if b.Hovered() {
					b.Background(a.t().Fill.Hover)
				}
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

package main

import (
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/engine"
	"github.com/morn/buoy/core/paramset"
	"github.com/morn/buoy/core/suite"
	"github.com/morn/buoy/core/vars"
	"github.com/morn/buoy/desktop/widget"
)

// ---------------------------------------------------------------------------
// User-facing message templates (centralized for future i18n)
// ---------------------------------------------------------------------------

func msgSetNotApplicable(set, env string) string {
	return "参数集「" + set + "」不在 " + env + " 上跑"
}
func msgPickSetToOpen() string { return "选一个参数集，在工作台打开…" }
func msgEnvGone() string       { return "这个环境已经不在了" }
func msgFillFromEnv() string   { return "从环境填入" }
func msgReproduce() string     { return "在工作台复现" }
func msgNothingSent() string   { return "这一格没有发出过消息，发布框留空" }
func msgNoRunForCell() string  { return "这一格还没有运行结果" }
func msgTopicUnrendered(topic string) string {
	return "等待的主题渲染不出来（缺参数？），要手动填：" + topic
}
func msgFillByHand(topic string) string {
	return "等待的主题引用了前面步骤的结果，要手动填：" + topic
}
func msgNoPasswordForEnv(env string) string {
	return "「" + env + "」有用户名，本机却没存它的密码：连接会不带密码"
}
func msgEnvSavedPasswordFailed(err error) string {
	return "环境已保存，密码没存上：" + err.Error() + "。在这里重新输入密码"
}
func msgCorrelationByHand() string {
	return "这一步按关联数据认领回包，没有主题可订：工作台里要自己看回包"
}

// reproNoteState is why 在工作台复现 could not open, for cell.
type reproNoteState struct {
	cell cellKey
	text string
}

func msgFillEnvLabel() string { return "环境" }
func msgPickSet() string      { return "参数集" }
func msgSetGone() string      { return "这个参数集已经不在了" }

// ---------------------------------------------------------------------------
// 矩阵 → 工作台（主界面改版 spec §7）：从一个环境加一个参数集建一条工作台
// 会话。连接参数由 engine.ConnectionFromEnv 填实（身份、遗嘱模板）；会话不
// 保存，所以从环境那一层取来的密码只放进会话的内存，不写任何存储。
// ---------------------------------------------------------------------------

// memPasswords reads real passwords but keeps what is written in memory:
// ConnectionFromEnv stores the connection's password under conn/<id>, and
// a session that was never saved must leave nothing behind.
type memPasswords struct {
	src interface {
		Get(key string) (string, error)
	}
	got map[string]string
	// keychainOnly is what core said for each key it wrote: replayed as is
	// when the write is made real, never recomputed here (review C2).
	keychainOnly map[string]bool
}

func (m *memPasswords) Get(key string) (string, error) { return m.src.Get(key) }

func (m *memPasswords) Set(key, pw string, keychainOnly bool) error {
	if m.got == nil {
		m.got, m.keychainOnly = map[string]string{}, map[string]bool{}
	}
	m.got[key], m.keychainOnly[key] = pw, keychainOnly
	return nil
}

var _ engine.PasswordStore = (*memPasswords)(nil)

// paramSetByID is the library's set id; with no sets at all, the empty set.
func (a *app) paramSetByID(id string) (paramset.Set, bool) {
	if len(a.lib.ParamSets) == 0 {
		return paramset.Set{}, true
	}
	for _, s := range a.lib.ParamSets {
		if s.ID == id {
			return s, true
		}
	}
	return paramset.Set{}, false
}

// sessionFromEnv is the connection environment envID gives with set setID,
// and its password, or why it cannot be made. note is something to say on
// the session that does not stop it: a user name with no password kept.
func (a *app) sessionFromEnv(envID, setID string) (cn connParams, pw, note, blocked string) {
	e, ok := a.lib.Cfg.Environment(envID)
	if !ok {
		return connParams{}, "", "", msgEnvGone()
	}
	set, ok := a.paramSetByID(setID)
	if !ok {
		return connParams{}, "", "", msgSetGone()
	}
	if !set.Applies(e.ID) {
		return connParams{}, "", "", msgSetNotApplicable(paramSetLabel(set), e.DisplayName())
	}
	mp := &memPasswords{src: a.passwords()}
	const id = "draft"
	conn, blocked, err := engine.ConnectionFromEnv(e, set, engine.SysEnv(), id, mp, a.lib.Cfg.ClientIDPrefix)
	if err != nil {
		return connParams{}, "", "", err.Error() // 读密码出错；「没有密码」不算错，下面另说
	}
	if blocked != "" {
		return connParams{}, "", "", blocked
	}
	cn = connParamsOf(conn)
	cn.ID = ""
	pw, kept := mp.got[paramset.ConnPasswordKey(id)]
	if conn.Connect.Username != "" && !kept {
		note = msgNoPasswordForEnv(e.DisplayName())
	}
	return cn, pw, note, ""
}

// openInWorkbench opens a new, unsaved workbench session on environment
// envID with set setID, and shows it; blocked says why it could not.
func (a *app) openInWorkbench(envID, setID string) (blocked string) {
	cn, pw, note, blocked := a.sessionFromEnv(envID, setID)
	if blocked != "" {
		return blocked
	}
	a.mock.ensure()
	m := &a.conn
	id := m.newDraft(cn)
	s := m.session(id)
	s.pass, s.initPass = pw, pw
	s.note = note
	// mock 会话自带一条演示用的发布内容；从环境来的会话不该带着它（复现时
	// 那会被当成失败那一步发的东西）。
	s.pubTopic, s.pubBody = "", ""
	m.choose(id)
	a.section = "connect"
	return ""
}

// openInWorkbenchFromHead is the column head menu's 在工作台打开: with a lens
// it opens at once; without one the drawer asks which set (不替人猜).
func (a *app) openInWorkbenchFromHead(envID string) {
	setID := ""
	if len(a.lib.ParamSets) > 0 {
		set, ok := a.lensSet()
		if !ok {
			a.requestDrawer(envID) // 抽屉里列出适用的参数集，让人选
			return
		}
		setID = set.ID
	}
	// 一个参数集都没有：用空参数集打开（review I1）。
	if blocked := a.openInWorkbench(envID, setID); blocked != "" {
		a.requestDrawerNote(envID, blocked)
	}
}

// requestDrawerNote opens the drawer on id with note shown in it. 原因跟着
// 换过去的那一刻写：抽屉若要先问「放弃修改？」，不能写到正开着的那个上
// （review I4）。
func (a *app) requestDrawerNote(id, note string) {
	if id == a.drawerEnv {
		a.drawerNote = note
		return
	}
	a.switchDrawer(func() {
		a.envEdit = envEditing{}
		a.drawerEnv = id
		a.drawerNote = note
	})
}

// drawerOpenRow is the drawer's 在工作台打开: a button with the lens, or a
// list of the sets that run on e without one; and why the last try failed.
func (a *app) drawerOpenRow(c *ui.Context, e config.Environment) {
	t := c.Theme()
	if a.drawerNote != "" {
		ui.Text(c, a.drawerNote).FontSize(a.t().Text.Meta).TextColor(t.Danger).Wrap()
	}
	open := func(setID string) {
		if blocked := a.openInWorkbench(e.ID, setID); blocked != "" {
			a.drawerNote = blocked
		}
	}
	if len(a.lib.ParamSets) == 0 {
		if widget.Button(c.Key("drawer-open-wb"), a.t(), msgOpenInWorkbench()).Clicked() {
			open("")
		}
		return
	}
	if set, ok := a.lensSet(); ok {
		if widget.Button(c.Key("drawer-open-wb"), a.t(), msgOpenInWorkbench()).Clicked() {
			open(set.ID)
		}
		return
	}
	var entries []widget.MenuItem
	for _, s := range a.lib.ParamSets {
		if s.Applies(e.ID) {
			entries = append(entries, widget.MenuItem{Key: s.ID, Label: paramSetLabel(s), Do: func() { open(s.ID) }})
		}
	}
	widget.Dropdown(c, a.t(), &a.dropdownState, "drawer-open-wb-pick", msgPickSetToOpen(), entries)
}

// fillFromEnv replaces s's form with what environment envID gives with set
// setID, keeping the session's ID and name; its password goes into the
// session. 阻塞时表单不动，原因进 formErr。
func (a *app) fillFromEnv(s *connSession, envID, setID string) (blocked string) {
	cn, pw, note, blocked := a.sessionFromEnv(envID, setID)
	if blocked != "" {
		s.formErr, s.formErrField = blocked, ""
		return blocked
	}
	s.note = note
	cn.ID = s.form.ID
	if s.form.Name != "" {
		cn.Name = s.form.Name
	}
	s.form, s.pass, s.passKept = cn, pw, false
	s.formErr, s.formErrField = "", ""
	return ""
}

// fillRow is the top of a fresh, never-connected draft's form: pick an
// environment and a parameter set and fill the form from them.
func (a *app) fillRow(c *ui.Context, s *connSession) {
	if a.lib == nil || a.lib.Cfg == nil || len(a.lib.Cfg.Environments) == 0 {
		return
	}
	envLabel := msgFillEnvLabel()
	if e, ok := a.lib.Cfg.Environment(s.fillEnv); ok {
		envLabel = e.DisplayName()
	}
	setLabel := msgPickSet()
	if set, ok := a.paramSetByID(s.fillSet); ok && s.fillSet != "" {
		setLabel = paramSetLabel(set)
	}
	a.connRow(c, msgFillFromEnv(), func() {
		var envs []widget.MenuItem
		for _, e := range a.tableEnvs() {
			envs = append(envs, widget.MenuItem{Key: e.ID, Label: e.DisplayName(), Checked: e.ID == s.fillEnv, Do: func() {
				s.fillEnv = e.ID
				if set, ok := a.paramSetByID(s.fillSet); ok && !set.Applies(e.ID) {
					s.fillSet = ""
				}
			}})
		}
		widget.Dropdown(c, a.t(), &a.dropdownState, "fill-env", envLabel, envs)
		if len(a.lib.ParamSets) > 0 {
			var sets []widget.MenuItem
			for _, set := range a.lib.ParamSets {
				if s.fillEnv == "" || set.Applies(s.fillEnv) {
					sets = append(sets, widget.MenuItem{Key: set.ID, Label: paramSetLabel(set),
						Checked: set.ID == s.fillSet, Do: func() { s.fillSet = set.ID }})
				}
			}
			widget.Dropdown(c, a.t(), &a.dropdownState, "fill-set", setLabel, sets)
		}
		ready := s.fillEnv != "" && (len(a.lib.ParamSets) == 0 || s.fillSet != "")
		if widget.Button(c.Key("fill-do"), a.t(), "填入").Disabled(!ready).Clicked() {
			a.fillFromEnv(s, s.fillEnv, s.fillSet)
		}
	})
}

// reproduce opens the failed cell k of rep in the workbench (spec §7 第二座
// 桥、§10): the session of its environment and parameter set, the publish
// box filled with what the failing step sent, and a subscription to the
// topic that step waited on. 不自动连接：人先看一眼预填的东西——受保护环境
// 替人连上，就是替人越过了一步。
func (a *app) reproduce(rep reportView, k cellKey) (blocked string) {
	run := rep.findRun(k)
	if run == nil {
		return msgNoRunForCell()
	}
	if blocked := a.openInWorkbench(k.EnvID, k.ParamSetID); blocked != "" {
		return blocked
	}
	s := a.conn.cur()
	s.prefilled = true
	i := len(run.Steps) - 1
	for j, st := range run.Steps {
		if st.Status != engine.Pass {
			i = j
			break
		}
	}
	if i < 0 || run.Steps[i].Sent == nil {
		s.addNote(msgNothingSent())
		return ""
	}
	sent := run.Steps[i].Sent
	s.pubTopic, s.pubBody = sent.Topic, string(sent.Raw)
	cs, ok := a.caseByID(k.CaseID)
	if !ok || i >= len(cs.Steps) {
		return ""
	}
	// QoS 与 retain 照那一步写的：QoS 0 和 1 在 broker 那边是两种行为。
	s.pubQoS, s.pubRetain = int(cs.Steps[i].Publish.QoS), cs.Steps[i].Publish.Retain
	if cs.Steps[i].Wait.Mode == "correlation" {
		s.addNote(msgCorrelationByHand())
		return ""
	}
	if cs.Steps[i].Wait.Topic == "" {
		return ""
	}
	tmpl := cs.Steps[i].Wait.Topic
	// 引用了前面步骤响应的主题，只有那次运行知道值：不拿半渲染的去订阅。
	if strings.Contains(tmpl, "{{steps.") {
		s.addNote(msgFillByHand(tmpl))
		return ""
	}
	e, _ := a.lib.Cfg.Environment(k.EnvID)
	set, _ := a.paramSetByID(k.ParamSetID)
	scope, err := engine.CellScope(e, set, cs)
	topic := ""
	if err == nil {
		topic, err = vars.Render(tmpl, scope)
	}
	if err != nil || strings.Contains(topic, "{{") {
		s.addNote(msgTopicUnrendered(tmpl))
		return ""
	}
	if !slices.ContainsFunc(s.wantSubs, func(w config.Subscription) bool { return w.Topic == topic }) {
		s.wantSubs = append(s.wantSubs, config.Subscription{Topic: topic, QoS: 1})
	}
	return ""
}

// addNote adds a line to the session's note, after what it already says:
// 复现的提示不能盖掉打开会话时说的（「没存密码」）（review M3）。
func (s *connSession) addNote(n string) {
	if s.note != "" {
		s.note += "；"
	}
	s.note += n
}

// caseByID is the library's case id.
func (a *app) caseByID(id string) (suite.Case, bool) {
	for _, s := range a.lib.Suites {
		if c, ok := s.Case(id); ok {
			return c, true
		}
	}
	return suite.Case{}, false
}

// reproduceButton is the drill-down's 在工作台复现, on a failed, timed-out or
// errored cell only.
func (a *app) reproduceButton(c *ui.Context, rep reportView, k cellKey) {
	// 原因只属于它说的那一格：画的是另一格，就清掉。
	if a.reproNote.cell != k {
		a.reproNote = reproNoteState{}
	}
	run := rep.findRun(k)
	if run == nil {
		return
	}
	switch run.Status {
	case engine.Fail, engine.Timeout, engine.Error:
	default:
		return
	}
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		if widget.Button(c.Key("reproduce"), a.t(), msgReproduce()).Clicked() {
			a.reproNote = reproNoteState{cell: k, text: a.reproduce(rep, k)}
		}
		if a.reproNote.text != "" {
			ui.Text(c, a.reproNote.text).FontSize(a.t().Text.Meta).TextColor(c.Theme().Danger)
		}
	})
}

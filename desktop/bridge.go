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
func msgReproduce() string     { return "在工作台复现" }
func msgNothingSent() string   { return "这一格没有发出过消息，发布框留空" }
func msgNoRunForCell() string  { return "这一格还没有运行结果" }
func msgTopicUnrendered(topic string) string {
	return "等待的主题渲染不出来（缺参数？），要手动填：" + topic
}
func msgFillByHand(topic string) string {
	return "等待的主题引用了前面步骤的结果，要手动填：" + topic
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
// 会话。会话只记引用——环境的接入点、这一格 Identify 出的客户端、取模板值
// 用的环境和参数集——不抄地址和身份，也不碰任何密码：密码跟着客户端走。
// ---------------------------------------------------------------------------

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

// sessionFromEnv is the connection environment envID gives with set setID
// — its endpoint, the client the cell connects as, the scope its templates
// are rendered for — or why it cannot be made.
func (a *app) sessionFromEnv(envID, setID string) (cn connParams, blocked string) {
	cfg := a.lib.Cfg
	e, ok := cfg.Environment(envID)
	if !ok {
		return connParams{}, msgEnvGone()
	}
	set, ok := a.paramSetByID(setID)
	if !ok {
		return connParams{}, msgSetGone()
	}
	if !set.Applies(e.ID) {
		return connParams{}, msgSetNotApplicable(paramSetLabel(set), e.DisplayName())
	}
	pick := paramset.Identify(cfg, e, set)
	cn = connParams{Client: pick.ClientID, Endpoint: e.Endpoint, ScopeEnv: e.ID, ScopeSet: set.ID}
	// 客户端没有模板时范围用不上，照样记着：它也说明这条会话来自哪个环境
	// （不再提供「存成环境」）。
	return cn, ""
}

// openInWorkbench opens a new, unsaved workbench session on environment
// envID with set setID, and shows it; blocked says why it could not.
func (a *app) openInWorkbench(envID, setID string) (blocked string) {
	cn, blocked := a.sessionFromEnv(envID, setID)
	if blocked != "" {
		return blocked
	}
	a.mock.ensure()
	m := &a.conn
	id := m.newDraft(cn)
	s := m.session(id)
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

// addNote adds a line to the session's note, after what it already says
// (review M3).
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

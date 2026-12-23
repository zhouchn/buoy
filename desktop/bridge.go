package main

import (
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/engine"
	"github.com/morn/buoy/core/suite"
	"github.com/morn/buoy/core/vars"
	"github.com/morn/buoy/desktop/widget"
)

// ---------------------------------------------------------------------------
// User-facing message templates (centralized for future i18n)
// ---------------------------------------------------------------------------

func msgPickClientToOpen() string { return "选一个客户端，在工作台打开…" }
func msgDefaultMark(name string) string {
	return name + "（默认）"
}
func msgEnvGone() string      { return "这个环境已经不在了" }
func msgReproduce() string    { return "在工作台复现" }
func msgNothingSent() string  { return "这一格没有发出过消息，发布框留空" }
func msgNoRunForCell() string { return "这一格还没有运行结果" }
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

// ---------------------------------------------------------------------------
// 矩阵 → 工作台（主界面改版 spec §7）：从一个环境加它的一个客户端建一条工作台
// 会话。会话只记引用——环境的接入点、这一格的客户端——不抄地址和身份，也不碰
// 任何密码：密码跟着客户端走。
// ---------------------------------------------------------------------------

// defaultClient is the client e is opened as when no cell says which: its
// first, "" (anonymous) when it lists none.
func defaultClient(e config.Environment) string {
	if len(e.Clients) == 0 {
		return ""
	}
	return e.Clients[0]
}

// sessionFromEnv is the connection environment envID gives as client
// clientID ("" anonymous) — its endpoint and that client — or why it cannot
// be made.
func (a *app) sessionFromEnv(envID, clientID string) (cn connParams, blocked string) {
	cfg := a.lib.Cfg
	e, ok := cfg.Environment(envID)
	if !ok {
		return connParams{}, msgEnvGone()
	}
	if _, ok := cfg.Client(clientID); clientID != "" && !ok {
		return connParams{}, msgClientGone()
	}
	return connParams{Client: clientID, Endpoint: e.Endpoint}, ""
}

// openInWorkbench opens a new, unsaved workbench session on environment
// envID as client clientID, and shows it; blocked says why it could not.
func (a *app) openInWorkbench(envID, clientID string) (blocked string) {
	cn, blocked := a.sessionFromEnv(envID, clientID)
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
	s.fromEnv = envID
	m.choose(id)
	a.section = "connect"
	return ""
}

// openInWorkbenchFromHead is the column head menu's 在工作台打开: as the
// environment's default client.
func (a *app) openInWorkbenchFromHead(envID string) {
	e, _ := a.lib.Cfg.Environment(envID)
	if blocked := a.openInWorkbench(envID, defaultClient(e)); blocked != "" {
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

// drawerOpenRow is the drawer's 在工作台打开: a button for an environment
// with one client (or none), a list of its clients — default first — for
// one with several; and why the last try failed.
func (a *app) drawerOpenRow(c *ui.Context, e config.Environment) {
	t := c.Theme()
	if a.drawerNote != "" {
		ui.Text(c, a.drawerNote).FontSize(a.t().Text.Meta).TextColor(t.Danger).Wrap()
	}
	open := func(clientID string) {
		if blocked := a.openInWorkbench(e.ID, clientID); blocked != "" {
			a.drawerNote = blocked
		}
	}
	if len(e.Clients) <= 1 {
		if widget.Button(c.Key("drawer-open-wb"), a.t(), msgOpenInWorkbench()).Clicked() {
			open(defaultClient(e))
		}
		return
	}
	var entries []widget.MenuItem
	for i, id := range e.Clients {
		label := clientName(a.lib.Cfg, id)
		if i == 0 {
			label = msgDefaultMark(label)
		}
		entries = append(entries, widget.MenuItem{Key: id, Label: label, Do: func() { open(id) }})
	}
	widget.Dropdown(c, a.t(), &a.dropdownState, "drawer-open-wb-pick", msgPickClientToOpen(), entries)
}

// reproduce opens the failed cell k of rep in the workbench (spec §7 第二座
// 桥、§10): the session of its environment and client, the publish
// box filled with what the failing step sent, and a subscription to the
// topic that step waited on. 不自动连接：人先看一眼预填的东西——受保护环境
// 替人连上，就是替人越过了一步。
func (a *app) reproduce(rep reportView, k cellKey) (blocked string) {
	run := rep.findRun(k)
	if run == nil {
		return msgNoRunForCell()
	}
	if blocked := a.openInWorkbench(k.EnvID, k.Client); blocked != "" {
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
	var cl *config.Client
	if found, ok := a.lib.Cfg.Client(k.Client); ok {
		cl = &found
	}
	scope, err := engine.CellScope(e, cl, cs)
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

package main

import (
	"github.com/egoist/mygo/ui"

	"github.com/morn/buoy/core/engine"
	"github.com/morn/buoy/core/plan"
	"github.com/morn/buoy/desktop/widget"
)

// ---------------------------------------------------------------------------
// 报告：一份结果的全部，不管它来自内存里这一轮还是磁盘上的存档。
//
// 「巡检结果」与「历史报告」曾经是侧栏里的两项，画的是同一张矩阵、同一条
// 泳道、同一个详情面板，区别只有数据从哪儿来。这个文件把那个区别收成一个
// 类型：视图只认识 reportView，不再知道自己画的是哪一种。存档接真实存储时，
// 要改的只有 archivedReports。
// ---------------------------------------------------------------------------

// currentReportID is the ID of 本次运行 — the report this session is
// producing or has just produced. It is not a stored report, so it needs an
// ID that no stored one can collide with.
const currentReportID = "current"

func msgCurrentRun() string      { return "本次运行" }
func msgRunStateIdle() string    { return "未跑" }
func msgRunStateLive() string    { return "进行中" }
func msgReportListTitle() string { return "最近运行" }
func msgReportPicker() string    { return "看哪一份" }

// reportView is one report's worth of results: everything the 报告 页 needs to
// draw, from the matrix down to the drill-down.
//
// Cells and Runs are two readings of the same thing — the matrix wants a
// lookup by cell, the swimlane wants the run itself — and they are built
// together so they can never disagree about what a cell says.
type reportView struct {
	// ID identifies this report among the ones the picker offers.
	ID string
	// Label is the line the sidebar list shows: when (or 本次运行) and the
	// plan, short enough for the sidebar.
	Label string
	// State is the badge beside Label: 进行中 or 未跑 for 本次运行, empty
	// for a finished report.
	State string
	// Live is true for 本次运行: the matrix lights up cell by cell, and the
	// conclusions that need the whole run (「同一时刻其他环境」, 复制为
	// Markdown) can still be computed. An archived report carries neither
	// until the archive is real storage.
	Live bool
	// Plan is the plan the report was run with. The matrix draws its rows
	// and columns from it, not from the plan selected in the toolbar: 换了
	// 工具栏上的计划，已经跑完的那一轮不会因此换一张表的形状。
	Plan    plan.Plan
	Cells   map[cellKey]cellState
	Summary engine.Summary
	Runs    []engine.CaseRun
}

// currentReport is 本次运行 as a reportView. It exists even before the first
// run: an untouched library draws a complete, all-pending matrix of the plan
// selected — what 跑一轮 is about to cover — and its 未跑 badge says why it
// is empty rather than leaving the user to guess.
func (a *app) currentReport() reportView {
	state := msgRunStateIdle()
	p := a.currentPlan()
	switch {
	case a.running:
		state = msgRunStateLive()
	case len(a.cells) > 0:
		state = ""
	}
	if a.runPlan != nil {
		p = *a.runPlan
	}
	return reportView{
		ID:      currentReportID,
		Label:   msgCurrentRun() + " · " + p.Label(),
		State:   state,
		Live:    true,
		Plan:    p,
		Cells:   a.cells,
		Summary: a.summary,
		Runs:    a.runs,
	}
}

// reports is what the sidebar lists, newest first: 本次运行, then the archive.
func (a *app) reports() []reportView {
	return append([]reportView{a.currentReport()}, a.archivedReports()...)
}

// shownReport resolves a.selectedReport into the report to draw. The zero
// value — and anything that no longer exists — is 本次运行.
//
// 默认停在本次运行而不是存档里最新那份，哪怕后者有真结果而前者是一张空矩阵。
// 考虑过反过来：打开应用就看见昨晚那一轮，省一次点击。但这一屏的职责是回答
// 「刚才这一轮哪几格挂了」，而「跑一轮」就在旁边——把一份隔夜的绿色矩阵摆成
// 默认画面，换来的不是省一次点击，是有人照着过期结论下判断。
// 「本次运行（还没跑）」读起来无歧义，存档离一次点击。
func (a *app) shownReport() reportView {
	if a.selectedReport == "" || a.selectedReport == currentReportID {
		return a.currentReport()
	}
	for _, r := range a.archivedReports() {
		if r.ID == a.selectedReport {
			return r
		}
	}
	// 选中的报告不在了：重新载入过，或者存档被清理。
	return a.currentReport()
}

// selectReport switches which report the 报告 页 draws.
//
// 下钻的选择必须跟着清掉：选中的那一格、那一段属于上一份报告，留着它们等于
// 让泳道和详情面板拿另一份报告的结论冒充这一份的。
func (a *app) selectReport(id string) {
	if a.selectedReport == id {
		return
	}
	a.selectedReport = id
	a.selectedCell = nil
	a.selectedSeg = nil
}

// showCurrentReport points the 报告 页 back at 本次运行. startRun calls it:
// 按下「跑一轮」的人要看的是刚按下去的这一轮，停在一份存档上看着它一动不动，
// 是最容易让人以为「点了没反应」的一种。
func (a *app) showCurrentReport() {
	a.selectReport(currentReportID)
}

// reportList is the recent-runs group of the matrix's sidebar list: 本次运行,
// then the archive. It is the shortcut to 「看哪一份」 in the toolbar (spec
// §5.6): 一眼看得见「有哪几份、哪份在跑」。
func (a *app) reportList(c *ui.Context) {
	sel := a.shownReport().ID
	ui.Sidebar(c, &sel, func() {
		a.listGroup(c, msgReportListTitle(), "", func() {
			for _, r := range a.reports() {
				it := ui.SidebarItem(c, r.ID, nil, r.Label)
				if r.State != "" {
					state := r.State
					it.Children(func() { ui.Badge(c, state) })
				}
			}
		})
	}).FillWidth().Grow(1).MinHeight(minListHeight).Background(a.t().Chrome)
	a.selectReport(sel)
}

// reportPicker is 「看哪一份 ▾」 at the right of the matrix's toolbar (spec
// §5.1, §5.6): 本次运行 first, then the archive, the report shown checked.
// The badge beside it is the shown report's state (进行中、未跑).
//
// 运行中照样能切：看一份存档不碍着这一轮跑，按「跑一轮」总跳回本次运行
// （showCurrentReport）。
func (a *app) reportPicker(c *ui.Context) {
	shown := a.shownReport()
	ui.Row(c).Gap(6).AlignItems(ui.Center).Shrink(1).MinWidth(0).Children(func() {
		var entries []widget.MenuItem
		for _, r := range a.reports() {
			entries = append(entries, widget.MenuItem{Key: r.ID, Label: r.Label,
				Checked: r.ID == shown.ID, Do: func() { a.selectReport(r.ID) }})
		}
		widget.Dropdown(c, a.t(), &a.dropdownState, "report-picker", shown.Label, entries).Label(msgReportPicker()).Tooltip(msgReportPicker()).Shrink(1).MinWidth(0)
		if shown.State != "" {
			ui.Badge(c, shown.State)
		}
	})
}

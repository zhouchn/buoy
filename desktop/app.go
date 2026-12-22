package main

import (
	"context"

	"github.com/egoist/mygo/ui"

	"github.com/morn/buoy/core/engine"
	"github.com/morn/buoy/core/plan"
	"github.com/morn/buoy/core/suite"
	"github.com/morn/buoy/desktop/theme"
	"github.com/morn/buoy/desktop/widget"
)

// app holds the whole interface state of the desktop window. The view
// function rebuilds the interface from it on every frame, so this struct is
// the single place where "what the window shows" lives.
//
// Fields are declared by the first feature that reads or writes them; nothing
// is reserved here for work that has not landed yet.
type app struct {
	// lib is the library loaded from the data directory: its targets,
	// suites, param sets and plans.
	lib *Library
	// section is the sidebar item chosen, one of the IDs in sidebarItems.
	section string
	// health is the last check of each environment, by ID (health.go);
	// healthCh is where checks running in the background hand theirs in.
	health   map[string]envHealth
	healthCh chan healthBatch
	// healthCtx is what the checks in flight run under; healthCancel stops
	// them all — reload does, so none outlives the library it asked about.
	healthCtx    context.Context
	healthCancel context.CancelFunc
	// healthGen is each environment's check generation (forgetHealth).
	healthGen map[string]int
	// shownSection is the section of the frame before: entering the matrix
	// is when it checks on its own.
	shownSection string
	// selectedConn is the environment whose 连接层 cell is drilled into, ""
	// for none (conndetail.go).
	selectedConn string
	// connDetailOpen is whether that drill-down's Detail is unfolded.
	connDetailOpen bool
	// matrixMode is the matrix's view: modeResults or modeParams.
	matrixMode int
	// drawerNote is why the drawer's last 在工作台打开 could not open.
	drawerNote string
	// reproNote is why the drill-down's last 在工作台复现 could not open,
	// and the cell it was about.
	reproNote reproNoteState
	// headMenuState is the matrix column head whose menu is open.
	headMenuState widget.MenuState
	// dropdownState is the dropdown whose menu shows, by key (dropdown.go):
	// 同一时刻只开得了一个。
	dropdownState widget.MenuState
	// drawerEnv is the environment whose drawer is open on the matrix, ""
	// when none is (drawer.go).
	drawerEnv string
	// sidebarHidden is true while the user has hidden the sidebar.
	sidebarHidden bool
	// sidebarWidth is how wide the user dragged the sidebar; zero is the
	// default. Hiding the sidebar keeps it, so showing it again comes back
	// at the same width. Read it through sidebarW.
	sidebarWidth float32
	// listGroups counts the groups listGroup drew in the section list being
	// built, so that only those after the first are spaced from the one
	// above. It is a count of this frame only; listSidebar resets it.
	listGroups int
	// warnings holds per-file warnings from the most recent load. They are
	// displayed in the main area so the user knows which files failed to load
	// without being blocked from using the rest.
	warnings []string

	// cells is every cell's verdict, keyed by 用例 × 参数集 × 环境. The run
	// orchestration writes it as the engine reports cells; the matrix reads
	// it. A missing key is a pending cell, so an untouched library
	// renders a complete, all-pending matrix.
	cells map[cellKey]cellState
	// summary is the counts the engine produced for the current results.
	// The view displays it and never recomputes it: the bucket definitions
	// belong to engine.summarize.
	summary engine.Summary
	// selectedReport is which report the 报告 页 draws, by ID. The zero
	// value is 本次运行 — see shownReport for why the newest archived one
	// is deliberately not the default.
	selectedReport string

	// running is true between 「跑一轮」 and the run's final report. It gates
	// the toolbar: while it is true the only thing to press is 「取消」.
	running bool
	// inbox is the current run's hand-off from the engine's goroutines to
	// this struct. It is replaced on every run, so a superseded run keeps
	// writing to an inbox nobody drains. nil when no run has started.
	inbox *runInbox
	// runs are the finished cells of the current run, in arrival order. The
	// summary is engine.Summarize of exactly this slice.
	runs []engine.CaseRun
	// selectedPlan is the plan the next run covers and the matrix shows, by
	// ID. The zero value is the built-in 全部.
	selectedPlan string
	// runPlan is the plan the current run (in flight or finished) was started
	// with. nil before the first run, when 本次运行 follows selectedPlan.
	runPlan *plan.Plan
	// selectedSets is the parameter sets the next run covers, by ID. The
	// zero value (nil or empty) means 全选 — sets that have never been
	// touched all run.
	selectedSets map[string]bool
	// unlocked is the protected environments the user has unlocked for the
	// next run, by environment ID — set from the 本轮解锁 switch in the
	// environment drawer. The zero value means 全未解锁.
	unlocked map[string]bool

	// paramSetSel is the parameter set the 参数 view shows (the lens), by
	// ID. Empty or unknown shows the first one.
	paramSetSel string
	// paramSets is what the 参数 view is in the middle of editing;
	// envEdit is the same for the environment drawer (its form, its error).
	paramSets paramSetEditing
	// plans is the plan list's editing state: its row menu, a rename in
	// progress, and why the last save failed.
	plans planEditing
	// pick is the matrix's ⌘-click selection of cases and environments, what
	// 「把当前选择存成计划…」 saves.
	pick    planPick
	envEdit envEditing
	// delAsk is the delete waiting for a yes, whichever page asked it.
	delAsk deleteAsk
	// catalog is the 连接信息 page.
	catalog catalogState
	// notice is what the window says once and waits for 知道了 on — the
	// report of converting old connection settings.
	notice noticeDialog

	// tok is this frame's resolved visual decisions: the type scale, the
	// panel color and the verdict colors. view installs it before building
	// anything; every other method reads it through a.t(). Widgets read the
	// ui.Theme by themselves — tok carries only what ui.Theme has no room
	// for.
	tok *theme.Tokens

	// services is this window's goroutine-safe handle, re-read every frame.
	// It is what a background run calls Invalidate on. The *ui.Context it
	// came from is never stored: a context and its elements are valid only
	// inside the frame that built them.
	services ui.Services

	// api owns the run in flight and the credential store. nil in headless
	// tests that do not run anything.
	api *API

	// mock holds the scratch state of the sections that are still interface
	// skeletons (see mock.go). It is not loaded data — the connection
	// scratch pad in particular belongs to the window — so reload carries it
	// forward. It disappears with mock.go once
	// every section is wired to real data.
	mock mockState
	// conn is the 连接 page: the connections and one session each. Like mock
	// it outlives a reload: live connections do not belong to the loaded data.
	conn connState

	// selectedCell is the cell the user clicked in the matrix to drill down
	// into its swimlane. nil when no cell is selected. Declared here by the
	// lane task (Task 9), the first consumer that needs it.
	selectedCell *cellKey
	// selectedSeg is the segment the user clicked in the lane. The detail
	// panel reads it; the lane task only writes it.
	selectedSeg *selectedSegment

	// detailSentTab / detailRecvTab are which of 结构 / 十六进制 / 文本 each
	// of the detail panel's two message columns shows. detailTabsFor is the
	// segment they belong to: drilling into another segment resets them, so
	// one undecodable payload does not leave every later message stuck on
	// 十六进制.
	detailSentTab, detailRecvTab int
	detailTabsFor                selectedSegment
	// detailCopyNote is what the 复制为 Markdown button last had to say —
	// 已复制, or why it could not. 静默失败的复制按钮是最坏的一种：用户会把
	// 上一次的剪贴板内容粘进缺陷单。
	detailCopyNote string

	// testLaunchHook, when set, is called by startRun with the cases and the
	// RunOptions it
	// is about to pass to api.launch. Tests use it to assert on the options
	// without needing a live broker. Nil outside tests.
	testLaunchHook func([]suite.Case, engine.RunOptions)
}

// t is this frame's visual tokens. It falls back to the chosen scheme's
// light tokens so that a method called outside a frame — a test that builds
// one widget, say — still draws with the app's own scale rather than
// panicking on a nil.
func (a *app) t() *theme.Tokens {
	if a.tok == nil {
		return theme.For(false, ui.Preferences{})
	}
	return a.tok
}

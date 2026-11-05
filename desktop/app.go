package main

import (
	"github.com/egoist/mygo/ui"

	"github.com/morn/buoy/core/engine"
)

// app holds the whole interface state of the desktop window. The view
// function rebuilds the interface from it on every frame, so this struct is
// the single place where "what the window shows" lives.
//
// Fields are declared by the first feature that reads or writes them; nothing
// is reserved here for work that has not landed yet.
type app struct {
	// ws is the workspace currently open: its targets, suites and param sets.
	ws *Workspace
	// section is the sidebar item chosen, one of the IDs in sidebarItems.
	section string
	// warnings holds per-file warnings from the most recent OpenWorkspace call.
	// They are displayed in the main area so the user knows which files failed
	// to load without being blocked from using the workspace.
	warnings []string

	// cells is every cell's verdict, keyed by 用例 × 参数集 × 目标. The run
	// orchestration writes it as the engine reports cells; the matrix reads
	// it. A missing key is a pending cell, so an untouched workspace
	// renders a complete, all-pending matrix.
	cells map[cellKey]cellState
	// summary is the counts the engine produced for the current results.
	// The view displays it and never recomputes it: the bucket definitions
	// belong to engine.summarize.
	summary engine.Summary
	// matrixState is the result table's own state: scroll position, column
	// widths and order the user dragged, sort.
	matrixState ui.ListState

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
	// conns is the ConnResult each cell's Connected event carried. A missing
	// key means that cell never dialed.
	//
	// 这张表存在的理由只有一个：「有没有发生过拨号尝试」这件事只存在于事件流
	// 里。引擎在真的拨过号时才发 Connected（拨号前就失败的预检、受保护未解锁
	// 的目标都不发），而最终的 CaseRun.Connection 分辨不出「拨号失败」和
	// 「从未拨号」——两者的 Connected 都是 false。泳道拿它判断连接段该按自己
	// 的耗时画，还是按整条轴画。
	conns map[cellKey]engine.ConnResult

	// selectedSets is the parameter sets the next run covers, by ID. The
	// zero value (nil or empty) means 全选 — a workspace whose sets have
	// never been touched runs all of them. Task 8 owns its interface.
	selectedSets map[string]bool
	// unlocked is the protected targets the user has unlocked, by target ID.
	// The zero value means 全未解锁. Task 11 owns its interface.
	unlocked map[string]bool

	// services is this window's goroutine-safe handle, re-read every frame.
	// It is what a background run calls Invalidate on. The *ui.Context it
	// came from is never stored: a context and its elements are valid only
	// inside the frame that built them.
	services ui.Services

	// api is the bound API surface. The native UI calls PickWorkspace and
	// Recent through it; nil in headless tests that do not need the dialog.
	api *API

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

	// testLaunchHook, when set, is called by startRun with the RunOptions it
	// is about to pass to api.launch. Tests use it to assert on the options
	// without needing a live broker. Nil outside tests.
	testLaunchHook func(engine.RunOptions)
}

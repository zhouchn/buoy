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

	// api is the bound API surface. The native UI calls PickWorkspace and
	// Recent through it; nil in headless tests that do not need the dialog.
	api *API
}

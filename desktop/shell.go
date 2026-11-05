package main

import (
	"fmt"
	"path/filepath"

	"github.com/egoist/mygo/ui"
)

// ---------------------------------------------------------------------------
// User-facing message templates (centralized for future i18n)
// ---------------------------------------------------------------------------

func msgOpenWorkspace() string  { return "打开工作区…" }
func msgRecentLabel() string    { return "最近打开" }
func msgWarningLabel() string   { return "警告" }

// sidebarItem is one row of the sidebar: the section ID it chooses and the
// label the user reads.
type sidebarItem struct {
	id    string
	label string
}

// sidebarItems are the six things this tool does, in the order of the design
// (§7.2): the MQTT client developers use, then the inspection results testers
// live in, then everything that feeds a run.
var sidebarItems = []sidebarItem{
	{"connect", "连接"},
	{"results", "巡检结果"},
	{"history", "历史报告"},
	{"cases", "用例"},
	{"targets", "目标"},
	{"paramsets", "参数集"},
}

// view builds one frame of the window. When no workspace is open the whole
// window is the guide screen; otherwise the sidebar and section content show.
func (a *app) view(c *ui.Context) {
	if a.ws == nil {
		a.guide(c)
		return
	}
	ui.Row(c).Fill().Children(func() {
		ui.Sidebar(c, &a.section, func() {
			if ui.Button(c.Key("ws-switch"), filepath.Base(a.ws.Dir)).Clicked() {
				a.pickAndOpen()
			}
			for _, it := range sidebarItems {
				ui.SidebarItem(c, it.id, nil, it.label)
			}
		}).Width(200)
		ui.Column(c).Grow(1).Fill().Children(func() {
			a.main(c)
		})
	})
}

// guide is the welcome screen shown when no workspace is open: a single
// primary button to open a directory, and the recent-workspace list below it.
// The sidebar does not appear.
func (a *app) guide(c *ui.Context) {
	ui.Column(c).Fill().Center().Gap(16).Children(func() {
		ui.Text(c, "Buoy").FontSize(32).Bold()
		if ui.PrimaryButton(c.Key("open-ws"), msgOpenWorkspace()).Clicked() {
			a.pickAndOpen()
		}
		if a.api != nil {
			dirs := a.api.Recent()
			if len(dirs) > 0 {
				ui.Text(c, msgRecentLabel()).FontSize(12).TextColor(c.Theme().TextMuted)
				for i, dir := range dirs {
					if ui.Button(c.Key(fmt.Sprintf("recent-%d", i)), filepath.Base(dir)).Clicked() {
						a.openWorkspace(dir)
					}
				}
			}
		}
	})
}

// pickAndOpen shows the native directory picker and opens whatever the user
// chose. Does nothing when api is nil (headless tests) or the user cancels.
func (a *app) pickAndOpen() {
	if a.api == nil {
		return
	}
	dir, err := a.api.PickWorkspace()
	if err != nil || dir == "" {
		return
	}
	a.openWorkspace(dir)
}

// openWorkspace loads a workspace directory, replacing any currently open one.
// A workspace that partially fails to load (bad suite files, bad paramsets
// file) still enters the interface with warnings; the user is never blocked
// behind an error dialog.
func (a *app) openWorkspace(dir string) {
	ws, warnings, err := OpenWorkspace(dir)
	if err != nil {
		// Total failure (e.g. targets.yaml unreadable): enter the interface
		// with the error shown as a warning, not a blank screen.
		a.ws = &Workspace{Dir: dir}
		a.warnings = []string{err.Error()}
		return
	}
	a.ws = ws
	a.warnings = warnings
	if a.api != nil {
		a.api.mu.Lock()
		a.api.ws = ws
		a.api.addRecent(dir)
		a.api.mu.Unlock()
	}
}

// main builds the main area for the section chosen. Warnings from workspace
// loading are shown at the top; sections that have not been built yet say so
// rather than showing an empty panel.
func (a *app) main(c *ui.Context) {
	for _, w := range a.warnings {
		ui.Text(c, w).FontSize(12).TextColor(c.Theme().TextMuted)
	}
	switch a.section {
	case "results":
		a.results(c)
	default:
		ui.Column(c).Fill().Center().Children(func() {
			ui.Text(c, "尚未实现")
		})
	}
}

// results is the inspection-results section: the matrix of cases against
// targets. Only the scale of the open workspace is shown so far; the matrix
// itself is still to be built.
func (a *app) results(c *ui.Context) {
	cases := 0
	targets := 0
	if a.ws != nil {
		for _, s := range a.ws.Suites {
			cases += len(s.Cases)
		}
		if a.ws.Cfg != nil {
			targets = len(a.ws.Cfg.Targets)
		}
	}
	ui.Column(c).Fill().Center().Gap(8).Children(func() {
		ui.Textf(c, "%d 条用例 · %d 个目标", cases, targets)
	})
}

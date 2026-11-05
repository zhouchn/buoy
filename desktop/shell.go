package main

import "github.com/egoist/mygo/ui"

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

// view builds one frame of the window: the sidebar on the left, the section it
// chose on the right.
func (a *app) view(c *ui.Context) {
	ui.Row(c).Fill().Children(func() {
		ui.Sidebar(c, &a.section, func() {
			ui.SidebarSection(c, "Buoy", nil, func() {
				for _, it := range sidebarItems {
					ui.SidebarItem(c, it.id, nil, it.label)
				}
			})
		}).Width(200)
		ui.Column(c).Grow(1).Fill().Children(func() {
			a.main(c)
		})
	})
}

// main builds the main area for the section chosen. Sections that have not
// been built yet say so rather than showing an empty panel.
func (a *app) main(c *ui.Context) {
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

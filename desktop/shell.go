package main

import (
	"fmt"
	"path/filepath"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// ---------------------------------------------------------------------------
// User-facing message templates (centralized for future i18n)
// ---------------------------------------------------------------------------

func msgOpenWorkspace() string   { return "打开工作区…" }
func msgRecentLabel() string     { return "最近打开" }
func msgWarningLabel() string    { return "警告" }
func msgMenuFile() string        { return "文件" }
func msgParamSetsButton() string { return "参数集 ▾" }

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
	// 每帧重新取一次 Services：它是窗口级的、可从任意 goroutine 调用的句柄，
	// 后台运行靠它请求重绘。*ui.Context 本身绝不存进 app——它和它的元素只在
	// 构建那一帧内有效。
	a.services = c.Services()
	// 把后台运行这一帧产出的格子折进模型，再构建界面。折叠发生在 UI 线程上，
	// 所以视图读 a.cells 时不会和引擎的 goroutine 撞上。
	a.drainRun()

	// 侧栏始终显示，没有工作区时也一样。整窗换成引导屏会把「连接」也挡在
	// 外面，而那一项按设计就不需要工作区——它是随手连一下的台子，和
	// targets.yaml 无关。需要工作区的几项各自在内容区说明并给出打开入口。
	ui.Row(c).Fill().Children(func() {
		ui.Sidebar(c, &a.section, func() {
			wsLabel := "未打开工作区"
			if a.ws != nil {
				wsLabel = filepath.Base(a.ws.Dir)
			}
			if ui.Button(c.Key("ws-switch"), wsLabel).Clicked() {
				a.pickAndOpen()
			}
			for _, it := range sidebarItems {
				ui.SidebarItem(c, it.id, nil, it.label)
			}
		}).Width(200)
		ui.Column(c).Grow(1).Fill().Children(func() {
			a.toolbar(c)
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
//
// The method reconstructs *a rather than assigning fields one by one.
// Later tasks add workspace-scoped fields to app (cells, selectedSets,
// unlocked, ...); reconstructing the struct zeros every field not carried
// forward, so a forgotten clearing line can never silently let one
// workspace's data bleed into another's view.
func (a *app) openWorkspace(dir string) {
	ws, warnings, err := OpenWorkspace(dir)
	if err != nil {
		// Total failure (e.g. targets.yaml unreadable): enter the interface
		// with the error shown as a warning, not a blank screen.
		ws = &Workspace{Dir: dir}
		warnings = []string{err.Error()}
	}
	if a.api != nil {
		// 切换工作区会取消并取代还在跑的那一轮：它打的是上一个工作区的目标，
		// 界面却已经换了名字，再跑下去只是在为没人看的结果占着连接。取消与
		// 代次推进都在 setWorkspace 里，和 a.ws 的赋值在同一个临界区——
		// 这里曾经写成 `if a.running { a.api.Cancel() }`，而 a.running 是界面
		// 的旗子：取消之后它立刻翻成 false，可那一轮还要把当前步骤走完才收尾，
		// 于是正在收尾的那一轮根本不会被取消，它的报告落在了新工作区上。
		a.api.setWorkspace(ws, dir)
	}
	*a = app{
		ws:       ws,
		section:  a.section,
		warnings: warnings,
		api:      a.api,
		// services 是窗口级的，和 api 一样跨工作区存活；它不是工作区状态。
		services: a.services,
		// mock 是窗口级的草稿（连接台的输入框等），不属于任何工作区。
		mock: a.mock,
	}
}

// toolbar renders the persistent toolbar at the top of the main area. It is
// visible in every sidebar section: testers pick a param set and hit 跑一轮
// without navigating away from whatever section they are looking at.
func (a *app) toolbar(c *ui.Context) {
	ui.Row(c).Gap(8).Children(func() {
		a.paramSetPicker(c)
		a.runBar(c)
	})
}

// paramSetPicker renders the parameter-set multi-select dropdown. When no
// param sets are defined (the common case for workspaces that haven't
// adopted parameterization), nothing renders — the button would open an
// empty menu.
//
// Implementation choice: PopoverMenuButton with Checked items. The
// alternatives were CheckboxGroup (takes too much vertical space for a
// toolbar) and a custom multi-select combo (more code for no extra value).
// PopoverMenuButton gives a compact dropdown whose items show check marks
// for the selected sets, matching the "多选 + 默认全选" requirement with
// the least code.
func (a *app) paramSetPicker(c *ui.Context) {
	if a.ws == nil || len(a.ws.ParamSets) == 0 {
		return
	}
	ui.PopoverMenuButton(c.Key("paramset-picker"), msgParamSetsButton(), func(m *ui.Menu) {
		for _, ps := range a.ws.ParamSets {
			selected := a.isParamSetSelected(ps.ID)
			if m.Item(ps.Name).Checked(selected).Chosen() {
				a.toggleParamSet(ps.ID)
			}
		}
	})
}

// isParamSetSelected reports whether the given param set is selected for the
// next run. The zero-value selectedSets (nil) means all are selected.
func (a *app) isParamSetSelected(id string) bool {
	if len(a.selectedSets) == 0 {
		return true // 零值 = 全选
	}
	return a.selectedSets[id]
}

// toggleParamSet flips the selection state of one parameter set. On the
// first toggle, the map is initialized from "all selected" so that
// deselecting one set selects the rest explicitly.
func (a *app) toggleParamSet(id string) {
	if a.selectedSets == nil {
		// 从全选状态初始化：把每个参数集标记为已选，然后翻转目标。
		a.selectedSets = make(map[string]bool, len(a.ws.ParamSets))
		for _, ps := range a.ws.ParamSets {
			a.selectedSets[ps.ID] = true
		}
	}
	a.selectedSets[id] = !a.selectedSets[id]
}

// main builds the main area for the section chosen. Warnings from workspace
// loading are shown at the top; sections that have not been built yet say so
// rather than showing an empty panel.
func (a *app) main(c *ui.Context) {
	for _, w := range a.warnings {
		ui.Text(c, w).FontSize(12).TextColor(c.Theme().TextMuted)
	}
	// 「连接」不需要工作区；其余五项需要，没有时各自说明并给出打开入口。
	if a.section == "connect" {
		a.mockConnect(c)
		return
	}
	if a.ws == nil {
		a.needWorkspace(c, sectionLabel(a.section))
		return
	}
	switch a.section {
	case "results":
		a.results(c)
	case "history":
		a.mockHistoryView(c)
	case "cases":
		a.mockCasesView(c)
	case "targets":
		a.mockTargetsView(c)
	case "paramsets":
		a.mockParamSetsView(c)
	default:
		a.results(c)
	}
}

// sectionLabel is the sidebar label of a section ID, for messages that name
// the section the user is looking at.
func sectionLabel(id string) string {
	for _, it := range sidebarItems {
		if it.id == id {
			return "「" + it.label + "」"
		}
	}
	return "这一项"
}

// results is the inspection-results section: the matrix of 用例 × 参数集
// against targets. It is the main screen of this tool — the first question a
// tester has is 「哪几格挂了」.
func (a *app) results(c *ui.Context) {
	ui.Column(c).Fill().Gap(8).Children(func() {
		a.matrixView(c)
	})
}

// buildMenu returns the application menu bar. On macOS the File menu sits
// beside the standard App/Edit/Window menus; elsewhere it is the first
// menu. The menu includes "打开工作区" and a "最近打开" submenu, matching
// spec §7.10's requirement that the menu bar provides workspace access even
// when a workspace is already open.
func (a *app) buildMenu() *mygo.Menu {
	recent := a.recentMenuItems()
	return mygo.NewMenu([]*mygo.MenuItem{
		{Role: mygo.RoleAppMenu},
		{Label: msgMenuFile(), Submenu: []*mygo.MenuItem{
			{
				ID:          "open-workspace",
				Label:       msgOpenWorkspace(),
				Accelerator: "CmdOrCtrl+O",
				Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
					a.pickAndOpen()
				},
			},
			{
				ID:      "recent-workspaces",
				Label:   msgRecentLabel(),
				Submenu: recent,
			},
			mygo.Separator(),
			{Role: mygo.RoleClose},
		}},
		{Role: mygo.RoleEditMenu},
		{Role: mygo.RoleWindowMenu},
	})
}

// recentMenuItems builds the submenu items for the "最近打开" menu. Each
// item opens its workspace directory when chosen.
func (a *app) recentMenuItems() []*mygo.MenuItem {
	if a.api == nil {
		return nil
	}
	dirs := a.api.Recent()
	items := make([]*mygo.MenuItem, 0, len(dirs))
	for _, dir := range dirs {
		dir := dir // capture for closure
		items = append(items, &mygo.MenuItem{
			Label: filepath.Base(dir),
			Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
				a.openWorkspace(dir)
			},
		})
	}
	return items
}

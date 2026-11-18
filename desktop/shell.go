package main

import (
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// ---------------------------------------------------------------------------
// User-facing message templates (centralized for future i18n)
// ---------------------------------------------------------------------------

func msgOpenWorkspace() string     { return "打开工作区…" }
func msgWorkspaceLabel() string    { return "工作区" }
func msgConnectScratch() string    { return "随手连一下，和工作区无关" }
func msgRunNeedsWorkspace() string { return "打开工作区后才能跑" }
func msgNoWorkspaceShort() string  { return "未打开" }
func msgRecentLabel() string       { return "最近打开" }
func msgWarningLabel() string      { return "警告" }
func msgMenuFile() string          { return "文件" }
func msgParamSetsButton() string   { return "参数集 ▾" }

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
	// AlignItems(Stretch)：没有它，侧栏按自身内容高度收缩并被竖直居中，
	// 在窗口里浮成一块灰方块。侧栏和内容区都要跟窗口一样高。
	ui.Row(c).Fill().AlignItems(ui.Stretch).Children(func() {
		ui.Column(c).Width(200).FillHeight().Children(func() {
			a.sidebarNav(c)
			a.workspaceBar(c)
		})
		// MinWidth(0)：没有它，内容区按自身最大内容宽度撑开（消息流表格的列
		// 加起来就超过窗口），Grow 便没有剩余空间可分，右边的东西被画到窗口外。
		ui.Column(c).Grow(1).MinWidth(0).FillHeight().Children(func() {
			a.toolbar(c)
			ui.Column(c).Grow(1).MinWidth(0).Padding(16).Children(func() {
				a.main(c)
			})
		})
	})
}

// sidebarNav 是侧栏的六项主导航。
func (a *app) sidebarNav(c *ui.Context) {
	ui.Column(c).Grow(1).Children(func() {
		ui.Sidebar(c, &a.section, func() {
			for _, it := range sidebarItems {
				ui.SidebarItem(c, it.id, nil, it.label)
			}
		}).Width(200).FillHeight()
	})
}

// workspaceBar 钉在侧栏底部，显示当前工作区，点开是最近打开与打开其他。
//
// 放底部而不是顶部：顶部留给六项主导航。做成一行加弹出菜单而不是常驻列表：
// Buoy 同一时刻只有一个工作区（openWorkspace 是替换），常驻列表会暗示可以
// 同时开好几个；而且六个长得一样的行紧挨着上面六个分区项，点错的后果是
// 整个应用换了数据源。
func (a *app) workspaceBar(c *ui.Context) {
	t := c.Theme()
	label := msgNoWorkspaceShort()
	if a.ws != nil {
		label = filepath.Base(a.ws.Dir)
	}
	ui.Divider(c)
	ui.Column(c).PaddingX(10).PaddingY(8).Children(func() {
		ui.Text(c, msgWorkspaceLabel()).FontSize(10).TextColor(t.TextMuted)
		ui.PopoverMenuButton(c.Key("ws-menu"), label, func(m *ui.Menu) {
			if a.api != nil {
				dirs := a.api.Recent()
				for _, dir := range dirs {
					d := dir
					if m.Item(menuLabelForDir(d)).Checked(a.ws != nil && a.ws.Dir == d).Chosen() {
						a.openWorkspace(d)
					}
				}
				if len(dirs) > 0 {
					m.Separator()
				}
			}
			if m.Item(msgOpenWorkspace()).Chosen() {
				a.pickAndOpen()
			}
		})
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
	t := c.Theme()
	// 工具栏要读成一条「栏」：有底色、有下边界、占满宽度。没有这些它就是
	// 一个浮在窗口左上角的孤零零的按钮。
	ui.Row(c).FillWidth().Gap(8).PaddingX(16).PaddingY(10).
		AlignItems(ui.Center).Background(t.Surface).
		Children(func() {
			// 连接页与工作区无关，跑一轮和参数集对它没有意义；没有工作区时
			// 整条运行控件都无从谈起——留着只会是个点了没反应的死按钮。
			if a.section == "connect" {
				ui.Text(c, msgConnectScratch()).FontSize(12).TextColor(t.TextMuted)
				return
			}
			if a.ws == nil {
				ui.Text(c, msgRunNeedsWorkspace()).FontSize(12).TextColor(t.TextMuted)
				return
			}
			a.paramSetPicker(c)
			a.runBar(c)
		})
	ui.Divider(c)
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
	// 「连接」不需要工作区，工作区的警告与它无关，也不该挤在它上面。
	if a.section == "connect" {
		a.mockConnect(c)
		return
	}
	for _, w := range a.warnings {
		ui.Text(c, w).FontSize(12).TextColor(c.Theme().TextMuted)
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

// menuLabelForDir 把一个工作区目录渲染成一行菜单文字。
//
// 完整路径又长又难扫（最近打开的几个往往前半截完全一样），只给文件夹名又在
// 重名时分不清——"Scheduled" 这种名字很容易撞。原生菜单项不支持副标题，所以
// 压成一行：文件夹名 + 父路径的末两级。
func menuLabelForDir(dir string) string {
	base := filepath.Base(dir)
	parent := filepath.Dir(dir)
	if parent == "." || parent == string(filepath.Separator) || parent == "" {
		return base
	}
	parts := strings.Split(filepath.ToSlash(parent), "/")
	// 去掉空段（绝对路径开头的那个）。
	var kept []string
	for _, p := range parts {
		if p != "" {
			kept = append(kept, p)
		}
	}
	if len(kept) == 0 {
		return base
	}
	if len(kept) > 2 {
		kept = kept[len(kept)-2:]
	}
	return base + "  —  " + strings.Join(kept, "/")
}

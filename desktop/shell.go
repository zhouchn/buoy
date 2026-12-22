package main

import (
	"fmt"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/plan"
	"github.com/morn/buoy/desktop/theme"
	"github.com/morn/buoy/desktop/widget"
)

// ---------------------------------------------------------------------------
// User-facing message templates (centralized for future i18n)
// ---------------------------------------------------------------------------

func msgMenuFile() string     { return "文件" }
func msgReload() string       { return "重新载入" }
func msgAllParamSets() string { return "全部" }
func msgSomeParamSets(n int) string {
	return fmt.Sprintf("已选 %d 组", n)
}
func msgPlanLabel() string     { return "计划" }
func msgParamSetLabel() string { return "参数集" }

// view builds one frame of the window: the sidebar, the toolbar and the
// section chosen.
func (a *app) view(c *ui.Context) {
	// 每帧重新取一次 Services：它是窗口级的、可从任意 goroutine 调用的句柄，
	// 后台运行靠它请求重绘。*ui.Context 本身绝不存进 app——它和它的元素只在
	// 构建那一帧内有效。
	a.services = c.Services()
	// 主题先装：SetTheme 只对它之后创建的控件生效，而这一行之后创建的就是
	// 整个窗口。tok 留在 a 上，供本帧其余方法读字阶与语义色。
	a.tok = theme.Apply(c)
	// 把后台运行这一帧产出的格子折进模型，再构建界面。折叠发生在 UI 线程上，
	// 所以视图读 a.cells 时不会和引擎的 goroutine 撞上。
	a.drainRun()
	a.drainHealth()
	a.drainProbe()
	// 连接页的会话在各自的 goroutine 里收发；它们报的事在这里折进界面。
	// invalidate 每帧存一份：会话从后台调它，不能去读这里正在改写的
	// a.services。
	a.conn.ensure()
	inv := a.services.Invalidate
	a.conn.rt.invalidate.Store(&inv)
	a.drainConn()
	// 进入矩阵的那一帧自动巡检一次（spec §5.7）。
	if a.section == "reports" && a.shownSection != "reports" {
		a.autoHealthCheck(time.Now())
	}
	a.shownSection = a.section
	// 连接页的保存的连接跟着数据目录走：打开了数据目录就从它的
	// connections.yaml 读，侧栏和内容区读到的是同一份。
	a.mock.ensure()
	a.conn.ensure()
	a.attachConnStore()

	// AlignItems(Stretch)：没有它，侧栏按自身内容高度收缩并被竖直居中，
	// 在窗口里浮成一块灰方块。侧栏和内容区都要跟窗口一样高。
	ui.Row(c).Fill().AlignItems(ui.Stretch).Children(func() {
		content := func() {
			// MinWidth(0)：没有它，内容区按自身最大内容宽度撑开（消息流表格的
			// 列加起来就超过窗口），Grow 便没有剩余空间可分，右边的东西被画到
			// 窗口外。
			ui.Column(c).Grow(1).MinWidth(0).FillHeight().Children(func() {
				a.toolbar(c)
				// 抽屉在内边距外面：贴着窗口右缘和底边，是窗口的一侧，不是内容
				// 里的一张卡片（spec §4.2）。
				ui.Row(c).Grow(1).MinHeight(0).FillWidth().AlignItems(ui.Stretch).Children(func() {
					ui.Column(c).Grow(1).MinWidth(0).Padding(16).Children(func() {
						a.main(c)
					})
					if a.section == "reports" {
						a.envDrawer(c)
					}
				})
			})
		}
		if a.sidebarHidden {
			content()
		} else {
			// 侧栏和内容区之间是一条可拖动的分隔线（ui.Split）。拖完之后在
			// 这里夹回范围内：Split 自己只管不让分隔线出窗口。
			a.sidebarWidth = a.sidebarW()
			ui.Split(c, &a.sidebarWidth, func() {
				// 整列一个底色，取 Chrome：侧栏是上下两个 ui.Sidebar 加中间
				// 一条分隔线、顶上一条空带，不给整列铺底的话，空带和分隔线
				// 那一截是另一个色，整列读成拼起来的几块。
				//
				// 不能用 Surface（上一版就是）：那是控件的面，侧栏底部的运行
				// 控件和它同色，等于不存在。也不能用 Panel：那是内容卡片的
				// 面，侧栏不是内容。
				ui.Column(c).Fill().Background(a.t().Chrome).Children(func() {
					a.windowControlsBand(c)
					a.sidebarNav(c)
					ui.Divider(c)
					a.sectionList(c)
				})
			}, content).Fill()
			a.sidebarWidth = a.sidebarW()
		}
		// 显示/隐藏侧栏的按钮不属于侧栏也不属于工具栏，它钉在窗口上：非全屏
		// 时紧挨在红绿灯右边，全屏时在左上角。侧栏开着关着它都在同一个位置，
		// 手不用去找。两边各自给它让出地方（windowControlsBand、toolbar）。
		a.sidebarToggle(c)
	})
	a.deleteAskDialog(c)
	a.noticeDialogView(c)
}

// card gives an element the look of a block laid on the page: 卡片的面、
// 圆角，再加一条发丝边。
//
// 那条边不是装饰：亮色里卡片比页面只亮 1.4 个 L*（卡片要浮在纸上，而纸本身
// 已经接近白，再亮没有余量），边界是靠这条线读出来的，不是靠底色。上一版
// 没有边、卡片又比页面深 3 个 L*，于是横幅、卡片、徽章在页面上糊成一块。
//
// 它在这里而不是在 theme 包：theme 只回答「卡片是什么颜色」，「卡片长什么
// 样」是界面的事。
func (a *app) card(c *ui.Context, e ui.Element) ui.Element {
	return e.Background(a.t().Panel).Radius(c.Theme().Radius).Border(1, c.Theme().Border)
}

// segmented is a segmented control in the app's look: a sunken track, the
// chosen segment raised out of it in the control face, its text full
// strength and the others muted.
//
// 不用 ui.Segmented 的样子：它的轨道是控件面色（白）、选中段是按下色（浅灰），
// 两者在这套配色里只差几个色阶，「MQTT 3.1.1 | MQTT 5」看不出选的是哪个。
// 方向也反了——选中的应该浮起来，不是陷下去。
func (a *app) segmented(c *ui.Context, selected *int, labels ...string) ui.Element {
	t := c.Theme()
	parts := ui.SegmentedBase(c, selected, len(labels))
	tok := a.t()
	track := parts.Track.Padding(2).Gap(2).Radius(t.Radius).Background(tok.Fill.Well)
	track.Children(func() {
		for i, label := range labels {
			seg := parts.Segment(i).PaddingX(tok.Control.Segment.X).PaddingY(tok.Control.Segment.Y).Radius(tok.Radius.Inner)
			on := i == *selected
			switch {
			case on:
				seg.Background(t.Surface).Shadow(0, 1, 2, 0, ui.RGBA(0, 0, 0, 0.14))
			case seg.Hovered():
				seg.Background(tok.Fill.Hover)
			}
			seg.Children(func() {
				txt := ui.Text(c, label).SingleLine()
				if !on {
					txt.TextColor(t.TextMuted)
				}
			})
		}
	})
	return track
}

// windowControlsBand 是侧栏最上面那条空带，让开窗口按钮（macOS 的红绿灯）
// 和钉在它们右边的显示/隐藏侧栏按钮。
//
// 标题栏藏起来之后（见 windowOptions）窗口按钮浮在内容上，不让开就压住侧栏
// 第一项：看不全，也点不着。高度取 togglePlace：非全屏时就是标题栏的高度，
// 全屏时窗口按钮没了，但侧栏按钮还在左上角，要给它留出一行。
//
// 这条带子拖得动窗口：标题栏没了，不给一块可拖的地方，这个窗口就只能靠边缘
// 移动。
func (a *app) windowControlsBand(c *ui.Context) {
	ui.Row(c).FillWidth().Height(togglePlace(c).band).DragWindow()
}

// reload reads the library from the data directory again, replacing what is
// loaded. A library that partially fails to load (bad suite files, bad
// paramsets or plans file) still enters the interface with warnings; the
// user is never blocked behind an error dialog.
//
// The method reconstructs *a rather than assigning fields one by one:
// reconstructing the struct zeros every field not carried forward, so a
// forgotten clearing line can never let results computed against the old
// files bleed into the view of the new ones.
func (a *app) reload() {
	// 每次载入都走一遍：搬过之后新目录有数据，再走就什么都不做。
	dir, notes := config.OpenDataDir()
	notice, err := a.migrateOnStart(dir)
	var lib *Library
	var warnings []string
	if err == nil {
		lib, warnings, err = LoadLibrary(dir)
	}
	if err != nil {
		// Total failure (e.g. environments.yaml unreadable): enter the interface
		// with the error shown as a warning, not a blank screen.
		// 什么都没载入：每一份文件都当「读不出来」，哪一页都不许写——拿空
		// 内容去存，会盖掉还没转换的旧文件（review Critical）。
		lib = &Library{Dir: dir, ParamSetsErr: err, PlansErr: err, WorkbenchErr: err}
		warnings = []string{err.Error()}
	}
	warnings = append(notes, warnings...)
	if a.api != nil {
		// 重新载入会取消并取代还在跑的那一轮：它打的是旧文件里的环境与用例，
		// 界面却已经换成了新的。取消与代次推进都在 setLibrary 里，和 a.lib
		// 的赋值在同一个临界区——不能写成 `if a.running { a.api.Cancel() }`：
		// a.running 是界面的旗子，取消之后它立刻翻成 false，可那一轮还要把
		// 当前步骤走完才收尾，它的报告会落在新载入的数据上。
		a.api.setLibrary(lib)
	}
	// 还在拨号的巡检问的是旧文件里的环境：停掉，不让它们堵在旧通道上。
	a.stopHealthChecks()
	// connections.yaml 上次读不出来：重新载入就是人修好了文件来看的，再读一次
	// （attachConnStore 只在目录变了时读）。
	if a.conn.loadErr != "" {
		a.conn.reread = true
	}
	*a = app{
		lib:      lib,
		section:  a.section,
		warnings: warnings,
		api:      a.api,
		// services 是窗口级的，和 api 一样跨载入存活。
		services: a.services,
		// mock 是窗口级的草稿（连接台的输入框等），不属于载入的数据。
		mock: a.mock,
		conn: a.conn,
		// tok 是本帧的视觉决定，窗口级的；reload 可能在帧中途被调用，
		// 丢掉它会让这一帧剩下的部分退回默认字阶。
		tok: a.tok,
		// 选中的计划与参数集是按 ID 记的选择，不是结论：改完 plans.yaml
		// 重新载入的人要的是接着跑同一个计划。ID 若已不存在，FindPlan 退回
		// 「全部」，runParamSets 只认还在的参数集。
		selectedPlan: a.selectedPlan,
		// 看的是结果还是参数，是人选的视图，不是载入的数据。
		matrixMode:   a.matrixMode,
		selectedSets: a.selectedSets,
		paramSetSel:  a.paramSetSel,
		// 侧栏藏没藏、多宽，是窗口的样子，不是载入的数据。
		sidebarHidden: a.sidebarHidden,
		sidebarWidth:  a.sidebarWidth,
		// unlocked 刻意不带过去：受保护环境的解锁不持久化，重新载入之后
		// 环境可能已经换了内容，旧的解锁不该替新的环境作数。
	}
	if notice != nil {
		a.notice = *notice
	}
}

func msgReloadDiscards() string { return "重新载入会丢掉还没保存的修改" }

// requestReload is ⌘R: reload, after a yes when the drawer or the 参数 view
// holds edits not saved — reload rebuilds both from the files.
func (a *app) requestReload() {
	if a.drawerDirty() || a.paramSets.typing() {
		a.askConfirm(msgReloadDiscards(), "", msgDiscard(), a.reload)
		return
	}
	a.reload()
}

// toolbar is the row at the very top of the content, level with the window
// controls: the title of the page on the left and, on 报告, the run controls
// on the right. It is outside every page's scroll, so whatever the page
// scrolls to, this row stays where it is and still says where you are —
// the way Claude's window keeps its header.
//
// 高度就是红绿灯那一行（togglePlace 的 band），和侧栏顶上那条空带一样高：
// 标题、按钮和红绿灯竖直中心对齐，读成同一行；侧栏和内容区的第一行也从
// 同一个高度开始。原先这一行按按钮的内边距自己长高，标题却画在各页的滚动区
// 里，一滚就走了，顶上只剩一条什么都不写的拖动带。
//
// 运行控件——计划、参数集、跑一轮——只在报告页〔2026-11-24 使用者决定〕：
// 选范围、跑、看矩阵是同一件事，矩阵也按这里选的计划画行列。别的页是来改
// 配置的，顶上再挂一个「参数集 全部」会和侧栏里选中的那个打架。它们靠右，
// 左边留给标题：标题是每页都有的，按钮只有这一页有。
//
// 没有自己的底色、不加分隔线：Claude、邮件这类窗口顶上都是内容区的延续，
// 一条底色加一条线就是把藏掉的标题栏又画了回来。它拖得动窗口：和侧栏那条
// 空带一起，是标题栏消失后仅有的可拖区域。
func (a *app) toolbar(c *ui.Context) {
	ui.Row(c).FillWidth().Height(togglePlace(c).band).Shrink(0).Gap(8).PaddingX(16).
		AlignItems(ui.Center).DragWindow().
		Children(func() {
			// 侧栏藏起来以后，窗口按钮和侧栏按钮都浮在这一行左端，让开它们。
			if a.sidebarHidden {
				ui.Row(c).Width(togglePlace(c).clear - 16).Shrink(0)
			}
			// 矩阵页（载入了数据时）不画标题：§5.1 的工具栏从「计划 ▾」开始，
			// 原来标题写的「本次运行 · 冒烟」由「看哪一份」和「计划」两个按钮各说
			// 一半，留着标题就是同一句话说两遍，还挤掉运行控件的位置。
			if a.section != "reports" || a.lib == nil {
				a.pageHeading(c)
			}
			// 还没载入数据时无从谈起——留着只会是个点了没反应的死按钮。
			if a.section != "reports" || a.lib == nil {
				return
			}
			a.planPicker(c)
			a.paramSetPicker(c)
			widget.Segmented(c.Key("matrix-mode"), a.t(), &a.matrixMode, msgViewResults(), msgViewParams())
			ui.Spacer(c)
			a.reportPicker(c)
			// 巡检只连不发，和「跑一轮」分开：它回答的是连接层（spec §5.1）。
			label := msgHealthCheck()
			if a.anyChecking() {
				label = msgChecking()
			}
			if widget.Button(c.Key("health-check"), a.t(), label).Disabled(a.anyChecking()).Clicked() {
				a.startHealthCheck(a.allEnvIDs(), time.Now())
			}
			a.runBar(c)
		})
}

// pageTitle is what the page is showing: the connection, case, parameter
// set, plan or report chosen in the sidebar, or the section's own name when
// nothing is.
func (a *app) pageTitle() string {
	switch a.section {
	case "connect":
		a.conn.ensure()
		return a.conn.title(a.conn.cur().id)
	case "cases":
		a.mock.ensure()
		if mc, ok := mockFindCase(a.mock.caseSel); ok {
			return mc.Name
		}
		return sectionLabel("cases")
	}
	return sectionLabel(a.section)
}

// pageHeading draws pageTitle in the toolbar. 它会被挤：窗口窄、报告页右边
// 又有一排运行控件时，标题先省略，按钮不让。
//
// 连接页的标题点了能改名（connTitle），只在表单那一屏：连上以后那一屏
// 是消息流，改名不是那时要做的事，侧栏里照样能改。报告页标题旁跟着这份
// 报告的状态（运行中、已取消……），说的是同一件事。
func (a *app) pageHeading(c *ui.Context) {
	if a.section == "connect" {
		a.conn.ensure()
	}
	if a.section == "connect" && !a.conn.cur().showsSession() {
		a.connTitle(c)
		return
	}
	ui.Text(c, a.pageTitle()).FontSize(a.t().Text.Title).Bold().SingleLine().Shrink(1).MinWidth(0)
}

// sectionLabel is the sidebar's name for section id.
func sectionLabel(id string) string {
	for _, it := range sidebarItems {
		if it.id == id {
			return it.label
		}
	}
	return ""
}

// planPicker is the single-select plan dropdown. 全部 is always there, so the
// picker never opens empty and a library without plans.yaml still runs.
//
// 运行中不许换计划：矩阵按选中的计划画行列，换了它，正在点亮的格子就会
// 落在另一张表的形状里——有的消失，有的变成待跑。
func (a *app) planPicker(c *ui.Context) {
	t := c.Theme()
	current, _ := a.lib.FindPlan(a.selectedPlan)
	ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
		ui.Text(c, msgPlanLabel()).FontSize(a.t().Text.Meta).TextColor(t.TextMuted)
		if a.running {
			ui.Text(c, current.Label()).SingleLine()
			return
		}
		var entries []widget.MenuItem
		for _, p := range a.lib.PlanList() {
			entries = append(entries, widget.MenuItem{Key: p.ID, Label: p.Label(),
				Checked: p.ID == current.ID, Do: func() { a.selectPlan(p.ID) }})
		}
		entries = append(entries, widget.MenuItem{Key: "save-pick", Label: msgSavePickAsPlan(), SepAbove: true,
			Disabled: !a.canSavePick(), Do: a.savePickAsPlan})
		widget.Dropdown(c, a.t(), &a.dropdownState, "plan-picker", current.Label(), entries)
	})
}

// selectPlan makes id the plan the next run covers and the matrix shows.
//
// 换了计划就清掉 ⌘ 多选：选中的行列可能不在新的范围里，留着它们会被存进
// 一个看不见它们的计划。
func (a *app) selectPlan(id string) {
	if a.selectedPlan != id {
		a.pick = planPick{}
	}
	a.selectedPlan = id
}

// currentPlan is the plan selected, or 全部 when the selection no longer
// exists (plans.yaml was edited and reloaded).
func (a *app) currentPlan() plan.Plan {
	if a.lib == nil {
		return plan.All()
	}
	p, _ := a.lib.FindPlan(a.selectedPlan)
	return p
}

// paramSetPicker renders the parameter-set multi-select dropdown. When no
// param sets are defined (the common case before parameterization is
// adopted), nothing renders — the button would open an empty menu.
//
// 一个下拉框（dropdown），选中的参数集带勾，点一项就切换它：满足「多选 +
// 默认全选」，又不像一排复选框那样占工具栏的高度。
func (a *app) paramSetPicker(c *ui.Context) {
	if a.lib == nil || len(a.lib.ParamSets) == 0 {
		return
	}
	t := c.Theme()
	ui.Text(c, msgParamSetLabel()).FontSize(a.t().Text.Meta).TextColor(t.TextMuted)
	var entries []widget.MenuItem
	for _, ps := range a.lib.ParamSets {
		// 用 paramSetLabel 不用 Name：没起名字的参数集在菜单里会是空白一项。
		entries = append(entries, widget.MenuItem{Key: ps.ID, Label: paramSetLabel(ps),
			Checked: a.isParamSetSelected(ps.ID), Do: func() { a.toggleParamSet(ps.ID) }})
	}
	if a.paramSetsWritable() {
		entries = append(entries, widget.MenuItem{Key: "new", Label: msgNewParamSet(), SepAbove: true, Do: a.newLensSet})
	}
	widget.Dropdown(c, a.t(), &a.dropdownState, "paramset-picker", a.paramSetSummary(), entries)
}

// paramSetSummary is what the param-set button says: which sets the next run
// covers, so the toolbar reads 「计划 冒烟 · 参数集 全部」 without opening
// either menu. 按钮前面已经有「参数集」标签，按钮里再写一遍只是重复。
func (a *app) paramSetSummary() string {
	sets, _ := a.runParamSets()
	if len(sets) == len(a.lib.ParamSets) {
		return msgAllParamSets()
	}
	return msgSomeParamSets(len(sets))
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
		// 从全选状态初始化：把每个参数集标记为已选，然后翻转环境。
		a.selectedSets = make(map[string]bool, len(a.lib.ParamSets))
		for _, ps := range a.lib.ParamSets {
			a.selectedSets[ps.ID] = true
		}
	}
	a.selectedSets[id] = !a.selectedSets[id]
}

// main builds the main area for the section chosen. Warnings from loading
// the library are shown at the top.
func (a *app) main(c *ui.Context) {
	// 「连接」不读载入的数据，载入的警告与它无关，也不该挤在它上面。
	if a.section == "connect" {
		a.connectPage(c)
		return
	}
	// 载入警告自成一块，和下面的页标题隔开：原先一行行直接贴在标题上方，
	// 读起来像标题的一部分。
	if len(a.warnings) > 0 {
		ui.Column(c).Gap(2).Margin(0, 0, 12, 0).Children(func() {
			for _, w := range a.warnings {
				ui.Text(c, w).FontSize(a.t().Text.Meta).TextColor(c.Theme().TextMuted)
			}
		})
	}
	switch a.section {
	case "reports":
		a.reportSection(c)
	case "cases":
		a.mockCasesView(c)
	case "catalog":
		a.catalogPage(c)
	default:
		a.reportSection(c)
	}
}

// reportSection is the 报告 section: one report at a time, as the matrix of
// 用例 × 参数集 against targets. It is the main screen of this tool — the
// first question a tester has is 「哪几格挂了」.
//
// 它原本是两项：「巡检结果」画内存里这一轮，「历史报告」画磁盘上的旧报告。
// 那是把存储实现摆进了导航。用户的问题从来是「这一轮怎么样」和「上周那轮
// 怎么样」，同一个问题换个时间点；两项意味着同一张矩阵永远有两条代码路径，
// 而旧的「历史报告」页里写着的正是「接真实存档后复用巡检结果那一屏」。
// 合成一项之后「看哪一份」是侧栏下半部分的列表，见 reportList。
func (a *app) reportSection(c *ui.Context) {
	ui.Column(c).Fill().MinWidth(0).Gap(8).Children(func() {
		a.matrixView(c)
	})
}

// buildMenu returns the application menu bar. 文件 holds 重新载入: the
// library is files on disk, and someone who edited them in an editor needs a
// way to see the edit without restarting the app.
func (a *app) buildMenu() *mygo.Menu {
	return mygo.NewMenu([]*mygo.MenuItem{
		{Role: mygo.RoleAppMenu},
		{Label: msgMenuFile(), Submenu: []*mygo.MenuItem{
			{
				ID:          "reload",
				Label:       msgReload(),
				Accelerator: "CmdOrCtrl+R",
				// Update 而不是直接调：它在主线程上改模型并要一帧新的，
				// 菜单这次点击不会和正在构建的那一帧抢 *a。
				Click: func(_ *mygo.MenuItem, w *mygo.Window) {
					if w == nil {
						a.requestReload()
						return
					}
					w.Update(a.requestReload)
				},
			},
			mygo.Separator(),
			{Role: mygo.RoleClose},
		}},
		{Role: mygo.RoleEditMenu},
		{Label: msgMenuView(), Submenu: []*mygo.MenuItem{
			{
				ID:          "toggle-sidebar",
				Label:       msgHideSidebar() + " / " + msgShowSidebar(),
				Accelerator: "Ctrl+Cmd+S",
				Click: func(_ *mygo.MenuItem, w *mygo.Window) {
					if w == nil {
						a.toggleSidebar()
						return
					}
					w.Update(a.toggleSidebar)
				},
			},
		}},
		{Role: mygo.RoleWindowMenu},
	})
}

package main

import (
	"github.com/egoist/mygo/ui"
)

// ---------------------------------------------------------------------------
// 侧栏：上半是导航，下半是当前这一页的列表。
//
// 下半部分放什么由当前页决定：工作台是会话与保存的连接，矩阵是计划与最近
// 运行。固定
// 放某一种列表（比如最近的报告）等于宣布那一类对象是这个应用的核心，而
// 测试人员和开发人员的核心对象不同——跟着页面走，谁都不被冷落。
//
// 各页原本在内容区里的「左列表」搬到了这里，内容区整块留给详情：不是
// 「侧栏 + 列表栏 + 详情」三栏，而是两栏。
// ---------------------------------------------------------------------------

func msgHideSidebar() string { return "隐藏侧栏" }
func msgShowSidebar() string { return "显示侧栏" }
func msgMenuView() string    { return "显示" }

// The sidebar's width is the user's: they drag the divider between it and
// the content, and the width is remembered across launches (see prefs.go).
// It stays between minSidebarWidth and maxSidebarWidth.
//
// 下限不能交给 ui.Split：它只保证分隔线离窗口边缘 40，侧栏被拖到 40 宽时
// 列表里的名字全被截没了。下半部分的列表要放名字和时间，160 是还读得出
// 「11-17 14:02 · 全部」的宽度；上限防的是侧栏吃掉内容区。
const (
	defaultSidebarWidth float32 = 200
	minSidebarWidth     float32 = 160
	maxSidebarWidth     float32 = 360
)

// clampSidebar keeps a width in range. Zero — never set, or nothing
// remembered — is the default.
func clampSidebar(w float32) float32 {
	switch {
	case w == 0:
		return defaultSidebarWidth
	case w < minSidebarWidth:
		return minSidebarWidth
	case w > maxSidebarWidth:
		return maxSidebarWidth
	}
	return w
}

// sidebarW is the sidebar's width this frame.
func (a *app) sidebarW() float32 { return clampSidebar(a.sidebarWidth) }

// sidebarItem is one row of the sidebar's navigation: the section ID it
// chooses and the label the user reads.
type sidebarItem struct {
	id    string
	label string
}

// sidebarItems are the main sections (spec 2026-11-25 主界面改版 §4.1，
// 使用者决定)：两个主角——矩阵、工作台——和它们共用的素材「用例」。环境、
// 参数集、计划挂在矩阵底下（列头抽屉、参数视图、计划列表），不再和主角平级。
//
// 内部 ID 不改：reports 就是矩阵、connect 就是工作台。ID 不给人看，改名只改
// 显示的字。
var sidebarItems = []sidebarItem{
	{"reports", "矩阵"},
	{"connect", "工作台"},
	{"cases", "用例"},
}

// sidebarNav is the upper half: the three sections. It is as tall as its
// items and does not scroll — the lower half takes whatever is left.
func (a *app) sidebarNav(c *ui.Context) {
	// ui.Sidebar 自己铺 Surface（控件的面）；侧栏是窗口的家具，不是控件，
	// 底色跟外面那一列一致取 Chrome，否则这半截会比上下两头亮一档。
	ui.Sidebar(c, &a.section, func() {
		for _, it := range sidebarItems {
			ui.SidebarItem(c, it.id, nil, it.label)
		}
	}).FillWidth().Background(a.t().Chrome)
}

// sectionList is the lower half: the list of the section shown. It grows to
// the bottom of the window and scrolls on its own.
//
// 每一项都用一个 ui.Sidebar 画：和上半部分同一种外观、同一套键盘操作（上下
// 键选、打首字母跳），读者不必学第二种列表。
func (a *app) sectionList(c *ui.Context) {
	ui.Column(c).Grow(1).MinHeight(0).Children(func() {
		switch a.section {
		case "connect":
			a.mockConnList(c)
		case "cases":
			a.mockCaseList(c)
		case "reports":
			a.matrixList(c)
		}
	})
}

// listSidebar draws one section list bound to *sel, whose groups fn builds
// with listGroup.
func (a *app) listSidebar(c *ui.Context, sel *string, fn func()) {
	a.listGroups = 0
	ui.Sidebar(c, sel, fn).FillWidth().Grow(1).Background(a.t().Chrome)
}

// listGroup draws one titled group of a section list holding the items fn
// builds. With newLabel it puts a + at the right end of the title, labeled
// newLabel, and returns true in the frame it is clicked.
//
// 新建放在组标题上，不放成列表末尾的一项：
//   - 它是动作不是条目。放在列表里，上下键会停在它上面，打「新」会跳到它，
//     选中以后还得把选中改回去；
//   - 列表一长它就沉到底，要滚下去才找得到；
//   - 标题是一组的标题（环境按地区分组、用例按文件分组），+ 在哪一组上就是
//     在哪一组里新建，比一个笼统的「新建环境…」多说一件事。
//
// newLabel 为空就没有 +：报告是跑出来的不是建出来的。
//
// 标题行自己画，不用 ui.SidebarSection：它的标题行右边没有放控件的地方。这里
// 照着它的样子画（字号、字重、颜色、内边距、组间距），没用上的只有它的折叠
// ——这里本来每组都是常开的。
func (a *app) listGroup(c *ui.Context, title, newLabel string, fn func()) bool {
	t := c.Theme()
	clicked := false
	g := ui.Column(c).Gap(t.Space(0.5)).Shrink(0)
	if a.listGroups > 0 {
		g.Margin(t.Space(3), 0, 0, 0)
	}
	a.listGroups++
	g.Children(func() {
		// 右内边距比 SidebarSection 的小：+ 的方块自己带留白，再加一层它就
		// 离侧栏右缘太远，和下面各项右端的徽标、圆点对不齐。
		ui.Row(c).AlignItems(ui.Center).Padding(t.Space(1), t.Space(0.5), t.Space(1), t.Space(2)).Shrink(0).Children(func() {
			ui.Text(c, title).FontSize(t.FontSize - 1).FontWeight(600).TextColor(t.TextMuted).Grow(1).SingleLine()
			if newLabel == "" {
				return
			}
			b := ui.ButtonBase(c.Key("new:"+title)).Size(groupAddSize, groupAddSize).Radius(t.Radius).
				Label(newLabel).Tooltip(newLabel).Shrink(0)
			// 悬停反馈同侧栏开关：正文色压一层薄的，不用带强调色的 Selection。
			if b.Hovered() {
				b.Background(t.Text.Alpha(0.08))
			}
			b.Children(func() {
				ui.Icon(c, plusIcon).Size(groupAddIcon, groupAddIcon).TextColor(t.TextMuted)
			})
			clicked = b.Clicked()
		})
		fn()
	})
	return clicked
}

// The + on a group's title is a square a little taller than the title's
// text, so it is a real hit target without making the title row taller than
// an item.
const (
	groupAddSize float32 = 20
	groupAddIcon float32 = 14
)

// plusIcon is the + on a group's title. Parsed once, not in the view.
var plusIcon = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16" width="16" height="16">
<path d="M8 3v10M3 8h10" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round"/>
</svg>`))

// The sidebar toggle is a square that fills the 28-point title bar on either
// side of a hair's margin, so it is still a real hit target beside the window
// controls. toggleIcon is the glyph inside it: left to itself, ui.Icon is only
// as tall as the font size, which reads as a small mark floating in the
// button.
const (
	toggleSize float32 = 26
	toggleIcon float32 = 18
	// toggleGap is the room between the window controls and the toggle, and
	// between the window's edges and the toggle in full screen.
	toggleGap float32 = 8
)

// toggleSpot is where the sidebar toggle sits and what it takes from the
// layout around it.
type toggleSpot struct {
	x, y float32
	// band is how tall the sidebar's top band must be to hold it.
	band float32
	// clear is how far from the window's left edge the toolbar's first
	// control must start while the sidebar is hidden.
	clear float32
}

// togglePlace says where the sidebar toggle goes, like Claude's: beside the
// window controls in a window, at the top left corner in full screen, where
// c.TitleBar() is zero because the controls hide.
func togglePlace(c *ui.Context) toggleSpot {
	bar := c.TitleBar()
	if bar.Height > 0 {
		return toggleSpot{
			x:     bar.Left + toggleGap,
			y:     (bar.Height - toggleSize) / 2,
			band:  bar.Height,
			clear: bar.Left + toggleGap + toggleSize + toggleGap,
		}
	}
	return toggleSpot{
		x:     toggleGap,
		y:     toggleGap,
		band:  toggleGap + toggleSize + toggleGap,
		clear: toggleGap + toggleSize + toggleGap,
	}
}

// sidebarToggle is the button that hides and shows the sidebar. It is pinned
// to the window (see togglePlace), not laid out in the sidebar or the
// toolbar, so it stays put whichever way the sidebar is.
func (a *app) sidebarToggle(c *ui.Context) {
	label := msgHideSidebar()
	if a.sidebarHidden {
		label = msgShowSidebar()
	}
	p := togglePlace(c)
	t := c.Theme()
	b := ui.ButtonBase(c.Key("sidebar-toggle")).Absolute().Left(p.x).Top(p.y).
		Size(toggleSize, toggleSize).Radius(t.Radius).
		Label(label).Tooltip(label)
	// ButtonBase 没有自己的样子：悬停时给一层底色，否则它是一个点上去没有
	// 任何反馈的图标。
	// 用正文色压一层薄的，而不是 Selection：Selection 带着强调色，在
	// 一个只是被指着的图标上读成「已选中」。正文色的薄层在侧栏和工具栏两种
	// 底色上都看得出来，且两种主题下都对。
	if b.Hovered() {
		b.Background(t.Text.Alpha(0.08))
	}
	b.Children(func() {
		ui.Icon(c, sidebarIcon).Size(toggleIcon, toggleIcon).TextColor(t.TextMuted)
	})
	if b.Clicked() {
		a.toggleSidebar()
	}
}

// toggleSidebar hides the sidebar, or shows it again.
func (a *app) toggleSidebar() {
	a.sidebarHidden = !a.sidebarHidden
}

// sidebarIcon is the usual 「窗口左边一条竖栏」 glyph. Parsed once, not in the
// view.
var sidebarIcon = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16" width="16" height="16">
<rect x="1.5" y="2.5" width="13" height="11" rx="2" fill="none" stroke="currentColor" stroke-width="1.2"/>
<line x1="6" y1="2.5" x2="6" y2="13.5" stroke="currentColor" stroke-width="1.2"/>
</svg>`))

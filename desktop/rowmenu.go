package main

import (
	"github.com/egoist/mygo/ui"
)

// ---------------------------------------------------------------------------
// 侧栏一行的菜单：悬停时出现的「⋯」和右键打开的是同一份菜单，开在「⋯」下面、
// 右边对齐、往左长，整个落在侧栏里。工作台的连接列表和侧栏的计划列表共用这一份——
// 原先它写在连接页里，第二处要再抄一遍，第三处还会再抄。
// ---------------------------------------------------------------------------

// rowMenu is which row's menu shows and where its highlight is.
type rowMenu struct {
	// owner is the row whose menu shows, by ID, "" for none. 菜单开没开记在
	// 这里而不是交给悬停：指针移进菜单时那一行已经不算被悬停了，按悬停画
	// 「⋯」，菜单就跟着它一起没了。
	owner string
	// hi is the item highlighted, by place, -1 for none: what Enter
	// chooses, and where Up and Down move from. pointer is the item the
	// pointer was last on, -1 for none; focused is set once the menu took
	// the focus.
	hi, pointer int
	focused     bool
}

// open shows row id's menu, nothing highlighted yet.
func (m *rowMenu) open(id string) { *m = rowMenu{owner: id, hi: -1, pointer: -1} }

// close closes the menu that shows.
func (m *rowMenu) close() { m.owner = "" }

// toggle opens row id's menu, or closes it when it shows.
func (m *rowMenu) toggle(id string) {
	if m.owner == id {
		m.close()
	} else {
		m.open(id)
	}
}

// menuEntry is one item of a row's menu. A danger item (删除) is set apart
// by a line above it and drawn in the danger color: it cannot be undone.
type menuEntry struct {
	key, label string
	danger     bool
	do         func()
}

// moreButton is a row's 「⋯」, labeled label, while the pointer is on the row
// or its menu shows. A click toggles the menu.
//
// 按钮 20 高、一行字只有 15 来高：按钮按自己的高度参与布局，悬停到哪行哪行
// 就被撑高几像素，指针往下划，列表就跟着一行一行地跳。上下各收回 3，让它在
// 布局里不比字高，画出来照旧是 20 的点击区。
func (a *app) moreButton(c *ui.Context, m *rowMenu, id, key, label string) ui.Element {
	t := c.Theme()
	open := m.owner == id
	more := ui.ButtonBase(c.Key(key)).Size(20, 20).MarginY(-3).
		Radius(t.Radius).Shrink(0).Center().Label(label).
		Role(ui.RoleMenuButton).Expanded(open)
	if more.Hovered() || open {
		more.Background(t.Text.Alpha(0.08))
	}
	more.Children(func() { ui.Icon(c, moreIcon).Size(14, 14).TextColor(t.TextMuted) })
	if more.Clicked() {
		m.toggle(id)
	}
	return more
}

// rowMenuPopover draws row id's menu while it shows, below anchor (the
// row's 「⋯」), and runs the item chosen. keyPrefix keeps its rows' keys
// apart from other menus'; title is what a screen reader calls the menu.
//
// 不用 PopoverMenuButton / PopoverMenu：前者把菜单左边对齐按钮左边往右展开，
// 按钮在侧栏最右，菜单一大半盖到内容区上；后者开在右击的那一点，同样往右长。
// 两者都没有改方向的参数，只能自己挂一个 Popover。右击也开在「⋯」下面：
// 同一份菜单，不该因为怎么打开的就换个地方出现。
func (a *app) rowMenuPopover(c *ui.Context, m *rowMenu, id, keyPrefix, title string, entries []menuEntry, anchor ui.Element) {
	t := c.Theme()
	open := m.owner == id
	if !open || len(entries) == 0 {
		return
	}
	last := len(entries) - 1
	if m.hi > last {
		m.hi = last
	}

	var pick func()
	var hiRow ui.Element
	panel := ui.Popover(c, anchor, &open, func() {
		ui.Column(c).Gap(1).FillWidth().Children(func() {
			rows := make([]ui.Element, len(entries))
			hovered := -1
			for i, e := range entries {
				if e.danger && i > 0 {
					// 和别的隔开：它收不回来。
					ui.Column(c).Height(1).MarginY(4).MarginX(8).Background(t.Border).Shrink(0)
				}
				row := ui.ButtonBase(c.Key(keyPrefix + e.key)).FillWidth().Justify(ui.Start).
					PaddingX(8).PaddingY(6).Radius(t.Radius).Label(e.label).Role(ui.RoleMenuItem)
				rows[i] = row
				if row.Hovered() {
					hovered = i
				}
				color := t.Text
				if e.danger {
					color = t.Danger
				}
				row.Children(func() { ui.Text(c, e.label).TextColor(color).SingleLine() })
				if row.Clicked() {
					pick = e.do
				}
			}
			// 键盘和指针共用一个高亮，和系统菜单一样。指针只在**移到另一项上**
			// 时才改高亮：停着不动的指针不能把方向键刚挪走的高亮又抢回来。
			//
			// 底色等所有行都建完、知道指针在哪一项以后再上：边建边按上一帧的
			// 高亮上色，高亮总落后指针一次移动。
			if hovered != m.pointer {
				m.pointer = hovered
				if hovered >= 0 {
					m.hi = hovered
				}
			}
			if m.hi >= 0 {
				hiRow = rows[m.hi]
				hiRow.Background(t.Text.Alpha(0.08))
			}
		})
	})
	// 焦点进菜单：侧栏自己就用上下键换选中的行，焦点留在侧栏（「⋯」就在
	// 侧栏里）时方向键先被它拿走，菜单收不到。
	panel.Focusable().FocusRing(false)
	if !m.focused {
		panel.Focus()
		m.focused = true
	}
	switch {
	case panel.Shortcut(0, ui.KeyDown):
		m.hi = min(m.hi+1, last)
	case panel.Shortcut(0, ui.KeyUp):
		if m.hi < 0 {
			m.hi = last
		} else {
			m.hi = max(m.hi-1, 0)
		}
	case panel.Shortcut(0, ui.KeyHome):
		m.hi = 0
	case panel.Shortcut(0, ui.KeyEnd):
		m.hi = last
	case panel.Shortcut(0, ui.KeyEnter), panel.Shortcut(0, ui.KeySpace):
		if m.hi >= 0 {
			pick = entries[m.hi].do
		}
	}
	if m.hi >= 0 {
		panel.ActiveDescendant(hiRow) // 读屏跟着高亮走
	}
	// 宽度要按「⋯」的右边算，左边留出 menuEdge：库放浮层时，只要左边离窗口
	// 左缘不到 4，就把它整个翻到另一边——变成左对齐「⋯」、往右长，盖到内容
	// 区上。侧栏拖到最窄（160）时按常数算正好被翻过去。
	right := anchor.Bounds().X + anchor.Bounds().W
	if right <= 0 { // 上一帧还没有「⋯」
		right = a.sidebarW() - 22
	}
	panel.AttachTo(anchor, ui.AnchorBottomEnd, ui.AnchorTopEnd).
		Width(min(menuWidth, right-menuEdge)).Label(title).Role(ui.RoleMenu)
	if !open {
		m.close()
	}
	if pick != nil {
		m.close()
		pick()
	}
}

// A row's menu is at most menuWidth wide, and keeps menuEdge from the
// window's left edge (see rowMenuPopover).
const (
	menuWidth float32 = 160
	menuEdge  float32 = 10
)

// moreIcon is the 「⋯」 of a row's menu.
var moreIcon = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16" width="16" height="16">
<circle cx="3.5" cy="8" r="1.3" fill="currentColor"/>
<circle cx="8" cy="8" r="1.3" fill="currentColor"/>
<circle cx="12.5" cy="8" r="1.3" fill="currentColor"/>
</svg>`))

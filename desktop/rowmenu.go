package main

import (
	"slices"

	"github.com/egoist/mygo/ui"
)

// ---------------------------------------------------------------------------
// 菜单：侧栏一行的菜单和所有下拉框（dropdown.go）共用这一份。
//
// 行菜单：悬停时出现的「⋯」和右键打开的是同一份菜单，开在「⋯」下面、右边
// 对齐、往左长，整个落在侧栏里。下拉框：开在按钮下面、左边对齐。
// ---------------------------------------------------------------------------

// rowMenu is which menu shows and where its highlight is.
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

// menuEntry is one item of a menu. A danger item (删除) is set apart by a
// line above it and drawn in the danger color: it cannot be undone.
// sepAbove sets an item apart so too (另一组). checked shows a ✓; a
// disabled item shows, muted, and cannot be chosen.
type menuEntry struct {
	key, label string
	danger     bool
	sepAbove   bool
	checked    bool
	disabled   bool
	do         func()
}

// menuSpec is what a menu shows and how: title is what a screen reader
// calls it, keyPrefix keeps its rows' keys apart from other menus'.
//
// rowEnd opens it under the end of the anchor, growing toward the start, no
// wider than menuWidth (行菜单，见 menuPopover); otherwise it opens under
// the start of the anchor, at least as wide (下拉框).
type menuSpec struct {
	title, keyPrefix string
	entries          []menuEntry
	rowEnd           bool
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

// menuPopover draws menu id's popover while m shows it, below anchor, and
// runs the item chosen. 行菜单（「⋯」、右键）和所有下拉框都是这一份。
//
// 不用库的 PopoverMenuButton / PopoverMenu：
//   - 尺寸不能调。面板最小宽、每项内边距、勾选那一栏都是 Theme.Spacing 的
//     倍数，窗口按 5 排，菜单就跟着一大块，左边还空着一整栏留给勾。
//   - 方向不能调。它总是左对齐锚点往右长，侧栏最右的「⋯」一开，菜单一大半
//     盖到内容区上；PopoverMenu 开在右击的那一点，同样往右长。
//
// 右击也开在「⋯」下面：同一份菜单，不该因为怎么打开的就换个地方出现。
func (a *app) menuPopover(c *ui.Context, m *rowMenu, id string, anchor ui.Element, spec menuSpec) {
	t := c.Theme()
	entries := spec.entries
	open := m.owner == id
	if !open || len(entries) == 0 {
		return
	}
	if m.hi >= len(entries) {
		m.hi = -1
	}

	// 有一项带勾，每一行都留出勾那一栏，字才对得齐；一项都没勾（还没选过）
	// 就不留——空着一栏读起来是莫名其妙的缩进。
	marks := slices.ContainsFunc(entries, func(e menuEntry) bool { return e.checked })

	var pick func()
	var hiRow ui.Element
	panel := ui.Popover(c, anchor, &open, func() {
		ui.Column(c).Gap(1).FillWidth().Children(func() {
			rows := make([]ui.Element, len(entries))
			hovered := -1
			for i, e := range entries {
				if (e.danger || e.sepAbove) && i > 0 {
					ui.Column(c).Height(1).MarginY(menuSepY).MarginX(menuPadX).Background(t.Border).Shrink(0)
				}
				row := ui.ButtonBase(c.Key(spec.keyPrefix + e.key)).FillWidth().Justify(ui.Start).
					Gap(menuMarkGap).PaddingX(menuPadX).PaddingY(menuPadY).Radius(t.Radius).
					Label(e.label).Role(ui.RoleMenuItem).Disabled(e.disabled)
				if marks {
					row.Role(ui.RoleMenuItemCheckBox).Checked(e.checked)
				}
				rows[i] = row
				if row.Hovered() && !e.disabled {
					hovered = i
				}
				color := t.Text
				switch {
				case e.disabled:
					color = t.TextMuted
				case e.danger:
					color = t.Danger
				}
				row.Children(func() {
					if marks {
						mark := ui.Column(c).Size(menuMark, menuMark).Shrink(0)
						if e.checked {
							mark.Children(func() { ui.Icon(c, checkIcon).Size(menuMark, menuMark).TextColor(color) })
						}
					}
					ui.Text(c, e.label).TextColor(color).SingleLine()
				})
				if row.Clicked() && !e.disabled {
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
	panel.Padding(menuPanelPad)
	// 焦点进菜单：侧栏自己就用上下键换选中的行，焦点留在侧栏（「⋯」就在
	// 侧栏里）时方向键先被它拿走，菜单收不到。
	panel.Focusable().FocusRing(false)
	if !m.focused {
		panel.Focus()
		m.focused = true
	}
	// 上下键、Home、End 跳过不能选的项。
	step := func(from, dir int) int {
		for i := from + dir; i >= 0 && i < len(entries); i += dir {
			if !entries[i].disabled {
				return i
			}
		}
		return m.hi
	}
	switch {
	case panel.Shortcut(0, ui.KeyDown):
		m.hi = step(m.hi, 1)
	case panel.Shortcut(0, ui.KeyUp):
		if m.hi < 0 {
			m.hi = step(len(entries), -1)
		} else {
			m.hi = step(m.hi, -1)
		}
	case panel.Shortcut(0, ui.KeyHome):
		m.hi = step(-1, 1)
	case panel.Shortcut(0, ui.KeyEnd):
		m.hi = step(len(entries), -1)
	case panel.Shortcut(0, ui.KeyEnter), panel.Shortcut(0, ui.KeySpace):
		if m.hi >= 0 && !entries[m.hi].disabled {
			pick = entries[m.hi].do
		}
	}
	if m.hi >= 0 {
		panel.ActiveDescendant(hiRow) // 读屏跟着高亮走
	}
	panel.Label(spec.title).Role(ui.RoleMenu)
	if spec.rowEnd {
		// 宽度要按「⋯」的右边算，左边留出 menuEdge：库放浮层时，只要左边离
		// 窗口左缘不到 4，就把它整个翻到另一边——变成左对齐「⋯」、往右长，
		// 盖到内容区上。侧栏拖到最窄（160）时按常数算正好被翻过去。
		right := anchor.Bounds().X + anchor.Bounds().W
		if right <= 0 { // 上一帧还没有「⋯」
			right = a.sidebarW() - 22
		}
		panel.AttachTo(anchor, ui.AnchorBottomEnd, ui.AnchorTopEnd).Width(min(menuWidth, right-menuEdge))
	}
	if !open {
		m.close()
	}
	if pick != nil {
		m.close()
		pick()
	}
}

// A row's menu is at most menuWidth wide, and keeps menuEdge from the
// window's left edge (see menuPopover).
const (
	menuWidth float32 = 160
	menuEdge  float32 = 10
)

// The measurements of a menu, the same for every one. 不跟 Theme.Spacing 走：
// 窗口按 5 排是为了控件之间透气，一列挨着的短选项照着放大就成了一大块。
const (
	menuPanelPad float32 = 4  // 面板四周
	menuPadX     float32 = 8  // 每项左右
	menuPadY     float32 = 5  // 每项上下
	menuSepY     float32 = 4  // 分隔线上下
	menuMark     float32 = 12 // ✓ 那一栏
	menuMarkGap  float32 = 6  // ✓ 和字之间
)

// checkIcon is the ✓ of a checked menu item.
var checkIcon = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 12 12" width="12" height="12">
<path d="M2.5 6.2 L5 8.6 L9.5 3.6" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"/>
</svg>`))

// moreIcon is the 「⋯」 of a row's menu.
var moreIcon = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16" width="16" height="16">
<circle cx="3.5" cy="8" r="1.3" fill="currentColor"/>
<circle cx="8" cy="8" r="1.3" fill="currentColor"/>
<circle cx="12.5" cy="8" r="1.3" fill="currentColor"/>
</svg>`))

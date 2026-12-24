package widget

import (
	"slices"

	"github.com/egoist/mygo/ui"

	"github.com/morn/buoy/desktop/theme"
)

// MenuState is which menu shows, of those sharing it, and where its
// highlight is. 一组同一时刻只开一个的菜单共用一份：侧栏一列的行菜单、
// 所有下拉框。
//
// 菜单开没开记在这里而不是交给悬停：指针移进菜单时那一行已经不算被悬停
// 了，按悬停画「⋯」，菜单就跟着它一起没了。
type MenuState struct {
	// owner is the menu that shows, by id, "" for none.
	owner string
	// hi is the item highlighted, by place, -1 for none: what Enter
	// chooses, and where Up and Down move from. pointer is the item the
	// pointer was last on, -1 for none; focused is set once the menu took
	// the focus.
	hi, pointer int
	focused     bool
	// reveal is set when the keyboard moved the highlight: 指针移的不用滚。
	reveal bool
}

// Open shows menu id, nothing highlighted yet.
func (m *MenuState) Open(id string) { *m = MenuState{owner: id, hi: -1, pointer: -1} }

// Close closes the menu that shows.
func (m *MenuState) Close() { m.owner = "" }

// Toggle opens menu id, or closes it when it shows.
func (m *MenuState) Toggle(id string) {
	if m.owner == id {
		m.Close()
	} else {
		m.Open(id)
	}
}

// Owner is the menu that shows, "" for none; Shows reports whether it is
// menu id.
func (m *MenuState) Owner() string        { return m.owner }
func (m *MenuState) Shows(id string) bool { return id != "" && m.owner == id }

// Highlighted is the item highlighted, by place, -1 for none.
func (m *MenuState) Highlighted() int { return m.hi }

// MenuItem is one item of a menu. A Danger item (删除) is set apart by a
// line above it and drawn in the danger color: it cannot be undone.
// SepAbove sets an item apart so too (另一组). Heading, when set, is small
// print above the item naming the group it starts (分组方式): 不是一项，选不
// 中，方向键也不停。Checked shows a ✓; a
// Disabled item shows, muted, and cannot be chosen. Do runs when it is
// chosen. Note is small print at the row's end (地址). Icon shows in the column
// of the ✓ (新建的 +). A Keep item leaves the menu open when chosen: 可以连着
// 选几个。它选没选照样只是有没有 ✓，和别的菜单一样，不另画方框。
type MenuItem struct {
	Key, Label string
	Note       string
	Icon       *ui.SVG
	Keep       bool
	Heading    string
	Danger     bool
	SepAbove   bool
	Checked    bool
	Disabled   bool
	Do         func()
}

// MenuSpec is what a menu shows and where.
type MenuSpec struct {
	// Title is what a screen reader calls it; KeyPrefix keeps its rows'
	// keys apart from other menus'.
	Title, KeyPrefix string
	Items            []MenuItem
	// AlignEnd opens it under the end of the anchor, growing toward the
	// start, no wider than rowMenuWidth (行菜单); otherwise it opens under
	// the start of the anchor, at least as wide (下拉框). EndFallback is
	// where the anchor's end is taken to be before it was laid out.
	AlignEnd    bool
	EndFallback float32
	// Search, when set, is a search box over the items, SearchHint its
	// placeholder: it takes the focus as the menu opens. The caller narrows
	// Items by it, and the items scroll.
	Search     *string
	SearchHint string
}

// menuMaxH is how tall the items of a menu with a search box get before
// they scroll.
const menuMaxH float32 = 300

// MenuPopover draws menu id's popover while m shows it, below anchor, and
// runs the item chosen. 行菜单（「⋯」、右键）和所有下拉框都是这一份。
//
// 不用库的 PopoverMenuButton / PopoverMenu：
//   - 尺寸不能调。面板最小宽、每项内边距、勾选那一栏都是 Theme.Spacing 的
//     倍数，窗口按 5 排，菜单就跟着一大块，左边还空着一整栏留给勾。
//   - 方向不能调。它总是左对齐锚点往右长，侧栏最右的「⋯」一开，菜单一大半
//     盖到内容区上；PopoverMenu 开在右击的那一点，同样往右长。
//
// 右击也开在「⋯」下面：同一份菜单，不该因为怎么打开的就换个地方出现。
func MenuPopover(c *ui.Context, tok *theme.Tokens, m *MenuState, id string, anchor ui.Element, spec MenuSpec) {
	t := tok.UI
	items := spec.Items
	open := m.Shows(id)
	if !open || len(items) == 0 {
		return
	}
	if m.hi >= len(items) {
		m.hi = -1
	}

	// 有一项带勾，每一行都留出勾那一栏，字才对得齐；一项都没勾（还没选过）
	// 就不留——空着一栏读起来是莫名其妙的缩进。
	ms := tok.Menu
	marks := slices.ContainsFunc(items, func(e MenuItem) bool { return e.Checked || e.Keep || e.Icon != nil })

	hasKeep := slices.ContainsFunc(items, func(e MenuItem) bool { return e.Keep })
	pick := -1
	var hiRow, search ui.Element
	panel := ui.Popover(c, anchor, &open, func() {
		if spec.Search != nil {
			search = TextInput(c.Key(spec.KeyPrefix+"search"), tok, spec.Search).FillWidth().
				Placeholder(spec.SearchHint).Label(spec.SearchHint).Margin(0, 0, ms.Pad, 0)
		}
		list := ui.Column(c).Gap(1).FillWidth()
		if spec.Search != nil {
			list = ui.Scroll(c.Key(spec.KeyPrefix + "list")).Gap(1).FillWidth().MaxHeight(menuMaxH)
		}
		list.Children(func() {
			rows := make([]ui.Element, len(items))
			hovered := -1
			for i, e := range items {
				if (e.Danger || e.SepAbove) && i > 0 {
					ui.Column(c).Height(1).MarginY(ms.SepY).MarginX(ms.Item.X).Background(t.Border).Shrink(0)
				}
				if e.Heading != "" {
					ui.Text(c, e.Heading).FontSize(tok.Text.Meta).TextColor(t.TextMuted).SingleLine().
						Margin(ms.Item.Y, ms.Item.X, 2, ms.Item.X)
				}
				row := ui.ButtonBase(c.Key(spec.KeyPrefix + e.Key)).FillWidth().Justify(ui.Start).
					Gap(ms.MarkGap).PaddingX(ms.Item.X).PaddingY(ms.Item.Y).Radius(t.Radius).
					Label(e.Label).Role(ui.RoleMenuItem).Disabled(e.Disabled)
				if marks && (e.Keep || !hasKeep) {
					row.Role(ui.RoleMenuItemCheckBox).Checked(e.Checked)
				}
				rows[i] = row
				if row.Hovered() && !e.Disabled {
					hovered = i
				}
				color := t.Text
				switch {
				case e.Disabled:
					color = t.TextMuted
				case e.Danger:
					color = t.Danger
				}
				row.Children(func() {
					if marks {
						mark := ui.Column(c).Size(ms.Mark, ms.Mark).Shrink(0)
						icon := e.Icon
						if e.Checked {
							icon = CheckIcon
						}
						if icon != nil {
							mark.Children(func() { ui.Icon(c, icon).Size(ms.Mark, ms.Mark).TextColor(color) })
						}
					}
					ui.Text(c, e.Label).TextColor(color).SingleLine()
					if e.Note != "" {
						ui.Text(c, e.Note).FontSize(tok.Text.Meta).TextColor(t.TextMuted).SingleLine().Width(0).Grow(1).MinWidth(0).TextAlign(ui.End)
					}
				})
				if row.Clicked() && !e.Disabled {
					pick = i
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
				hiRow.Background(tok.Fill.Hover)
				if m.reveal {
					m.reveal = false
					hiRow.ScrollIntoView()
				}
			}
		})
	})
	panel.Padding(ms.Pad)
	// 焦点进菜单：侧栏自己就用上下键换选中的行，焦点留在侧栏（「⋯」就在
	// 侧栏里）时方向键先被它拿走，菜单收不到。
	panel.Focusable().FocusRing(false)
	if !m.focused {
		if spec.Search != nil {
			search.Focus()
		} else {
			panel.Focus()
		}
		m.focused = true
	}
	// 焦点在搜索框里时，空格、Home、End 是打字用的，回车由搜索框报。
	typing := spec.Search != nil && search.Focused()
	was := m.hi
	// 上下键、Home、End 跳过不能选的项。
	step := func(from, dir int) int {
		for i := from + dir; i >= 0 && i < len(items); i += dir {
			if !items[i].Disabled {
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
			m.hi = step(len(items), -1)
		} else {
			m.hi = step(m.hi, -1)
		}
	case !typing && panel.Shortcut(0, ui.KeyHome):
		m.hi = step(-1, 1)
	case !typing && panel.Shortcut(0, ui.KeyEnd):
		m.hi = step(len(items), -1)
	case typing && search.Submitted(), !typing && (panel.Shortcut(0, ui.KeyEnter) || panel.Shortcut(0, ui.KeySpace)):
		if m.hi >= 0 && !items[m.hi].Disabled {
			pick = m.hi
		}
	}
	if m.hi != was && m.hi >= 0 && spec.Search != nil {
		m.reveal = true // 方向键走到看不见的一项：下一帧滚过去
	}
	if m.hi >= 0 {
		panel.ActiveDescendant(hiRow) // 读屏跟着高亮走
	}
	panel.Label(spec.Title).Role(ui.RoleMenu)
	if spec.AlignEnd {
		// 宽度要按锚点的右边算，左边留出 rowMenuEdge：库放浮层时，只要左边离
		// 窗口左缘不到 4，就把它整个翻到另一边——变成左对齐锚点、往右长，
		// 盖到内容区上。侧栏拖到最窄（160）时按常数算正好被翻过去。
		right := anchor.Bounds().X + anchor.Bounds().W
		if right <= 0 { // 上一帧还没有锚点
			right = spec.EndFallback
		}
		panel.AttachTo(anchor, ui.AnchorBottomEnd, ui.AnchorTopEnd).Width(min(rowMenuWidth, right-rowMenuEdge))
	}
	if !open {
		m.Close()
	}
	if pick >= 0 {
		if !items[pick].Keep {
			m.Close()
		}
		items[pick].Do()
	}
}

// A menu opened at its anchor's end is at most rowMenuWidth wide, and keeps
// rowMenuEdge from the window's left edge (see MenuPopover).
const (
	rowMenuWidth float32 = 160
	rowMenuEdge  float32 = 10
)

// MenuButton makes b open menu key's popover: a click on it, or Down while
// it has the focus, opens or closes it. Dropdown is one with the look of a
// button; a chip or an icon can be one too.
func MenuButton(c *ui.Context, tok *theme.Tokens, m *MenuState, key string, b ui.Element, spec MenuSpec) ui.Element {
	open := m.Shows(key)
	b.Role(ui.RoleMenuButton).Expanded(open)
	if b.Clicked() || !open && b.Focused() && b.Shortcut(0, ui.KeyDown) {
		m.Toggle(key)
	}
	MenuPopover(c, tok, m, key, b, spec)
	return b
}

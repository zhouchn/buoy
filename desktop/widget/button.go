package widget

import (
	"github.com/egoist/mygo/ui"

	"github.com/morn/buoy/desktop/theme"
)

// 按钮只有五种样子，界面文件从这里挑一种，不自己给库的按钮补内边距和底色：
//
//   - Button：有面、有边框的普通按钮，一个动作（保存、取消、巡检）。
//   - PrimaryButton：强调色的那一个，一块地方至多一个（连接、跑一轮）。
//   - QuietButton：没有面，指着时压一层薄底（表头、「+ 添加参数」、可点的标题）。
//   - TextButton：写着字的 QuietButton（编辑、还原、「+ 添加」）。
//   - IconButton：方的 QuietButton，里面一个图标（×、+、⋯）。
//
// 原来同一个「×」有三种做法：带边框的库按钮、指着有底色的、指着什么都不变的。

// Button is a button with a face showing label, its sides padded by
// Controls.Button. Name an icon-only one with Label.
func Button(c *ui.Context, tok *theme.Tokens, label string) ui.Element {
	return ui.Button(c, label).PaddingX(tok.Control.Button.X)
}

// PrimaryButton is Button in the accent color: 一块地方里最该按的那一个。
func PrimaryButton(c *ui.Context, tok *theme.Tokens, label string) ui.Element {
	return ui.PrimaryButton(c, label).PaddingX(tok.Control.Button.X)
}

// QuietButton is a button without a face, labeled label for assistive
// technology: a tint (Fill.Hover) while the pointer is on it, nothing
// otherwise. The caller gives it its children, and may pad or size it
// otherwise than Controls.Quiet.
//
// 用正文色压一层薄的，不用 Selection：Selection 带着强调色，在一个只是被
// 指着的东西上读成「已选中」。
func QuietButton(c *ui.Context, tok *theme.Tokens, label string) ui.Element {
	b := ui.ButtonBase(c).Radius(tok.UI.Radius).
		PaddingX(tok.Control.Quiet.X).PaddingY(tok.Control.Quiet.Y).Label(label)
	if b.Hovered() {
		b.Background(tok.Fill.Hover)
	}
	return b
}

// TextButton is a QuietButton showing label. QuietButton 的 label 只是给辅助
// 技术的名字，不画出来：要字的地方用这个，不然就是一块看不见的按钮。
func TextButton(c *ui.Context, tok *theme.Tokens, label string) ui.Element {
	b := QuietButton(c, tok, label).Shrink(0)
	col := tok.UI.TextMuted
	if b.Hovered() {
		col = tok.UI.Text
	}
	b.Children(func() { ui.Text(c, label).FontSize(tok.Text.Meta).TextColor(col).SingleLine() })
	return b
}

// IconButton is a square QuietButton showing icon, labeled label, which
// is also its tooltip: 只有图标的按钮，指着时得说出它是干什么的。The icon is
// muted, and full strength while the pointer is on it.
func IconButton(c *ui.Context, tok *theme.Tokens, label string, icon *ui.SVG) ui.Element {
	t := tok.UI
	b := QuietButton(c, tok, label).Padding(0).Size(tok.Control.Icon, tok.Control.Icon).
		Shrink(0).Center().Tooltip(label)
	col := t.TextMuted
	if b.Hovered() {
		col = t.Text
	}
	b.Children(func() { ui.Icon(c, icon).Size(tok.Control.IconGlyph, tok.Control.IconGlyph).TextColor(col) })
	return b
}

// ToggleIconButton is an IconButton that is on or off, as 订阅行的铃铛: on,
// the icon is the accent; off, muted like any IconButton. Assistive
// technology hears it as a toggle button that is (not) checked. The caller
// passes the icon for each state — 铃铛 / 带斜杠的铃铛 — and a label that
// says what a click does.
func ToggleIconButton(c *ui.Context, tok *theme.Tokens, label string, icon *ui.SVG, on bool) ui.Element {
	t := tok.UI
	b := QuietButton(c, tok, label).Padding(0).Size(tok.Control.Icon, tok.Control.Icon).
		Shrink(0).Center().Tooltip(label).Checked(on)
	col := t.TextMuted
	switch {
	case on:
		col = t.Accent
	case b.Hovered():
		col = t.Text
	}
	b.Children(func() { ui.Icon(c, icon).Size(tok.Control.IconGlyph, tok.Control.IconGlyph).TextColor(col) })
	return b
}

// MoreButton is a row's 「⋯」, keyed key and labeled label, toggling row
// id's menu in m, tinted while the menu shows. 菜单本身由调用方用
// MenuPopover 画：右键也开同一份。
//
// 按钮 20 高、一行字只有 15 来高：按钮按自己的高度参与布局，悬停到哪行哪行
// 就被撑高几像素，指针往下划，列表就跟着一行一行地跳。上下各收回 3，让它在
// 布局里不比字高，画出来照旧是 20 的点击区。
func MoreButton(c *ui.Context, tok *theme.Tokens, m *MenuState, id, key, label string) ui.Element {
	open := m.Shows(id)
	more := IconButton(c.Key(key), tok, label, MoreIcon).MarginY(-3).
		Role(ui.RoleMenuButton).Expanded(open)
	if open {
		more.Background(tok.Fill.Hover)
	}
	if more.Clicked() {
		m.Toggle(id)
	}
	return more
}

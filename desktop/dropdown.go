package main

import (
	"github.com/egoist/mygo/ui"
)

// ---------------------------------------------------------------------------
// 下拉框：界面上所有点一下弹出一列选项的地方都走这里——按钮写着当前的选择和
// 一个「⌄」，菜单是 menuPopover 那一份（rowmenu.go），开在按钮下面、左边对齐。
//
// 不用库的 PopoverMenuButton：它的菜单尺寸全是 Theme.Spacing 的倍数、没有
// 口子，窗口按 5 排，菜单就松成一大块，左边还空一整栏留给勾。
// ---------------------------------------------------------------------------

// dropdown is a button showing label and an arrow, keyed key, whose menu
// lists entries, the chosen ones (checked) marked with ✓.
// Choosing one runs its do. A click on the button, or Down while it has the
// focus, opens the menu.
func (a *app) dropdown(c *ui.Context, key, label string, entries []menuEntry) ui.Element {
	t := c.Theme()
	m := &a.dropdownState
	open := m.owner == key
	tok := a.t()
	b := ui.Button(c.Key(key), "").Label(label).PaddingX(tok.Control.Dropdown.X).Gap(tok.Control.DropdownGap).
		Role(ui.RoleMenuButton).Expanded(open)
	b.Children(func() {
		ui.Text(c, label).SingleLine()
		ui.Icon(c, chevronIcon).Size(10, 10).TextColor(t.TextMuted).Shrink(0)
	})
	if b.Clicked() || !open && b.Focused() && b.Shortcut(0, ui.KeyDown) {
		m.toggle(key)
	}
	a.menuPopover(c, m, key, b, menuSpec{title: label, keyPrefix: key + "-item-", entries: entries})
	return b
}

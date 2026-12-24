package widget

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/morn/buoy/desktop/theme"
)

// 输入框：库的样子，只换圆角（Radius.Field，比按钮小一档）。内边距不动：
// 库的左右 2.5 个 Spacing 比圆角大，字落在直边上，不在弯里。

// TextInput is a one-line text input editing *value.
func TextInput(c *ui.Context, tok *theme.Tokens, value *string) ui.Element {
	return ui.TextInput(c, value).Radius(tok.Radius.Field)
}

// TextArea is a text input of several lines editing *value.
func TextArea(c *ui.Context, tok *theme.Tokens, value *string) ui.Element {
	return ui.TextArea(c, value).Radius(tok.Radius.Field)
}

// DigitsInput is a TextInput that keeps only the digits typed into *s: a
// port, a timeout in milliseconds. 不用 ui.NumberInput：它编辑的是一个数，
// 表达不了「留空用默认」。
func DigitsInput(c *ui.Context, tok *theme.Tokens, s *string) ui.Element {
	in := TextInput(c, tok, s)
	if in.Changed() {
		*s = strings.Map(func(r rune) rune {
			if r >= '0' && r <= '9' {
				return r
			}
			return -1
		}, *s)
	}
	return in
}

// ComboInput is a TextInput keyed key whose value can also be chosen from a
// menu: spec.Items, opened by the arrow inside its end, the menu as wide as
// the input. Without items it is a plain input. It returns the input, for
// its Label and Placeholder; it takes the row's free width.
//
// 箭头画在框里、菜单对着整个框开：放在框外时它像另一个控件，菜单贴着那个小
// 按钮往右长，伸出了卡片。
func ComboInput(c *ui.Context, tok *theme.Tokens, m *MenuState, key string, value *string, spec MenuSpec) ui.Element {
	var in ui.Element
	box := ui.Row(c.Key(key + "-box")).Grow(1).MinWidth(0)
	box.Children(func() {
		in = TextInput(c.Key(key+"-input"), tok, value).Grow(1).MinWidth(0)
		if len(spec.Items) == 0 {
			return
		}
		in.PaddingEnd(tok.Control.Icon + 2*endInset)
		// 开着时点回框里打字：框属于锚点，点它不算点在菜单外面，得自己收。
		if m.Shows(key) && m.focused && in.Focused() {
			m.Close()
		}
		ui.Row(c).Absolute().Right(endInset).Top(0).Bottom(0).AlignItems(ui.Center).Children(func() {
			b := QuietButton(c.Key(key), tok, spec.Title).Padding(0).Size(tok.Control.Icon, tok.Control.Icon).
				Center().Tooltip(spec.Title).Role(ui.RoleMenuButton).Expanded(m.Shows(key))
			b.Children(func() { ui.Icon(c, ChevronIcon).Size(10, 10).TextColor(tok.UI.TextMuted) })
			if b.Clicked() || !m.Shows(key) && b.Focused() && b.Shortcut(0, ui.KeyDown) {
				m.Toggle(key)
			}
		})
	})
	MenuPopover(c, tok, m, key, box, spec)
	return in
}

// endInset is how far a button inside an input sits from the input's edge and its text.
const endInset float32 = 6

// PasswordInput is a TextInput that hides its text unless *shown, with the
// eye that turns it inside its end; eye false leaves the eye out: 空框没有
// 东西可看。It returns the input, for its Label and Placeholder; it takes the
// row's free width up to maxW.
func PasswordInput(c *ui.Context, tok *theme.Tokens, key string, value *string, shown *bool, eye bool, maxW float32) ui.Element {
	var in ui.Element
	ui.Row(c.Key(key + "-box")).Grow(1).MinWidth(0).MaxWidth(maxW).Children(func() {
		in = TextInput(c.Key(key), tok, value).Grow(1).MinWidth(0)
		if !*shown {
			in.Password()
		}
		if !eye {
			return
		}
		in.PaddingEnd(tok.Control.Icon + 2*endInset)
		label, icon := "显示密码", EyeIcon
		if *shown {
			label, icon = "隐藏密码", EyeOffIcon
		}
		ui.Row(c).Absolute().Right(endInset).Top(0).Bottom(0).AlignItems(ui.Center).Children(func() {
			if IconButton(c.Key(key+"-eye"), tok, label, icon).Clicked() {
				*shown = !*shown
			}
		})
	})
	return in
}

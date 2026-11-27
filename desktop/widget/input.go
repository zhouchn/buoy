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

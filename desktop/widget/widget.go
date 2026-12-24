// Package widget is the project's own controls: 菜单、下拉框、「⋯」按钮、
// 分段按钮、标签片。界面文件用它们，不直接给库的 ButtonBase 补内边距和底色。
//
// 它只依赖 mygo/ui 和 theme：尺寸、圆角、状态底色一律从 theme.Tokens 读，
// 这里不写数字；它也不认识 app——一个控件要记的状态（哪个菜单开着）由调用方
// 持有、传进来。这样同一个意思在整个窗口里只有一个样子，换一套尺寸只改
// theme。
package widget

import (
	"github.com/egoist/mygo/ui"

	"github.com/morn/buoy/desktop/theme"
)

// Dropdown is a button showing label and an arrow, keyed key, whose menu
// lists items, the chosen ones (Checked) marked with ✓. Choosing one runs
// its Do. 菜单开在按钮下面、左边对齐（MenuPopover）。
//
// It is as wide as label unless the caller sizes it: 比字宽时字靠左、箭头靠右，
// 比字窄时字截断，箭头总在。
//
// 不用库的 PopoverMenuButton：它的菜单尺寸全是 Theme.Spacing 的倍数、没有
// 口子，窗口按 5 排，菜单就松成一大块，左边还空一整栏留给勾。按钮本身和
// Button 一个样子。
func Dropdown(c *ui.Context, tok *theme.Tokens, m *MenuState, key, label string, items []MenuItem) ui.Element {
	t := tok.UI
	b := Button(c.Key(key), tok, "").Label(label).Gap(tok.Control.ButtonGap).Justify(ui.SpaceBetween)
	b.Children(func() {
		ui.Text(c, label).SingleLine().Shrink(1).MinWidth(0)
		ui.Icon(c, ChevronIcon).Size(10, 10).TextColor(t.TextMuted).Shrink(0)
	})
	return MenuButton(c, tok, m, key, b, MenuSpec{Title: label, KeyPrefix: key + "-item-", Items: items})
}

// MultiSelect is a button as wide as an input, showing label (how many are
// chosen) and an arrow at its end, keyed key, whose menu of Keep items is as
// wide. Its name for assistive technology is spec.Title.
func MultiSelect(c *ui.Context, tok *theme.Tokens, m *MenuState, key, label string, spec MenuSpec) ui.Element {
	b := Button(c.Key(key), tok, "").Label(spec.Title).FillWidth().Justify(ui.SpaceBetween).Radius(tok.Radius.Field)
	b.Children(func() {
		ui.Text(c, label).SingleLine().Shrink(1).MinWidth(0)
		ui.Icon(c, ChevronIcon).Size(10, 10).TextColor(tok.UI.TextMuted).Shrink(0)
	})
	return MenuButton(c, tok, m, key, b, spec)
}

// Segmented is a segmented control: a sunken track, the chosen segment
// raised out of it in the control face, its text full strength and the
// others muted. It is as wide as its labels; given more room, the segments
// are of equal width.
//
// 不用 ui.Segmented 的样子：它的轨道是控件面色（白）、选中段是按下色（浅灰），
// 两者在这套配色里只差几个色阶，「MQTT 3.1.1 | MQTT 5」看不出选的是哪个。
// 方向也反了——选中的应该浮起来，不是陷下去。
func Segmented(c *ui.Context, tok *theme.Tokens, selected *int, labels ...string) ui.Element {
	t := tok.UI
	parts := ui.SegmentedBase(c, selected, len(labels))
	track := parts.Track.Padding(2).Gap(2).Radius(t.Radius).Background(tok.Fill.Well)
	track.Children(func() {
		for i, label := range labels {
			// 均分，但不窄过自己的字：光有 Grow，按内容宽时长的会截成「m…」。
			w, _ := c.MeasureText(0, ui.Span{Text: label, Font: t.Font, Size: t.FontSize})
			seg := parts.Segment(i).PaddingX(tok.Control.Segment.X).PaddingY(tok.Control.Segment.Y).Radius(tok.Radius.Inner).
				Grow(1).MinWidth(w + 2*tok.Control.Segment.X).Center()
			on := i == *selected
			switch {
			case on:
				face := t.Surface
				if t.Dark { // 暗色的卡片上轨道比控件面还亮，选中段会陷下去
					face = t.SurfacePressed
				}
				seg.Background(face).Shadow(0, 1, 2, 0, ui.RGBA(0, 0, 0, 0.14))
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

// ChipButton is a button labeled label with the face of a Chip, off: the
// caller gives it its children.
func ChipButton(c *ui.Context, tok *theme.Tokens, label string) ui.Element {
	return Chip(tok, ui.ButtonBase(c).Label(label), false)
}

// Chip gives b the quiet face of a small control (编辑器底边的 QoS、retain):
// no border, a tint while the pointer is on it, the accent while on.
func Chip(tok *theme.Tokens, b ui.Element, on bool) ui.Element {
	t := tok.UI
	b = b.PaddingX(tok.Control.Chip.X).PaddingY(tok.Control.Chip.Y).Radius(t.Radius).Gap(4)
	switch {
	case on:
		b.Background(tok.Fill.Accent).TextColor(t.Accent)
	case b.Hovered():
		b.Background(tok.Fill.Hover).TextColor(t.Text)
	default:
		b.TextColor(t.TextMuted)
	}
	return b
}

// ChevronIcon is the small 「⌄」 of a dropdown; CheckIcon the ✓ of a
// checked menu item; CloseIcon the × that removes or closes; MoreIcon the
// 「⋯」 of a row's menu; ListIcon the lines of how a list is shown (分组); PlusIcon the + that adds; CopyIcon the two sheets
// of 复制; EditIcon the pencil of 编辑; EyeIcon / EyeOffIcon show / hide a password; BellIcon / BellOffIcon a subscription on / paused.
var (
	ChevronIcon = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 10 10" width="10" height="10">
<path d="M2 3.5 L5 6.5 L8 3.5" fill="none" stroke="currentColor" stroke-width="1.3" stroke-linecap="round" stroke-linejoin="round"/>
</svg>`))
	CheckIcon = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 12 12" width="12" height="12">
<path d="M2.5 6.2 L5 8.6 L9.5 3.6" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"/>
</svg>`))
	CloseIcon = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16" width="16" height="16">
<path d="M4.5 4.5 L11.5 11.5 M11.5 4.5 L4.5 11.5" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round"/>
</svg>`))
	MoreIcon = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16" width="16" height="16">
<circle cx="3.5" cy="8" r="1.3" fill="currentColor"/>
<circle cx="8" cy="8" r="1.3" fill="currentColor"/>
<circle cx="12.5" cy="8" r="1.3" fill="currentColor"/>
</svg>`))
	ListIcon = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16" width="16" height="16">
<path d="M2.5 4.5h11M4.5 8h7M6.5 11.5h3" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round"/>
</svg>`))
	PlusIcon = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16" width="16" height="16">
<path d="M8 3v10M3 8h10" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round"/>
</svg>`))
	BellIcon = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16" width="16" height="16">
<path d="M4 11.5V7.2a4 4 0 0 1 8 0v4.3l1 1H3l1-1z" fill="none" stroke="currentColor" stroke-width="1.3" stroke-linejoin="round"/>
<path d="M6.6 14a1.5 1.5 0 0 0 2.8 0" fill="none" stroke="currentColor" stroke-width="1.3" stroke-linecap="round"/>
</svg>`))
	BellOffIcon = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16" width="16" height="16">
<path d="M4 11.5V7.2a4 4 0 0 1 8 0v4.3l1 1H3l1-1z" fill="none" stroke="currentColor" stroke-width="1.3" stroke-linejoin="round"/>
<path d="M6.6 14a1.5 1.5 0 0 0 2.8 0" fill="none" stroke="currentColor" stroke-width="1.3" stroke-linecap="round"/>
<path d="M2.5 2.5l11 11" fill="none" stroke="currentColor" stroke-width="1.3" stroke-linecap="round"/>
</svg>`))
	EyeIcon = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16" width="16" height="16">
<path d="M1.5 8s2.4-4.5 6.5-4.5S14.5 8 14.5 8 12.1 12.5 8 12.5 1.5 8 1.5 8z" fill="none" stroke="currentColor" stroke-width="1.2" stroke-linejoin="round"/>
<circle cx="8" cy="8" r="2" fill="none" stroke="currentColor" stroke-width="1.2"/>
</svg>`))
	EyeOffIcon = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16" width="16" height="16">
<path d="M1.5 8s2.4-4.5 6.5-4.5S14.5 8 14.5 8 12.1 12.5 8 12.5 1.5 8 1.5 8z" fill="none" stroke="currentColor" stroke-width="1.2" stroke-linejoin="round"/>
<circle cx="8" cy="8" r="2" fill="none" stroke="currentColor" stroke-width="1.2"/>
<line x1="2.5" y1="13.5" x2="13.5" y2="2.5" stroke="currentColor" stroke-width="1.2"/>
</svg>`))
	EditIcon = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16" width="16" height="16">
<path d="M3 13l.6-2.8 7.2-7.2a1.4 1.4 0 0 1 2.2 2.2L5.8 12.4 3 13zM9.6 4.2l2.2 2.2" fill="none" stroke="currentColor" stroke-width="1.3" stroke-linecap="round" stroke-linejoin="round"/>
</svg>`))
	CopyIcon = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16" width="16" height="16">
<rect x="5.5" y="5.5" width="8" height="8" rx="1.5" fill="none" stroke="currentColor" stroke-width="1.3"/>
<path d="M10.5 3.5v-.5A1.5 1.5 0 0 0 9 1.5H4A1.5 1.5 0 0 0 2.5 3v5A1.5 1.5 0 0 0 4 9.5h.5" fill="none" stroke="currentColor" stroke-width="1.3"/>
</svg>`))
)

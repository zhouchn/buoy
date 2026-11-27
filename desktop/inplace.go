package main

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/morn/buoy/desktop/widget"
)

// ---------------------------------------------------------------------------
// 原地编辑：一段展示的文字，点一下（或双击、或菜单「重命名」）就在原处变成
// 输入框。
//
// 规矩只有一条：**变成输入框前后，它占的盒子一样大**。高了矮了，下面的东西
// 就跟着上下一跳，改完又跳回来。侧栏连接名和连接页标题都栽过这个跟头，各自
// 手算内边距修过一回（一个矮 7 像素，一个高 2 像素）——各写各的，第三处还会
// 再错一次，所以收成这一个。
//
// 怎么做到一样大：
//   - 展示时的盒子用 editBox 描述（内边距、字号、粗细），展示的那一侧照它
//     摆；输入框由 inPlaceInput 从同一个 editBox 推出来。输入框比展示多一道
//     1 的边框，内边距就各减 1。
//   - 名字不合法时的提示**浮**在框下面，不占布局：原来是框下面插一行红字，
//     一出错下面照样被挤下去一行。
//
// 改到一半不想改了：Esc 放弃；把字删光，框里以淡字显示原来的名字，这时回车
// 或点别处也等于放弃——**留空就是不改**，不会把名字清掉，也不会悄悄换成
// 别的什么（原来已保存的连接清空后会被改名成它的地址）。要换名字就输一个。
// ---------------------------------------------------------------------------

// editBox is the box a text is shown in, which its input in place keeps.
type editBox struct {
	padX, padY float32
	// size is the font size, 0 for the theme's; bold as the text shown.
	size float32
	bold bool
}

// inputBorder is the width of a text input's border.
const inputBorder float32 = 1

// editResult is what happened to an input in place this frame.
type editResult int

const (
	editGoing  editResult = iota // still editing
	editCancel                   // Esc: put the text back as it was
	editCommit                   // Enter, Tab or a click elsewhere: take the draft
	// editEmpty is Enter or a click elsewhere with the draft left empty.
	// For a name that means 不改, the same as editCancel; for a value it
	// can mean 清掉 — the caller says which.
	editEmpty
)

// inPlaceEdit is one input in place's state, besides its draft.
type inPlaceEdit struct {
	// err is why the draft cannot be taken, shown under the input until it
	// changes. focused is set once the input took the focus: losing it
	// after that is a click elsewhere, which commits.
	err     string
	focused bool
	// ended is how the last commit came: a caller that goes on to the next
	// input after Enter or Tab stops after a click elsewhere — the user went
	// to do something else.
	ended editEnd
}

// editEnd is the key, or the click, that ended an input in place.
type editEnd int

const (
	endEnter editEnd = iota
	endTab
	endClick // the input lost the focus: a click elsewhere
)

// inPlaceInput draws the input of a text edited where it stands, in box,
// editing *draft, and reports what the user did; original is the text as it
// was, shown faint once the draft is emptied. A draft left empty, or only
// spaces, is never committed: Enter or a click elsewhere then reports
// editEmpty, which a name treats as cancel (留空就是不改). style
// sets what differs between places (width, label); it runs before the box
// and the placeholder are set, so it cannot change them.
//
// 点了别处就提交，和 Enter 一样——除非名字有错：那时不提交也不收起，错误
// 还挂着，等人改。Tab 也和 Enter 一样：表格里一格填完按 Tab 往下走是表格
// 的习惯，不能让它把焦点甩到不相干的控件上、再当成「点了别处」。
func (a *app) inPlaceInput(c *ui.Context, key, original string, draft *string, box editBox, st *inPlaceEdit, style func(ui.Element)) editResult {
	t := c.Theme()
	in := widget.TextInput(c.Key(key), a.t(), draft).AutoFocus()
	if style != nil {
		style(in)
	}
	in.PaddingX(box.padX - inputBorder).PaddingY(box.padY - inputBorder).Radius(a.t().Radius.Field).Placeholder(original)
	if box.size > 0 {
		in.FontSize(box.size)
	}
	if box.bold {
		in.Bold()
	}
	if in.Changed() {
		st.err = ""
	}
	if st.err != "" {
		in.Border(inputBorder, t.Danger)
		// 浮在框下面、盖在别的东西上，不把下面挤开。
		ui.Overlay(c, func() {
			ui.Text(c.Key(key+"-err"), st.err).FontSize(a.t().Text.Meta).TextColor(t.Danger).Wrap().
				MaxWidth(320).PaddingX(8).PaddingY(4).Radius(t.Radius).
				Background(t.Background).Border(1, t.Danger.Alpha(0.4)).
				Shadow(0, 4, 12, 0, ui.RGBA(0, 0, 0, 0.12)).
				AttachTo(in, ui.AnchorBottomStart, ui.AnchorTopStart).Margin(4, 0, 0, 0)
		})
	}
	commit := func() editResult {
		if strings.TrimSpace(*draft) == "" {
			return editEmpty
		}
		return editCommit
	}
	switch {
	case in.Shortcut(0, ui.KeyEscape):
		return editCancel
	case in.Shortcut(0, ui.KeyTab):
		st.ended = endTab
		return commit()
	case in.Submitted():
		st.ended = endEnter
		return commit()
	case in.Focused():
		st.focused = true
	case st.focused && st.err == "":
		st.ended = endClick
		return commit() // 点了别处
	}
	return editGoing
}

// editableTitle is a page's title in the toolbar that is renamed where it
// stands: while editing, an input of the same size holding *draft (title
// shown faint once it is emptied), else the title as a button. It reports
// what the input did, and whether the title was clicked to start editing;
// the caller keeps the state and says what a commit means.
//
// 大号粗体字默认读作标题、不像能点：鼠标移上去给底色和一支铅笔，点了才有
// 人知道它能改。Enter 或点别处提交，Esc 放弃；删光了提交也是放弃，名字不变。
// 字号跟其他页的标题一样（pageHeading）：它就在顶栏那一行里。连接和环境的
// 标题都走这一份。
func (a *app) editableTitle(c *ui.Context, key, title, renameLabel, inputLabel string,
	editing bool, draft *string, st *inPlaceEdit) (res editResult, start bool) {
	t := c.Theme()
	box := editBox{padX: titlePadX, padY: titlePadY, size: a.t().Text.Title, bold: true}
	if editing {
		w := a.titleInputWidth(c, box, title, *draft)
		res = a.inPlaceInput(c, key+"-input", title, draft, box, st, func(in ui.Element) {
			in.Width(w).Margin(0, 0, 0, -titlePadX).Label(inputLabel)
		})
		return res, false
	}
	b := widget.QuietButton(c.Key(key), a.t(), renameLabel).PaddingX(box.padX).PaddingY(box.padY).Margin(0, 0, 0, -box.padX).
		Tooltip("点击重命名")
	hover := b.Hovered()
	b.Children(func() {
		ui.Row(c).Gap(titlePenGap).AlignItems(ui.Center).Children(func() {
			ui.Text(c, title).FontSize(box.size).Bold().SingleLine()
			pen := ui.Icon(c, pencilIcon).Size(titlePen, titlePen).TextColor(t.TextMuted)
			if !hover {
				// 不悬停时铅笔透明而不是不画：画不画会让标题宽度一跳一跳。
				pen.Opacity(0)
			}
		})
	})
	return editGoing, b.Clicked()
}

// titleInputWidth is how wide a title's input is: as wide as the title's
// button it stands in for (text, the pencil's room, the padding), so that
// starting to edit moves nothing, then as wide as the draft as it grows —
// at least titleInputMin, at most titleInputMax.
//
// 原来定死 360：三个字的名字也拖着一条长框，右边大半截空着。按草稿量：
// 删光时按原来的名字量（框里淡字显示的就是它）。
func (a *app) titleInputWidth(c *ui.Context, box editBox, title, draft string) float32 {
	text := draft
	if text == "" {
		text = title
	}
	w, _ := c.MeasureText(0, ui.Span{Text: text, Font: c.Theme().Font, Size: box.size, Weight: 700})
	return min(max(w+titlePenGap+titlePen+2*box.padX, titleInputMin), titleInputMax)
}

// The title's pencil is titlePen wide, titlePenGap after the text; its
// input is titleInputMin to titleInputMax wide (titleInputWidth).
const (
	titlePen      float32 = 14
	titlePenGap   float32 = 8
	titleInputMin float32 = 80
	titleInputMax float32 = 360
)

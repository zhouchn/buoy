package main

import (
	"github.com/egoist/mygo/ui"

	"github.com/morn/buoy/desktop/widget"
)

// deleteAsk is a delete waiting for a yes: what the dialog says, and what
// the yes does.
//
// 删除的确认统一走这一个窗口级的弹窗，不再各页在内容顶上插一条横幅：横幅
// 跟着页面走，删侧栏里另一页的东西时它出现在看不见的地方，而且确认期间
// 页面照样能点。弹窗盖住整个窗口，答完才能做别的。
type deleteAsk struct {
	open          bool
	title, detail string
	// verb is the button that goes ahead: 删除, or 放弃修改 when what is
	// lost is unsaved edits rather than a saved thing.
	verb string
	yes  func()
}

// askDelete asks for the yes before yes runs. The text is fixed when asked:
// the dialog blocks the window, so nothing it names changes under it but a
// reload, and yes is written to cope with what it deletes being gone.
func (a *app) askDelete(title, detail string, yes func()) {
	a.askConfirm(title, detail, "删除", yes)
}

// askConfirm asks before something that cannot be taken back, with verb on
// the button that goes ahead.
func (a *app) askConfirm(title, detail, verb string, yes func()) {
	a.delAsk = deleteAsk{open: true, title: title, detail: detail, verb: verb, yes: yes}
}

// deleteAskDialog draws the delete waiting for a yes, if any, over the
// whole window: title, detail, 删除 and 取消.
//
// 不用 ui.AlertDialog：它把最后一个按钮定成主按钮、给它焦点，删除放最后
// 就是回车即删，放前面又成了普通色、不显红。这里照 macOS 对破坏性操作的
// 做法：取消是默认按钮，拿焦点，回车就是不删；删除单独标红，要点才删。
// Esc 也是不删；点弹窗外面什么都不做，免得手滑当成答了。
func (a *app) deleteAskDialog(c *ui.Context) {
	d := &a.delAsk
	if !d.open {
		return
	}
	t := c.Theme()
	cancel, ok := false, false
	ui.Overlay(c, func() {
		back := ui.Box(c).Absolute().Left(0).Top(0).Right(0).Bottom(0).Center().
			Background(ui.RGBA(0, 0, 0, 0.4)).Modal()
		cancel = back.OverlayShortcut(0, ui.KeyEscape)
		back.Children(func() {
			panel := ui.Column(c).Width(t.Space(75)).Shrink(1).Padding(t.Space(5)).Gap(t.Space(3)).
				Radius(a.t().Radius.Dialog).Background(t.Background).Role(ui.RoleAlertDialog).
				Label(d.title).Description(d.detail).Shadow(0, 10, 30, 0, ui.RGBA(0, 0, 0, 0.3))
			panel.Children(func() {
				ui.Text(c, d.title).Bold().FontSize(t.FontSize + 1)
				if d.detail != "" {
					ui.Text(c, d.detail).TextColor(t.TextMuted).Wrap()
				}
				ui.Row(c).Gap(t.Space(2)).Justify(ui.End).Margin(t.Space(2), 0, 0, 0).Children(func() {
					if widget.Button(c.Key("del-ask-ok"), a.t(), d.verb).TextColor(t.Danger).Clicked() {
						ok = true
					}
					if widget.PrimaryButton(c.Key("del-ask-cancel"), a.t(), "取消").AutoFocus().Clicked() {
						cancel = true
					}
				})
			})
		})
	})
	if !ok && !cancel {
		return
	}
	yes := d.yes
	*d = deleteAsk{}
	if ok {
		yes()
	}
}

package main

import (
	"errors"
	"fmt"

	"github.com/egoist/mygo/ui"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/creds"
	"github.com/morn/buoy/core/migrate"
	"github.com/morn/buoy/desktop/widget"
)

func msgMigrated() string           { return "连接配置已转换" }
func msgMigrateFailedTitle() string { return "连接配置没能转换" }
func msgMigrateFailed(err error) string {
	return fmt.Sprintf("旧文件原样保留，数据没有载入。%v", err)
}
func msgKeyNotProtected() string { return "密码只做了混淆，未受系统保护" }
func msgNoticeOK() string        { return "知道了" }

// loadMasterKey is this installation's master key; TestMain replaces it to
// keep tests off the login keychain.
var loadMasterKey = creds.LoadOrCreateMasterKey

// noticeDialog is something the window says once and the user acknowledges:
// a title, a body and one button.
type noticeDialog struct {
	open                bool
	title, body, button string
}

// migrateOnStart converts dir from the old shape if it is in it. It returns
// the notice to show — the report, or why it failed — and, on failure, the
// error: the data is then not loaded, and the old files are as they were.
// Nil and nil when there was nothing to convert.
func (a *app) migrateOnStart(dir string) (*noticeDialog, error) {
	if !migrate.Needed(dir) {
		return nil, nil
	}
	fail := func(err error) (*noticeDialog, error) {
		return &noticeDialog{open: true, title: msgMigrateFailedTitle(), body: msgMigrateFailed(err), button: msgNoticeOK()}, err
	}
	key, _, err := loadMasterKey(dir)
	if err != nil {
		return fail(err)
	}
	src := migrate.Sources{}
	if a.api != nil {
		src.Keychain = a.api.keychain
	}
	rep, err := migrate.Run(dir, key, src)
	if err != nil {
		return fail(err)
	}
	return &noticeDialog{open: true, title: msgMigrated(), body: rep.Text(), button: msgNoticeOK()}, nil
}

// noticeDialogView draws the notice, if any, over the whole window.
func (a *app) noticeDialogView(c *ui.Context) {
	d := &a.notice
	if !d.open {
		return
	}
	t := c.Theme()
	done := false
	ui.Overlay(c, func() {
		back := ui.Box(c).Absolute().Left(0).Top(0).Right(0).Bottom(0).Center().
			Background(ui.RGBA(0, 0, 0, 0.4)).Modal()
		done = back.OverlayShortcut(0, ui.KeyEscape)
		back.Children(func() {
			panel := ui.Column(c).Width(t.Space(110)).Shrink(1).Padding(t.Space(5)).Gap(t.Space(3)).
				Radius(a.t().Radius.Dialog).Background(t.Background).Role(ui.RoleAlertDialog).
				Label(d.title).Shadow(0, 10, 30, 0, ui.RGBA(0, 0, 0, 0.3))
			panel.Children(func() {
				ui.Text(c, d.title).Bold().FontSize(t.FontSize + 1)
				ui.Text(c, d.body).TextColor(t.TextMuted).Wrap().Selectable()
				ui.Row(c).Justify(ui.End).Margin(t.Space(2), 0, 0, 0).Children(func() {
					if widget.PrimaryButton(c.Key("notice-ok"), a.t(), d.button).AutoFocus().Clicked() {
						done = true
					}
				})
			})
		})
	})
	if done {
		*d = noticeDialog{}
	}
}

// pwState is what a client's password looks like from here.
type pwState int

const (
	pwNone       pwState = iota // none set
	pwSet                       // set, and this installation can open it
	pwUnreadable                // sealed with a master key this one is not
)

func (s pwState) String() string {
	switch s {
	case pwSet:
		return "已设置"
	case pwUnreadable:
		return "需重新输入"
	}
	return "未设置"
}

// passwordState is c's password's state. One this installation cannot open
// (another machine's master key, a cleared keychain) is pwUnreadable, not an
// error: the user enters it again.
func (a *app) passwordState(c config.Client) pwState {
	if a.lib == nil {
		return pwNone
	}
	_, err := a.lib.Passwords.Get(c)
	switch {
	case err == nil:
		return pwSet
	case errors.Is(err, creds.ErrUndecryptable):
		return pwUnreadable
	}
	return pwNone
}

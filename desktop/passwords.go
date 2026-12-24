package main

import (
	"errors"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/creds"
	"github.com/morn/buoy/desktop/widget"
)

func msgKeyNotProtected() string { return "密码只做了混淆，未受系统保护" }

// loadMasterKey is this installation's master key; TestMain replaces it to
// keep tests off the login keychain.
var loadMasterKey = creds.LoadOrCreateMasterKey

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

// passMask is what a saved password shows as: the same row of dots, however
// long the password is.
const passMask = "\u2022\u2022\u2022\u2022\u2022\u2022\u2022\u2022"

// pwView is how the password field on screen looks: only one is at a time.
// 不跟着连接或客户端存：换一个、离开这一页，明文都该收起来。
type pwView struct {
	of      string // which field, and whose password
	drawn   bool   // drawn since the last frame began
	shown   bool   // the eye is open
	emptied bool   // the shown password was deleted: 删空了别又冒出来
	focused bool   // it had the focus the frame before
}

// frame begins a frame: a field the last one did not draw is hidden again.
func (v *pwView) frame() {
	if !v.drawn {
		*v = pwView{}
	}
	v.drawn = false
}

// pwInput is what a password field is to show.
type pwInput struct {
	key, of string // the input's key, and whose password it is
	// saved is the client whose password is used while none is typed, nil
	// for none; the eye shows it too. dots stands a row of dots for it.
	saved    *config.Client
	dots     bool
	hint     string
	disabled bool
}

// passwordInput draws p over *pw, the password typed, and reports whether the
// user changed it. 看一眼保存的密码不算改动：它只进输入框，不进 *pw。
func (a *app) passwordInput(c *ui.Context, p pwInput, pw *string) bool {
	v := &a.pwView
	if of := p.key + "/" + p.of; v.of != of {
		*v = pwView{of: of}
	}
	v.drawn = true
	value := *pw
	if value == "" && p.saved != nil {
		if v.shown && !v.emptied {
			value, _ = a.lib.Passwords.Get(*p.saved)
		} else if p.dots && !v.shown && !v.focused {
			value = passMask
		}
	}
	before, was := value, v.shown
	in := widget.PasswordInput(c, a.t(), p.key, &value, &v.shown, *pw != "" || p.saved != nil, connFieldW).
		Placeholder(p.hint).Label(msgPassword()).Disabled(p.disabled)
	v.focused = in.Focused()
	if v.shown != was {
		v.emptied = false
	}
	if value == before {
		return false
	}
	// 圆点只是「有密码」的样子，不是密码的一部分。
	if before == passMask {
		if value = strings.ReplaceAll(value, "\u2022", ""); value == "" {
			return false
		}
	}
	*pw, v.emptied = value, value == ""
	return true
}

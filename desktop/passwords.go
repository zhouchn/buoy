package main

import (
	"errors"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/creds"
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

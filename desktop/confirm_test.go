package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// 确认是盖住整个窗口的弹窗，不跟着页面走：在别的页上问，也看得见；取消
// 就什么都不删，弹窗随之消失。
func TestDeleteAskIsWindowDialogAndCancelKeeps(t *testing.T) {
	a := envApp(t)
	a.askDeleteEnv("alpha")
	title, _ := msgDeleteEnvAsk("alpha", nil)
	a.section = "cases"
	tt := ui.NewTester(a.view, 1200, 700)
	if !tt.HasText(title) {
		t.Fatalf("换了页弹窗也该在; texts %q", tt.Texts())
	}
	if err := tt.Click("取消"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.delAsk.open || tt.HasText(title) {
		t.Error("取消后弹窗应关掉")
	}
	if len(a.lib.Cfg.Environments) != 3 {
		t.Error("取消不该删")
	}
}

// 取消是默认按钮：弹出来直接回车是不删；Esc 也是不删。
func TestDeleteAskEnterAndEscapeKeep(t *testing.T) {
	for _, key := range []ui.Key{ui.KeyEnter, ui.KeyEscape} {
		a := envApp(t)
		tt := ui.NewTester(a.view, 1200, 700)
		a.askDeleteEnv("alpha")
		tt.Frame()
		tt.Frame() // AutoFocus 落到取消上
		tt.Key(0, key)
		tt.Frame()
		if a.delAsk.open {
			t.Errorf("按 %v 后弹窗应关掉", key)
		}
		if len(a.lib.Cfg.Environments) != 3 {
			t.Errorf("按 %v 不该删", key)
		}
	}
}

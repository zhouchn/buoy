package widget

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/morn/buoy/desktop/theme"
)

// 按钮左右按 Controls.Button 留白，不按库的 3.5 个 Spacing；上下不动，和库的
// 按钮（以及同一行的输入框）一样高。
func TestButtonPadsItsSidesByTheToken(t *testing.T) {
	tok := theme.For(false, ui.Preferences{})
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(tok.UI)
		ui.Row(c).Gap(10).Padding(10).AlignItems(ui.Start).Children(func() {
			ui.Button(c.Key("lib"), "保存").Label("库")
			Button(c.Key("ours"), tok, "保存").Label("我们")
		})
	}, 400, 200)
	lib, _ := tt.Find("库")
	ours, _ := tt.Find("我们")
	if want := 2 * (tok.UI.Space(3.5) - tok.Control.Button.X); lib.W-ours.W != want {
		t.Errorf("比库的按钮窄 %v，want %v（两边各 %v → %v）", lib.W-ours.W, want, tok.UI.Space(3.5), tok.Control.Button.X)
	}
	if lib.H != ours.H {
		t.Errorf("高度 %v，库的是 %v：同一行会对不齐", ours.H, lib.H)
	}
}

// 图标按钮是 Controls.Icon 见方的，名字就是它的提示：只有图标的按钮得说出
// 它是干什么的。
func TestIconButtonIsASquareNamedByItsLabel(t *testing.T) {
	tok := theme.For(false, ui.Preferences{})
	clicked := false
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(tok.UI)
		ui.Column(c).Padding(10).AlignItems(ui.Start).Children(func() {
			if IconButton(c.Key("x"), tok, "删除这一行", CloseIcon).Clicked() {
				clicked = true
			}
		})
	}, 200, 200)
	r, ok := tt.Find("删除这一行")
	if !ok {
		t.Fatalf("图标按钮没有名字; texts %q", tt.Texts())
	}
	if r.W != tok.Control.Icon || r.H != tok.Control.Icon {
		t.Errorf("图标按钮 %v×%v，want %v 见方", r.W, r.H, tok.Control.Icon)
	}
	if err := tt.Click("删除这一行"); err != nil {
		t.Fatal(err)
	}
	if !clicked {
		t.Error("点了没反应")
	}
}

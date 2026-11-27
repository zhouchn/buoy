package widget

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/morn/buoy/desktop/theme"
)

// 勾那一栏只在有一项带勾时才留：一项都没勾（「环境」还没选）时字贴着菜单项
// 左边，不空出一截莫名其妙的缩进；有勾时每一行都留，字对齐。
func TestDropdownMarkColumnOnlyWhenChecked(t *testing.T) {
	tok := theme.For(false, ui.Preferences{})
	var st MenuState
	entries := []MenuItem{
		{Key: "test", Label: "test", Do: func() {}},
		{Key: "pre", Label: "pre", Do: func() {}},
	}
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Padding(20).Children(func() { Dropdown(c, tok, &st, "env", "环境", entries) })
	}, 400, 300)
	// textIndent is how far into item s's row its first ink is.
	textIndent := func(s string) float32 {
		r, ok := tt.Find(s)
		if !ok {
			t.Fatalf("菜单里没有 %q; texts %q", s, tt.Texts())
		}
		img := tt.Image()
		for x := int(r.X); x < int(r.X+r.W); x++ {
			for y := int(r.Y); y < int(r.Y+r.H); y++ {
				if c := img.RGBAAt(x, y); int(c.R)+int(c.G)+int(c.B) < 3*128 {
					return float32(x) - r.X
				}
			}
		}
		t.Fatalf("%q 那一行没有字", s)
		return 0
	}

	if err := tt.Click("环境"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	ms := tok.Menu
	if got := textIndent("test"); got > ms.Item.X+2 {
		t.Errorf("没有一项带勾，字却离行首 %v（该是 Menu.Item.X=%v 左右）", got, ms.Item.X)
	}
	if err := tt.Click("pre"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	entries[1].Checked = true
	if err := tt.Click("环境"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	// 没勾的「test」也要让出勾那一栏，和带勾的「pre」的字对齐。
	if got := textIndent("test"); got < ms.Item.X+ms.Mark+ms.MarkGap-1 {
		t.Errorf("有一项带勾时，没勾的那行没留出勾那一栏：字离行首 %v", got)
	}
}

// 菜单的键盘：↑ 在没有高亮时落到最后一项能选的，上下键跳过禁用项，Enter 选
// 中并收起；点禁用项既不选也不收。
func TestMenuKeysSkipDisabled(t *testing.T) {
	tok := theme.For(false, ui.Preferences{})
	var st MenuState
	var picked string
	items := []MenuItem{
		{Key: "a", Label: "甲", Do: func() { picked = "a" }},
		{Key: "b", Label: "乙", Disabled: true, Do: func() { picked = "b" }},
		{Key: "c", Label: "丙", Do: func() { picked = "c" }},
		{Key: "d", Label: "丁", Disabled: true, Do: func() { picked = "d" }},
	}
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Padding(20).Children(func() { Dropdown(c, tok, &st, "k", "选", items) })
	}, 400, 300)
	if err := tt.Click("选"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !st.Shows("k") || st.Highlighted() != -1 {
		t.Fatalf("点开后 Shows=%v Highlighted=%d，want true、-1", st.Shows("k"), st.Highlighted())
	}
	tt.Key(0, ui.KeyUp)
	tt.Frame()
	if st.Highlighted() != 2 {
		t.Fatalf("↑ 落在第 %d 项，want 2（「丁」不能选）", st.Highlighted())
	}
	tt.Key(0, ui.KeyUp)
	tt.Frame()
	if st.Highlighted() != 0 {
		t.Fatalf("再 ↑ 落在第 %d 项，want 0（跳过「乙」）", st.Highlighted())
	}
	if err := tt.Click("乙"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if picked != "" || !st.Shows("k") {
		t.Fatalf("点了禁用项：picked=%q、菜单开着=%v", picked, st.Shows("k"))
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if picked != "a" || st.Owner() != "" {
		t.Errorf("Enter 后 picked=%q、Owner=%q，want a 且收起", picked, st.Owner())
	}
}

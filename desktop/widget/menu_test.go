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

// 多选菜单：选了不关，搜索框接着打字（空格也是字），方向键和回车照样选。
func TestMultiSelectStaysOpen(t *testing.T) {
	tok := theme.For(false, ui.Preferences{})
	var m MenuState
	on := map[string]bool{}
	search, made := "", false
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Padding(20).FillWidth().Children(func() {
			items := []MenuItem{}
			for _, k := range []string{"甲", "乙"} {
				items = append(items, MenuItem{Key: k, Label: k, Note: "在" + k, Keep: true, Checked: on[k], Do: func() { on[k] = !on[k] }})
			}
			items = append(items, MenuItem{Key: "new", Label: "新建", SepAbove: true, Do: func() { made = true }})
			MultiSelect(c, tok, &m, "ms", "已选", MenuSpec{Title: "选几个", KeyPrefix: "ms-", Items: items, Search: &search, SearchHint: "搜索"})
		})
	}, 400, 300)
	click := func(s string) {
		t.Helper()
		if err := tt.Click(s); err != nil {
			t.Fatalf("%v %q", err, tt.Texts())
		}
		tt.Frame()
	}
	click("选几个")
	click("甲")
	click("乙")
	click("甲")
	if on["甲"] || !on["乙"] || !m.Shows("ms") || !tt.HasText("在甲") {
		t.Errorf("on=%v 开着=%v", on, m.Shows("ms"))
	}
	click("搜索")
	tt.Type("a b")
	tt.Frame()
	if search != "a b" {
		t.Errorf("搜索框里是 %q", search)
	}
	m.hi = -1
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if !on["甲"] || !m.Shows("ms") {
		t.Errorf("回车没选上: %v", on)
	}
	click("新建")
	if !made || m.Shows("ms") {
		t.Error("不带 Keep 的一项应照常收起菜单")
	}
}

// 多选菜单和别的菜单一个样子：勾就是 ✓，不另画方框；「新建」的 + 占勾那一
// 栏，字和上面各项对齐；地址靠右，收成一条边。
func TestMultiSelectLooksLikeOtherMenus(t *testing.T) {
	tok := theme.For(false, ui.Preferences{})
	var m MenuState
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Padding(20).FillWidth().Children(func() {
			MultiSelect(c, tok, &m, "ms", "已选", MenuSpec{Title: "选几个", KeyPrefix: "ms-", Items: []MenuItem{
				{Key: "a", Label: "Haa", Note: "near", Keep: true, Do: func() {}},
				{Key: "b", Label: "Hbbbbbbb", Note: "far away", Keep: true, Do: func() {}},
				{Key: "new", Label: "Hnew", Icon: PlusIcon, SepAbove: true, Do: func() {}},
			}})
		})
	}, 400, 300)
	if err := tt.Click("选几个"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	// ink is the first and last dark column of the row holding s.
	img := tt.Image()
	ink := func(s string, from, to float32) (first, last int) {
		t.Helper()
		r, ok := tt.Find(s)
		if !ok {
			t.Fatalf("没有 %q: %q", s, tt.Texts())
		}
		first = -1
		for x := int(r.X + from); x < int(r.X+min(to, r.W)); x++ {
			for y := int(r.Y) + 2; y < int(r.Y+r.H)-2; y++ {
				if p := img.RGBAAt(x, y); int(p.R)+int(p.G)+int(p.B) < 3*150 {
					if first < 0 {
						first = x
					}
					last = x
				}
			}
		}
		return first, last
	}
	mark := tok.Menu.Item.X + tok.Menu.Mark + tok.Menu.MarkGap/2
	if x, _ := ink("Haa", 0, mark); x >= 0 {
		t.Errorf("没选的一项在勾那一栏画了东西（x=%d）", x)
	}
	if x, _ := ink("Hnew", 0, mark); x < 0 {
		t.Error("「新建」的 + 应在勾那一栏")
	}
	a, aEnd := ink("Haa", mark, 1000)
	b, bEnd := ink("Hbbbbbbb", mark, 1000)
	n, _ := ink("Hnew", mark, 1000)
	if a != b || a != n {
		t.Errorf("字没对齐: %d %d %d", a, b, n)
	}
	if d := aEnd - bEnd; d < -2 || d > 2 {
		t.Errorf("右边的小字没靠右对齐: %d %d", aEnd, bEnd)
	}
}

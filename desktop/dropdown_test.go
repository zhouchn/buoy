package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// 工具栏的计划下拉框：点开是画在窗口里的菜单，选中的那项带勾；「存成计划」
// 不能用时点了没反应、菜单也不关；选一项就换计划、菜单收起。
func TestPlanDropdown(t *testing.T) {
	lib, _ := planLibrary(t)
	a := &app{lib: lib, section: "reports", selectedPlan: "smoke", sidebarHidden: true}
	a.mock = newMockState()
	a.conn = testConnState(t)
	tt := ui.NewTester(a.view, 1200, 700)
	if err := tt.Click("冒烟"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tt.Menu() != nil {
		t.Fatalf("弹出的是系统菜单 %v，应画在窗口里", tt.Menu())
	}
	if a.dropdownState.owner != "plan-picker" || !tt.HasText(msgSavePickAsPlan()) {
		t.Fatalf("点了计划按钮菜单没开; texts %q", tt.Texts())
	}
	if err := tt.Click(msgSavePickAsPlan()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.dropdownState.owner != "plan-picker" {
		t.Error("点了不能用的「存成计划」，菜单却关了")
	}
	if err := tt.Click("拼错"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.selectedPlan != "typo" {
		t.Errorf("从下拉框选了「拼错」，计划是 %q", a.selectedPlan)
	}
	if a.dropdownState.owner != "" {
		t.Error("选完一项菜单没收起")
	}
}

// 键盘：按钮有焦点时 ↓ 打开，↑↓ 跳过不能选的项，Enter 选中。
func TestPlanDropdownKeys(t *testing.T) {
	lib, _ := planLibrary(t)
	a := &app{lib: lib, section: "reports", selectedPlan: "smoke", sidebarHidden: true}
	a.mock = newMockState()
	a.conn = testConnState(t)
	tt := ui.NewTester(a.view, 1200, 700)
	if err := tt.Click("冒烟"); err != nil { // 开
		t.Fatal(err)
	}
	tt.Frame()
	// ↑ 从无高亮开始到最后一项能选的：「存成计划」此时不能用，落在它上面那项。
	tt.Key(0, ui.KeyUp)
	tt.Frame()
	plans := a.lib.PlanList()
	if a.dropdownState.hi != len(plans)-1 {
		t.Fatalf("↑ 高亮在第 %d 项，want %d（跳过不能用的「存成计划」）", a.dropdownState.hi, len(plans)-1)
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if want := plans[len(plans)-1].ID; a.selectedPlan != want {
		t.Errorf("Enter 选的是 %q，want %q", a.selectedPlan, want)
	}
}

// 勾那一栏只在有一项带勾时才留：一项都没勾（「环境」还没选）时字贴着菜单项
// 左边，不空出一截莫名其妙的缩进；有勾时每一行都留，字对齐。
func TestDropdownMarkColumnOnlyWhenChecked(t *testing.T) {
	a := &app{}
	entries := []menuEntry{
		{key: "test", label: "test", do: func() {}},
		{key: "pre", label: "pre", do: func() {}},
	}
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Padding(20).Children(func() { a.dropdown(c, "env", "环境", entries) })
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
	ms := a.t().Menu
	if got := textIndent("test"); got > ms.Item.X+2 {
		t.Errorf("没有一项带勾，字却离行首 %v（该是 Menu.Item.X=%v 左右）", got, ms.Item.X)
	}
	if err := tt.Click("pre"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	entries[1].checked = true
	if err := tt.Click("环境"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	// 没勾的「test」也要让出勾那一栏，和带勾的「pre」的字对齐。
	if got := textIndent("test"); got < ms.Item.X+ms.Mark+ms.MarkGap-1 {
		t.Errorf("有一项带勾时，没勾的那行没留出勾那一栏：字离行首 %v", got)
	}
}

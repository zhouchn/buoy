package widget

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/morn/buoy/desktop/theme"
)

// 超时和端口的框只收数字：敲进去的字母不进框。
func TestDigitsInputTakesDigitsOnly(t *testing.T) {
	tok := theme.For(false, ui.Preferences{})
	s := ""
	tt := ui.NewTester(func(c *ui.Context) {
		DigitsInput(c.Key("n"), tok, &s).Label("数字")
	}, 300, 100)
	if err := tt.Click("数字"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Type("12ab3")
	tt.Frame()
	if s != "123" {
		t.Errorf("应只留下数字 123，得到 %q", s)
	}
}

// comboTester shows a ComboInput over *value with one item, and where the
// input was laid out.
func comboTester(m *MenuState, value *string, items ...MenuItem) (*ui.Tester, *ui.Rect) {
	tok := theme.For(false, ui.Preferences{})
	field := new(ui.Rect)
	return ui.NewTester(func(c *ui.Context) {
		ui.Row(c).Padding(20).FillWidth().Children(func() {
			in := ComboInput(c, tok, m, "role", value, MenuSpec{Title: "选角色", KeyPrefix: "role-", Items: items})
			in.Label("角色")
			*field = in.Bounds()
		})
	}, 400, 200), field
}

// 下拉输入框是一个整体：箭头在框里，菜单和框左右对齐，不是框外另挂一个
// 按钮、菜单从按钮底下往右冒出去。
func TestComboInputMenuLinesUpWithInput(t *testing.T) {
	var m MenuState
	value := "设备"
	tt, field := comboTester(&m, &value, MenuItem{Key: "a", Label: "后台", Do: func() { value = "后台" }})
	tt.Frame()
	tt.Frame()
	arrow, ok := tt.Find("选角色")
	if !ok || arrow.X < field.X || arrow.X+arrow.W > field.X+field.W || arrow.Y < field.Y || arrow.Y+arrow.H > field.Y+field.H {
		t.Fatalf("箭头 %+v 应在输入框 %+v 里", arrow, *field)
	}
	if err := tt.Click("选角色"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	item, ok := tt.Find("后台")
	if !ok {
		t.Fatalf("菜单没开: %q", tt.Texts())
	}
	left, right := item.X-field.X, field.X+field.W-item.X-item.W
	if left < 0 || left > 10 || right < 0 || right > 10 {
		t.Errorf("菜单项 %+v 没和输入框 %+v 左右对齐", item, *field)
	}
	if err := tt.Click("后台"); err != nil {
		t.Fatal(err)
	}
	if value != "后台" || m.Owner() != "" {
		t.Errorf("value=%q owner=%q", value, m.Owner())
	}
}

// 先点进框再开菜单，菜单开得了；开着时点回框里接着打字，菜单收起来。
func TestComboInputTypingClosesMenu(t *testing.T) {
	var m MenuState
	value := ""
	tt, field := comboTester(&m, &value, MenuItem{Key: "a", Label: "后台", Do: func() {}})
	tt.Frame()
	tt.Frame()
	into := func() { tt.ClickAt(field.X+20, field.Y+field.H/2); tt.Frame() }
	into()
	if err := tt.Click("选角色"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !m.Shows("role") {
		t.Fatal("菜单没开")
	}
	into()
	tt.Type("运")
	tt.Frame()
	if m.Shows("role") || value != "运" {
		t.Errorf("菜单开着=%v value=%q", m.Shows("role"), value)
	}
}

// 没有可选的就是普通输入框，不留一个点了没反应的箭头。
func TestComboInputWithoutItemsHasNoArrow(t *testing.T) {
	var m MenuState
	value := ""
	tt, _ := comboTester(&m, &value)
	tt.Frame()
	if _, ok := tt.Find("选角色"); ok {
		t.Error("没有可选的却有箭头")
	}
}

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

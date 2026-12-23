package widget

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/morn/buoy/desktop/theme"
)

// 各段按自己的字宽，长短不一也不能把长的截成「m…」：段平分宽度时就会这样。
func TestSegmentedShowsEveryLabelWhole(t *testing.T) {
	tok := theme.For(false, ui.Preferences{})
	labels := []string{"mqtt", "mqtts", "ws", "wss"}
	sel := 0
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(tok.UI)
		ui.Column(c).Padding(10).AlignItems(ui.Start).Children(func() {
			for _, l := range labels {
				ui.Text(c, "a"+l).Label("ref-" + l).SingleLine()
			}
			Segmented(c.Key("s"), tok, &sel, labels...)
		})
	}, 400, 300)
	for _, l := range labels {
		got, ok := tt.Find(l)
		ref, _ := tt.Find("ref-" + l)
		// 参照多一个字母 a，段里的字至少该有它减去一个字母那么宽。
		if !ok || got.W < ref.W-10 {
			t.Errorf("%s 只有 %v 宽，完整的约 %v", l, got.W, ref.W)
		}
	}
}

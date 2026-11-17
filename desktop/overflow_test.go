package main

// 任何分区都不得有元素溢出窗口右边。
//
// 这条是看着截图写的：连接页的「订阅」「发送」按钮和消息流的「内容」列
// 当时都被切在窗口外。根因是这个工具包的布局——Grow 的子项会撑过父容器，
// 而 FillWidth 在 Grow 撑出来的父容器里解析到的参照宽度是错的。两者都不会
// 报错，只会把东西画到窗口外面，无窗口测试里也看不出来，除非量几何。
import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// 每个分区都不得有元素溢出窗口右边。
func TestNoSectionOverflowsTheWindow(t *testing.T) {
	const w, h = 960, 640
	labels := map[string][]string{
		"connect":   {"地址", "订阅", "发送", "消息流", "内容", "把这几步存成用例"},
		"targets":   {"目标", "中国", "解锁", "凭证别名 cn-prod"},
		"paramsets": {"参数集", "全局参数 —— 覆盖所有用例"},
		"cases":     {"用例", "YAML", "保存", "添加步骤"},
		"history":   {"历史报告", "通过 30"},
	}
	for _, sec := range []string{"connect", "targets", "paramsets", "cases", "history"} {
		a := &app{section: sec, ws: testWorkspace(t)}
		a.mock = newMockState()
		a.mock.connected = true
		a.mock.setIdx, a.mock.caseIdx, a.mock.reportIdx = 0, 0, 0
		tt := ui.NewTester(a.view, w, h)
		for _, label := range labels[sec] {
			r, ok := tt.Find(label)
			if !ok {
				continue
			}
			if r.X+r.W > w+0.5 {
				t.Errorf("[%s] %q 溢出窗口右边: X=%.1f W=%.1f 右缘=%.1f", sec, label, r.X, r.W, r.X+r.W)
			}
		}
	}
}

// 工作区控件钉在侧栏底部，且不得被顶出窗口下边。
//
// 和溢出那条同源：Grow 的子项会撑过父容器。侧栏导航占满剩余高度、工作区
// 那一行跟在它后面，一旦 Grow 失控，这一行会被推到窗口外面而测试照样全绿。
func TestWorkspaceBarIsPinnedToTheSidebarBottom(t *testing.T) {
	const w, h = 960, 640
	a := &app{section: "results", ws: testWorkspace(t)}
	a.mock = newMockState()
	tt := ui.NewTester(a.view, w, h)

	bar, ok := tt.Find(msgWorkspaceLabel())
	if !ok {
		t.Fatalf("侧栏底部没有工作区控件，texts %q", tt.Texts())
	}
	if bar.Y+bar.H > h {
		t.Errorf("工作区控件被顶出窗口下边: Y=%.1f H=%.1f 下缘=%.1f", bar.Y, bar.H, bar.Y+bar.H)
	}
	// 它在下半屏，而不是跟着导航项挤在顶上。
	if bar.Y < h/2 {
		t.Errorf("工作区控件没有钉在底部: Y=%.1f（窗口高 %d）", bar.Y, h)
	}
	// 六项导航从顶部开始，不再被工作区按钮挤下去。
	first, ok := tt.Find(sidebarItems[0].label)
	if !ok {
		t.Fatalf("侧栏第一项不见了，texts %q", tt.Texts())
	}
	if first.Y > 40 {
		t.Errorf("侧栏第一项不在顶部: Y=%.1f", first.Y)
	}
}

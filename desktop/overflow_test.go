package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// 内容区不得有东西被窗口右缘切掉。
//
// 这条是看着真实截图写的，而且**第一版是按文字位置写的，它放行了一个明显
// 被切掉的界面**：tt.Find 量的是文字元素，而文字都在容器左边，容器本身超出
// 窗口多少它一无所知。所以这里改成查渲染出来的像素。
//
// 根因是这个工具包的两条布局行为，都不报错、只把东西画到窗口外面：
//   - Grow 的列没有确定宽度：子项的最大内容宽度（比如消息流表格的列宽之和）
//     把行撑爆后，Grow 没有剩余空间可分。要加 MinWidth(0) 才允许它收缩。
//   - FillWidth 与 Padding 用在同一个元素上，宽度算的是内容盒、内边距加在
//     外面，于是比父容器宽一整个内边距。
func TestNoSectionIsClippedByTheWindowEdge(t *testing.T) {
	const w, h = 1100, 720
	for _, sec := range []string{"connect", "results", "history", "cases", "targets", "paramsets"} {
		a := &app{section: sec, ws: testWorkspace(t)}
		a.mock = newMockState()
		a.mock.setIdx, a.mock.caseIdx, a.mock.reportIdx = 0, 0, 0
		tt := ui.NewTester(a.view, w, h)
		img := tt.Image()

		var bg ui.Color
		ui.NewTester(func(c *ui.Context) { bg = c.Theme().Background; ui.Text(c, "x") }, 10, 10)

		// 跳过顶部工具栏：它按设计就是一条通栏。
		for y := 70; y < h-8; y += 10 {
			px := img.RGBAAt(w-1, y)
			if px.R != bg.R || px.G != bg.G || px.B != bg.B {
				t.Errorf("[%s] y=%d 处内容顶到了窗口右缘 rgb(%d,%d,%d)，右侧没有留白——很可能被切掉了",
					sec, y, px.R, px.G, px.B)
				break
			}
		}
	}
}

// 工作区控件钉在侧栏底部，且不得被顶出窗口下边。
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
	if bar.Y < h/2 {
		t.Errorf("工作区控件没有钉在底部: Y=%.1f（窗口高 %d）", bar.Y, h)
	}
	first, ok := tt.Find(sidebarItems[0].label)
	if !ok {
		t.Fatalf("侧栏第一项不见了，texts %q", tt.Texts())
	}
	if first.Y > 40 {
		t.Errorf("侧栏第一项不在顶部: Y=%.1f", first.Y)
	}
}

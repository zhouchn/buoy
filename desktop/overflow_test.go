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
	for _, sec := range []string{"connect", "reports", "cases"} {
		a := &app{section: sec, lib: testLibrary(t)}
		a.mock = newMockState()
		a.conn = testConnState(t)
		tt := ui.NewTester(a.view, w, h)
		img := tt.Image()

		// 背景色要从**这一帧自己**的主题里取。这里原先另开一个 tester 读
		// c.Theme().Background，取到的是库的默认主题——和 a.view 用
		// theme.Apply 装上的那一套没有任何关系。两者碰巧都是白的时候这条
		// 测试照常通过，换一套配色之后它把整片正常留白判成「被切掉」。
		// a.tok 是 view 刚刚装上的那一套，不会错。
		bg := a.t().UI.Background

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

// 默认窗口尺寸下，侧栏每一项都要完整装在窗口里。侧栏是可滚动的，所以挤出去
// 不会报错，只会安静地让人够不着最后一项「报告」——测试人员的落点。
func TestSidebarFitsTheDefaultWindow(t *testing.T) {
	// main.go 开窗用的尺寸。
	const w, h = 960, 640
	a := &app{section: "reports", lib: testLibrary(t)}
	a.mock = newMockState()
	a.conn = testConnState(t)
	tt := ui.NewTester(a.view, w, h)

	for _, it := range sidebarItems {
		r, ok := tt.Find(it.label)
		if !ok {
			t.Fatalf("侧栏缺少 %q，texts %q", it.label, tt.Texts())
		}
		if r.Y+r.H > h {
			t.Errorf("「%s」被挤出窗口下边: 下缘=%.1f（窗口高 %d）", it.label, r.Y+r.H, h)
		}
	}
}

// 整页滚动的页面，滚动条挨着窗口右缘：页面的留白在滚动区里面。留白原先
// 套在滚动区外面，滚动条就悬在离窗口边近 20 的地方。
func TestPageScrollbarHugsTheWindowEdge(t *testing.T) {
	const w, h = 1100, 240 // 矮到每一页都得滚
	for _, sec := range []string{"connect", "catalog", "reports"} {
		a := &app{section: sec, lib: matrixLibrary(t)}
		a.mock = newMockState()
		a.conn = testConnState(t)
		tt := ui.NewTester(a.view, w, h)
		tt.Move(w-100, h-60) // 滚动条只在鼠标停在滚动区里时才画
		tt.Frame()
		img := tt.Image()
		bg := a.t().UI.Background

		// 从右往左找第一列画了东西的：就是滚动条的右缘。
		right := 0
		for x := w - 1; x > w-60 && right == 0; x-- {
			for y := 70; y < h; y++ {
				px := img.RGBAAt(x, y)
				if px.R != bg.R || px.G != bg.G || px.B != bg.B {
					right = x + 1
					break
				}
			}
		}
		if gap := w - right; gap > 4 {
			t.Errorf("[%s] 滚动条离窗口右缘 %d，应该挨着", sec, gap)
		}
	}
}

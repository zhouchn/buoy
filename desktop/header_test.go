package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// 每一页的标题都在窗口顶上那一行：和红绿灯同一行、竖直居中对齐，不随页面
// 内容滚动。标题原先画在各页自己的滚动区里，往下一滚就跟着内容走了，顶上
// 只剩一条空着的拖动带——和 Claude 那种「顶栏常驻、写着现在在哪儿」的窗口
// 不是一回事。
func TestPageTitleSitsInTheTitleBarRow(t *testing.T) {
	bar := ui.TitleBar{Height: 40, Left: 84}
	// 侧栏藏起来量：侧栏开着时，标题多半和侧栏列表里选中的那一项同名，
	// tt.Find 只认第一个，量到的会是侧栏。侧栏开着时的那一行见下一条测试。
	for _, it := range sidebarItems {
		a := &app{section: it.id, lib: matrixLibrary(t), sidebarHidden: true}
		a.mock = newMockState()
		a.conn = testConnState(t)
		tt := ui.NewTester(a.view, 1100, 360)
		tt.SetTitleBar(bar)
		tt.Frame()

		title := a.pageTitle()
		if it.id == "reports" {
			// 矩阵页不画标题（第 4 期）：顶栏从「计划 ▾」开始，量它的标签。
			title = msgPlanLabel()
		}
		r, ok := tt.Find(title)
		if !ok {
			t.Fatalf("[%s] 顶栏缺标题 %q; texts %q", it.id, title, tt.Texts())
		}
		if mid := r.Y + r.H/2; mid < bar.Height/2-3 || mid > bar.Height/2+3 {
			t.Errorf("[%s] 标题竖直中心 %.1f，不和红绿灯（中心 %.1f）同一行", it.id, mid, bar.Height/2)
		}
		// 标题要让开红绿灯和侧栏按钮。
		if r.X < bar.Left {
			t.Errorf("[%s] 标题 x=%.1f 压在窗口按钮上", it.id, r.X)
		}

		// 往下滚内容区，标题不动。
		tt.Scroll(700, 250, 0, -400)
		tt.Frame()
		if r2, ok := tt.Find(title); !ok || r2.Y != r.Y {
			t.Errorf("[%s] 滚动后标题从 y=%.1f 变成 %.1f (found=%v)", it.id, r.Y, r2.Y, ok)
		}
	}
}

// 侧栏开着时，顶栏这一行也和红绿灯对齐：拿只在顶栏出现的「跑一轮」量。
func TestToolbarRowIsLevelWithTheWindowControls(t *testing.T) {
	bar := ui.TitleBar{Height: 40, Left: 84}
	a := &app{section: "reports", lib: matrixLibrary(t)}
	a.mock = newMockState()
	a.conn = testConnState(t)
	tt := ui.NewTester(a.view, 1100, 500)
	tt.SetTitleBar(bar)
	tt.Frame()
	r, ok := tt.Find(msgStartRun())
	if !ok {
		t.Fatalf("没有「%s」; texts %q", msgStartRun(), tt.Texts())
	}
	if mid := r.Y + r.H/2; mid < bar.Height/2-3 || mid > bar.Height/2+3 {
		t.Errorf("「%s」竖直中心 %.1f，不和红绿灯（中心 %.1f）同一行", msgStartRun(), mid, bar.Height/2)
	}
}

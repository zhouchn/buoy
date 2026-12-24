package main

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/morn/buoy/core/engine"
	"github.com/morn/buoy/core/suite"
	"github.com/morn/buoy/desktop/widget"
)

// 运行控件只在报告页：选范围、跑、看矩阵是同一件事。别的页是来改配置的，
// 顶上再挂一个「计划 全部」会和侧栏里选中的那个打架。
func TestRunControlIsOnlyOnReports(t *testing.T) {
	lib := matrixLibrary(t)

	for _, it := range sidebarItems {
		t.Run(it.id, func(t *testing.T) {
			a := &app{lib: lib, section: it.id}
			a.conn = testConnState(t)
			tt := ui.NewTester(a.view, 1200, 700)
			// 按钮按点得到算，不按 HasText：计划页的预检那句话里也有「跑一轮」三个字。
			has := tt.Click(msgStartRun()) == nil
			want := it.id == "reports"
			if has != want {
				t.Errorf("section %q: 有「%s」=%v，期望 %v; texts: %q",
					it.id, msgStartRun(), has, want, tt.Texts())
			}
		})
	}
}

// 数据还没载入时不出现「跑一轮」：它什么都跑不了，点了也没有反馈，
// 留着就是一个死按钮。
func TestNoRunControlWithoutALibrary(t *testing.T) {
	for _, it := range sidebarItems {
		a := &app{section: it.id}
		a.conn = testConnState(t)
		tt := ui.NewTester(a.view, 1200, 700)
		if tt.HasText(msgStartRun()) {
			t.Errorf("section %q 没有数据却显示了「%s」", it.id, msgStartRun())
		}
	}
}

// TestRunUsesAllCasesAndAllTargets: 没选计划（= 内置的「全部」）时，startRun
// 传给 RunOptions 的 TargetIDs 为空切片（= 全部环境），Tags 也为空，用例是
// 全部。
func TestRunUsesAllCasesAndAllTargets(t *testing.T) {
	lib := matrixLibrary(t)

	var captured engine.RunOptions
	var ran []suite.Case
	var called bool
	a := &app{
		lib:     lib,
		section: "reports",
		api:     &API{},
		testLaunchHook: func(cases []suite.Case, opts engine.RunOptions) {
			captured = opts
			ran = cases
			called = true
		},
	}

	a.startRun()

	if !called {
		t.Fatal("startRun did not reach the launch path")
	}
	if len(captured.EnvIDs) != 0 {
		t.Errorf("TargetIDs = %v, want empty (= all targets)", captured.EnvIDs)
	}
	if len(captured.Tags) != 0 {
		t.Errorf("Tags = %v, want empty (= all cases)", captured.Tags)
	}
	if len(ran) != 3 {
		t.Errorf("ran %d cases, want all 3", len(ran))
	}
}

// 顶部那条工具栏不许再长高。
//
// 全屏时它最吃亏：macOS 鼠标上划划出来的那层（菜单栏 + 标题栏）正好压在它
// 上面，两者又是同一个底色，于是读成一整条特别厚的窗口头——「比 Claude 的
// 还宽」说的就是这个。窗口模式下看不出来，所以这条栏加厚几点不会有任何别的
// 测试失败，只会在全屏时还回来。
//
// 42 点是「一个按钮加上下各一个间距单位」的量；这里量的是按钮里那行字的
// 下缘，所以留了一点余量。真要加东西进来（比如第二行控件），改这个数之前
// 先在全屏下看一眼。
func TestToolbarStaysThin(t *testing.T) {
	a := &app{section: "reports", lib: testLibrary(t)}
	a.conn = testConnState(t)
	tt := ui.NewTester(a.view, 960, 640)

	r, ok := tt.Find(msgStartRun())
	if !ok {
		t.Fatalf("工具栏里没有「%s」，texts %q", msgStartRun(), tt.Texts())
	}
	const maxBottom = 32
	if r.Y+r.H > maxBottom {
		t.Errorf("工具栏变厚了：「%s」下缘=%.1f，上限 %d", msgStartRun(), r.Y+r.H, maxBottom)
	}
}

// 下拉框：点开是画在窗口里的菜单；不能用的项点了没反应、菜单也不关；选一项就
// 换过去、菜单收起。键盘 ↑ 跳过不能选的项，Enter 选中。
func TestDropdown(t *testing.T) {
	var st widget.MenuState
	th := (&app{}).t()
	got := ""
	tt := ui.NewTester(func(c *ui.Context) {
		widget.Dropdown(c, th, &st, "dd", "现在的", []widget.MenuItem{
			{Key: "a", Label: "甲", Do: func() { got = "a" }},
			{Key: "b", Label: "乙", Do: func() { got = "b" }},
			{Key: "off", Label: "不能用", Disabled: true, Do: func() { got = "off" }},
		})
	}, 400, 400)
	click := func(s string) {
		t.Helper()
		if err := tt.Click(s); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	click("现在的")
	if tt.Menu() != nil || !st.Shows("dd") {
		t.Fatalf("菜单应画在窗口里: %q", tt.Texts())
	}
	click("不能用")
	if !st.Shows("dd") || got != "" {
		t.Errorf("点了不能用的项: 菜单开着 %v，选了 %q", st.Shows("dd"), got)
	}
	click("甲")
	if got != "a" || st.Owner() != "" {
		t.Errorf("选了 %q，菜单属主 %q", got, st.Owner())
	}
	click("现在的")
	tt.Key(0, ui.KeyUp)
	tt.Frame()
	if st.Highlighted() != 1 {
		t.Fatalf("↑ 高亮在第 %d 项，want 1（跳过不能用的）", st.Highlighted())
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if got != "b" {
		t.Errorf("Enter 选的是 %q，want b", got)
	}
}

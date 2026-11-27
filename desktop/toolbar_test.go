package main

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/morn/buoy/core/engine"
	"github.com/morn/buoy/core/paramset"
	"github.com/morn/buoy/core/suite"
)

// TestAllParamSetsSelectedByDefault: 零值 selectedSets 等于全选。工具栏的参数
// 集菜单必须为每一个参数集显示已选中状态，而 runParamSets 返回全部参数集。
func TestAllParamSetsSelectedByDefault(t *testing.T) {
	lib := matrixLibrary(t) // 2 个参数集: set-a, set-b
	a := &app{lib: lib, section: "reports"}

	// runParamSets 在 selectedSets 为 nil 时返回全部参数集。
	sets, ok := a.runParamSets()
	if !ok {
		t.Fatal("runParamSets returned not-ok with nil selectedSets")
	}
	if len(sets) != len(lib.ParamSets) {
		t.Errorf("runParamSets returned %d sets, want %d", len(sets), len(lib.ParamSets))
	}

	// 界面：工具栏必须有参数集下拉按钮。
	tt := ui.NewTester(a.view, 1200, 700)
	if !tt.HasText(msgParamSetLabel()) || !tt.HasText(msgAllParamSets()) {
		t.Errorf("toolbar missing param sets picker showing %q; texts: %q",
			msgAllParamSets(), tt.Texts())
	}
	a.selectedSets = map[string]bool{"set-a": true}
	tt.Frame()
	if !tt.HasText(msgSomeParamSets(1)) {
		t.Errorf("取消一个参数集后按钮应显示 %q; texts: %q", msgSomeParamSets(1), tt.Texts())
	}
}

// 运行控件只在报告页：选范围、跑、看矩阵是同一件事。别的页是来改配置的，
// 顶上再挂一个「参数集 全部」会和侧栏里选中的那个打架。
func TestRunControlIsOnlyOnReports(t *testing.T) {
	lib := matrixLibrary(t)

	for _, it := range sidebarItems {
		t.Run(it.id, func(t *testing.T) {
			a := &app{lib: lib, section: it.id}
			a.mock = newMockState()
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

// 没起名字的参数集在菜单里显示它的 ID，不是空白一项。
func TestParamSetPickerLabelsUnnamedSets(t *testing.T) {
	lib := matrixLibrary(t)
	lib.ParamSets = []paramset.Set{{ID: "no-name"}}
	a := &app{lib: lib, section: "reports"}
	tt := ui.NewTester(a.view, 1200, 700)
	if err := tt.Click(msgAllParamSets()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("no-name") {
		t.Errorf("菜单里应有 no-name; texts %q", tt.Texts())
	}
}

// 数据还没载入时不出现「跑一轮」：它什么都跑不了，点了也没有反馈，
// 留着就是一个死按钮。
func TestNoRunControlWithoutALibrary(t *testing.T) {
	for _, it := range sidebarItems {
		a := &app{section: it.id}
		a.mock = newMockState()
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
	// 参数集是全选（selectedSets 零值 → lib.ParamSets）
	if len(captured.ParamSets) != len(lib.ParamSets) {
		t.Errorf("ParamSets count = %d, want %d", len(captured.ParamSets), len(lib.ParamSets))
	}
}

// TestDeselectOneParamSet: 取消选中一个参数集后，runParamSets 只返回剩下的。
func TestDeselectOneParamSet(t *testing.T) {
	lib := matrixLibrary(t) // set-a, set-b
	a := &app{lib: lib, section: "reports"}

	// 只选 set-a
	a.selectedSets = map[string]bool{"set-a": true}
	sets, ok := a.runParamSets()
	if !ok {
		t.Fatal("runParamSets not ok with one set selected")
	}
	if len(sets) != 1 || sets[0].ID != "set-a" {
		t.Errorf("sets = %v, want only set-a", paramSetIDs(sets))
	}
}

// TestDeselectAllParamSetsIsNotOk: 全部取消选中 → ok=false，不能跑。
func TestDeselectAllParamSetsIsNotOk(t *testing.T) {
	lib := matrixLibrary(t)
	a := &app{lib: lib, section: "reports"}

	// 空 map 但不是 nil → 谁都没选
	a.selectedSets = map[string]bool{"set-a": false, "set-b": false}
	_, ok := a.runParamSets()
	if ok {
		t.Error("runParamSets should return not-ok when all sets are deselected")
	}
}

func paramSetIDs(sets []paramset.Set) []string {
	ids := make([]string, len(sets))
	for i, s := range sets {
		ids[i] = s.ID
	}
	return ids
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
	a.mock = newMockState()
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

// 「看哪一份」在工具栏右半边，按钮写的是正在看的那份；菜单里本次运行在前、
// 存档随后；选一份存档就换过去，下钻跟着清掉；按跑一轮跳回本次运行。
// 侧栏藏起来：「最近运行」列表里有同名的项，Find 会先取到它们。
func TestToolbarReportPicker(t *testing.T) {
	launched := false
	a := &app{lib: matrixLibrary(t), section: "reports", api: &API{}, sidebarHidden: true,
		testLaunchHook: func([]suite.Case, engine.RunOptions) { launched = true }}
	a.mock = newMockState()
	a.conn = testConnState(t)
	tt := ui.NewTester(a.view, 1200, 700)
	r, ok := tt.Find(msgReportPicker())
	if !ok || r.X < 600 || r.Y > 40 {
		t.Fatalf("工具栏右半边没有「看哪一份」: %v %v; texts %q", ok, r, tt.Texts())
	}
	arch := a.archivedReports()
	if len(arch) == 0 {
		t.Fatal("没有存档可选")
	}
	a.selectedCell = &cellKey{CaseID: "c1"}
	if err := tt.Click(msgReportPicker()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	// 菜单里的顺序：本次运行，然后存档。
	var order []string
	want := map[string]bool{a.currentReport().Label: true}
	for _, rv := range arch {
		want[rv.Label] = true
	}
	for _, s := range tt.Texts() {
		if want[s] && (len(order) == 0 || order[len(order)-1] != s) {
			order = append(order, s)
		}
	}
	// 第一个是按钮上的字（本次运行），之后是菜单：本次运行、存档……
	if len(order) < 2 || order[len(order)-len(arch)-1] != a.currentReport().Label {
		t.Errorf("菜单顺序 %q", order)
	}
	if err := tt.Click(arch[0].Label); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.shownReport().ID != arch[0].ID || a.selectedCell != nil {
		t.Fatalf("选存档后 shown %q selectedCell %v", a.shownReport().ID, a.selectedCell)
	}
	a.startRun()
	if !launched || a.shownReport().ID != currentReportID {
		t.Errorf("跑一轮后应回到本次运行: launched %v shown %q", launched, a.shownReport().ID)
	}
}

// 矩阵页工具栏不画页标题：「看哪一份」按钮已经写着本次运行 · 计划，状态徽标跟着它。
func TestMatrixToolbarHasNoPageTitle(t *testing.T) {
	lib, _ := planLibrary(t)
	a := &app{lib: lib, section: "reports", selectedPlan: "smoke", sidebarHidden: true}
	a.mock = newMockState()
	a.conn = testConnState(t)
	tt := ui.NewTester(a.view, 1200, 700)
	n := 0
	for _, s := range tt.Texts() {
		if s == msgCurrentRun()+" · 冒烟" {
			n++
		}
	}
	if n != 1 {
		t.Errorf("「本次运行 · 冒烟」出现 %d 次，want 1（只在「看哪一份」按钮上）; texts %q", n, tt.Texts())
	}
	b, _ := tt.Find(msgReportPicker())
	st, ok := tt.Find(msgRunStateIdle())
	if !ok || st.X < b.X {
		t.Errorf("「未跑」应跟在「看哪一份」按钮右边: %v %v", b, st)
	}
	// 没有库时标题是页名「矩阵」，不是「最近运行」。
	a2 := &app{section: "reports", sidebarHidden: true}
	a2.mock = newMockState()
	a2.conn = testConnState(t)
	tt2 := ui.NewTester(a2.view, 1200, 700)
	if !tt2.HasText("矩阵") || tt2.HasText(msgReportListTitle()) {
		t.Errorf("没有库时的标题; texts %q", tt2.Texts())
	}
}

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
	if !a.dropdownState.Shows("plan-picker") || !tt.HasText(msgSavePickAsPlan()) {
		t.Fatalf("点了计划按钮菜单没开; texts %q", tt.Texts())
	}
	if err := tt.Click(msgSavePickAsPlan()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.dropdownState.Shows("plan-picker") {
		t.Error("点了不能用的「存成计划」，菜单却关了")
	}
	if err := tt.Click("拼错"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.selectedPlan != "typo" {
		t.Errorf("从下拉框选了「拼错」，计划是 %q", a.selectedPlan)
	}
	if a.dropdownState.Owner() != "" {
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
	if a.dropdownState.Highlighted() != len(plans)-1 {
		t.Fatalf("↑ 高亮在第 %d 项，want %d（跳过不能用的「存成计划」）", a.dropdownState.Highlighted(), len(plans)-1)
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if want := plans[len(plans)-1].ID; a.selectedPlan != want {
		t.Errorf("Enter 选的是 %q，want %q", a.selectedPlan, want)
	}
}

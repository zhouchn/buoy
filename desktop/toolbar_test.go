package main

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/morn/buoy/core/engine"
	"github.com/morn/buoy/core/paramset"
)

// TestAllParamSetsSelectedByDefault: 零值 selectedSets 等于全选。工具栏的参数
// 集菜单必须为每一个参数集显示已选中状态，而 runParamSets 返回全部参数集。
func TestAllParamSetsSelectedByDefault(t *testing.T) {
	ws := matrixWorkspace(t) // 2 个参数集: set-a, set-b
	a := &app{ws: ws, section: "results"}

	// runParamSets 在 selectedSets 为 nil 时返回全部参数集。
	sets, ok := a.runParamSets()
	if !ok {
		t.Fatal("runParamSets returned not-ok with nil selectedSets")
	}
	if len(sets) != len(ws.ParamSets) {
		t.Errorf("runParamSets returned %d sets, want %d", len(sets), len(ws.ParamSets))
	}

	// 界面：工具栏必须有参数集下拉按钮。
	tt := ui.NewTester(a.view, 1200, 700)
	if !tt.HasText(msgParamSetsButton()) {
		t.Errorf("toolbar missing param sets button %q; texts: %q",
			msgParamSetsButton(), tt.Texts())
	}
}

// TestToolbarVisibleInEverySection: 工具栏在六个侧栏分区都可见。「跑一轮」不
// 随分区切换消失，因为测试人员的工作就是在任何分区都能一键跑。
// 「跑一轮」在每一个与工作区有关的分区里都在，不必为了跑一轮而先切回巡检结果。
//
// 「连接」是例外：它与工作区无关，跑一轮对它没有意义。这条原先要求六项全有，
// 包括连接——那是在界面只有骨架、还没人真的点过的时候写的。
func TestRunControlIsInEveryWorkspaceSection(t *testing.T) {
	ws := matrixWorkspace(t)

	for _, it := range sidebarItems {
		t.Run(it.id, func(t *testing.T) {
			a := &app{ws: ws, section: it.id}
			a.mock = newMockState()
			tt := ui.NewTester(a.view, 1200, 700)
			has := tt.HasText(msgStartRun())
			want := it.id != "connect"
			if has != want {
				t.Errorf("section %q: 有「%s」=%v，期望 %v; texts: %q",
					it.id, msgStartRun(), has, want, tt.Texts())
			}
		})
	}
}

// 没有工作区时不出现「跑一轮」：它什么都跑不了，点了也没有反馈，
// 留着就是一个死按钮。
func TestNoRunControlWithoutAWorkspace(t *testing.T) {
	for _, it := range sidebarItems {
		a := &app{section: it.id}
		a.mock = newMockState()
		tt := ui.NewTester(a.view, 1200, 700)
		if tt.HasText(msgStartRun()) {
			t.Errorf("section %q 没有工作区却显示了「%s」", it.id, msgStartRun())
		}
	}
}

// TestRunUsesAllCasesAndAllTargets: startRun 传给 RunOptions 的 TargetIDs 为
// 空切片（= 全部目标），Tags 也为空。工具栏不做任何目标或用例的过滤。
func TestRunUsesAllCasesAndAllTargets(t *testing.T) {
	ws := matrixWorkspace(t)

	var captured engine.RunOptions
	var called bool
	a := &app{
		ws:      ws,
		section: "results",
		api:     &API{},
		testLaunchHook: func(opts engine.RunOptions) {
			captured = opts
			called = true
		},
	}

	a.startRun()

	if !called {
		t.Fatal("startRun did not reach the launch path")
	}
	if len(captured.TargetIDs) != 0 {
		t.Errorf("TargetIDs = %v, want empty (= all targets)", captured.TargetIDs)
	}
	if len(captured.Tags) != 0 {
		t.Errorf("Tags = %v, want empty (= all cases)", captured.Tags)
	}
	// 参数集是全选（selectedSets 零值 → ws.ParamSets）
	if len(captured.ParamSets) != len(ws.ParamSets) {
		t.Errorf("ParamSets count = %d, want %d", len(captured.ParamSets), len(ws.ParamSets))
	}
}

// TestDeselectOneParamSet: 取消选中一个参数集后，runParamSets 只返回剩下的。
func TestDeselectOneParamSet(t *testing.T) {
	ws := matrixWorkspace(t) // set-a, set-b
	a := &app{ws: ws, section: "results"}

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
	ws := matrixWorkspace(t)
	a := &app{ws: ws, section: "results"}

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

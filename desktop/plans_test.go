package main

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/engine"
	"github.com/morn/buoy/core/suite"
)

// planLibrary is matrixLibrary (c1..c3 × set-a, set-b × alpha, beta) plus a
// plans.yaml: 冒烟 runs c1 on alpha only, and 拼错 names only a case that
// does not exist.
func planLibrary(t *testing.T) (*Library, []string) {
	t.Helper()
	dir := matrixLibrary(t).Dir
	writeFile(t, filepath.Join(dir, "plans.yaml"), `
plans:
  - id: smoke
    name: 冒烟
    cases: [c1]
    environments: [alpha]
  - id: typo
    name: 拼错
    cases: [nope]
`)
	lib, warnings, err := LoadLibrary(dir)
	if err != nil {
		t.Fatal(err)
	}
	return lib, warnings
}

// 计划框定矩阵：行只有计划里的用例（× 参数集），列只有计划里的环境。
func TestPlanScopesTheMatrix(t *testing.T) {
	lib, _ := planLibrary(t)
	smoke, ok := lib.FindPlan("smoke")
	if !ok {
		t.Fatal("smoke 没载入")
	}
	m := matrixFromCells(lib, smoke, nil)
	if len(m.Rows) != 2 {
		t.Errorf("rows = %d, want 2 (c1 × 2 个参数集)", len(m.Rows))
	}
	for _, r := range m.Rows {
		if r.CaseID != "c1" {
			t.Errorf("计划之外的用例 %q 进了矩阵", r.CaseID)
		}
	}
	if len(m.Envs) != 1 || m.Envs[0].ID != "alpha" {
		t.Errorf("targets = %+v, want only alpha", m.Envs)
	}
}

// 跑一轮只跑选中计划里的用例和环境。
func TestStartRunUsesTheSelectedPlan(t *testing.T) {
	lib, _ := planLibrary(t)
	var cases []suite.Case
	var opts engine.RunOptions
	a := &app{
		lib: lib, section: "reports", api: &API{}, selectedPlan: "smoke",
		testLaunchHook: func(c []suite.Case, o engine.RunOptions) { cases, opts = c, o },
	}
	a.startRun()

	if len(cases) != 1 || cases[0].ID != "c1" {
		t.Errorf("cases = %v, want only c1", cases)
	}
	if len(opts.EnvIDs) != 1 || opts.EnvIDs[0] != "alpha" {
		t.Errorf("TargetIDs = %v, want [alpha]", opts.EnvIDs)
	}
}

// 计划引用了不存在的用例：载入时有警告，而且这个计划绝不因此变成「全部」——
// 列表被丢空后若当成空列表，空列表的含义正是全部用例。
func TestUnknownPlanReferenceWarnsAndNeverWidensToAll(t *testing.T) {
	lib, warnings := planLibrary(t)
	found := false
	for _, w := range warnings {
		if strings.Contains(w, "nope") {
			found = true
		}
	}
	if !found {
		t.Errorf("没有关于 nope 的警告: %v", warnings)
	}

	typo, _ := lib.FindPlan("typo")
	if got := lib.PlanCases(typo); len(got) != 0 {
		t.Errorf("拼错的计划选中了 %d 条用例，want 0", len(got))
	}

	called := false
	a := &app{
		lib: lib, section: "reports", api: &API{}, selectedPlan: "typo",
		testLaunchHook: func([]suite.Case, engine.RunOptions) { called = true },
	}
	a.startRun()
	if called {
		t.Error("没有用例可跑的计划仍然开跑了")
	}
	if len(a.warnings) != 1 || a.warnings[0] != msgNothingToRun() {
		t.Errorf("warnings = %v, want %q", a.warnings, msgNothingToRun())
	}
}

// 已经开跑的这一轮属于按下按钮那一刻的计划：之后在工具栏换计划，本次运行的
// 矩阵不跟着换形状；而还没跑过时，本次运行跟着工具栏走，预览将要跑的范围。
func TestCurrentReportKeepsThePlanItRanWith(t *testing.T) {
	lib, _ := planLibrary(t)
	a := &app{lib: lib, section: "reports"}

	a.selectPlan("smoke")
	if got := a.currentReport().Plan.ID; got != "smoke" {
		t.Errorf("还没跑时本次运行的计划 = %q, want smoke", got)
	}

	a.beginRun()
	a.selectPlan("")
	if got := a.currentReport().Plan.ID; got != "smoke" {
		t.Errorf("换了工具栏上的计划之后，本次运行的计划 = %q, want smoke", got)
	}
}

// 解锁按环境：没解锁的 us 照样挡住，已解锁的 eu 不被它连累；不受保护的
// 环境不需要也不出现在解锁列表里。
func TestUnlockedEnvsIsPerEnvironment(t *testing.T) {
	cfg := &config.Config{
		Endpoints: []config.Endpoint{{ID: "ep-locked", Host: "h", Port: 1883, Protected: true}, {ID: "ep-free", Host: "h", Port: 1883}},
	}
	envs := []config.Environment{{ID: "eu", Endpoint: "ep-locked"}, {ID: "us", Endpoint: "ep-locked"}, {ID: "free", Endpoint: "ep-free"}}
	cfg.Environments = envs
	a := &app{lib: &Library{Cfg: cfg}, unlocked: map[string]bool{"eu": true, "free": true}}
	if got := a.unlockedEnvs(envs); len(got) != 1 || got[0] != "eu" {
		t.Errorf("unlockedEnvs = %v, want [eu]", got)
	}
}

// 报告页工具栏上的计划选择器显示选中的计划。
func TestToolbarHasPlanPicker(t *testing.T) {
	lib, _ := planLibrary(t)
	// 侧栏藏起来：计划列表里也有「冒烟」，Find 会先取到侧栏那一个。
	a := &app{lib: lib, section: "reports", selectedPlan: "smoke", sidebarHidden: true}
	a.mock = newMockState()
	a.conn = testConnState(t)
	tt := ui.NewTester(a.view, 1200, 700)
	r, ok := tt.Find("冒烟")
	if !ok || r.Y > 40 {
		t.Errorf("工具栏没有显示选中的计划; texts %q", tt.Texts())
	}
}

// 还没跑时矩阵回答「点跑一轮会跑什么」：汇总行给出运行前预检的格数；
// 跑过之后格子本身就是答案，预检收起。
func TestIdleMatrixShowsPreflight(t *testing.T) {
	lib, _ := planLibrary(t)
	a := &app{lib: lib, section: "reports", selectedPlan: "smoke"}
	a.mock = newMockState()
	a.conn = testConnState(t)
	tt := ui.NewTester(a.view, 1200, 700)
	want := msgPlanPreflight(1, 2, 1, 2)
	if !tt.HasText(want) {
		t.Fatalf("缺少预检 %q; texts %q", want, tt.Texts())
	}
	a.cells = map[cellKey]cellState{{CaseID: "c1", ParamSetID: "set-a", EnvID: "alpha"}: {Status: engine.Pass}}
	tt.Frame()
	if tt.HasText(want) {
		t.Errorf("跑过之后还显示预检; texts %q", tt.Texts())
	}
}

// 在矩阵侧栏点一个计划就是选中它：看的和要跑的是同一个。
func TestClickingAPlanSelectsIt(t *testing.T) {
	lib, _ := planLibrary(t)
	a := &app{lib: lib, section: "reports"}
	a.mock = newMockState()
	a.conn = testConnState(t)
	tt := ui.NewTester(a.view, 1200, 700)
	r := findInSidebar(t, tt, a, "冒烟")
	tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
	tt.Frame()
	if a.selectedPlan != "smoke" {
		t.Errorf("selectedPlan = %q, want smoke", a.selectedPlan)
	}
}

// 运行中计划不许换（同工具栏）：矩阵正按选中的计划点亮格子。
func TestPlanListLockedWhileRunning(t *testing.T) {
	lib, _ := planLibrary(t)
	a := &app{lib: lib, section: "reports", running: true}
	a.mock = newMockState()
	a.conn = testConnState(t)
	tt := ui.NewTester(a.view, 1200, 700)
	r := findInSidebar(t, tt, a, "冒烟")
	tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
	tt.Frame()
	if a.selectedPlan != "" {
		t.Errorf("运行中换了计划: selectedPlan = %q", a.selectedPlan)
	}
}

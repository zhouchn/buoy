package main

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/morn/buoy/core/engine"
	"github.com/morn/buoy/core/suite"
)

func passed(cases ...cellKey) []engine.CaseRun {
	var out []engine.CaseRun
	for _, k := range cases {
		out = append(out, engine.CaseRun{CaseID: k.CaseID, EnvID: k.EnvID, Client: k.Client, Status: engine.Pass})
	}
	return out
}

// finishRun puts a finished run of the plan selected on a, with runs as its
// results.
func finishRun(a *app, runs []engine.CaseRun) {
	in := a.beginRun()
	in.finish(engine.RunReport{Cases: runs, Summary: engine.Summarize(runs)})
	for _, cr := range runs {
		in.accept(engine.Event{Kind: engine.CaseFinished, EnvID: cr.EnvID, CaseID: cr.CaseID, Client: cr.Client, Case: &cr})
	}
	a.drainRun()
}

// 矩阵页就是首屏：打开就有用例行。
func TestReportsSectionShowsTheMatrix(t *testing.T) {
	a := &app{lib: matrixLibrary(t), section: "reports"}
	a.conn = testConnState(t)
	tt := ui.NewTester(a.view, 1100, 700)
	wantTexts(t, tt, msgRowHeader(), "上报一次")
}

// 没跑过就没有历史：曾经一有用例就冒出三条编的。
// 计划也只在侧栏选，工具栏不再摆一个同样的。
func TestNoHistoryBeforeTheFirstRunAndOnePlanList(t *testing.T) {
	a, tt := planApp(t)
	for _, s := range tt.Texts() {
		if strings.Contains(s, "最近运行") || strings.Contains(s, "11-17") {
			t.Errorf("还有历史入口 %q", s)
		}
	}
	smoke := 0
	for _, s := range tt.Texts() {
		if s == "冒烟" {
			smoke++
		}
	}
	if smoke != 1 {
		t.Errorf("没选中的计划「冒烟」出现 %d 次，want 1（侧栏）: %q", smoke, tt.Texts())
	}
	findInSidebar(t, tt, a, "冒烟")
}

// 跑完「全部」再选冒烟：矩阵马上换成冒烟的行列，跑过的那格结论还在，计数只数
// 看得见的格子。
func TestSwitchingPlanAfterARunRedrawsTheMatrix(t *testing.T) {
	a, _ := planApp(t)
	all := matrixFromCells(a.lib, a.currentPlan(), nil)
	var ks []cellKey
	for _, r := range all.Rows {
		for _, col := range all.Cols {
			ks = append(ks, col.cell(r.CaseID))
		}
	}
	finishRun(a, passed(ks...))
	if got := a.currentReport().Summary.Passed; got != len(ks) {
		t.Fatalf("前提：全部通过 %d 格，得到 %d", len(ks), got)
	}
	a.selectPlan("smoke")
	rep := a.currentReport()
	m := matrixFromCells(a.lib, rep.Plan, rep.Cells)
	if rep.Plan.ID != "smoke" || len(m.Rows) != 1 || len(m.Envs) != 1 {
		t.Fatalf("矩阵没跟着换到冒烟: 计划 %q，%d 行 %d 环境", rep.Plan.ID, len(m.Rows), len(m.Envs))
	}
	if n := len(m.Rows) * len(m.Cols); rep.Summary.Passed != n || len(rep.Runs) != n {
		t.Errorf("计数应只含这 %d 格: %+v，%d 个结果", n, rep.Summary, len(rep.Runs))
	}
}

// 从小计划换到大计划：没跑过的格子还是待定，并说清再跑会跑多少。
func TestWiderPlanAfterARunShowsPreflight(t *testing.T) {
	a, tt := planApp(t)
	a.selectPlan("smoke")
	finishRun(a, passed(cellKey{CaseID: "c1", EnvID: "alpha", Client: "cl-a"}))
	tt.Frame()
	line := func() bool {
		for _, s := range tt.Texts() {
			if strings.HasPrefix(s, "跑一轮是") {
				return true
			}
		}
		return false
	}
	if line() {
		t.Errorf("刚跑过这个计划，不用再预告: %q", tt.Texts())
	}
	a.selectPlan("")
	tt.Frame()
	if !line() {
		t.Errorf("换了没跑过的计划，应预告要跑多少: %q", tt.Texts())
	}
	wantTexts(t, tt, statusText(""))
}

// 下钻的那一格可能不在新计划里：换计划就收起。
func TestSwitchingPlanClearsTheDrillDown(t *testing.T) {
	a, _ := planApp(t)
	k := cellKey{CaseID: "c1", Client: "cl-a", EnvID: "alpha"}
	a.selectedCell = &k
	a.selectedSeg = &selectedSegment{Cell: k, StepIndex: 0}
	a.selectPlan("smoke")
	if a.selectedCell != nil || a.selectedSeg != nil {
		t.Error("换计划之后下钻的选择还留着")
	}
}

// 没有用例：请人建第一条；不摆一排 0；「跑一轮」点不动。
func TestNoCasesIsHonest(t *testing.T) {
	a, tt := matrixApp(t)
	launched := false
	a.api = &API{}
	a.testLaunchHook = func([]suite.Case, engine.RunOptions) { launched = true }
	a.lib.Suites = nil
	tt.Frame()
	wantTexts(t, tt, msgNoCasesYet(), msgNewCase(), msgOrSaveFromWorkbench())
	for _, s := range tt.Texts() {
		if strings.Contains(s, "通过 0") || strings.Contains(s, "0 条用例") {
			t.Errorf("没有用例时不该说 %q", s)
		}
	}
	_ = tt.Click(msgStartRun())
	tt.Frame()
	if launched || a.running || len(a.warnings) != 0 {
		t.Errorf("没有用例「跑一轮」应点不动: launched %v running %v warnings %q", launched, a.running, a.warnings)
	}
}

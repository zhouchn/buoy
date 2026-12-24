package main

import (
	"slices"

	"github.com/morn/buoy/core/engine"
	"github.com/morn/buoy/core/plan"
)

func msgCurrentRun() string   { return "本次运行" }
func msgRunStateIdle() string { return "未跑" }

// reportView is what the matrix page draws, from the grid down to the
// drill-down: a plan's scope, and the results the last run has for it.
//
// Cells and Runs are two readings of the same thing — the matrix wants a
// lookup by cell, the swimlane wants the run itself — and they are built
// together so they can never disagree about what a cell says.
//
// 本次运行和一份存档（history.go）都是它：同一套画法，数据和行列不同。
type reportView struct {
	// Plan is the scope drawn: the plan selected, or the running one's own.
	Plan plan.Plan
	// Lib is what the grid is laid out from: the library loaded, or a past
	// run's own cases and environments.
	Lib     *Library
	Cells   map[cellKey]cellState
	Summary engine.Summary
	Runs    []engine.CaseRun
	// Ran reports whether the last run was of exactly this scope: 没跑过、
	// 或者跑完又换了计划，页面就要预告「跑一轮」会跑多少。
	Ran bool
	// Done is true once the run finished on its own: only then does a
	// comparison across environments have a verdict.
	Done bool
	// Archived is a past run: it is only looked at, nothing on it edits the
	// library.
	Archived bool
}

// currentReport is what the matrix page shows: a past run when one is
// chosen, else the plan selected with the last run's results on it. The latter
// exists even before the first run: an all-pending matrix of what 跑一轮 is
// about to cover.
//
// 矩阵跟着选中的计划走，跑完之后也一样〔2026-12-24 使用者决定，推翻「跑过的
// 那一轮不换形状」〕：那时工具栏写着冒烟、底下画着全部，再点「跑一轮」跑的不是
// 看着的。只有跑着的时候画那一轮自己的计划，正在点亮的格子不能换位置。
//
// 上一轮跑过、又在这个计划里的格子，结论照样留着；计数只数看得见的这些。
func (a *app) currentReport() reportView {
	if a.archive != nil {
		return a.archive.view()
	}
	p := a.currentPlan()
	if a.running && a.runPlan != nil {
		p = *a.runPlan
	}
	rep := reportView{Plan: p, Lib: a.lib, Done: a.runDone, Cells: a.cells, Summary: a.summary, Runs: a.runs, Ran: len(a.cells) > 0}
	if a.lib == nil || a.runPlan == nil ||
		slices.Equal(p.Cases, a.runPlan.Cases) && slices.Equal(p.Envs, a.runPlan.Envs) {
		return rep
	}
	in := map[cellKey]bool{}
	m := matrixFromCells(a.lib, p, nil)
	for _, r := range m.Rows {
		for _, col := range m.Cols {
			in[col.cell(r.CaseID)] = true
		}
	}
	rep.Ran, rep.Runs, rep.Cells = false, nil, map[cellKey]cellState{}
	for _, cr := range a.runs {
		if in[runCell(cr)] {
			rep.Runs = append(rep.Runs, cr)
		}
	}
	for k, st := range a.cells {
		if in[k] {
			rep.Cells[k] = st
		}
	}
	rep.Summary = engine.Summarize(rep.Runs)
	return rep
}

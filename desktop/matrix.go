package main

import (
	"fmt"

	"github.com/egoist/mygo/ui"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/engine"
	"github.com/morn/buoy/core/report"
)

// ---------------------------------------------------------------------------
// User-facing message templates (centralized for future i18n)
//
// 这一屏是给测试人员看的，不是给协议实现者看的：文案里只有「通过 / 失败 /
// 超时 / 错误 / 阻塞」这类结论词，没有任何 MQTT 协议词汇。
// ---------------------------------------------------------------------------

func msgRowHeader() string { return "用例 · 参数集" }
func msgNoTargets() string { return "这个工作区里还没有目标" }
func msgNoCases() string   { return "这个工作区里还没有用例" }
func msgTargetCount(n int) string {
	return fmt.Sprintf("%d 个目标", n)
}

func msgSummaryCounts(s engine.Summary) string {
	return fmt.Sprintf("通过 %d · 失败 %d · 超时 %d · 错误 %d · 阻塞 %d",
		s.Passed, s.Failed, s.TimedOut, s.Errored, s.Blocked)
}

// statusText is the word in a cell. 待定 is "this cell has no verdict yet";
// 未知 is "this build does not know this verdict" — they are deliberately
// different words, because one is a run that has not reached the cell and the
// other is a result this interface cannot interpret.
func statusText(s engine.Status) string {
	switch s {
	case engine.Pass:
		return "通过"
	case engine.Fail:
		return "失败"
	case engine.Timeout:
		return "超时"
	case engine.Error:
		return "错误"
	case engine.Blocked:
		return "阻塞"
	case engine.Skipped:
		return "跳过"
	case "":
		return "待定"
	}
	return "未知"
}

// msgCellLabel is the text assistive technology reads for one cell, and the
// tooltip the pointer reveals. A blocked cell carries the engine's reason:
// 「这一格没跑」本身不是结论，原因才是。
func msgCellLabel(rowLabel, targetLabel string, st cellState) string {
	base := fmt.Sprintf("%s · %s · %s", rowLabel, targetLabel, statusText(st.Status))
	if st.Note != "" {
		return base + "：" + st.Note
	}
	return base
}

// ---------------------------------------------------------------------------
// Model
// ---------------------------------------------------------------------------

// cellKey identifies one cell of the result matrix. The result is three
// dimensional — 用例 × 目标 × 参数集 — and all three belong in the key:
// dropping the parameter set would make two runs of the same case against the
// same target overwrite each other and show one of them as the whole truth.
type cellKey struct {
	CaseID     string
	ParamSetID string
	TargetID   string
}

// cellState is what one cell knows about itself. The zero value is the
// pending cell: no verdict yet, which is what every cell is before a run.
//
// Note carries the engine's reason for a blocked cell (protected target not
// unlocked, or a required parameter missing). It is not decoration: without
// it a blocked cell is indistinguishable from a cell nobody looked at.
type cellState struct {
	Status engine.Status
	Note   string
}

// matrixRow is one row of the matrix: one case under one parameter set. The
// two are never folded into one row — "the same case with different inputs"
// is two verdicts, and showing one would hide the other.
type matrixRow struct {
	CaseID     string
	ParamSetID string
	Label      string
	// Cells holds this row's verdict per target ID. A target with no entry
	// is pending.
	Cells map[string]cellState
}

// matrixModel is the whole grid: the rows above, and the target columns they
// are scored against, in column order.
type matrixModel struct {
	Rows    []matrixRow
	Targets []config.Target
}

// buildMatrix builds the matrix for a workspace from a finished run's cases.
// It is the entry point for results that arrive as a slice — a RunReport, or
// a report loaded from history.
//
// 实时运行走的是另一条路：引擎按格发事件，编排把它们写进 app.cells，视图直接
// 用 matrixFromCells 渲染。两条路共用同一个 cellState 和同一套排版逻辑，矩阵
// 的形状只有这一处定义。
func buildMatrix(ws *Workspace, runs []engine.CaseRun) matrixModel {
	return matrixFromCells(ws, cellsFromRuns(runs))
}

// cellsFromRuns folds a slice of CaseRun into the per-cell map the matrix
// reads.
func cellsFromRuns(runs []engine.CaseRun) map[cellKey]cellState {
	if len(runs) == 0 {
		return nil
	}
	cells := make(map[cellKey]cellState, len(runs))
	for _, cr := range runs {
		cells[cellKey{CaseID: cr.CaseID, ParamSetID: cr.ParamSetID, TargetID: cr.TargetID}] =
			cellState{Status: cr.Status, Note: cr.Note}
	}
	return cells
}

// matrixFromCells lays out the grid: rows are cases × parameter sets (case
// outer, parameter set inner, both in the order the workspace declares them),
// columns are targets grouped by region.
//
// A workspace without parameter sets still has one row per case: the engine
// treats "no parameter sets" as a single anonymous set with an empty ID, and
// so does this.
func matrixFromCells(ws *Workspace, cells map[cellKey]cellState) matrixModel {
	var m matrixModel
	if ws == nil {
		return m
	}
	if ws.Cfg != nil {
		m.Targets = groupTargetsByRegion(ws.Cfg.Targets)
	}

	sets := ws.ParamSets
	for _, s := range ws.Suites {
		for _, cs := range s.Cases {
			caseName := cs.Name
			if caseName == "" {
				caseName = cs.ID
			}
			if len(sets) == 0 {
				m.Rows = append(m.Rows, buildRow(cs.ID, "", caseName, m.Targets, cells))
				continue
			}
			for _, set := range sets {
				setName := set.Name
				if setName == "" {
					setName = set.ID
				}
				label := caseName
				if setName != "" {
					label = caseName + " · " + setName
				}
				m.Rows = append(m.Rows, buildRow(cs.ID, set.ID, label, m.Targets, cells))
			}
		}
	}
	return m
}

func buildRow(caseID, paramSetID, label string, targets []config.Target, cells map[cellKey]cellState) matrixRow {
	row := matrixRow{
		CaseID:     caseID,
		ParamSetID: paramSetID,
		Label:      label,
		Cells:      make(map[string]cellState, len(targets)),
	}
	for _, t := range targets {
		row.Cells[t.ID] = cells[cellKey{CaseID: caseID, ParamSetID: paramSetID, TargetID: t.ID}]
	}
	return row
}

// groupTargetsByRegion orders targets so that targets sharing a region label
// are adjacent columns: 「欧洲整列红」只有在同区域的列挨着时才扫得出来。
// Groups appear in order of first appearance, and so do the targets within a
// group; targets without a region label form their own group, also placed
// where it first appears.
func groupTargetsByRegion(targets []config.Target) []config.Target {
	var order []string
	groups := make(map[string][]config.Target)
	for _, t := range targets {
		region := t.Labels["region"]
		if _, seen := groups[region]; !seen {
			order = append(order, region)
		}
		groups[region] = append(groups[region], t)
	}
	out := make([]config.Target, 0, len(targets))
	for _, region := range order {
		out = append(out, groups[region]...)
	}
	return out
}

// ---------------------------------------------------------------------------
// Colors
// ---------------------------------------------------------------------------

// statusColor is the color of one cell.
//
// 未知状态返回中性色，这是一条红线。core 以后新增的 Status 在这里会落到
// default 分支；把一个没人知道结论的格子涂成绿色，等于告诉测试人员「这里没
// 问题」。engine 的 summarize 和 report 的汇总都刻意不猜未知状态，渲染层同样
// 不许猜，尤其不许猜成「通过」。
//
// 颜色从不单独承载结论：每一格同时写着状态词（statusText），色觉障碍用户和
// 截图里的灰度都读得出来。
func statusColor(t ui.Theme, s engine.Status) ui.Color {
	switch s {
	case engine.Pass:
		return t.Success
	case engine.Fail:
		return t.Danger
	case engine.Timeout:
		return t.Warning
	case engine.Error:
		// Distinct from Fail: an error is "the run could not reach a
		// verdict", not "the verdict is no".
		return t.Danger.Mix(t.Text, 0.4)
	case engine.Blocked:
		return t.TextMuted
	case engine.Skipped:
		return t.Border
	}
	// Unknown, and the pending cell: neutral. Never the pass color.
	return t.Surface
}

// ---------------------------------------------------------------------------
// View
// ---------------------------------------------------------------------------

// matrixView is the main screen: the inspection result matrix. Rows are
// 用例 × 参数集, columns are targets. A workspace that has not been run shows
// the same grid with every cell pending, so the shape of the work is visible
// before anything runs.
//
// 横向策略：目标列宽度固定（targetColumnWidth），不随窗口压缩。规模前提是
// 十几个目标以内，一屏放得下；超出时 ui.Table 自己横向滚动，行头列
// （Fixed）留在原地，所以滚到第十二个目标时仍然知道看的是哪一行。宁可滚动
// 也不压缩：压扁到 40 像素的列谁也读不出「哪几格挂了」。
const (
	rowHeaderWidth     float32 = 260
	targetColumnWidth  float32 = 140
	cellCornerRadius   float32 = 4
	cellBackgroundTint float32 = 0.18
)

func (a *app) matrixView(c *ui.Context) {
	m := matrixFromCells(a.ws, a.cells)

	ui.Column(c).Fill().Gap(8).Children(func() {
		a.summaryBar(c)

		if len(m.Rows) == 0 {
			ui.Column(c).Grow(1).Center().Children(func() {
				ui.Text(c, msgNoCases())
			})
			return
		}
		// A workspace without targets still shows its rows: the user has
		// written cases and needs to see that they loaded. Only the
		// columns are missing, and the hint says so.
		if len(m.Targets) == 0 {
			ui.Text(c, msgNoTargets()).TextColor(c.Theme().TextMuted)
		}

		columns := make([]ui.TableColumn, 0, len(m.Targets)+1)
		columns = append(columns, ui.TableColumn{
			Title:     msgRowHeader(),
			ID:        "row-header",
			Width:     rowHeaderWidth,
			Fixed:     true,
			RowHeader: true,
		})
		for _, t := range m.Targets {
			columns = append(columns, ui.TableColumn{
				Title: report.TargetDisplay(t.ID, t.Labels),
				ID:    t.ID,
				Width: targetColumnWidth,
				Align: ui.Center,
			})
		}

		rows := m.Rows
		targets := m.Targets
		a.matrixState.Key = func(row int) any {
			return cellKey{CaseID: rows[row].CaseID, ParamSetID: rows[row].ParamSetID}
		}
		a.matrixState.Label = func(row int) string { return rows[row].Label }

		ui.Table(c, &a.matrixState, columns, len(rows), func(row, col int) {
			r := rows[row]
			if col == 0 {
				ui.Text(c, r.Label).SingleLine()
				return
			}
			t := targets[col-1]
			a.matrixCell(c, r, t.ID, report.TargetDisplay(t.ID, t.Labels), r.Cells[t.ID])
		}).Grow(1)

		// The drill-down chain: 哪几格挂了 → 时间花在哪一步 → 这一步到底
		// 发生了什么. Each step appears only once the one above it has been
		// answered, so the screen never opens with three panels of nothing.
		if a.selectedCell != nil {
			a.laneView(c, *a.selectedCell)
		}
		if a.selectedSeg != nil {
			a.detailView(c, a.selectedSeg.Cell, a.selectedSeg.StepIndex)
		}
	})
}

// matrixCell draws one cell: the status word on a tinted background, labeled
// for assistive technology and the tooltip with the full conclusion, reason
// included. Clicking a cell selects it for the swimlane drill-down below.
func (a *app) matrixCell(c *ui.Context, r matrixRow, targetID, targetLabel string, st cellState) {
	theme := *c.Theme()
	color := statusColor(theme, st.Status)
	label := msgCellLabel(r.Label, targetLabel, st)

	box := ui.Box(c).
		Background(color.Alpha(cellBackgroundTint)).
		Radius(cellCornerRadius).
		Label(label).
		Tooltip(label).
		Children(func() {
			ui.Row(c).Center().Children(func() {
				ui.Text(c, statusText(st.Status)).SingleLine()
			})
		})

	if box.Clicked() {
		k := cellKey{CaseID: r.CaseID, ParamSetID: r.ParamSetID, TargetID: targetID}
		// Toggle: clicking the same cell again closes the lane.
		if a.selectedCell != nil && *a.selectedCell == k {
			a.selectedCell = nil
			a.selectedSeg = nil
		} else {
			a.selectedCell = &k
			a.selectedSeg = nil
		}
	}
}

// summaryBar is the one line above the matrix: how many targets this
// workspace scores against, and the counts the engine produced.
//
// 数字取自 engine.Summary，不在视图里重算一遍：重算会悄悄和 engine 的口径分叉
// （未知状态怎么计、总数是不是各桶之和），而桶的定义是 engine 的事。
func (a *app) summaryBar(c *ui.Context) {
	targets := 0
	if a.ws != nil && a.ws.Cfg != nil {
		targets = len(a.ws.Cfg.Targets)
	}
	ui.Row(c).Gap(12).Children(func() {
		ui.Text(c, msgTargetCount(targets)).SingleLine()
		ui.Text(c, msgSummaryCounts(a.summary)).
			SingleLine().
			TextColor(c.Theme().TextMuted)
	})
}

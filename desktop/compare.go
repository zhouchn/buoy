package main

import (
	"fmt"
	"slices"

	"github.com/egoist/mygo/ui"

	"github.com/morn/buoy/core/engine"
	"github.com/morn/buoy/core/report"
)

// ---------------------------------------------------------------------------
// User-facing message templates (centralized for future i18n)
// ---------------------------------------------------------------------------

func msgCompareTitle(cmp report.Comparison, what string) string {
	switch {
	case cmp.Role != "":
		return "同角色对比：" + what + " · " + cmp.Role
	case cmp.Client != "":
		return "同客户端对比：" + what + " · " + cmp.ClientName
	}
	return "匿名对比：" + what
}
func msgCompareWait() string      { return "跑完后给出对比结论" }
func msgCompareCancelled() string { return "这一轮已取消，没有对比结论" }
func msgComparePeer(m report.Member) string {
	return m.EnvName + " · " + statusText(m.Status) + " · " + m.ClientName
}
func msgCompareAbsent(e report.Excluded) string { return e.EnvName + "：" + e.Reason }
func msgStepNumber(i int) string                { return fmt.Sprintf("步骤 %d", i+1) }

// compareCardWidth is fixed, as the matrix's columns are: 宁可横着滚也不压扁。
const compareCardWidth float32 = 200

// stepName is what run's step i is called; the connection for one it does
// not have.
func stepName(run *engine.CaseRun, i int) string {
	switch {
	case i < 0 || i >= len(run.Steps):
		return msgConnectionStep()
	case run.Steps[i].Name == "":
		return msgStepNumber(i)
	}
	return run.Steps[i].Name
}

// comparePanel is the line this whole tool exists for: 同一角色在其他环境
// 是什么情况。别的工具只会告诉你欧洲挂了；这里顺手告诉你同一轮其他环境是
// 好的，把「可能是代码 bug」缩小成「是那一套部署的问题」。
//
// It is about the cell at k as a whole, or the segment selected in its lane.
// 谁和谁比、结论是什么都来自 report.Compare，和「复制为 Markdown」是同一份
// 判断；这里只管排版。结论要一轮跑完才算数：跑着的、取消了的只摆已有的状态。
func (a *app) comparePanel(c *ui.Context, rep reportView, m matrixModel, k cellKey) {
	run := rep.findRun(k)
	if !rep.Live || run == nil { // 存档是假数据，不拿它下结论
		return
	}
	step, what := report.WholeCase, k.CaseID
	for _, r := range m.Rows {
		if r.CaseID == k.CaseID {
			what = r.Label
		}
	}
	if a.selectedSeg != nil && a.selectedSeg.Cell == k {
		step = a.selectedSeg.StepIndex
		what += " / " + stepName(run, step)
	}
	cmp, ok := report.Compare(rep.Runs, report.Selection{EnvID: k.EnvID, CaseID: k.CaseID, Client: k.Client, StepIndex: step})
	if !ok {
		return
	}
	// 没参与但跑过的（被阻塞、没跑到这一步）也是卡片：写明原因，点得过去——
	// 连接失败的那个环境往往正是要看的。一格都没有的只写一行。
	var cards, absent []report.Excluded
	for _, p := range cmp.Members {
		cards = append(cards, report.Excluded{Member: p})
	}
	for _, e := range cmp.Excluded {
		if e.Status != "" {
			cards = append(cards, e)
		} else if a.runDone { // 没跑完时还说不准：那一格可能只是没轮到
			absent = append(absent, e)
		}
	}
	// 卡片和矩阵的列同一个顺序，不是谁先跑完谁在前。
	place := func(p report.Excluded) int {
		if i := slices.Index(m.Cols, matrixCol{p.EnvID, p.Client}); i >= 0 {
			return i
		}
		return len(m.Cols)
	}
	slices.SortStableFunc(cards, func(x, y report.Excluded) int { return place(x) - place(y) })

	t := c.Theme()
	meta := a.t().Text.Meta
	ui.Column(c).FillWidth().Gap(6).Children(func() {
		ui.Text(c, msgCompareTitle(cmp, what)).FontSize(a.t().Text.Body).Bold().Wrap()
		switch {
		case a.running:
			ui.Text(c, msgCompareWait()).FontSize(meta).TextColor(t.TextMuted)
		case a.runDone:
			ui.Text(c, cmp.Line).Wrap()
		default:
			ui.Text(c, msgCompareCancelled()).FontSize(meta).TextColor(t.TextMuted)
		}
		ui.ScrollHorizontal(c).FillWidth().Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Stretch).Children(func() {
				for _, p := range cards {
					a.compareCard(c, rep, k, p)
				}
			})
		})
		for _, e := range absent {
			ui.Text(c, msgCompareAbsent(e)).FontSize(meta).TextColor(t.TextMuted).Wrap()
		}
		if a.runDone && cmp.Caution != "" {
			ui.Text(c, cmp.Caution).FontSize(meta).TextColor(t.TextMuted).Wrap()
		}
	})
}

// compareCard is one environment of the comparison with the cell at k, with
// the reason when it took no part; clicking it selects its cell.
func (a *app) compareCard(c *ui.Context, rep reportView, k cellKey, p report.Excluded) {
	t := c.Theme()
	meta := a.t().Text.Meta
	to := matrixCol{p.EnvID, p.Client}.cell(k.CaseID)
	label := msgComparePeer(p.Member)
	tip := label
	var notes []string
	for _, s := range []string{p.Reason, p.Detail} {
		if s != "" {
			notes = append(notes, s)
			tip += "\n" + s
		}
	}
	card := ui.ButtonBase(c.Key("peer-"+p.EnvID+"/"+p.Client)).Width(compareCardWidth).Shrink(0).
		Justify(ui.Start).AlignItems(ui.Start).PaddingX(10).PaddingY(8).
		Radius(a.t().Radius.Inner).Background(a.t().Panel).Border(1, t.Border).Label(label).Tooltip(tip)
	if to == k {
		card.Border(1, t.Accent)
	}
	card.Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Text(c, p.EnvName).SingleLine().Shrink(1).MinWidth(0)
				ui.Spacer(c)
				ui.Text(c, statusText(p.Status)).SingleLine().Shrink(0).TextColor(statusColor(a.t().Status, p.Status))
			})
			ui.Text(c, p.ClientName).SingleLine().FontSize(meta).TextColor(t.TextMuted)
			for _, s := range notes {
				ui.Text(c, s).SingleLine().FontSize(meta).TextColor(t.TextMuted)
			}
		})
	})
	if card.Clicked() && to != k {
		a.selectPeer(rep, to)
	}
}

// selectPeer moves the drill-down to the cell at k, on the same step when
// that cell has it; the detail closes when it does not (连接失败的格子一个
// 步骤都没有).
func (a *app) selectPeer(rep reportView, k cellKey) {
	a.selectedCell = &k
	if a.selectedSeg == nil {
		return
	}
	step := a.selectedSeg.StepIndex
	a.selectedSeg = nil
	if run := rep.findRun(k); run != nil && step < len(run.Steps) {
		a.selectedSeg = &selectedSegment{Cell: k, StepIndex: step}
	}
}

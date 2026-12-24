package main

import (
	"fmt"
	"slices"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/engine"
	"github.com/morn/buoy/core/history"
	"github.com/morn/buoy/core/plan"
	"github.com/morn/buoy/core/report"
	"github.com/morn/buoy/core/suite"
	"github.com/morn/buoy/desktop/widget"
)

// ---------------------------------------------------------------------------
// 运行历史：每跑完一轮存一份（core/history），矩阵侧栏计划下面按时间倒序列着。
// 选中一份，矩阵、泳道、详情、对比就都是那一份的——和本次运行同一套画法，只是
// 数据和行列都用当时存下的。
//
// 取消的那一轮不存：引擎收尾时，还没跑到的格子会记成失败，存下来就分不清是真
// 的挂了还是被取消的。
// ---------------------------------------------------------------------------

func msgRecentRuns() string { return "最近运行" }
func msgShowAllRuns(n int) string {
	return fmt.Sprintf("显示全部 %d 份", n)
}
func msgRunSaveFailed(err error) string { return "这一轮没存进历史：" + err.Error() }
func msgRunLoadFailed(err error) string { return "这份记录读不出来：" + err.Error() }
func msgRunDeleteFailed(err error) string {
	return "没删掉：" + err.Error()
}
func msgArchiveNote(h history.Header) string {
	return "这是 " + h.StartedAt.Format("2006-01-02 15:04:05") + " 跑的结果"
}
func msgBackToCurrent() string   { return "回到本次运行" }
func msgDeleteRun() string       { return "删除记录" }
func msgDeleteRunAsk() string    { return "删除这份运行记录？" }
func msgDeleteRunDetail() string { return "只删这份结果，没法撤销" }
func msgAllPassed() string       { return "通过" }
func msgNotPassed(n int) string  { return fmt.Sprintf("%d 没过", n) }
func msgRunsBlocked(n int) string {
	return fmt.Sprintf("%d 阻塞", n)
}

// runItemPrefix marks a run in the sidebar list, whose other items are plans.
const runItemPrefix = "\x00run:"

// recentRuns is how many runs the sidebar lists before 显示全部.
const recentRuns = 8

// archivedRun is a past run being shown.
type archivedRun struct {
	history.Header
	report engine.RunReport
	// lib is the cases and environments as they were then: what the matrix
	// is laid out from.
	lib *Library
}

// runTime is when h ran, short: the year only when it is not this one.
func runTime(at, now time.Time) string {
	if at.Year() != now.Year() {
		return at.Format("2006-01-02 15:04")
	}
	return at.Format("01-02 15:04")
}

// runHeader is the scope of a run of p about to start, for its record.
func (l *Library) runHeader(p plan.Plan) history.Header {
	h := history.Header{PlanID: p.ID, PlanName: p.Label()}
	for _, cs := range l.PlanCases(p) {
		h.Cases = append(h.Cases, history.Case{ID: cs.ID, Name: cs.Name})
	}
	for _, e := range l.PlanEnvs(p) {
		ep := l.Cfg.EnvEndpoint(e)
		h.Envs = append(h.Envs, history.Env{ID: e.ID, Name: e.Name, Group: ep.Tags[l.Cfg.GroupBy()],
			Stage: stageOf(l.Cfg, e), Host: ep.Host, Clients: slices.Clone(e.Clients)})
	}
	return h
}

// archiveLibrary is a library of just what run h covered, as it was then.
// The clients' names and roles come from the results.
func archiveLibrary(h history.Header, runs []engine.CaseRun) *Library {
	cfg := &config.Config{}
	for _, e := range h.Envs {
		cfg.Endpoints = append(cfg.Endpoints, config.Endpoint{ID: e.ID, Host: e.Host,
			Tags: config.Tags{cfg.GroupBy(): e.Group, "stage": e.Stage}})
		cfg.Environments = append(cfg.Environments, config.Environment{ID: e.ID, Name: e.Name, Endpoint: e.ID, Clients: e.Clients})
	}
	for _, cr := range runs {
		if _, ok := cfg.Client(cr.Client); !ok && cr.Client != "" {
			cfg.Clients = append(cfg.Clients, config.Client{ID: cr.Client, Name: cr.ClientName, Role: cr.ClientRole})
		}
	}
	s := &suite.Suite{}
	for _, c := range h.Cases {
		s.Cases = append(s.Cases, suite.Case{ID: c.ID, Name: c.Name})
	}
	return &Library{Cfg: cfg, Suites: []*suite.Suite{s}}
}

// saveRun keeps the run that just finished.
func (a *app) saveRun(rep engine.RunReport) {
	if a.lib == nil || a.lib.Dir == "" {
		return
	}
	h, err := history.Save(a.lib.Dir, a.runScope, rep)
	if err != nil {
		a.historyErr = msgRunSaveFailed(err)
		return
	}
	a.historyErr = ""
	a.lib.Runs = append([]history.Header{h}, a.lib.Runs...)
	a.lib.Runs = a.lib.Runs[:min(len(a.lib.Runs), history.Keep)]
}

// showRun shows past run id in the matrix. 它的计划还在的话一并选中：「跑一轮」
// 跑的要是眼前这一份的计划，不是之前选着的另一个。
func (a *app) showRun(id string) {
	if a.running || a.archive != nil && a.archive.ID == id {
		return
	}
	i := slices.IndexFunc(a.lib.Runs, func(h history.Header) bool { return h.ID == id })
	if i < 0 {
		return
	}
	rep, err := history.Load(a.lib.Dir, id)
	if err != nil {
		a.historyErr = msgRunLoadFailed(err)
		return
	}
	a.historyErr = ""
	h := a.lib.Runs[i]
	if _, ok := a.lib.FindPlan(h.PlanID); ok {
		a.selectPlan(h.PlanID)
	}
	a.leaveRun()
	a.closeDrawer()
	a.archive = &archivedRun{Header: h, report: rep, lib: archiveLibrary(h, rep.Cases)}
}

// leaveRun goes back to the current run. The drill-down and the pick were of
// what was shown until now.
func (a *app) leaveRun() {
	a.archive = nil
	a.pick = planPick{}
	a.selectedCell, a.selectedSeg, a.selectedConn = nil, nil, ""
}

// deleteRun deletes past run id's record.
func (a *app) deleteRun(id string) {
	if err := history.Delete(a.lib.Dir, id); err != nil {
		a.historyErr = msgRunDeleteFailed(err)
		return
	}
	a.historyErr = ""
	a.lib.Runs = slices.DeleteFunc(slices.Clone(a.lib.Runs), func(h history.Header) bool { return h.ID == id })
	if a.archive != nil && a.archive.ID == id {
		a.leaveRun()
	}
}

// view is the run as the matrix page draws it.
func (r *archivedRun) view() reportView {
	return reportView{Plan: plan.Plan{ID: r.PlanID, Name: r.PlanName}, Lib: r.lib, Cells: cellsFromRuns(r.report.Cases),
		Summary: r.report.Summary, Runs: r.report.Cases, Ran: true, Done: true, Archived: true}
}

// failureMarkdown is the paste-ready report of one cell and step of what is
// shown.
func (a *app) failureMarkdown(k cellKey, step int) (string, error) {
	if a.archive == nil {
		return a.api.FailureReport(k.EnvID, k.CaseID, k.Client, step)
	}
	rep := a.archive.report
	return renderFailure(rep, report.Attribute(rep), k, step)
}

// runList is the sidebar's 最近运行, under the plans.
func (a *app) runList(c *ui.Context) {
	if len(a.lib.Runs) == 0 && a.historyErr == "" {
		return
	}
	t := c.Theme()
	meta := a.t().Text.Meta
	a.listGroup(c, msgRecentRuns(), "", func() {
		now := time.Now()
		for i, h := range a.lib.Runs {
			shown := a.archive != nil && a.archive.ID == h.ID
			if i >= recentRuns && !a.historyAll && !shown {
				continue
			}
			word, color := msgAllPassed(), t.TextMuted
			s := h.Summary
			switch bad := s.Total - s.Passed - s.Blocked; {
			case bad > 0:
				word, color = msgNotPassed(bad), statusColor(a.t().Status, engine.Fail)
			case s.Blocked > 0:
				word = msgRunsBlocked(s.Blocked)
			}
			at := runTime(h.StartedAt, now) // 时间在前：放不下时截掉的是计划名
			ui.SidebarItem(c, runItemPrefix+h.ID, nil, at+" "+h.PlanName).
				Tooltip(h.PlanName + " · " + h.StartedAt.Format("2006-01-02 15:04:05") + "\n" + msgSummaryCounts(s)).
				Children(func() {
					ui.Text(c, word).SingleLine().Shrink(0).FontSize(meta).TextColor(color)
				})
		}
		if n := len(a.lib.Runs); n > recentRuns && !a.historyAll {
			if a.linkButton(c.Key("runs-all"), msgShowAllRuns(n)).Clicked() {
				a.historyAll = true
			}
		}
		if a.historyErr != "" {
			ui.Text(c, a.historyErr).FontSize(meta).TextColor(t.Danger).Wrap().PaddingX(t.Space(2))
		}
	})
}

// archiveBar says that what is below is a past run, and when it ran.
func (a *app) archiveBar(c *ui.Context) {
	h := a.archive.Header
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Text(c, msgArchiveNote(h)).SingleLine().Shrink(1).MinWidth(0)
		if widget.Button(c.Key("run-back"), a.t(), msgBackToCurrent()).Clicked() {
			a.leaveRun()
		}
		if widget.Button(c.Key("run-delete"), a.t(), msgDeleteRun()).Clicked() {
			a.askDelete(msgDeleteRunAsk(), msgArchiveNote(h)+"。"+msgDeleteRunDetail(), func() { a.deleteRun(h.ID) })
		}
	})
}

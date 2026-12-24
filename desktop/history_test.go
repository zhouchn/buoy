package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/morn/buoy/core/assert"
	"github.com/morn/buoy/core/engine"
	"github.com/morn/buoy/core/history"
	"github.com/morn/buoy/core/message"
)

// ranOnce is planApp after one finished run of 冒烟: alpha's cl-a failed a
// step, its other client passed.
func ranOnce(t *testing.T) (*app, *ui.Tester, cellKey) {
	t.Helper()
	a, tt := planApp(t)
	a.api = &API{}
	a.api.setLibrary(a.lib)
	a.selectPlan("smoke")
	var runs []engine.CaseRun
	e, _ := a.lib.Cfg.Environment("alpha")
	for i, cl := range e.Clients {
		st, ttl := engine.Pass, "300"
		if i == 0 {
			st, ttl = engine.Fail, "600"
		}
		runs = append(runs, engine.CaseRun{EnvID: "alpha", CaseID: "c1", Client: cl, ClientName: cl, ClientRole: "旧角色", Status: st,
			Connection: engine.ConnResult{EnvID: "alpha", Dialed: true, Connected: true, Status: engine.Pass},
			Steps: []engine.StepRun{{Name: "上报", Status: st, Sent: &message.Message{Topic: "t/1", Raw: []byte("{}")},
				Received:   &message.Message{Topic: "t/1/reply", Raw: []byte(`{"ttl":` + ttl + `}`), Body: map[string]any{"ttl": ttl}},
				Assertions: []assert.Result{{Passed: st == engine.Pass, Expected: "300", Actual: ttl, Message: "ttl"}}}}})
	}
	finishRunAt(a, runs, time.Date(2026, 12, 24, 14, 33, 5, 0, time.Local))
	tt.Frame()
	return a, tt, cellKey{CaseID: "c1", EnvID: "alpha", Client: e.Clients[0]}
}

func finishRunAt(a *app, runs []engine.CaseRun, at time.Time) {
	in := a.beginRun()
	in.finish(engine.RunReport{StartedAt: at, Cases: runs, Summary: engine.Summarize(runs)})
	for _, cr := range runs {
		in.accept(engine.Event{Kind: engine.CaseFinished, Case: &cr})
	}
	a.drainRun()
}

// 跑完就存：重新载入以后还在列表里，点开是当时的结论，能一路下钻、复制。
func TestFinishedRunIsKeptAndReopened(t *testing.T) {
	a, _, k := ranOnce(t)
	if a.historyErr != "" || len(a.lib.Runs) != 1 {
		t.Fatalf("err %q，%d 份", a.historyErr, len(a.lib.Runs))
	}
	lib, _, err := LoadLibrary(a.lib.Dir)
	if err != nil {
		t.Fatal(err)
	}
	b := &app{lib: lib, section: "reports", api: &API{}, conn: testConnState(t)}
	tt := ui.NewTester(b.view, 1200, 900)
	at := runTime(time.Date(2026, 12, 24, 14, 33, 0, 0, time.Local), time.Now())
	clickText(t, tt, at+" 冒烟")
	if b.archive == nil {
		t.Fatal("点了没打开")
	}
	wantTexts(t, tt, msgArchiveNote(b.archive.Header), "旧角色")
	if b.pageTitle() != "矩阵 · 冒烟 · "+at || b.selectedPlan != "smoke" {
		t.Errorf("标题 %q 计划 %q", b.pageTitle(), b.selectedPlan)
	}
	rep := b.currentReport()
	if rep.Summary.Failed != 1 || rep.Cells[k].Status != engine.Fail {
		t.Errorf("结论 %+v", rep.Summary)
	}
	b.selectedCell, b.selectedSeg = &k, &selectedSegment{Cell: k, StepIndex: 0}
	tt.Frame()
	wantTexts(t, tt, msgDetailReceived(), "上报")
	if tt.HasText(msgCompareCancelled()) {
		t.Error("跑完的一份，对比说成了被取消")
	}
	md, err := b.failureMarkdown(k, 0)
	if err != nil || !strings.Contains(md, "600") || !strings.Contains(md, "2026-12-24 14:33:05") {
		t.Errorf("复制出来是 %q %v", md, err)
	}
	clickText(t, tt, msgBackToCurrent())
	if b.archive != nil || b.selectedCell != nil || b.currentReport().Ran {
		t.Error("回到本次运行应是还没跑的样子")
	}
}

// 用例和环境后来删了、改名了，旧结果照旧画在当时的行列上。
func TestArchiveKeepsItsOwnRowsAndColumns(t *testing.T) {
	a, tt, _ := ranOnce(t)
	a.lib.Suites, a.lib.Cfg.Environments, a.lib.Plans = nil, nil, nil
	a.showRun(a.lib.Runs[0].ID)
	tt.Frame()
	wantTexts(t, tt, "上报一次", statusText(engine.Fail), statusText(engine.Pass))
	if tt.HasText(msgNoCasesYet()) || tt.HasText(msgNoEnvsHero()) || tt.HasText(msgConnLayer()) {
		t.Errorf("存档里混进了现在的提示: %q", tt.Texts())
	}
	if a.canRun() {
		t.Error("计划已经删了，「跑一轮」不能改跑别的")
	}
}

// 存档里「跑一轮」：跑的是它的计划，画面回到本次运行。
func TestRunFromAnArchive(t *testing.T) {
	a, tt, _ := ranOnce(t)
	a.selectPlan("")
	a.showRun(a.lib.Runs[0].ID)
	tt.Frame()
	a.beginRun()
	if a.archive != nil || a.currentReport().Plan.ID != "smoke" {
		t.Errorf("archive %v 计划 %q", a.archive, a.currentReport().Plan.ID)
	}
	a.showRun(a.lib.Runs[0].ID)
	if a.archive != nil {
		t.Error("运行中不该换到存档")
	}
}

func TestPickingAPlanLeavesTheArchive(t *testing.T) {
	a, tt, _ := ranOnce(t)
	a.showRun(a.lib.Runs[0].ID)
	tt.Frame()
	findInSidebar(t, tt, a, "全部")
	clickText(t, tt, "全部")
	if a.archive != nil || a.selectedPlan != "" {
		t.Errorf("archive %v 计划 %q", a.archive != nil, a.selectedPlan)
	}
}

func TestCancelledRunIsNotKept(t *testing.T) {
	a, _ := planApp(t)
	in := a.beginRun()
	a.cancelRun()
	in.finish(engine.RunReport{StartedAt: time.Now()})
	a.drainRun()
	if hs, _ := history.List(a.lib.Dir); len(hs) != 0 || len(a.lib.Runs) != 0 {
		t.Error("取消的一轮也存了")
	}
}

func TestDeleteRunAsksFirst(t *testing.T) {
	a, tt, _ := ranOnce(t)
	a.showRun(a.lib.Runs[0].ID)
	tt.Frame()
	clickText(t, tt, msgDeleteRun())
	if hs, _ := history.List(a.lib.Dir); len(hs) != 1 {
		t.Fatal("没问就删了")
	}
	a.delAsk.yes()
	if hs, _ := history.List(a.lib.Dir); len(hs) != 0 || len(a.lib.Runs) != 0 || a.archive != nil {
		t.Error("没删干净")
	}
}

// 存不下、读不出都要说出来，而且不影响眼前的结果。
func TestHistoryFailuresAreShown(t *testing.T) {
	a, tt, k := ranOnce(t)
	id := a.lib.Runs[0].ID
	dir := filepath.Join(a.lib.Dir, "runs")
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	a.showRun(id)
	if a.archive != nil || a.historyErr == "" {
		t.Error("文件没了还打开了，或者没说")
	}
	writeFile(t, dir, "占着这个名字的文件")
	finishRun(a, passed(k))
	tt.Frame()
	if a.historyErr == "" || !tt.HasText(a.historyErr) || a.summary.Passed != 1 {
		t.Errorf("err %q summary %+v", a.historyErr, a.summary)
	}
}

func TestLongHistoryIsFolded(t *testing.T) {
	a, tt := planApp(t)
	for i := range recentRuns + 2 {
		finishRunAt(a, passed(cellKey{CaseID: "c1", EnvID: "alpha"}), time.Date(2026, 1, 1, 10, i, 0, 0, time.Local))
	}
	tt.Frame()
	oldest := runTime(time.Date(2026, 1, 1, 10, 0, 0, 0, time.Local), time.Now()) + " 全部"
	if tt.HasText(oldest) {
		t.Error("最旧的不该直接列出来")
	}
	clickText(t, tt, msgShowAllRuns(recentRuns+2))
	if !tt.HasText(oldest) {
		t.Error("展开后没有最旧的那份")
	}
}

package main

import (
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/morn/buoy/core/assert"
	"github.com/morn/buoy/core/engine"
	"github.com/morn/buoy/core/report"
)

// compareRun is client's finished cell c1 in env, its one step 上报 ended st.
func compareRun(env, client, name, role string, st engine.Status) engine.CaseRun {
	step := engine.StepRun{Name: "上报", Status: st}
	if st != engine.Pass {
		step.Assertions = []assert.Result{{Message: "ttl 期望 300，实际 600"}}
	}
	return engine.CaseRun{EnvID: env, CaseID: "c1", Client: client, ClientName: name, ClientRole: role,
		Connection: engine.ConnResult{Status: engine.Pass, Connected: true},
		Steps:      []engine.StepRun{step}, Status: st}
}

// compareApp shows runs as a finished run, the cell of the first selected.
func compareApp(t *testing.T, runs ...engine.CaseRun) (*app, *ui.Tester) {
	t.Helper()
	a := &app{lib: matrixLibrary(t), section: "reports", selectedReport: currentReportID}
	a.mock = newMockState()
	a.conn = testConnState(t)
	a.runs, a.cells, a.runDone = runs, cellsFromRuns(runs), true
	k := runCell(runs[0])
	a.selectedCell = &k
	return a, ui.NewTester(a.view, 1300, 1000)
}

func devicePair() []engine.CaseRun {
	return []engine.CaseRun{
		compareRun("alpha", "cl-a", "设备 CN", "设备", engine.Pass),
		compareRun("beta", "cl-b", "设备 EU", "设备", engine.Fail),
	}
}

func wantTexts(t *testing.T, tt *ui.Tester, want ...string) {
	t.Helper()
	for _, w := range want {
		if !slices.Contains(tt.Texts(), w) {
			t.Errorf("缺 %q: %q", w, tt.Texts())
		}
	}
}

func lineOf(t *testing.T, a *app, step int) string {
	t.Helper()
	k := *a.selectedCell
	cmp, ok := report.Compare(a.runs, report.Selection{EnvID: k.EnvID, CaseID: k.CaseID, Client: k.Client, StepIndex: step})
	if !ok {
		t.Fatal("前置条件不成立：这一格没有结果")
	}
	return cmp.Line
}

func TestComparePanelShowsVerdict(t *testing.T) {
	a, tt := compareApp(t, devicePair()...)
	wantTexts(t, tt, "同角色对比：上报一次 · 设备", lineOf(t, a, report.WholeCase),
		"alpha · 通过 · 设备 CN", "beta · 失败 · 设备 EU", "ttl 期望 300，实际 600",
		"各环境用的客户端不同，差异也可能来自账号权限或客户端配置。")
}

func TestComparePanelTitles(t *testing.T) {
	_, tt := compareApp(t, compareRun("alpha", "cl-a", "常规设备", "", engine.Pass), compareRun("beta", "cl-a", "常规设备", "", engine.Pass))
	wantTexts(t, tt, "同客户端对比：上报一次 · 常规设备", "参与对比的环境都通过")
	_, tt = compareApp(t, compareRun("alpha", "", "", "", engine.Pass), compareRun("beta", "", "", "", engine.Pass))
	wantTexts(t, tt, "匿名对比：上报一次")
}

func TestComparePanelStep(t *testing.T) {
	a, tt := compareApp(t, devicePair()...)
	a.selectedSeg = &selectedSegment{Cell: *a.selectedCell, StepIndex: 0}
	tt.Frame()
	wantTexts(t, tt, "同角色对比：上报一次 / 上报 · 设备", lineOf(t, a, 0))
	a.selectedSeg.StepIndex = report.ConnStep
	tt.Frame()
	wantTexts(t, tt, "同角色对比：上报一次 / 连接 · 设备", "参与对比的环境都通过")
}

func TestComparePanelNoVerdictWhileRunning(t *testing.T) {
	a, tt := compareApp(t, devicePair()...)
	a.running, a.runDone = true, false
	tt.Frame()
	wantTexts(t, tt, "beta · 失败 · 设备 EU", "跑完后给出对比结论")
	if tt.HasText(lineOf(t, a, report.WholeCase)) {
		t.Errorf("没跑完不该下结论: %q", tt.Texts())
	}
}

// 没跑到的环境在跑完之前不能说成「没有这个角色」：它可能只是还没轮到。
func TestComparePanelNoAbsenceBeforeDone(t *testing.T) {
	a, tt := compareApp(t, devicePair()[0], compareRun("beta", "cl-a", "运维号", "运维", engine.Pass))
	const absent = "beta：没有「设备」，未参与"
	wantTexts(t, tt, absent)
	a.running, a.runDone = true, false
	tt.Frame()
	if tt.HasText(absent) {
		t.Errorf("没跑完就说没有这个角色: %q", tt.Texts())
	}
}

func TestComparePanelNoVerdictAfterCancel(t *testing.T) {
	a := &app{lib: matrixLibrary(t), section: "reports", selectedReport: currentReportID, api: &API{}}
	a.beginRun()
	for _, cr := range devicePair() {
		a.onRunEvent(engine.Event{Kind: engine.CaseFinished, EnvID: cr.EnvID, CaseID: cr.CaseID, Client: cr.Client, Case: &cr})
	}
	a.drainRun()
	a.cancelRun()
	k := runCell(a.runs[0])
	a.selectedCell = &k
	tt := ui.NewTester(a.view, 1300, 1000)
	wantTexts(t, tt, "beta · 失败 · 设备 EU", "这一轮已取消，没有对比结论")
	if tt.HasText(lineOf(t, a, report.WholeCase)) || tt.HasText("跑完后给出对比结论") {
		t.Errorf("取消的一轮不下结论，也不会再有: %q", tt.Texts())
	}
}

func TestRunDoneOnlyAfterFinish(t *testing.T) {
	a := &app{lib: matrixLibrary(t), runDone: true}
	in := a.beginRun()
	if a.runDone {
		t.Error("新一轮开始，上一轮的跑完标记应清掉")
	}
	in.finish(engine.RunReport{})
	a.drainRun()
	if !a.runDone {
		t.Error("正常结束应标记跑完")
	}
}

func TestComparePanelHiddenOnArchive(t *testing.T) {
	a, tt := compareApp(t, devicePair()...)
	a.selectedReport = a.archivedReports()[0].ID
	k := runCell(a.shownReport().Runs[0])
	a.selectedCell = &k
	tt.Frame()
	for _, s := range tt.Texts() {
		if strings.Contains(s, "对比：") {
			t.Errorf("存档是假数据，不该出现对比: %q", s)
		}
	}
}

func TestClickPeerCardKeepsStep(t *testing.T) {
	a, tt := compareApp(t, devicePair()...)
	a.selectedSeg = &selectedSegment{Cell: *a.selectedCell, StepIndex: 0}
	tt.Frame()
	if err := tt.Click("beta · 失败 · 设备 EU"); err != nil {
		t.Fatal(err)
	}
	want := cellKey{CaseID: "c1", EnvID: "beta", Client: "cl-b"}
	if *a.selectedCell != want || a.selectedSeg == nil || a.selectedSeg.Cell != want || a.selectedSeg.StepIndex != 0 {
		t.Errorf("cell = %+v, seg = %+v, want both at %+v step 0", a.selectedCell, a.selectedSeg, want)
	}
}

func TestSelectPeerWithoutStepClosesDetail(t *testing.T) {
	down := compareRun("beta", "cl-b", "设备 EU", "设备", engine.Error)
	down.Steps, down.Connection = nil, engine.ConnResult{Status: engine.Error, Error: "连不上"}
	a, tt := compareApp(t, devicePair()[0], down)
	a.selectedSeg = &selectedSegment{Cell: *a.selectedCell, StepIndex: 0}
	a.selectPeer(a.currentReport(), runCell(down))
	if a.selectedSeg != nil {
		t.Errorf("beta 没有这一步，详情应关掉: %+v", a.selectedSeg)
	}
	tt.Frame()
	if *a.selectedCell != runCell(down) {
		t.Errorf("selectedCell = %+v", a.selectedCell)
	}
}

func TestExcludedReasonShown(t *testing.T) {
	_, tt := compareApp(t, devicePair()[0], engine.CaseRun{EnvID: "beta", CaseID: "c1", Client: "cl-b",
		ClientName: "设备 EU", ClientRole: "设备", Status: engine.Blocked, Connection: engine.ConnResult{Status: engine.Blocked}})
	wantTexts(t, tt, "beta · 阻塞 · 设备 EU", "被阻塞，未参与", "可对比的环境不足两个，没有结论")
}

// 环境多到放不下时在自己里面横着滚，不能把「跑一轮」推出窗口。
func TestComparePanelScrollsNotClips(t *testing.T) {
	a, tt := compareApp(t, devicePair()...)
	for _, id := range []string{"e1", "e2", "e3", "e4", "e5", "e6", "e7", "e8"} {
		a.runs = append(a.runs, compareRun(id, "cl-a", "设备 "+id, "设备", engine.Pass))
	}
	tt.SetSize(900, 800)
	tt.Frame()
	if r, ok := tt.Find(msgStartRun()); !ok || r.X+r.W > 900 {
		t.Errorf("「跑一轮」被推出了窗口: %+v", r)
	}
	wantTexts(t, tt, "e8 · 通过 · 设备 e8")
}

// 取消的一轮不下结论，复制出的 Markdown 也不能下：没跑完的失败可能只是被
// 取消的。不论报告是取消之后才到，还是已经到了、界面还没看见。
func TestCancelledRunCopiesNoVerdict(t *testing.T) {
	for _, reportFirst := range []bool{false, true} {
		api := &API{}
		rep := engine.RunReport{Cases: devicePair()}
		if reportFirst {
			injectReport(t, api, &rep)
			api.Cancel()
		} else {
			api.Cancel()
			injectReport(t, api, &rep)
		}
		md, err := api.FailureReport("beta", "c1", "cl-b", 0)
		if err != nil {
			t.Fatalf("取消后已完成的格子仍应能复制: %v", err)
		}
		if strings.Contains(md, report.CrossTargetLabel()) {
			t.Errorf("报告先到 = %v：取消的一轮不该有跨环境结论:\n%s", reportFirst, md)
		}
	}
}

// 取消只管那一轮：下一份数据的报告照常有结论。
func TestCancelDoesNotSilenceLaterReports(t *testing.T) {
	api := &API{}
	api.Cancel()
	api.setLibrary(matrixLibrary(t))
	rep := engine.RunReport{Cases: devicePair()}
	injectReport(t, api, &rep)
	if md, err := api.FailureReport("beta", "c1", "cl-b", 0); err != nil || !strings.Contains(md, report.CrossTargetLabel()) {
		t.Errorf("err = %v, md = %s", err, md)
	}
}

// 看着某一步时，连接失败的环境说得出它是错误，也点得过去；它没有这一步，
// 详情就关掉。
func TestClickExcludedCardClosesDetail(t *testing.T) {
	down := compareRun("beta", "cl-b", "设备 EU", "设备", engine.Error)
	down.Steps, down.Connection = nil, engine.ConnResult{Status: engine.Error, Error: "连不上"}
	a, tt := compareApp(t, devicePair()[0], down)
	a.selectedSeg = &selectedSegment{Cell: *a.selectedCell, StepIndex: 0}
	tt.Frame()
	wantTexts(t, tt, "没跑到这一步，未参与")
	if err := tt.Click("beta · 错误 · 设备 EU"); err != nil {
		t.Fatal(err)
	}
	if *a.selectedCell != runCell(down) || a.selectedSeg != nil {
		t.Errorf("cell = %+v, seg = %+v", a.selectedCell, a.selectedSeg)
	}
}

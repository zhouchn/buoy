package main

import (
	"github.com/morn/buoy/core/suite"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/morn/buoy/core/engine"
)

// 「巡检结果」和「历史报告」是同一张矩阵的两份：前者在内存里，后者在磁盘上。
// 那是存储实现泄漏进了导航——用户的问题从来是「这一轮怎么样」和「上周那轮
// 怎么样」，同一个问题换个时间点。合成一项之后侧栏里不该再剩下那两个名字。
func TestSidebarHasOneReportsSection(t *testing.T) {
	a := &app{lib: matrixLibrary(t), section: "reports"}
	a.mock = newMockState()
	a.conn = testConnState(t)
	tt := ui.NewTester(a.view, 1100, 700)

	if _, ok := tt.Find("矩阵"); !ok {
		t.Fatalf("侧栏缺少「矩阵」，texts %q", tt.Texts())
	}
	for _, gone := range []string{"巡检结果", "历史报告"} {
		if _, ok := tt.Find(gone); ok {
			t.Errorf("侧栏仍有 %q，它应当已并进「报告」", gone)
		}
	}
}

// 报告页就是原来的巡检结果页：矩阵是首屏。
func TestReportsSectionShowsTheMatrix(t *testing.T) {
	a := &app{lib: matrixLibrary(t), section: "reports"}
	a.mock = newMockState()
	a.conn = testConnState(t)
	tt := ui.NewTester(a.view, 1100, 700)

	if !tt.HasText(msgRowHeader()) {
		t.Errorf("报告页没有矩阵，texts %q", tt.Texts())
	}
	if !tt.HasText("上报一次") {
		t.Errorf("报告页没有用例行，texts %q", tt.Texts())
	}
}

// 「看哪一份」是侧栏下半部分的列表：本次运行在最前，存档按时间倒序跟在后面。
// 点一份存档，报告页就换成那一份。
func TestReportListIsInTheSidebar(t *testing.T) {
	a := &app{lib: matrixLibrary(t), section: "reports"}
	a.mock = newMockState()
	a.conn = testConnState(t)
	tt := ui.NewTester(a.view, 1100, 700)

	cur, ok := tt.Find(a.currentReport().Label)
	if !ok || cur.X > defaultSidebarWidth {
		t.Fatalf("侧栏里没有本次运行，texts %q", tt.Texts())
	}
	if !tt.HasText(msgRunStateIdle()) {
		t.Errorf("没跑过的本次运行没有「%s」徽标，texts %q", msgRunStateIdle(), tt.Texts())
	}
	archive := a.archivedReports()
	if len(archive) != len(mockReports) {
		t.Fatalf("存档 %d 份，want %d", len(archive), len(mockReports))
	}
	for _, r := range archive {
		it, ok := tt.Find(r.Label)
		if !ok || it.X > defaultSidebarWidth {
			t.Errorf("侧栏里没有存档 %q，texts %q", r.Label, tt.Texts())
		}
	}

	if err := tt.Click(archive[0].Label); err != nil {
		t.Fatal(err)
	}
	if a.shownReport().ID != archive[0].ID {
		t.Errorf("点了存档，报告页仍是 %q", a.shownReport().ID)
	}
}

// 换一份报告，矩阵和摘要都要跟着换。这条守的是「一个视图服务两种来源」真的
// 成立——而不是选择器换了标题、底下还是同一张表。
func TestSelectingAnArchivedReportRedrawsTheMatrix(t *testing.T) {
	lib := matrixLibrary(t)
	a := &app{lib: lib, section: "reports"}
	a.mock = newMockState()
	a.conn = testConnState(t)

	// 还没跑过：本次运行是一张全待定的矩阵。
	if got := a.shownReport().Summary; got.Passed != 0 {
		t.Fatalf("没跑过却有通过数: %+v", got)
	}

	archive := a.archivedReports()
	if len(archive) == 0 {
		t.Fatal("没有存档报告可选")
	}
	a.selectReport(archive[0].ID)

	rep := a.shownReport()
	if rep.ID != archive[0].ID {
		t.Fatalf("选中的是 %q，期望 %q", rep.ID, archive[0].ID)
	}
	if rep.Summary.Total == 0 {
		t.Error("存档报告的摘要是空的，矩阵会是一张全待定的表")
	}
	if len(rep.Cells) == 0 {
		t.Error("存档报告没有格子")
	}

	tt := ui.NewTester(a.view, 1100, 700)
	if !tt.HasText(msgSummaryCounts(rep.Summary)) {
		t.Errorf("摘要条没有跟着换成这份报告的计数，texts %q", tt.Texts())
	}
}

// 下钻选中的那一格属于某一份报告。换报告不清掉它，泳道和详情就会拿上一份
// 报告的结论冒充这一份的。
func TestSwitchingReportClearsTheDrillDown(t *testing.T) {
	lib := matrixLibrary(t)
	a := &app{lib: lib, section: "reports"}
	a.mock = newMockState()
	a.conn = testConnState(t)

	k := cellKey{CaseID: "c1", ParamSetID: "set-a", EnvID: "alpha"}
	a.selectedCell = &k
	a.selectedSeg = &selectedSegment{Cell: k, StepIndex: 0}

	a.selectReport(a.archivedReports()[0].ID)

	if a.selectedCell != nil || a.selectedSeg != nil {
		t.Error("换报告之后下钻的选择还留着")
	}
}

// 按下「跑一轮」时用户正在看哪一份不重要：他要看的是刚按下去的这一轮。停在
// 一份存档上看着它一动不动，是最容易让人以为「点了没反应」的一种。
func TestStartingARunSnapsBackToTheCurrentRun(t *testing.T) {
	lib := matrixLibrary(t)
	a := &app{
		lib:            lib,
		section:        "reports",
		api:            &API{},
		testLaunchHook: func([]suite.Case, engine.RunOptions) {},
	}
	a.selectReport(a.archivedReports()[0].ID)

	a.startRun()

	if a.shownReport().ID != currentReportID {
		t.Errorf("跑一轮之后仍停在 %q", a.shownReport().ID)
	}
}

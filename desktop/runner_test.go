package main

import (
	"fmt"
	"github.com/morn/buoy/core/plan"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/morn/buoy/core/creds"
	"github.com/morn/buoy/core/engine"
	"github.com/morn/buoy/core/mqttx/testbroker"

	// Force registration of codecs and verifiers used by the live run below.
	_ "github.com/morn/buoy/core/codec"
	_ "github.com/morn/buoy/core/verify"
)

// caseFinished builds the event the engine emits when one cell has a verdict.
// The CaseRun is the very value the final report will carry, which is what
// the engine does too — the desktop layer never invents a second shape.
func caseFinished(targetID, caseID, setID string, st engine.Status, note string) engine.Event {
	cr := engine.CaseRun{
		EnvID:      targetID,
		CaseID:     caseID,
		ParamSetID: setID,
		Status:     st,
		Note:       note,
	}
	return engine.Event{
		Kind:       engine.CaseFinished,
		EnvID:      targetID,
		CaseID:     caseID,
		ParamSetID: setID,
		Case:       &cr,
	}
}

// TestCellsLightUpOnCaseFinished: a CaseFinished lights exactly its own cell.
// 「未收到事件的格仍是零值」是这条测试的要害：顺手把同一行、同一列或同一个
// 参数集的其它格一起填掉，等于凭空给出一个没人跑过的结论。
func TestCellsLightUpOnCaseFinished(t *testing.T) {
	lib := matrixLibrary(t)
	a := &app{lib: lib, section: "reports"}

	a.beginRun()
	a.onRunEvent(engine.Event{Kind: engine.TargetStarted, EnvID: "alpha"})
	a.onRunEvent(caseFinished("alpha", "c1", "set-a", engine.Fail, ""))
	a.onRunEvent(caseFinished("beta", "c2", "set-b", engine.Blocked, "缺少必填参数 freq"))
	a.onRunEvent(engine.Event{Kind: engine.TargetFinished, EnvID: "alpha"})
	a.drainRun()

	lit := map[cellKey]cellState{
		{CaseID: "c1", ParamSetID: "set-a", EnvID: "alpha"}: {Status: engine.Fail},
		{CaseID: "c2", ParamSetID: "set-b", EnvID: "beta"}: {
			Status: engine.Blocked, Note: "缺少必填参数 freq",
		},
	}
	for k, want := range lit {
		got := a.cells[k]
		if got.Status != want.Status || got.Note != want.Note {
			t.Errorf("cell %+v = %+v, want %+v", k, got, want)
		}
	}
	if len(a.cells) != len(lit) {
		t.Errorf("cells = %d entries, want exactly %d; got %+v", len(a.cells), len(lit), a.cells)
	}

	// Every other cell of the matrix is still the pending zero value.
	m := matrixFromCells(lib, plan.All(), a.cells)
	for _, row := range m.Rows {
		for _, tgt := range m.Envs {
			k := cellKey{CaseID: row.CaseID, ParamSetID: row.ParamSetID, EnvID: tgt.ID}
			if _, isLit := lit[k]; isLit {
				continue
			}
			if st := row.Cells[tgt.ID]; st.Status != "" || st.Note != "" {
				t.Errorf("cell %+v was filled in without an event: %+v", k, st)
			}
		}
	}

	// The summary is the engine's own count of the runs seen so far.
	want := engine.Summarize([]engine.CaseRun{
		{Status: engine.Fail}, {Status: engine.Blocked},
	})
	if a.summary != want {
		t.Errorf("summary = %+v, want %+v", a.summary, want)
	}
}

// TestCancelMidRunKeepsFinishedCells: 取消保留已得出的结论，并且绝不把没跑过
// 的格补成通过。巡检会悬在黑洞主机上远超连接超时，没有取消这一区就是
// 「进得去出不来」。
func TestCancelMidRunKeepsFinishedCells(t *testing.T) {
	lib := matrixLibrary(t)
	a := &app{lib: lib, section: "reports", api: &API{}}

	a.beginRun()
	if !a.running {
		t.Fatal("beginRun did not mark the run as running")
	}
	a.onRunEvent(caseFinished("alpha", "c1", "set-a", engine.Pass, ""))
	a.onRunEvent(caseFinished("beta", "c1", "set-a", engine.Timeout, ""))
	a.drainRun()

	a.cancelRun()

	if a.running {
		t.Error("running is still true after cancelRun")
	}
	kept := map[cellKey]engine.Status{
		{CaseID: "c1", ParamSetID: "set-a", EnvID: "alpha"}: engine.Pass,
		{CaseID: "c1", ParamSetID: "set-a", EnvID: "beta"}:  engine.Timeout,
	}
	for k, want := range kept {
		if got := a.cells[k].Status; got != want {
			t.Errorf("cancel lost cell %+v: status = %q, want %q", k, got, want)
		}
	}
	m := matrixFromCells(lib, plan.All(), a.cells)
	for _, row := range m.Rows {
		for _, tgt := range m.Envs {
			k := cellKey{CaseID: row.CaseID, ParamSetID: row.ParamSetID, EnvID: tgt.ID}
			if _, isKept := kept[k]; isKept {
				continue
			}
			if st := row.Cells[tgt.ID]; st.Status == engine.Pass {
				t.Errorf("cell %+v was never run but reads as 通过", k)
			}
		}
	}
}

// TestRunButtonBecomesCancelWhileRunning: 运行中只剩「取消」可点，不能再有一个
// 可点的「跑一轮」——点下去就是两条时间线写进同一张矩阵。
func TestRunButtonBecomesCancelWhileRunning(t *testing.T) {
	lib := matrixLibrary(t)

	idle := &app{lib: lib, section: "reports"}
	tt := ui.NewTester(idle.view, 1200, 700)
	if !tt.HasText(msgStartRun()) {
		t.Fatalf("idle screen has no %q; texts: %q", msgStartRun(), tt.Texts())
	}

	busy := &app{lib: lib, section: "reports", running: true}
	bt := ui.NewTester(busy.view, 1200, 700)
	if !bt.HasText(msgCancelRun()) {
		t.Errorf("running screen has no %q; texts: %q", msgCancelRun(), bt.Texts())
	}
	if err := bt.Click(msgStartRun()); err == nil {
		t.Errorf("%q is still clickable while running; texts: %q", msgStartRun(), bt.Texts())
	}
	if !busy.running {
		t.Error("rendering the running screen cleared running")
	}
}

// TestReloadClearsCells: 重新载入把旧数据跑出来的结论全部清空。reload 用
// 结构体整体重建来保证这一点，这条测试守住它。选择（计划、参数集）按 ID
// 带过去，解锁不带。
func TestReloadClearsCells(t *testing.T) {
	lib := matrixLibrary(t)
	a := &app{lib: lib, section: "reports", api: &API{}}
	a.cells = map[cellKey]cellState{
		{CaseID: "c1", ParamSetID: "set-a", EnvID: "alpha"}: {Status: engine.Pass},
	}
	a.runs = []engine.CaseRun{{CaseID: "c1", Status: engine.Pass}}
	a.summary = engine.Summary{Total: 1, Passed: 1}
	a.running = true
	a.selectedSets = map[string]bool{"set-a": true}
	a.unlocked = map[string]bool{"alpha": true}

	a.selectedPlan = "smoke"
	t.Setenv("BUOY_DATA_DIR", lib.Dir)
	a.reload()

	if len(a.cells) != 0 {
		t.Errorf("cells survived the reload: %+v", a.cells)
	}
	if len(a.runs) != 0 {
		t.Errorf("runs survived the reload: %+v", a.runs)
	}
	if (a.summary != engine.Summary{}) {
		t.Errorf("summary survived the reload: %+v", a.summary)
	}
	if a.running {
		t.Error("running survived the reload")
	}
	if !a.selectedSets["set-a"] {
		t.Errorf("selectedSets lost on reload: %+v", a.selectedSets)
	}
	if a.selectedPlan != "smoke" {
		t.Errorf("selectedPlan lost on reload: %q", a.selectedPlan)
	}
	if len(a.unlocked) != 0 {
		t.Errorf("unlocked survived the reload: %+v", a.unlocked)
	}
}

// TestStartRunLightsEveryCellAgainstLiveBroker wires the whole path together:
// 按钮 → 后台 Runner → 事件 → inbox → drain → a.cells。它跑的是真引擎和真
// broker，因此它同时证明矩阵填的是 RunReport 里的那些值。
func TestStartRunLightsEveryCellAgainstLiveBroker(t *testing.T) {
	host, port := testbroker.Start(t)
	echoResponder(t, host, port)

	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "environments.yaml"), fmt.Sprintf(`
environments:
  - id: good
    labels:
      region: 欧洲
    connect:
      host: %s
      port: %d
      protocol: "5"
  - id: unreachable
    labels:
      region: 亚洲
    connect:
      host: 127.0.0.1
      port: 1
      protocol: "5"
defaultTimeoutMs: 1500
connectTimeoutMs: 1000
`, host, port))

	suitesDir := filepath.Join(dir, "suites")
	if err := os.MkdirAll(suitesDir, 0o755); err != nil {
		t.Fatal(err)
	}
	// 必填参数只有 set-a 给得出来：set-b 那一格必须是阻塞灰，而整轮其余格
	// 照常跑完。这正是规格对「某个参数集缺必填参数」的要求。
	writeFile(t, filepath.Join(dir, "paramsets.yaml"), `
param_sets:
  - id: set-a
    name: 常规参数
    params:
      hz: "440"
  - id: set-b
    name: 空参数
    params:
      other: "x"
`)
	writeFile(t, filepath.Join(suitesDir, "beacon.yaml"), `
name: beacon
cases:
  - id: ok
    name: 回声一致
    inputs:
      - name: hz
        label: 频率
        required: true
    steps:
      - name: send
        publish:
          topic: beacon/req
          payload: '{"hz":"{{params.hz}}"}'
        wait:
          mode: subscribe
          topic: beacon/res
          timeoutMs: 2000
        assertions:
          - path: body.hz
            kind: equals
            expected: "440"
`)

	lib, _, err := LoadLibrary(dir)
	if err != nil {
		t.Fatalf("LoadLibrary: %v", err)
	}
	api := &API{creds: creds.Chain{}}
	api.setLibrary(lib)
	a := &app{lib: lib, section: "reports", api: api}

	a.startRun()
	if !a.running {
		t.Fatal("startRun did not mark the run as running")
	}

	deadline := time.Now().Add(30 * time.Second)
	for a.running {
		if time.Now().After(deadline) {
			t.Fatalf("run did not finish; cells so far: %+v", a.cells)
		}
		time.Sleep(10 * time.Millisecond)
		a.drainRun()
	}

	want := map[cellKey]engine.Status{
		{CaseID: "ok", ParamSetID: "set-a", EnvID: "good"}:        engine.Pass,
		{CaseID: "ok", ParamSetID: "set-a", EnvID: "unreachable"}: engine.Error,
		// 缺必填参数的那一格阻塞，而不是整轮拒绝启动。
		{CaseID: "ok", ParamSetID: "set-b", EnvID: "good"}:        engine.Blocked,
		{CaseID: "ok", ParamSetID: "set-b", EnvID: "unreachable"}: engine.Blocked,
	}
	for k, st := range want {
		got := a.cells[k]
		if got.Status != st {
			t.Errorf("cell %+v = %q, want %q", k, got.Status, st)
		}
	}
	// A blocked cell without its reason is indistinguishable from one nobody
	// looked at.
	if note := a.cells[cellKey{CaseID: "ok", ParamSetID: "set-b", EnvID: "good"}].Note; note == "" {
		t.Error("blocked cell carries no reason")
	}
	if a.summary.Total != len(want) || a.summary.Passed != 1 || a.summary.Blocked != 2 {
		t.Errorf("summary = %+v, want 4 total / 1 passed / 2 blocked", a.summary)
	}
}

// TestCancelDuringLiveRunIsRaceFree cancels while the engine's goroutines are
// still emitting. 事件回调跑在引擎的 goroutine 上，取消跑在 UI 线程上；两者
// 之间任何共享的可变字段都是一个数据竞争。这条测试要在 -race 下跑才有意义。
func TestCancelDuringLiveRunIsRaceFree(t *testing.T) {
	host, port := testbroker.Start(t)

	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "environments.yaml"), fmt.Sprintf(`
environments:
  - id: a
    connect: {host: %s, port: %d, protocol: "5"}
  - id: b
    connect: {host: %s, port: %d, protocol: "5"}
  - id: c
    connect: {host: %s, port: %d, protocol: "5"}
defaultTimeoutMs: 4000
connectTimeoutMs: 2000
`, host, port, host, port, host, port))

	suitesDir := filepath.Join(dir, "suites")
	if err := os.MkdirAll(suitesDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(suitesDir, "quiet.yaml"), `
name: quiet
cases:
  - id: q1
    name: 等一条不会来的回复
    steps:
      - name: ping
        publish:
          topic: quiet/req
          payload: "{}"
        wait:
          mode: subscribe
          topic: quiet/res
`)

	lib, _, err := LoadLibrary(dir)
	if err != nil {
		t.Fatalf("LoadLibrary: %v", err)
	}
	api := &API{creds: creds.Chain{}}
	api.setLibrary(lib)
	a := &app{lib: lib, section: "reports", api: api}

	a.startRun()
	// Drain a few frames while the run is in flight, as the window would.
	for i := 0; i < 5; i++ {
		time.Sleep(20 * time.Millisecond)
		a.drainRun()
	}
	a.cancelRun()
	if a.running {
		t.Error("running is still true after cancelRun")
	}
	// 引擎要把当前步骤走完才收尾；它的迟到事件写进的是已经没人读的 inbox。
	api.running.Wait()
	a.drainRun()

	// 取消之后没有一格冒充通过：没人等到那条不会来的回复。
	for k, st := range a.cells {
		if st.Status == engine.Pass {
			t.Errorf("cell %+v reads as 通过 after cancel", k)
		}
	}
}

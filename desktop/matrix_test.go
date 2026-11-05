package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/morn/buoy/core/engine"
	"github.com/morn/buoy/core/mqttx/testbroker"
	"github.com/morn/buoy/core/report"

	// Force registration of codecs and verifiers used by the real run below.
	_ "github.com/morn/buoy/core/codec"
	_ "github.com/morn/buoy/core/verify"
)

// matrixWorkspace writes a workspace with three cases and two parameter sets,
// so the matrix has a non-trivial row set (3 × 2 = 6 rows) and two targets in
// different regions.
func matrixWorkspace(t *testing.T) *Workspace {
	t.Helper()
	dir := t.TempDir()

	writeFile(t, filepath.Join(dir, "targets.yaml"), `
targets:
  - id: alpha
    labels:
      region: 欧洲
    broker:
      host: broker-alpha.local
      port: 1883
      protocol: "5"
  - id: beta
    labels:
      region: 亚洲
    broker:
      host: broker-beta.local
      port: 1883
      protocol: "3.1.1"
defaultTimeoutMs: 5000
`)

	writeFile(t, filepath.Join(dir, "paramsets.yaml"), `
param_sets:
  - id: set-a
    name: 常规参数
    values:
      freq: "440"
  - id: set-b
    name: 边界参数
    values:
      freq: "0"
`)

	suitesDir := filepath.Join(dir, "suites")
	if err := os.MkdirAll(suitesDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(suitesDir, "basic.yaml"), `
name: basic-suite
cases:
  - id: c1
    name: 上报一次
    steps:
      - name: 上报
        publish:
          topic: t/1
          payload: "{}"
        wait:
          mode: subscribe
          topic: t/1/reply
  - id: c2
    name: 再上报一次
    steps:
      - name: 上报
        publish:
          topic: t/2
          payload: "{}"
        wait:
          mode: subscribe
          topic: t/2/reply
  - id: c3
    name: 第三次上报
    steps:
      - name: 上报
        publish:
          topic: t/3
          payload: "{}"
        wait:
          mode: subscribe
          topic: t/3/reply
`)

	ws, _, err := OpenWorkspace(dir)
	if err != nil {
		t.Fatalf("OpenWorkspace(%s) failed: %v", dir, err)
	}
	return ws
}

// TestBuildMatrixRowsAreCasesTimesParamSets: 3 用例 × 2 参数集 → 6 行，顺序
// 稳定（用例外层、参数集内层）。一维都不压：两个参数集下的同一用例是两行，
// 不是一行里被覆盖掉的两个结果。
func TestBuildMatrixRowsAreCasesTimesParamSets(t *testing.T) {
	ws := matrixWorkspace(t)

	m := buildMatrix(ws, nil)

	if len(m.Rows) != 6 {
		t.Fatalf("rows = %d, want 6; got %+v", len(m.Rows), m.Rows)
	}
	want := []cellKey{
		{CaseID: "c1", ParamSetID: "set-a"},
		{CaseID: "c1", ParamSetID: "set-b"},
		{CaseID: "c2", ParamSetID: "set-a"},
		{CaseID: "c2", ParamSetID: "set-b"},
		{CaseID: "c3", ParamSetID: "set-a"},
		{CaseID: "c3", ParamSetID: "set-b"},
	}
	for i, w := range want {
		got := m.Rows[i]
		if got.CaseID != w.CaseID || got.ParamSetID != w.ParamSetID {
			t.Errorf("row %d = (%s, %s), want (%s, %s)",
				i, got.CaseID, got.ParamSetID, w.CaseID, w.ParamSetID)
		}
	}
	if len(m.Targets) != 2 || m.Targets[0].ID != "alpha" || m.Targets[1].ID != "beta" {
		t.Errorf("targets = %+v, want alpha then beta", m.Targets)
	}
	// Rebuilding gives the same order: the row set is not map iteration.
	again := buildMatrix(ws, nil)
	for i := range m.Rows {
		if again.Rows[i].CaseID != m.Rows[i].CaseID ||
			again.Rows[i].ParamSetID != m.Rows[i].ParamSetID ||
			again.Rows[i].Label != m.Rows[i].Label {
			t.Fatalf("row %d unstable: %+v vs %+v", i, m.Rows[i], again.Rows[i])
		}
	}
}

// TestUnknownStatusGetsNeutralColorNotPass: a status this build has never
// heard of must not be painted as "passing". Nobody knows that cell's
// verdict; green would tell a tester it is fine.
func TestUnknownStatusGetsNeutralColorNotPass(t *testing.T) {
	var theme ui.Theme
	ui.NewTester(func(c *ui.Context) { theme = *c.Theme() }, 200, 100)

	unknown := statusColor(theme, engine.Status("future"))
	if unknown == statusColor(theme, engine.Pass) {
		t.Error("unknown status is painted with the pass color")
	}
	for _, s := range []engine.Status{engine.Fail, engine.Timeout, engine.Error, engine.Blocked} {
		if statusColor(theme, s) == statusColor(theme, engine.Pass) {
			t.Errorf("status %q shares the pass color", s)
		}
	}
	// The pending cell (zero status) is unknown too, and equally neutral.
	if statusColor(theme, engine.Status("")) == statusColor(theme, engine.Pass) {
		t.Error("pending cell is painted with the pass color")
	}
	// An unknown verdict must not look like any verdict this build knows:
	// borrowing "blocked" or "skipped" would claim a conclusion too.
	for _, s := range []engine.Status{engine.Fail, engine.Timeout, engine.Error, engine.Blocked, engine.Skipped} {
		if unknown == statusColor(theme, s) {
			t.Errorf("unknown status shares the color of %q", s)
		}
	}
	// The status word carries the meaning on its own; color is never the
	// only channel.
	if statusText(engine.Status("future")) == statusText(engine.Pass) {
		t.Error("unknown status reads as 通过")
	}
}

// TestMatrixShowsBlockedReasonOnHoverText: a blocked cell is not a failure
// and not a mystery — the reason the engine recorded in Note must reach the
// user, through the cell's accessible text.
func TestMatrixShowsBlockedReasonOnHoverText(t *testing.T) {
	ws := matrixWorkspace(t)
	a := &app{ws: ws, section: "results"}
	const note = "目标受保护，未解锁"
	a.cells = map[cellKey]cellState{
		{CaseID: "c1", ParamSetID: "set-a", TargetID: "alpha"}: {
			Status: engine.Blocked,
			Note:   note,
		},
	}

	tt := ui.NewTester(a.view, 1200, 700)

	if !tt.HasText(note) {
		t.Errorf("blocked cell does not surface its reason %q; texts: %q", note, tt.Texts())
	}
}

// TestMatrixVocabularyHasNoProtocolJargon: this screen is read by testers,
// not by protocol implementers.
func TestMatrixVocabularyHasNoProtocolJargon(t *testing.T) {
	ws := matrixWorkspace(t)
	a := &app{ws: ws, section: "results"}
	a.cells = map[cellKey]cellState{
		{CaseID: "c1", ParamSetID: "set-a", TargetID: "alpha"}: {Status: engine.Pass},
		{CaseID: "c2", ParamSetID: "set-b", TargetID: "beta"}:  {Status: engine.Blocked, Note: "缺少必填参数 freq"},
	}

	tt := ui.NewTester(a.view, 1200, 700)

	jargon := []string{"QoS", "qos", "retain", "Retain", "correlation", "Correlation", "correlation-data"}
	for _, text := range tt.Texts() {
		for _, j := range jargon {
			if strings.Contains(text, j) {
				t.Errorf("matrix text %q contains protocol jargon %q", text, j)
			}
		}
	}
}

// TestSummaryBarCountsMatchSummary: the bar above the matrix displays what
// the engine counted, not a second count computed in the view. The run below
// is a real engine run, so the expected numbers are engine.summarize's.
func TestSummaryBarCountsMatchSummary(t *testing.T) {
	host, port := testbroker.Start(t)
	echoResponder(t, host, port)

	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "targets.yaml"), fmt.Sprintf(`
targets:
  - id: good
    labels:
      region: 欧洲
    broker:
      host: %s
      port: %d
      protocol: "5"
  - id: unreachable
    labels:
      region: 亚洲
    broker:
      host: 127.0.0.1
      port: 1
      protocol: "5"
  - id: locked
    labels:
      region: 亚洲
    broker:
      host: %s
      port: %d
      protocol: "5"
    protected: true
defaultTimeoutMs: 1500
connectTimeoutMs: 1000
`, host, port, host, port))

	suitesDir := filepath.Join(dir, "suites")
	if err := os.MkdirAll(suitesDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(suitesDir, "beacon.yaml"), `
name: beacon
cases:
  - id: ok
    name: 回声一致
    steps:
      - name: send
        publish:
          topic: beacon/req
          payload: '{"hz":"440"}'
        wait:
          mode: subscribe
          topic: beacon/res
          timeoutMs: 2000
        assertions:
          - path: body.hz
            kind: equals
            expected: "440"
  - id: wrong
    name: 回声不一致
    steps:
      - name: send
        publish:
          topic: beacon/req
          payload: '{"hz":"440"}'
        wait:
          mode: subscribe
          topic: beacon/res
          timeoutMs: 2000
        assertions:
          - path: body.hz
            kind: equals
            expected: "999"
  - id: silent
    name: 无人回应
    steps:
      - name: send
        publish:
          topic: quiet/req
          payload: '{}'
        wait:
          mode: subscribe
          topic: quiet/res
          timeoutMs: 300
`)

	ws, _, err := OpenWorkspace(dir)
	if err != nil {
		t.Fatalf("OpenWorkspace: %v", err)
	}
	r := &engine.Runner{Cfg: ws.Cfg}
	rep := r.Run(context.Background(), ws.Suites[0], engine.RunOptions{})
	s := rep.Summary

	// The fixture is built so every bucket is exercised; if one is empty the
	// test is no longer checking what it claims to check.
	if s.Passed == 0 || s.Failed == 0 || s.TimedOut == 0 || s.Errored == 0 || s.Blocked == 0 {
		t.Fatalf("fixture did not exercise every bucket: %+v", s)
	}

	a := &app{ws: ws, section: "results", summary: s}
	tt := ui.NewTester(a.view, 1200, 700)

	for _, want := range []string{
		fmt.Sprintf("%d 个目标", len(ws.Cfg.Targets)),
		fmt.Sprintf("通过 %d", s.Passed),
		fmt.Sprintf("失败 %d", s.Failed),
		fmt.Sprintf("超时 %d", s.TimedOut),
		fmt.Sprintf("错误 %d", s.Errored),
		fmt.Sprintf("阻塞 %d", s.Blocked),
	} {
		if !tt.HasText(want) {
			t.Errorf("summary bar missing %q; texts: %q", want, tt.Texts())
		}
	}
}

// TestMatrixColumnsUseSharedTargetDisplay: the column heads must read the
// same as the target reads everywhere else in the product.
func TestMatrixColumnsUseSharedTargetDisplay(t *testing.T) {
	ws := matrixWorkspace(t)
	a := &app{ws: ws, section: "results"}
	tt := ui.NewTester(a.view, 1200, 700)

	for _, tg := range ws.Cfg.Targets {
		want := report.TargetDisplay(tg.ID, tg.Labels)
		if !tt.HasText(want) {
			t.Errorf("column head %q missing; texts: %q", want, tt.Texts())
		}
	}
}

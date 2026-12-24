package main

import (
	"context"
	"fmt"
	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/plan"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/morn/buoy/core/engine"
	"github.com/morn/buoy/core/mqttx/testbroker"
	"github.com/morn/buoy/desktop/theme"

	// Force registration of codecs and verifiers used by the real run below.
	_ "github.com/morn/buoy/core/codec"
	_ "github.com/morn/buoy/core/verify"
)

// matrixLibrary writes a library with three cases and two environments in
// different regions, each tested as clients cl-a (常规设备) and cl-b (边界
// 设备) in turn: 3 rows × 4 columns.
func matrixLibrary(t *testing.T) *Library {
	t.Helper()
	dir := t.TempDir()

	writeConfig(t, dir, config.Config{DefaultTimeoutMS: 5000},
		testEnv{ID: "alpha", Host: "broker-alpha.local", Port: 1883, Tags: config.Tags{"region": "欧洲"}},
		testEnv{ID: "beta", Host: "broker-beta.local", Port: 1883, Tags: config.Tags{"region": "亚洲"}})
	testEnvsAs(t, dir,
		config.Client{ID: "cl-a", Name: "常规设备", Protocol: "5", Params: map[string]string{"freq": "440"}},
		config.Client{ID: "cl-b", Name: "边界设备", Protocol: "3.1.1", Params: map[string]string{"freq": "0"}})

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

	lib, _, err := LoadLibrary(dir)
	if err != nil {
		t.Fatalf("LoadLibrary(%s) failed: %v", dir, err)
	}
	return lib
}

// TestBuildMatrixColumnsAreEnvsTimesClients: 3 用例 → 3 行；2 环境 × 各自的
// 2 个客户端 → 4 列，顺序稳定（环境外层、客户端按环境里列的顺序）。一维都不
// 压：两个客户端下的同一格是两格，不是一格里被覆盖掉的两个结果。
func TestBuildMatrixColumnsAreEnvsTimesClients(t *testing.T) {
	lib := matrixLibrary(t)

	m := buildMatrix(lib, plan.All(), nil)

	if len(m.Rows) != 3 || m.Rows[0].CaseID != "c1" || m.Rows[2].CaseID != "c3" {
		t.Fatalf("rows = %+v, want c1 c2 c3", m.Rows)
	}
	if len(m.Envs) != 2 || m.Envs[0].ID != "alpha" || m.Envs[1].ID != "beta" {
		t.Errorf("targets = %+v, want alpha then beta", m.Envs)
	}
	want := []matrixCol{{"alpha", "cl-a"}, {"alpha", "cl-b"}, {"beta", "cl-a"}, {"beta", "cl-b"}}
	if !slices.Equal(m.Cols, want) {
		t.Fatalf("cols = %+v, want %+v", m.Cols, want)
	}
	for _, r := range m.Rows {
		if len(r.Cells) != 4 {
			t.Errorf("row %s has %d cells, want 4", r.CaseID, len(r.Cells))
		}
	}
}

// 一格 = (用例, 环境, 客户端)：B 跑完的 CaseFinished 落在 B 那一格，A 那一格
// 还是待定。
func TestCaseFinishedLandsOnItsClientsCell(t *testing.T) {
	lib := matrixLibrary(t)
	a := &app{lib: lib, section: "reports"}
	a.beginRun()
	cr := engine.CaseRun{EnvID: "alpha", CaseID: "c1", Client: "cl-b", Status: engine.Fail}
	a.onRunEvent(engine.Event{Kind: engine.CaseFinished, EnvID: "alpha", CaseID: "c1", Client: "cl-b", Case: &cr})
	a.drainRun()
	m := matrixFromCells(lib, plan.All(), a.cells)
	row := m.Rows[0]
	if got := row.Cells[matrixCol{"alpha", "cl-b"}].Status; got != engine.Fail {
		t.Errorf("B 那一格 = %q, want 失败", got)
	}
	if got := row.Cells[matrixCol{"alpha", "cl-a"}].Status; got != "" {
		t.Errorf("A 那一格 = %q, 应仍待定", got)
	}
}

// hasClientsRow reports whether the matrix draws its clients row. 侧栏导航里也有
// 一项「客户端」，要多出来的那个才是。
func hasClientsRow(tt *ui.Tester) bool {
	n := 0
	for _, s := range tt.Texts() {
		if s == msgClientsRow() {
			n++
		}
	}
	return n > 1
}

// 有环境分了列时，列头下面一行写出各列的客户端；只有一个客户端的环境就是
// 普通的一列，不写。
func TestMatrixLabelsSplitColumnsWithClient(t *testing.T) {
	lib := matrixLibrary(t)
	lib.Cfg.Environments[1].Clients = []string{"cl-a"}
	a := &app{lib: lib, section: "reports"}
	tt := ui.NewTester(a.view, 1400, 700)
	n := 0
	for _, s := range tt.Texts() {
		if s == "常规设备" {
			n++
		}
	}
	if !hasClientsRow(tt) || n != 1 || !slices.Contains(tt.Texts(), "边界设备") {
		t.Errorf("alpha 的两列应各写客户端，beta 只有一列不写: 常规设备×%d; %q", n, tt.Texts())
	}
	lib.Cfg.Environments[0].Clients = []string{"cl-a"}
	tt.Frame()
	if hasClientsRow(tt) || slices.Contains(tt.Texts(), "常规设备") {
		t.Errorf("没有环境分列时不该有客户端一行: %q", tt.Texts())
	}
}

// TestUnknownStatusGetsNeutralColorNotPass: a status this build has never
// heard of must not be painted as "passing". Nobody knows that cell's
// verdict; green would tell a tester it is fine.
func TestUnknownStatusGetsNeutralColorNotPass(t *testing.T) {
	sc := theme.For(false, ui.Preferences{}).Status

	unknown := statusColor(sc, engine.Status("future"))
	if unknown == statusColor(sc, engine.Pass) {
		t.Error("unknown status is painted with the pass color")
	}
	for _, s := range []engine.Status{engine.Fail, engine.Timeout, engine.Error, engine.Blocked} {
		if statusColor(sc, s) == statusColor(sc, engine.Pass) {
			t.Errorf("status %q shares the pass color", s)
		}
	}
	// The pending cell (zero status) is unknown too, and equally neutral.
	if statusColor(sc, engine.Status("")) == statusColor(sc, engine.Pass) {
		t.Error("pending cell is painted with the pass color")
	}
	// An unknown verdict must not look like any verdict this build knows:
	// borrowing "blocked" or "skipped" would claim a conclusion too.
	for _, s := range []engine.Status{engine.Fail, engine.Timeout, engine.Error, engine.Blocked, engine.Skipped} {
		if unknown == statusColor(sc, s) {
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
	lib := matrixLibrary(t)
	a := &app{lib: lib, section: "reports"}
	const note = "环境受保护，未解锁"
	a.cells = map[cellKey]cellState{
		{CaseID: "c1", Client: "cl-a", EnvID: "alpha"}: {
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
	lib := matrixLibrary(t)
	a := &app{lib: lib, section: "reports"}
	a.cells = map[cellKey]cellState{
		{CaseID: "c1", Client: "cl-a", EnvID: "alpha"}: {Status: engine.Pass},
		{CaseID: "c2", Client: "cl-b", EnvID: "beta"}:  {Status: engine.Blocked, Note: "缺少必填参数 freq"},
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
	writeConfig(t, dir, config.Config{DefaultTimeoutMS: 1500, ConnectTimeoutMS: 1000},
		testEnv{ID: "good", Host: host, Port: port, Protocol: "5", Tags: config.Tags{"region": "欧洲"}},
		testEnv{ID: "unreachable", Host: "127.0.0.1", Port: 1, Protocol: "5", Tags: config.Tags{"region": "亚洲"}},
		testEnv{ID: "locked", Host: host, Port: port, Protocol: "5", Tags: config.Tags{"region": "亚洲"}, Protected: true})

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

	lib, _, err := LoadLibrary(dir)
	if err != nil {
		t.Fatalf("LoadLibrary: %v", err)
	}
	r := &engine.Runner{Cfg: lib.Cfg}
	rep := r.Run(context.Background(), lib.Suites[0], engine.RunOptions{})
	s := rep.Summary

	// The fixture is built so every bucket is exercised; if one is empty the
	// test is no longer checking what it claims to check.
	if s.Passed == 0 || s.Failed == 0 || s.TimedOut == 0 || s.Errored == 0 || s.Blocked == 0 {
		t.Fatalf("fixture did not exercise every bucket: %+v", s)
	}

	a := &app{lib: lib, section: "reports", summary: s}
	tt := ui.NewTester(a.view, 1200, 700)

	for _, want := range []string{
		fmt.Sprintf("%d 个环境", len(lib.Cfg.Environments)),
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
	lib := matrixLibrary(t)
	a := &app{lib: lib, section: "reports"}
	tt := ui.NewTester(a.view, 1200, 700)

	for _, tg := range lib.Cfg.Environments {
		want := tg.DisplayName()
		if !tt.HasText(want) {
			t.Errorf("column head %q missing; texts: %q", want, tt.Texts())
		}
	}
}

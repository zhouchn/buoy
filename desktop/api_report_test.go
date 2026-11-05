package main

import (
	"strings"
	"testing"
	"time"

	"github.com/morn/buoy/core/assert"
	"github.com/morn/buoy/core/engine"
	"github.com/morn/buoy/core/message"
)

// ---------------------------------------------------------------------------
// Helpers local to this file
// ---------------------------------------------------------------------------

func fakeReport() engine.RunReport {
	return engine.RunReport{
		StartedAt: time.Date(2026, 11, 1, 8, 0, 0, 0, time.UTC),
		Elapsed:   3 * time.Second,
		Cases: []engine.CaseRun{
			{
				TargetID:     "tgt-north",
				TargetLabels: map[string]string{"region": "arctic", "env": "staging"},
				CaseID:       "case-ping",
				Connection: engine.ConnResult{
					TargetID:   "tgt-north",
					Connected:  true,
					Subscribed: true,
					Status:     engine.Pass,
					Elapsed:    100 * time.Millisecond,
				},
				Steps: []engine.StepRun{
					{
						Name:    "send-ping",
						Status:  engine.Fail,
						Elapsed: 200 * time.Millisecond,
						Sent: &message.Message{
							Topic: "cmd/ping",
							Raw:   []byte(`{"action":"ping"}`),
							Body:  map[string]any{"action": "ping"},
						},
						Received: &message.Message{
							Topic: "data/pong",
							Raw:   []byte(`{"ttl":600}`),
							Body:  map[string]any{"ttl": float64(600)},
						},
						Assertions: []assert.Result{
							{Passed: false, Expected: "300", Actual: "600", Message: "ttl 期望 300，实际 600"},
						},
					},
				},
				Status:  engine.Fail,
				Elapsed: 300 * time.Millisecond,
			},
			{
				TargetID:     "tgt-south",
				TargetLabels: map[string]string{"region": "tropic", "env": "staging"},
				CaseID:       "case-ping",
				Connection: engine.ConnResult{
					TargetID:   "tgt-south",
					Connected:  true,
					Subscribed: true,
					Status:     engine.Pass,
					Elapsed:    80 * time.Millisecond,
				},
				Steps: []engine.StepRun{
					{
						Name:    "send-ping",
						Status:  engine.Pass,
						Elapsed: 150 * time.Millisecond,
						Sent: &message.Message{
							Topic: "cmd/ping",
							Raw:   []byte(`{"action":"ping"}`),
							Body:  map[string]any{"action": "ping"},
						},
						Received: &message.Message{
							Topic: "data/pong",
							Raw:   []byte(`{"ttl":300}`),
							Body:  map[string]any{"ttl": float64(300)},
						},
						Assertions: []assert.Result{
							{Passed: true, Message: "ttl 等于 300"},
						},
					},
				},
				Status:  engine.Pass,
				Elapsed: 230 * time.Millisecond,
			},
		},
		Summary: engine.Summary{Total: 2, Passed: 1, Failed: 1},
	}
}

// ---------------------------------------------------------------------------
// Tests
// ---------------------------------------------------------------------------

func TestFailureReportUsesLastRun(t *testing.T) {
	api := &API{}
	// Inject the report directly — no need for a real run.
	rep := fakeReport()
	api.setLastReport(&rep)

	md, err := api.FailureReport("tgt-north", "case-ping", 0)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if md == "" {
		t.Fatal("got empty markdown")
	}

	// Must include the environment label, not a raw target ID.
	if !strings.Contains(md, "arctic") {
		t.Errorf("markdown should mention region label: %s", md)
	}
	// Must include the cross-target conclusion (tgt-north alone failed).
	if !strings.Contains(md, "tgt-north") || !strings.Contains(md, "tgt-south") {
		t.Errorf("markdown should include cross-target attribution: %s", md)
	}
	t.Logf("markdown:\n%s", md)
}

func TestFailureReportBeforeAnyRun(t *testing.T) {
	api := &API{}

	_, err := api.FailureReport("tgt-north", "case-ping", 0)
	if err == nil {
		t.Fatal("expected error when no run has been performed")
	}
	t.Logf("error: %v", err)
}

func TestFailureReportUnknownSelection(t *testing.T) {
	api := &API{}
	rep := fakeReport()
	api.setLastReport(&rep)

	_, err := api.FailureReport("nonexistent-target", "case-ping", 0)
	if err == nil {
		t.Fatal("expected error for unknown target ID")
	}
	t.Logf("error: %v", err)
}

// C2：详情面板在运行途中就能打开，而 FailureReport 读的是 a.lastReport。
// 新的一轮被接受的那一刻，上一轮的报告必须作废——否则「复制报告」交出的是
// 上一次运行的时间戳、报文、断言值和归因结论，一份自信地错误的产物。
func TestRunInvalidatesPreviousReport(t *testing.T) {
	api := openRunnableWorkspace(t, 3000)
	rep := fakeReport()
	api.setLastReport(&rep)

	if _, err := api.FailureReport("tgt-north", "case-ping", 0); err != nil {
		t.Fatalf("前置条件不成立，上一轮报告应当可读: %v", err)
	}

	rec := newRecorder()
	api.setSink(rec.sink())
	if err := api.Run([]string{"q1"}, []string{"dock-1"}, nil, false); err != nil {
		t.Fatalf("Run: %v", err)
	}
	t.Cleanup(func() {
		api.Cancel()
		api.running.Wait()
	})

	_, err := api.FailureReport("tgt-north", "case-ping", 0)
	if err == nil {
		t.Fatal("运行途中仍然能复制到上一轮的报告")
	}
	if !strings.Contains(err.Error(), msgNoRunYet()) {
		t.Errorf("err = %v, want %q", err, msgNoRunYet())
	}
}

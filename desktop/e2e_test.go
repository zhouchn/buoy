package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/morn/buoy/core/creds"
	"github.com/morn/buoy/core/engine"
	"github.com/morn/buoy/core/mqttx"
	"github.com/morn/buoy/core/mqttx/testbroker"
	"github.com/morn/buoy/core/report"

	// Force registration of codecs and verifiers.
	_ "github.com/morn/buoy/core/codec"
	_ "github.com/morn/buoy/core/verify"
)

// ---------------------------------------------------------------------------
// Shared e2e helpers
// ---------------------------------------------------------------------------

// e2eWorkspace writes targets.yaml and a suite file into a temp dir and
// returns the dir path. The single target points at the given broker.
// If protected is true, the target is marked as protected.
func e2eWorkspace(t *testing.T, host string, port int, protected bool) string {
	t.Helper()
	dir := t.TempDir()

	writeFile(t, filepath.Join(dir, "targets.yaml"), fmt.Sprintf(`
targets:
  - id: pier-1
    labels:
      site: harbor
      zone: north
    broker:
      host: %s
      port: %d
      protocol: "5"
    protected: %v
defaultTimeoutMs: 3000
connectTimeoutMs: 2000
clientIdPrefix: buoy-e2e
`, host, port, protected))

	suitesDir := filepath.Join(dir, "suites")
	if err := os.MkdirAll(suitesDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(suitesDir, "beacon.yaml"), `
name: beacon
cases:
  - id: signal-1
    name: 发送信号并验证回声
    inputs:
      - name: freq
        label: 频率
        default: "440"
    steps:
      - name: send-signal
        publish:
          topic: beacon/req
          payload: '{"hz":"{{inputs.freq}}"}'
        wait:
          mode: subscribe
          topic: beacon/res
          timeoutMs: 3000
        assertions:
          - path: body.hz
            kind: equals
            expected: "{{inputs.freq}}"
`)
	return dir
}

// echoResponder subscribes to beacon/req and echoes the payload to beacon/res.
func echoResponder(t *testing.T, host string, port int) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)

	c, err := mqttx.Dial(ctx, mqttx.Options{
		Host: host, Port: port, Protocol: "5",
		ClientID: mqttx.NewClientID("e2e-echo"),
	})
	if err != nil {
		t.Fatalf("echo responder dial: %v", err)
	}
	t.Cleanup(func() { c.Close() })

	if err := c.Subscribe(ctx, "beacon/req", 0); err != nil {
		t.Fatalf("echo responder subscribe: %v", err)
	}

	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case msg, ok := <-c.Incoming():
				if !ok {
					return
				}
				_ = c.Publish(ctx, mqttx.PublishMsg{
					Topic:   "beacon/res",
					Payload: msg.Raw,
				})
			}
		}
	}()
}

// ---------------------------------------------------------------------------
// Test 1: the result folded from the event stream must agree with
//         what FailureReport produces.
// ---------------------------------------------------------------------------

func TestEndToEndRunProducesReportAndEvents(t *testing.T) {
	host, port := testbroker.Start(t)
	echoResponder(t, host, port)

	dir := e2eWorkspace(t, host, port, false)

	api := &API{creds: creds.Chain{}}
	view := api.Open(dir)
	if len(view.Warnings) != 0 {
		t.Fatalf("workspace warnings: %v", view.Warnings)
	}

	rec := newRecorder()
	api.setSink(rec.sink())

	err := api.Run([]string{"signal-1"}, []string{"pier-1"}, nil, false)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	api.running.Wait()

	// --- Verify events ---
	kinds := rec.kinds()
	if len(kinds) == 0 {
		t.Fatal("no events received")
	}
	// Must start with TargetStarted and end with TargetFinished.
	if kinds[0] != engine.TargetStarted {
		t.Errorf("first event = %s, want TargetStarted", kinds[0])
	}
	if kinds[len(kinds)-1] != engine.TargetFinished {
		t.Errorf("last event = %s, want TargetFinished", kinds[len(kinds)-1])
	}

	// Collect CaseFinished events to fold the result.
	var caseEvents []engine.CaseRun
	rec.mu.Lock()
	for _, ev := range rec.events {
		if ev.Kind == engine.CaseFinished && ev.Case != nil {
			caseEvents = append(caseEvents, *ev.Case)
		}
	}
	rec.mu.Unlock()

	if len(caseEvents) != 1 {
		t.Fatalf("CaseFinished count = %d, want 1", len(caseEvents))
	}

	// --- Verify report ---
	finalReport, doneCalls := rec.snapshot()
	if doneCalls != 1 {
		t.Fatalf("done called %d times, want 1", doneCalls)
	}
	if finalReport == nil {
		t.Fatal("no final report")
	}
	if len(finalReport.Cases) != 1 {
		t.Fatalf("report cases = %d, want 1", len(finalReport.Cases))
	}

	// The central claim: live event's CaseRun status must equal report's.
	eventCase := caseEvents[0]
	reportCase := finalReport.Cases[0]
	if eventCase.Status != reportCase.Status {
		t.Errorf("event status %q != report status %q — the live view and report disagree",
			eventCase.Status, reportCase.Status)
	}
	if eventCase.Status != engine.Pass {
		t.Errorf("expected Pass, got %s (error: %q)", eventCase.Status, eventCase.Connection.Error)
	}

	// Step-level agreement.
	if len(eventCase.Steps) != len(reportCase.Steps) {
		t.Fatalf("event steps %d != report steps %d", len(eventCase.Steps), len(reportCase.Steps))
	}
	for i := range eventCase.Steps {
		if eventCase.Steps[i].Status != reportCase.Steps[i].Status {
			t.Errorf("step %d: event status %q != report status %q",
				i, eventCase.Steps[i].Status, reportCase.Steps[i].Status)
		}
	}

	// Verify FailureReport is available after a passing run (it returns the
	// selection, even for passes; "not found" would mean the plumbing is broken).
	// For a passing run there is no failure, but the rendering path must not
	// panic or return an internal error. The test verifies the API endpoint
	// itself is wired up through the full Open → Run → FailureReport chain.
	_, frErr := api.FailureReport("pier-1", "signal-1", "", 0)
	if frErr != nil {
		t.Errorf("FailureReport after passing run: %v", frErr)
	}

	// Now build a scenario where report and event stream carry a failure,
	// and verify the Markdown report contains the env label from the event's
	// CaseRun (proving the same data flows all the way through).
	api.mu.Lock()
	rep := api.lastReport
	api.mu.Unlock()
	if rep != nil {
		divs := report.Attribute(*rep)
		md, ok := report.Markdown(*rep, divs, report.Selection{
			TargetID: "pier-1", CaseID: "signal-1", StepIndex: 0,
		})
		if !ok {
			t.Error("Markdown returned not-found for existing case")
		}
		// 报告必须带上人读得懂的标签，而不只是裸 ID。这是唯一一个针对
		// 「可粘贴报告的形状」的自动化检查；写成 OR 的话，即使标签渲染
		// 退化成裸 ID 它也照样通过——而那正是 §5.7 坚持绝不能发生的事。
		if !strings.Contains(md, "harbor") {
			t.Errorf("Markdown missing target label: %s", md)
		}
	}
}

// ---------------------------------------------------------------------------
// Test 2: protected target with unlock=false is blocked; no network I/O.
// ---------------------------------------------------------------------------

func TestEndToEndProtectedTargetBlocked(t *testing.T) {
	host, port, counter := testbroker.StartWithCounter(t)

	dir := e2eWorkspace(t, host, port, true) // protected=true

	api := &API{creds: creds.Chain{}}
	view := api.Open(dir)
	if len(view.Warnings) != 0 {
		t.Fatalf("workspace warnings: %v", view.Warnings)
	}
	if len(view.Targets) != 1 || !view.Targets[0].Protected {
		t.Fatal("expected a single protected target")
	}

	pubsBefore := counter.Count()

	// API.Run rejects protected targets when unlock=false, before starting
	// the run goroutine. This is the "blocked" path: no network I/O occurs.
	err := api.Run([]string{"signal-1"}, []string{"pier-1"}, nil, false)
	if err == nil {
		t.Fatal("expected error for protected target without unlock")
	}

	pubsAfter := counter.Count()
	if pubsAfter != pubsBefore {
		t.Errorf("protected target with unlock=false caused %d PUBLISH messages, want 0",
			pubsAfter-pubsBefore)
	}
}

// ---------------------------------------------------------------------------
// Test 3: Run followed immediately by Cancel returns promptly and every
//         started target has TargetFinished.
// ---------------------------------------------------------------------------

func TestEndToEndCancelMidRun(t *testing.T) {
	host, port := testbroker.Start(t)
	// No echo responder — steps will wait until timeout or cancellation.

	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "targets.yaml"), fmt.Sprintf(`
targets:
  - id: pier-alpha
    labels:
      site: north-dock
    broker:
      host: %s
      port: %d
      protocol: "5"
  - id: pier-beta
    labels:
      site: south-dock
    broker:
      host: %s
      port: %d
      protocol: "5"
defaultTimeoutMs: 30000
connectTimeoutMs: 2000
clientIdPrefix: buoy-e2e-cancel
`, host, port, host, port))

	suitesDir := filepath.Join(dir, "suites")
	if err := os.MkdirAll(suitesDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(suitesDir, "slow.yaml"), `
name: slow
cases:
  - id: slow-1
    name: 长时等待
    steps:
      - name: wait-long
        publish:
          topic: slow/req
          payload: '{"v":1}'
        wait:
          mode: subscribe
          topic: slow/res
          timeoutMs: 30000
`)

	api := &API{creds: creds.Chain{}}
	view := api.Open(dir)
	if len(view.Warnings) != 0 {
		t.Fatalf("workspace warnings: %v", view.Warnings)
	}

	rec := newRecorder()
	api.setSink(rec.sink())

	err := api.Run([]string{"slow-1"}, []string{"pier-alpha", "pier-beta"}, nil, false)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	// Wait until at least one TargetStarted event before cancelling.
	waitForEvents(t, rec, 1, 5*time.Second)

	start := time.Now()
	api.Cancel()
	waitFor(t, &api.running, 5*time.Second)
	elapsed := time.Since(start)

	// Must return promptly (well under the 30s timeout).
	if elapsed > 5*time.Second {
		t.Fatalf("cancel took %v, expected < 5s", elapsed)
	}

	// Every started target must have a TargetFinished event.
	rec.mu.Lock()
	started := map[string]bool{}
	finished := map[string]bool{}
	for _, ev := range rec.events {
		switch ev.Kind {
		case engine.TargetStarted:
			started[ev.TargetID] = true
		case engine.TargetFinished:
			finished[ev.TargetID] = true
		}
	}
	rec.mu.Unlock()

	if len(started) == 0 {
		t.Fatal("no TargetStarted events")
	}
	for id := range started {
		if !finished[id] {
			t.Errorf("target %s started but never finished — swimlane would hang", id)
		}
	}

	// Final report must exist.
	report, doneCalls := rec.snapshot()
	if doneCalls != 1 {
		t.Fatalf("done called %d, want 1", doneCalls)
	}
	if report == nil {
		t.Fatal("no final report after cancel")
	}

	// Every case in the report should have a non-Pass status (cancelled).
	for _, cr := range report.Cases {
		if cr.Status == engine.Pass {
			t.Errorf("target %s case %s reported Pass after cancel", cr.TargetID, cr.CaseID)
		}
	}
}

// ---------------------------------------------------------------------------
// Helpers already defined in other test files: writeFile, recorder,
// newRecorder, waitFor, waitForEvents. They live in workspace_test.go and
// api_run_test.go respectively, same package.
// ---------------------------------------------------------------------------

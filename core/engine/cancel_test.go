package engine

import (
	"context"
	"testing"
	"time"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/creds"
	"github.com/morn/buoy/core/mqttx/testbroker"
	"github.com/morn/buoy/core/suite"

	// Force registration of codecs and verifiers.
	_ "github.com/morn/buoy/core/codec"
	_ "github.com/morn/buoy/core/verify"
)

// silentCase builds a case with a single step that publishes and waits on a
// topic to which no responder is attached. The broker never replies, so the
// step will block for the full timeout window unless the context is cancelled.
func silentCase(id string, timeoutMS int) suite.Case {
	tms := timeoutMS
	return suite.Case{
		ID: id,
		Steps: []suite.Step{{
			Name:    "wait-forever",
			Publish: suite.Publish{Topic: "cancel/req", Payload: `{"v":1}`},
			Wait: suite.Wait{
				Mode:      "subscribe",
				Topic:     "cancel/res",
				TimeoutMS: &tms,
			},
		}},
	}
}

func TestCancelDuringWaitReturnsPromptly(t *testing.T) {
	h, p := testbroker.Start(t)
	// No echo responder — broker never replies.

	target := makeTarget("tgt-cancel", h, p, false)
	cfg := &config.Config{
		Environments:     []config.Environment{target},
		DefaultTimeoutMS: 10000,
		ClientIDPrefix:   "buoy-test",
	}
	s := &suite.Suite{Cases: []suite.Case{silentCase("case-1", 10000)}}

	// Short deadline so a regression fails in ~2s, not ~10s.
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	// Cancel explicitly after 200ms — well before the 2s deadline.
	go func() {
		time.Sleep(200 * time.Millisecond)
		cancel()
	}()

	runner := &Runner{Cfg: cfg, Creds: creds.Chain{}}
	start := time.Now()
	runner.Run(ctx, s, RunOptions{})
	elapsed := time.Since(start)

	// The run must return well within 2s (the 10s step timeout would prove
	// the cancellation path is broken).
	if elapsed > 2*time.Second {
		t.Fatalf("Run took %v after cancel; expected < 2s (timeout is 10s)", elapsed)
	}
}

func TestCancelledStepIsNotReportedAsPass(t *testing.T) {
	h, p := testbroker.Start(t)

	target := makeTarget("tgt-cancel", h, p, false)
	cfg := &config.Config{
		Environments:     []config.Environment{target},
		DefaultTimeoutMS: 10000,
		ClientIDPrefix:   "buoy-test",
	}
	s := &suite.Suite{Cases: []suite.Case{silentCase("case-1", 10000)}}

	// Short deadline so a regression fails in ~2s, not ~10s.
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	go func() {
		time.Sleep(200 * time.Millisecond)
		cancel()
	}()

	runner := &Runner{Cfg: cfg, Creds: creds.Chain{}}
	report := runner.Run(ctx, s, RunOptions{})

	if len(report.Cases) != 1 {
		t.Fatalf("expected 1 case, got %d", len(report.Cases))
	}
	cr := report.Cases[0]

	// A cancelled step must be Error, not Pass or Timeout.
	if cr.Status == Pass {
		t.Errorf("cancelled run reported as Pass — a cancelled run must never look green")
	}
	if cr.Status == Timeout {
		t.Errorf("cancelled run reported as Timeout — cancellation is a user action, not a finding about the SUT")
	}
	if cr.Status != Error {
		t.Errorf("expected Status %s for a cancelled run, got %s", Error, cr.Status)
	}

	// The step itself should carry the cancellation error.
	if len(cr.Steps) == 0 {
		t.Fatalf("expected steps in the result")
	}
	step := cr.Steps[0]
	if step.Status != Error {
		t.Errorf("expected step status %s, got %s (error=%q)", Error, step.Status, step.Error)
	}
}

func TestCancelEmitsTargetFinished(t *testing.T) {
	h, p := testbroker.Start(t)

	targets := []config.Environment{
		makeTarget("tgt-a", h, p, false),
		makeTarget("tgt-b", h, p, false),
	}
	cfg := &config.Config{
		Environments:     targets,
		DefaultTimeoutMS: 10000,
		ClientIDPrefix:   "buoy-test",
	}
	s := &suite.Suite{Cases: []suite.Case{silentCase("case-1", 10000)}}

	// Short deadline so a regression fails in ~2s, not ~10s.
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	go func() {
		time.Sleep(200 * time.Millisecond)
		cancel()
	}()

	var c collector
	runner := &Runner{Cfg: cfg, Creds: creds.Chain{}}
	runner.Run(ctx, s, RunOptions{OnEvent: c.on})

	// Every target that emitted TargetStarted must also emit TargetFinished.
	started := map[string]bool{}
	finished := map[string]bool{}
	for _, ev := range c.snapshot() {
		switch ev.Kind {
		case TargetStarted:
			started[ev.EnvID] = true
		case TargetFinished:
			finished[ev.EnvID] = true
		}
	}

	if len(started) == 0 {
		t.Fatal("no TargetStarted events observed")
	}
	for id := range started {
		if !finished[id] {
			t.Errorf("target %s emitted TargetStarted but not TargetFinished — the GUI swimlane would be stuck", id)
		}
	}
}

// TestDeadlineExceededIsTimeoutNotCancelled verifies that a parent context's
// deadline expiring is reported as Timeout, not as user cancellation. A
// deadline is a real finding about the system under test; a cancellation is
// the user's own action. Conflating them leads to wrong conclusions.
func TestDeadlineExceededIsTimeoutNotCancelled(t *testing.T) {
	h, p := testbroker.Start(t)

	target := makeTarget("tgt-deadline", h, p, false)
	cfg := &config.Config{
		Environments:     []config.Environment{target},
		DefaultTimeoutMS: 10000,
		ClientIDPrefix:   "buoy-test",
	}
	s := &suite.Suite{Cases: []suite.Case{silentCase("case-1", 10000)}}

	// Parent deadline fires at 300ms — no explicit cancel. The step's own
	// timeout is 10s, so the parent deadline wins.
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()

	runner := &Runner{Cfg: cfg, Creds: creds.Chain{}}
	report := runner.Run(ctx, s, RunOptions{})

	if len(report.Cases) != 1 {
		t.Fatalf("expected 1 case, got %d", len(report.Cases))
	}
	cr := report.Cases[0]

	// A deadline expiry must be Timeout, not Error.
	if cr.Status == Error {
		t.Errorf("deadline expiry reported as Error — a deadline is a timeout, not a user cancellation")
	}
	if cr.Status != Timeout {
		t.Errorf("expected Status %s for a deadline expiry, got %s", Timeout, cr.Status)
	}
}

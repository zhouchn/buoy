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
		Targets:          []config.Target{target},
		DefaultTimeoutMS: 10000,
		ClientIDPrefix:   "buoy-test",
	}
	s := &suite.Suite{Cases: []suite.Case{silentCase("case-1", 10000)}}

	ctx, cancel := context.WithCancel(context.Background())
	// Cancel after 200ms — far shorter than the 10s timeout.
	go func() {
		time.Sleep(200 * time.Millisecond)
		cancel()
	}()

	runner := &Runner{Cfg: cfg, Creds: creds.Chain{}}
	start := time.Now()
	runner.Run(ctx, s, RunOptions{})
	elapsed := time.Since(start)

	// The run must return well within 2s (the 10s timeout would prove
	// the cancellation path is broken).
	if elapsed > 2*time.Second {
		t.Fatalf("Run took %v after cancel; expected < 2s (timeout is 10s)", elapsed)
	}
}

func TestCancelledStepIsNotReportedAsPass(t *testing.T) {
	h, p := testbroker.Start(t)

	target := makeTarget("tgt-cancel", h, p, false)
	cfg := &config.Config{
		Targets:          []config.Target{target},
		DefaultTimeoutMS: 10000,
		ClientIDPrefix:   "buoy-test",
	}
	s := &suite.Suite{Cases: []suite.Case{silentCase("case-1", 10000)}}

	ctx, cancel := context.WithCancel(context.Background())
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

	targets := []config.Target{
		makeTarget("tgt-a", h, p, false),
		makeTarget("tgt-b", h, p, false),
	}
	cfg := &config.Config{
		Targets:          targets,
		DefaultTimeoutMS: 10000,
		ClientIDPrefix:   "buoy-test",
	}
	s := &suite.Suite{Cases: []suite.Case{silentCase("case-1", 10000)}}

	ctx, cancel := context.WithCancel(context.Background())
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
			started[ev.TargetID] = true
		case TargetFinished:
			finished[ev.TargetID] = true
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

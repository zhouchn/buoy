package engine

import (
	"context"
	"reflect"
	"sync"
	"testing"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/creds"
	"github.com/morn/buoy/core/mqttx/testbroker"
	"github.com/morn/buoy/core/suite"
)

// collector accumulates the event stream under its own lock, so that the test
// never depends on the emitter's serialization guarantee while verifying it.
type collector struct {
	mu     sync.Mutex
	events []Event
}

func (c *collector) on(ev Event) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.events = append(c.events, ev)
}

func (c *collector) snapshot() []Event {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]Event(nil), c.events...)
}

// twoStepCase builds a case whose two steps use distinct topic pairs, so one
// step can never consume the other's response.
func twoStepCase(id string) suite.Case {
	return suite.Case{
		ID: id,
		Steps: []suite.Step{
			{
				Name:    "step-one",
				Publish: suite.Publish{Topic: "ev/req-1", Payload: `{"v":1}`},
				Wait:    suite.Wait{Mode: "subscribe", Topic: "ev/res-1"},
			},
			{
				Name:    "step-two",
				Publish: suite.Publish{Topic: "ev/req-2", Payload: `{"v":2}`},
				Wait:    suite.Wait{Mode: "subscribe", Topic: "ev/res-2"},
			},
		},
	}
}

// twoEchoTargets starts n brokers, each with echo responders for both step
// topic pairs, and returns the matching target configs.
func twoEchoTargets(t *testing.T, ids ...string) []config.Target {
	t.Helper()
	targets := make([]config.Target, len(ids))
	for i, id := range ids {
		h, p := testbroker.Start(t)
		startEchoForRun(t, h, p, "ev/req-1", "ev/res-1", "5")
		startEchoForRun(t, h, p, "ev/req-2", "ev/res-2", "5")
		targets[i] = makeTarget(id, h, p, false)
	}
	return targets
}

func TestEventStreamFoldsToSameReport(t *testing.T) {
	targets := twoEchoTargets(t, "tgt-a", "tgt-b")
	s := &suite.Suite{Cases: []suite.Case{twoStepCase("case-1")}}
	cfg := &config.Config{
		Targets:          targets,
		DefaultTimeoutMS: 5000,
		ClientIDPrefix:   "buoy-test",
	}

	var c collector
	runner := &Runner{Cfg: cfg, Creds: creds.Chain{}}
	report := runner.Run(context.Background(), s, RunOptions{OnEvent: c.on})

	fromEvents := map[[2]string]*CaseRun{}
	for _, ev := range c.snapshot() {
		if ev.Kind != CaseFinished {
			continue
		}
		if ev.Case == nil {
			t.Fatalf("CaseFinished event for %s/%s carries a nil *CaseRun", ev.TargetID, ev.CaseID)
		}
		key := [2]string{ev.TargetID, ev.CaseID}
		if _, dup := fromEvents[key]; dup {
			t.Fatalf("duplicate CaseFinished for %v", key)
		}
		fromEvents[key] = ev.Case
	}

	if len(fromEvents) != len(report.Cases) {
		t.Fatalf("expected %d CaseFinished events, got %d", len(report.Cases), len(fromEvents))
	}

	for i := range report.Cases {
		want := report.Cases[i]
		key := [2]string{want.TargetID, want.CaseID}
		got, ok := fromEvents[key]
		if !ok {
			t.Fatalf("no CaseFinished event for %v", key)
		}
		if !reflect.DeepEqual(*got, want) {
			t.Errorf("event and report disagree for %v:\n event: %+v\nreport: %+v", key, *got, want)
		}
	}
}

func TestEventOrderPerTarget(t *testing.T) {
	targets := twoEchoTargets(t, "tgt-a", "tgt-b")
	s := &suite.Suite{Cases: []suite.Case{twoStepCase("case-1")}}
	cfg := &config.Config{
		Targets:          targets,
		DefaultTimeoutMS: 5000,
		ClientIDPrefix:   "buoy-test",
	}

	var c collector
	runner := &Runner{Cfg: cfg, Creds: creds.Chain{}}
	report := runner.Run(context.Background(), s, RunOptions{OnEvent: c.on})
	if report.Summary.Passed != 2 {
		t.Fatalf("expected both targets to pass, got %+v", report.Summary)
	}

	perTarget := map[string][]Event{}
	for _, ev := range c.snapshot() {
		perTarget[ev.TargetID] = append(perTarget[ev.TargetID], ev)
	}
	if len(perTarget) != 2 {
		t.Fatalf("expected events for 2 targets, got %d", len(perTarget))
	}

	wantKinds := []EventKind{
		TargetStarted, Connected, StepFinished, StepFinished, CaseFinished, TargetFinished,
	}
	for id, evs := range perTarget {
		if len(evs) != len(wantKinds) {
			t.Fatalf("target %s: expected %d events, got %d (%v)", id, len(wantKinds), len(evs), kindsOf(evs))
		}
		for i, want := range wantKinds {
			if evs[i].Kind != want {
				t.Fatalf("target %s: event %d is %s, want %s (full: %v)", id, i, evs[i].Kind, want, kindsOf(evs))
			}
		}
		if evs[2].StepIndex != 0 || evs[3].StepIndex != 1 {
			t.Errorf("target %s: step indexes are %d,%d, want 0,1", id, evs[2].StepIndex, evs[3].StepIndex)
		}
		if evs[2].Step == nil || evs[3].Step == nil {
			t.Fatalf("target %s: StepFinished events must carry a *StepRun", id)
		}
		if evs[2].Step.Name != "step-one" || evs[3].Step.Name != "step-two" {
			t.Errorf("target %s: step names are %q,%q, want step-one,step-two",
				id, evs[2].Step.Name, evs[3].Step.Name)
		}
		if evs[1].Conn == nil || !evs[1].Conn.Connected {
			t.Errorf("target %s: Connected event must carry a connected *ConnResult", id)
		}
	}
}

func kindsOf(evs []Event) []EventKind {
	ks := make([]EventKind, len(evs))
	for i, ev := range evs {
		ks[i] = ev.Kind
	}
	return ks
}

func TestOnEventNilDoesNotPanic(t *testing.T) {
	targets := twoEchoTargets(t, "tgt-a")
	s := &suite.Suite{Cases: []suite.Case{twoStepCase("case-1")}}
	cfg := &config.Config{
		Targets:          targets,
		DefaultTimeoutMS: 5000,
		ClientIDPrefix:   "buoy-test",
	}

	runner := &Runner{Cfg: cfg, Creds: creds.Chain{}}
	report := runner.Run(context.Background(), s, RunOptions{OnEvent: nil})
	if report.Summary.Passed != 1 {
		t.Fatalf("expected 1 passed with a nil OnEvent, got %+v", report.Summary)
	}
}

func TestOnEventCalledSerially(t *testing.T) {
	targets := twoEchoTargets(t, "tgt-a", "tgt-b", "tgt-c")
	s := &suite.Suite{Cases: []suite.Case{twoStepCase("case-1"), twoStepCase("case-2")}}
	cfg := &config.Config{
		Targets:          targets,
		DefaultTimeoutMS: 5000,
		ClientIDPrefix:   "buoy-test",
	}

	// Deliberately unsynchronized state: if two callbacks ever ran at the same
	// time, `inside` would be observed true on entry and the plain-int counter
	// would not return to zero. The race detector sees these as unguarded only
	// if the emitter fails to serialize.
	var (
		inside   bool
		overlap  bool
		counter  int
		nonZero  bool
		observed int
	)
	onEvent := func(Event) {
		if inside {
			overlap = true
		}
		inside = true
		observed++
		for i := 0; i < 10000; i++ {
			counter++
		}
		for i := 0; i < 10000; i++ {
			counter--
		}
		if counter != 0 {
			nonZero = true
		}
		inside = false
	}

	runner := &Runner{Cfg: cfg, Creds: creds.Chain{}}
	report := runner.Run(context.Background(), s, RunOptions{OnEvent: onEvent})
	if report.Summary.Passed != 6 {
		t.Fatalf("expected 6 passed (3 targets x 2 cases), got %+v", report.Summary)
	}
	if observed == 0 {
		t.Fatal("no events observed; the serialization check proved nothing")
	}
	if overlap {
		t.Error("a callback was entered while another was still running")
	}
	if nonZero {
		t.Error("the callback-local counter was corrupted by a concurrent callback")
	}
}

func TestBlockedTargetStillEmitsCaseFinished(t *testing.T) {
	h, p, counter := testbroker.StartWithCounter(t)
	s := &suite.Suite{Cases: []suite.Case{twoStepCase("case-1")}}
	cfg := &config.Config{
		Targets:          []config.Target{makeTarget("prod", h, p, true)},
		DefaultTimeoutMS: 5000,
		ClientIDPrefix:   "buoy-test",
	}

	var c collector
	runner := &Runner{Cfg: cfg, Creds: creds.Chain{}}
	report := runner.Run(context.Background(), s, RunOptions{Unlock: false, OnEvent: c.on})

	if report.Summary.Blocked != 1 {
		t.Fatalf("expected 1 blocked, got %+v", report.Summary)
	}
	if n := counter.Count(); n != 0 {
		t.Fatalf("a blocked target must not publish, broker saw %d", n)
	}

	evs := c.snapshot()
	got := kindsOf(evs)
	want := []EventKind{TargetStarted, CaseFinished, TargetFinished}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("blocked target events are %v, want %v", got, want)
	}
	if evs[1].Case == nil || evs[1].Case.Status != Blocked {
		t.Errorf("CaseFinished for a blocked target must carry Status %s, got %+v", Blocked, evs[1].Case)
	}
}

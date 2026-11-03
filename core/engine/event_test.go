package engine

import (
	"context"
	"reflect"
	"strings"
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

// ---------------------------------------------------------------------------
// The stream and the report must not disagree, including on the failure paths.
// ---------------------------------------------------------------------------

func TestPanicKeepsAlreadyFinishedCasesInReport(t *testing.T) {
	// 目标协议是 3.1.1 且凭证引用非空，而 Runner.Creds 是 nil 接口。
	// case-precheck 用 correlation 模式，在协议预检就返回（跑完，有结果）；
	// case-panic 用 subscribe 模式，会走到 r.Creds.Resolve —— 对 nil 接口
	// 调用方法必定 panic。两条用例因此确定性地一前一后。
	cfg := &config.Config{
		Targets: []config.Target{{
			ID: "tgt",
			Broker: config.BrokerConfig{
				Host: "127.0.0.1", Port: 1, Protocol: "3.1.1",
				CredentialRef: "missing-store",
			},
		}},
		DefaultTimeoutMS: 1000,
		ClientIDPrefix:   "buoy-test",
	}
	s := &suite.Suite{Cases: []suite.Case{
		{
			ID: "case-precheck",
			Steps: []suite.Step{{
				Name:    "needs-mqtt5",
				Publish: suite.Publish{Topic: "ev/req", Payload: `{"v":1}`},
				Wait:    suite.Wait{Mode: "correlation", Topic: "ev/res"},
			}},
		},
		{
			ID: "case-panic",
			Steps: []suite.Step{{
				Name:    "send",
				Publish: suite.Publish{Topic: "ev/req", Payload: `{"v":2}`},
				Wait:    suite.Wait{Mode: "subscribe", Topic: "ev/res"},
			}},
		},
	}}

	var c collector
	runner := &Runner{Cfg: cfg, Creds: nil}
	report := runner.Run(context.Background(), s, RunOptions{OnEvent: c.on})

	// The panic entry must be there...
	panicPrefix := msgTargetPanic("tgt", "")
	panicSeen := false
	for i := range report.Cases {
		if strings.HasPrefix(report.Cases[i].Connection.Error, panicPrefix) {
			panicSeen = true
		}
	}
	if !panicSeen {
		t.Fatalf("expected a panic entry in the report, got %+v", report.Cases)
	}

	// ...and so must the case that had already finished before the panic.
	// Dropping it is exactly the drift this task exists to prevent: the lane
	// already drew case-precheck from its CaseFinished event.
	var finished *CaseRun
	for i := range report.Cases {
		if report.Cases[i].CaseID == "case-precheck" {
			finished = &report.Cases[i]
		}
	}
	if finished == nil {
		t.Fatalf("case-precheck finished and was streamed, but is absent from the report: %+v", report.Cases)
	}

	// Every CaseFinished event must be matched by a report entry.
	for _, ev := range c.snapshot() {
		if ev.Kind != CaseFinished || ev.CaseID == "" {
			continue
		}
		found := false
		for i := range report.Cases {
			if report.Cases[i].CaseID == ev.CaseID && report.Cases[i].TargetID == ev.TargetID {
				found = true
			}
		}
		if !found {
			t.Errorf("CaseFinished was streamed for %s/%s but the report has no such case",
				ev.TargetID, ev.CaseID)
		}
	}
}

func TestPanickingConsumerDoesNotCorruptTheVerdict(t *testing.T) {
	h, p, counter := testbroker.StartWithCounter(t)
	cfg := &config.Config{
		Targets:          []config.Target{makeTarget("prod", h, p, true)},
		DefaultTimeoutMS: 5000,
		ClientIDPrefix:   "buoy-test",
	}
	s := &suite.Suite{Cases: []suite.Case{twoStepCase("case-1")}}

	// A view-model bug: a nil map write on CaseFinished. It must not be
	// laundered into "目标执行时发生内部错误" — a GUI defect reported as a
	// verdict about the system under test is worse than a crash.
	var viewModel map[string]string
	onEvent := func(ev Event) {
		if ev.Kind == CaseFinished {
			viewModel[ev.CaseID] = string(ev.Case.Status)
		}
	}

	runner := &Runner{Cfg: cfg, Creds: creds.Chain{}}
	report := runner.Run(context.Background(), s, RunOptions{OnEvent: onEvent})

	if n := counter.Count(); n != 0 {
		t.Fatalf("a blocked target must not publish, broker saw %d", n)
	}
	if len(report.Cases) != 1 {
		t.Fatalf("expected 1 case in the report, got %d", len(report.Cases))
	}
	cr := report.Cases[0]
	if cr.Status != Blocked {
		t.Errorf("expected the real verdict %s, got %s (err=%q)", Blocked, cr.Status, cr.Connection.Error)
	}
	if strings.HasPrefix(cr.Connection.Error, msgTargetPanic("prod", "")) {
		t.Errorf("a consumer panic was reported as a target failure: %q", cr.Connection.Error)
	}
}

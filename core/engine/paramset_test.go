package engine

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/creds"
	"github.com/morn/buoy/core/mqttx/testbroker"
	"github.com/morn/buoy/core/paramset"
	"github.com/morn/buoy/core/suite"

	_ "github.com/morn/buoy/core/codec"
	_ "github.com/morn/buoy/core/verify"
)

// caseWithRequiredSN builds a one-step case whose publish topic embeds the
// required input {{params.sn}}, so a missing value is both a resolve failure
// and an observable difference on the wire.
func caseWithRequiredSN(id, reqTopic, resTopic string) suite.Case {
	return suite.Case{
		ID: id,
		Inputs: []suite.Input{
			{Name: "sn", Label: "sn", Required: true},
		},
		Steps: []suite.Step{{
			Name:    "send",
			Publish: suite.Publish{Topic: reqTopic, Payload: `{"sn":"{{params.sn}}"}`},
			Wait:    suite.Wait{Mode: "subscribe", Topic: resTopic},
		}},
	}
}

func TestRunProducesOneCaseRunPerParamSet(t *testing.T) {
	reqTopic := "ps/req/a"
	resTopic := "ps/res/a"

	host, port := testbroker.Start(t)
	startEchoForRun(t, host, port, reqTopic, resTopic, "5")

	s := &suite.Suite{
		Cases: []suite.Case{caseWithRequiredSN("case-1", reqTopic, resTopic)},
	}
	cfg := &config.Config{
		Environments:     []config.Environment{makeTarget("tgt-a", host, port, false)},
		DefaultTimeoutMS: 5000,
		ClientIDPrefix:   "buoy-test",
	}
	runner := &Runner{Cfg: cfg, Creds: creds.Chain{}}

	rep := runner.Run(context.Background(), s, RunOptions{
		ParamSets: []paramset.Set{
			{ID: "set-a", Name: "A", Params: map[string]string{"sn": "SN-A"}},
			{ID: "set-b", Name: "B", Params: map[string]string{"sn": "SN-B"}},
		},
	})

	if len(rep.Cases) != 2 {
		t.Fatalf("len(rep.Cases) = %d, want 2", len(rep.Cases))
	}
	seen := map[string]bool{}
	for _, cr := range rep.Cases {
		if cr.ParamSetID == "" {
			t.Fatalf("CaseRun %s/%s has empty ParamSetID", cr.EnvID, cr.CaseID)
		}
		if seen[cr.ParamSetID] {
			t.Fatalf("duplicate ParamSetID %q", cr.ParamSetID)
		}
		seen[cr.ParamSetID] = true
	}
	if !seen["set-a"] || !seen["set-b"] {
		t.Fatalf("ParamSetIDs = %v, want set-a and set-b", seen)
	}
}

func TestEventsCarryParamSetID(t *testing.T) {
	reqTopic := "ps/req/b"
	resTopic := "ps/res/b"

	host, port := testbroker.Start(t)
	startEchoForRun(t, host, port, reqTopic, resTopic, "5")

	s := &suite.Suite{
		Cases: []suite.Case{caseWithRequiredSN("case-1", reqTopic, resTopic)},
	}
	cfg := &config.Config{
		Environments:     []config.Environment{makeTarget("tgt-a", host, port, false)},
		DefaultTimeoutMS: 5000,
		ClientIDPrefix:   "buoy-test",
	}
	runner := &Runner{Cfg: cfg, Creds: creds.Chain{}}

	var mu sync.Mutex
	var all, finished []Event
	rep := runner.Run(context.Background(), s, RunOptions{
		ParamSets: []paramset.Set{
			{ID: "set-a", Params: map[string]string{"sn": "SN-A"}},
			{ID: "set-b", Params: map[string]string{"sn": "SN-B"}},
		},
		OnEvent: func(ev Event) {
			mu.Lock()
			defer mu.Unlock()
			cp := ev
			all = append(all, cp)
			if ev.Kind == CaseFinished {
				finished = append(finished, cp)
			}
		},
	})

	// 每一条「属于某一格」的事件都必须带 ParamSetID：Connected / StepFinished
	// 少了它，消费方会把两个参数集的进度画到同一格上。
	for _, ev := range all {
		switch ev.Kind {
		case TargetStarted, TargetFinished:
			continue
		}
		if ev.ParamSetID == "" {
			t.Fatalf("%s event for %s/%s has empty ParamSetID",
				ev.Kind, ev.EnvID, ev.CaseID)
		}
	}

	if len(finished) != len(rep.Cases) {
		t.Fatalf("CaseFinished events = %d, want %d", len(finished), len(rep.Cases))
	}
	for _, ev := range finished {
		if ev.ParamSetID == "" {
			t.Fatalf("CaseFinished event for %s/%s has empty ParamSetID",
				ev.EnvID, ev.CaseID)
		}
		if ev.Case == nil {
			t.Fatalf("CaseFinished event for %s/%s has nil Case", ev.EnvID, ev.CaseID)
		}
		if ev.Case.ParamSetID != ev.ParamSetID {
			t.Fatalf("event ParamSetID = %q but CaseRun.ParamSetID = %q",
				ev.ParamSetID, ev.Case.ParamSetID)
		}
	}
}

func TestMissingRequiredInputBlocksOnlyThatCell(t *testing.T) {
	reqTopic := "ps/req/c"
	resTopic := "ps/res/c"

	host, port := testbroker.Start(t)
	startEchoForRun(t, host, port, reqTopic, resTopic, "5")

	s := &suite.Suite{
		Cases: []suite.Case{caseWithRequiredSN("case-1", reqTopic, resTopic)},
	}
	cfg := &config.Config{
		Environments:     []config.Environment{makeTarget("tgt-a", host, port, false)},
		DefaultTimeoutMS: 5000,
		ClientIDPrefix:   "buoy-test",
	}
	runner := &Runner{Cfg: cfg, Creds: creds.Chain{}}

	rep := runner.Run(context.Background(), s, RunOptions{
		ParamSets: []paramset.Set{
			{ID: "set-a", Params: map[string]string{"sn": "SN-A"}},
			{ID: "set-b"}, // 没给 sn
		},
	})

	if rep.Summary.Total != 2 {
		t.Fatalf("Summary.Total = %d, want 2 (整轮不因缺参数而中止)", rep.Summary.Total)
	}

	byset := map[string]CaseRun{}
	for _, cr := range rep.Cases {
		byset[cr.ParamSetID] = cr
	}

	a, ok := byset["set-a"]
	if !ok {
		t.Fatal("no CaseRun for set-a")
	}
	if a.Status != Pass {
		t.Fatalf("set-a status = %s, want pass (note=%q err=%q)",
			a.Status, a.Note, a.Connection.Error)
	}

	b, ok := byset["set-b"]
	if !ok {
		t.Fatal("no CaseRun for set-b")
	}
	if b.Status != Blocked {
		t.Fatalf("set-b status = %s, want blocked", b.Status)
	}
	if !strings.Contains(b.Note, "sn") {
		t.Fatalf("set-b Note = %q, want it to mention the missing input 'sn'", b.Note)
	}
	if len(b.Steps) != 0 {
		t.Errorf("set-b should not have run any step, got %d", len(b.Steps))
	}
	if rep.Summary.Blocked != 1 || rep.Summary.Passed != 1 {
		t.Fatalf("summary = %+v, want 1 passed / 1 blocked", rep.Summary)
	}
}

func TestEmptyParamSetsBehavesAsSingleAnonymousSet(t *testing.T) {
	reqTopic := "ps/req/d"
	resTopic := "ps/res/d"

	host, port := testbroker.Start(t)
	startEchoForRun(t, host, port, reqTopic, resTopic, "5")

	s := &suite.Suite{
		Cases: []suite.Case{makeCase("case-1", reqTopic, resTopic, `{"v":1}`, nil)},
	}
	cfg := &config.Config{
		Environments:     []config.Environment{makeTarget("tgt-a", host, port, false)},
		DefaultTimeoutMS: 5000,
		ClientIDPrefix:   "buoy-test",
	}
	runner := &Runner{Cfg: cfg, Creds: creds.Chain{}}

	rep := runner.Run(context.Background(), s, RunOptions{ParamSets: nil})

	if len(rep.Cases) != 1 {
		t.Fatalf("len(rep.Cases) = %d, want 1", len(rep.Cases))
	}
	if rep.Cases[0].ParamSetID != "" {
		t.Fatalf("ParamSetID = %q, want \"\"", rep.Cases[0].ParamSetID)
	}
	if rep.Cases[0].Status != Pass {
		t.Fatalf("status = %s, want pass", rep.Cases[0].Status)
	}
	if rep.Summary.Total != 1 || rep.Summary.Passed != 1 {
		t.Fatalf("summary = %+v, want 1 total / 1 passed", rep.Summary)
	}
}

package engine

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/creds"
	"github.com/morn/buoy/core/mqttx"
	"github.com/morn/buoy/core/mqttx/testbroker"
	"github.com/morn/buoy/core/suite"

	// Force registration of codecs and verifiers.
	_ "github.com/morn/buoy/core/codec"
	_ "github.com/morn/buoy/core/verify"
)

// startEchoForRun subscribes to reqTopic and echoes back on resTopic.
func startEchoForRun(t *testing.T, host string, port int, reqTopic, resTopic, protocol string) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)

	c, err := mqttx.Dial(ctx, mqttx.Options{ConnectParams: config.ConnectParams{Host: host, Port: port, Protocol: protocol, ClientID: mqttx.NewClientID("echo-run")}})
	if err != nil {
		t.Fatalf("echo responder: dial failed: %v", err)
	}
	t.Cleanup(func() { c.Close() })

	if _, err := c.Subscribe(ctx, reqTopic, 0); err != nil {
		t.Fatalf("echo responder: subscribe failed: %v", err)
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
					Topic: resTopic, Payload: msg.Raw, QoS: 0,
				})
			}
		}
	}()
}

// barrierEcho subscribes to reqTopic and echoes back on resTopic, but only
// after the shared barrier is released. This proves that all N goroutines
// are executing concurrently: if they were serial, the first one would
// time out waiting for the barrier and the test would fail.
func barrierEcho(t *testing.T, host string, port int, reqTopic, resTopic, protocol string, barrier *sync.WaitGroup) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)

	c, err := mqttx.Dial(ctx, mqttx.Options{ConnectParams: config.ConnectParams{Host: host, Port: port, Protocol: protocol, ClientID: mqttx.NewClientID("barrier-echo")}})
	if err != nil {
		t.Fatalf("barrier echo: dial failed: %v", err)
	}
	t.Cleanup(func() { c.Close() })

	if _, err := c.Subscribe(ctx, reqTopic, 0); err != nil {
		t.Fatalf("barrier echo: subscribe failed: %v", err)
	}

	// sync.Once protects against duplicate deliveries: a second message
	// calling barrier.Done() again would panic (negative WaitGroup counter).
	var once sync.Once
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case msg, ok := <-c.Incoming():
				if !ok {
					return
				}
				once.Do(func() {
					barrier.Done()
					barrier.Wait()
				})
				_ = c.Publish(ctx, mqttx.PublishMsg{
					Topic: resTopic, Payload: msg.Raw, QoS: 0,
				})
			}
		}
	}()
}

func makeCase(id, reqTopic, resTopic, payload string, tags []string) suite.Case {
	return suite.Case{
		ID: id, Tags: tags,
		Steps: []suite.Step{{
			Name:    "send",
			Publish: suite.Publish{Topic: reqTopic, Payload: payload},
			Wait:    suite.Wait{Mode: "subscribe", Topic: resTopic},
		}},
	}
}

func makeTarget(id, host string, port int, protected bool) config.Environment {
	return config.Environment{
		ID:        id,
		Connect:   config.ConnectParams{Host: host, Port: port, Protocol: "5"},
		Protected: protected,
	}
}

func TestRunAcrossTargetsConcurrently(t *testing.T) {
	// 1 case, 3 targets each with its own broker. Each broker has a barrier
	// echo responder that won't reply until all 3 have received a request.
	// If Run were serial, the first goroutine would time out waiting for the
	// barrier, proving the test only passes with concurrent execution.
	const n = 3
	reqTopic := "test/req"
	resTopic := "test/res"

	barrier := &sync.WaitGroup{}
	barrier.Add(n)

	targets := make([]config.Environment, n)
	ids := [n]string{"tgt-a", "tgt-b", "tgt-c"}
	for i := range n {
		h, p := testbroker.Start(t)
		targets[i] = makeTarget(ids[i], h, p, false)
		barrierEcho(t, h, p, reqTopic, resTopic, "5", barrier)
	}

	s := &suite.Suite{
		Cases: []suite.Case{makeCase("case-1", reqTopic, resTopic, `{"v":1}`, nil)},
	}
	cfg := &config.Config{
		Environments:     targets,
		DefaultTimeoutMS: 5000,
		ClientIDPrefix:   "buoy-test",
	}
	runner := &Runner{Cfg: cfg, Creds: creds.Chain{}}
	report := runner.Run(context.Background(), s, RunOptions{})

	// 1 case x 3 targets = 3 total.
	if report.Summary.Total != n {
		t.Fatalf("expected %d total, got %d", n, report.Summary.Total)
	}
	if report.Summary.Passed != n {
		t.Fatalf("expected %d passed, got %d (failed=%d errored=%d)",
			n, report.Summary.Passed, report.Summary.Failed, report.Summary.Errored)
	}
}

func TestTagFilterSelectsCases(t *testing.T) {
	h, p := testbroker.Start(t)
	reqTopic := "test/tag-req"
	resTopic := "test/tag-res"
	startEchoForRun(t, h, p, reqTopic, resTopic, "5")

	s := &suite.Suite{
		Cases: []suite.Case{
			makeCase("case-smoke", reqTopic, resTopic, `{"v":1}`, []string{"smoke"}),
			makeCase("case-regression", reqTopic, resTopic, `{"v":2}`, []string{"regression"}),
			makeCase("case-both", reqTopic, resTopic, `{"v":3}`, []string{"smoke", "regression"}),
		},
	}

	cfg := &config.Config{
		Environments:     []config.Environment{makeTarget("tgt", h, p, false)},
		DefaultTimeoutMS: 5000,
		ClientIDPrefix:   "buoy-test",
	}
	runner := &Runner{Cfg: cfg, Creds: creds.Chain{}}
	report := runner.Run(context.Background(), s, RunOptions{Tags: []string{"smoke"}})

	// Should run case-smoke and case-both (2 cases on 1 target = 2 total).
	if report.Summary.Total != 2 {
		t.Fatalf("expected 2 cases (tag=smoke), got %d", report.Summary.Total)
	}

	caseIDs := map[string]bool{}
	for _, cr := range report.Cases {
		caseIDs[cr.CaseID] = true
	}
	if !caseIDs["case-smoke"] || !caseIDs["case-both"] {
		t.Errorf("expected case-smoke and case-both, got %v", caseIDs)
	}
	if caseIDs["case-regression"] {
		t.Error("case-regression should not have been included")
	}
}

func TestProtectedTargetIsBlocked(t *testing.T) {
	h, p, counter := testbroker.StartWithCounter(t)

	s := &suite.Suite{
		Cases: []suite.Case{makeCase("case-1", "req", "res", `{"v":1}`, nil)},
	}

	cfg := &config.Config{
		Environments:     []config.Environment{makeTarget("prod", h, p, true)},
		DefaultTimeoutMS: 5000,
		ClientIDPrefix:   "buoy-test",
	}
	runner := &Runner{Cfg: cfg, Creds: creds.Chain{}}
	report := runner.Run(context.Background(), s, RunOptions{})

	if report.Summary.Blocked != 1 {
		t.Fatalf("expected 1 blocked, got %d", report.Summary.Blocked)
	}
	if report.Summary.Total != 1 {
		t.Fatalf("expected 1 total, got %d", report.Summary.Total)
	}
	// Hard criterion: broker received exactly 0 publishes.
	if n := counter.Count(); n != 0 {
		t.Fatalf("expected 0 publishes at broker, got %d", n)
	}
	cr := report.Cases[0]
	if cr.Status != Blocked {
		t.Errorf("expected status Blocked, got %s", cr.Status)
	}
}

func TestProtectedTargetRunsWhenUnlocked(t *testing.T) {
	h, p, counter := testbroker.StartWithCounter(t)
	reqTopic := "test/unlock-req"
	resTopic := "test/unlock-res"
	startEchoForRun(t, h, p, reqTopic, resTopic, "5")

	s := &suite.Suite{
		Cases: []suite.Case{makeCase("case-1", reqTopic, resTopic, `{"v":1}`, nil)},
	}

	cfg := &config.Config{
		Environments:     []config.Environment{makeTarget("prod", h, p, true)},
		DefaultTimeoutMS: 5000,
		ClientIDPrefix:   "buoy-test",
	}
	runner := &Runner{Cfg: cfg, Creds: creds.Chain{}}
	report := runner.Run(context.Background(), s, RunOptions{Unlock: []string{"prod"}})

	if report.Summary.Passed != 1 {
		t.Fatalf("expected 1 passed, got %d (blocked=%d errored=%d)",
			report.Summary.Passed, report.Summary.Blocked, report.Summary.Errored)
	}
	// Positive control: unlocked run MUST produce publishes, proving the
	// counter works. Without this, the 0-publish assertions in
	// TestProtectedTargetIsBlocked and TestCheckProbesConnectionOnly
	// would pass even if the hook were broken.
	if n := counter.Count(); n == 0 {
		t.Fatal("expected counter > 0 for unlocked run, got 0 (counter hook may be broken)")
	} else {
		t.Logf("positive control: broker received %d publish(es)", n)
	}
}

func TestCheckProbesConnectionOnly(t *testing.T) {
	h, p, counter := testbroker.StartWithCounter(t)

	cfg := &config.Config{
		Environments: []config.Environment{
			makeTarget("prod", h, p, true),
			makeTarget("staging", h, p, false),
		},
		DefaultTimeoutMS: 5000,
		ClientIDPrefix:   "buoy-test",
	}
	runner := &Runner{Cfg: cfg, Creds: creds.Chain{}}
	results := runner.Check(context.Background(), nil)

	if len(results) != 2 {
		t.Fatalf("expected 2 results, got %d", len(results))
	}
	for _, r := range results {
		if r.Status != Pass {
			t.Errorf("target %s: expected Pass, got %s (err=%s)", r.EnvID, r.Status, r.Error)
		}
		if !r.Connected {
			t.Errorf("target %s: expected Connected=true", r.EnvID)
		}
	}
	// Check only connects, never publishes.
	if n := counter.Count(); n != 0 {
		t.Fatalf("expected 0 publishes for Check, got %d", n)
	}
}

func TestOneTargetFailureDoesNotAbortOthers(t *testing.T) {
	hA, pA := testbroker.Start(t)
	reqTopic := "test/iso-req"
	resTopic := "test/iso-res"
	startEchoForRun(t, hA, pA, reqTopic, resTopic, "5")

	s := &suite.Suite{
		Cases: []suite.Case{makeCase("case-1", reqTopic, resTopic, `{"v":1}`, nil)},
	}

	cfg := &config.Config{
		Environments: []config.Environment{
			makeTarget("good", hA, pA, false),
			{
				ID:      "bad",
				Connect: config.ConnectParams{Host: "127.0.0.1", Port: 1, Protocol: "5"},
			},
		},
		DefaultTimeoutMS: 2000,
		ClientIDPrefix:   "buoy-test",
	}
	runner := &Runner{Cfg: cfg, Creds: creds.Chain{}}
	report := runner.Run(context.Background(), s, RunOptions{})

	if report.Summary.Total != 2 {
		t.Fatalf("expected 2 total, got %d", report.Summary.Total)
	}

	var goodRun, badRun *CaseRun
	for i := range report.Cases {
		switch report.Cases[i].EnvID {
		case "good":
			goodRun = &report.Cases[i]
		case "bad":
			badRun = &report.Cases[i]
		}
	}

	if goodRun == nil || goodRun.Status != Pass {
		status := "nil"
		if goodRun != nil {
			status = string(goodRun.Status)
		}
		t.Errorf("target 'good' expected Pass, got %s", status)
	}
	if badRun == nil || badRun.Status != Error {
		status := "nil"
		if badRun != nil {
			status = string(badRun.Status)
		}
		t.Errorf("target 'bad' expected Error, got %s", status)
	}
}

// 结果和原因说明里写环境的名字，不写内部 id：id 是随机串，人看不懂。
func TestResultsNameTheEnvironment(t *testing.T) {
	h, p, _ := testbroker.StartWithCounter(t)
	env := makeTarget("e7f3a9", h, p, true)
	env.Name = "线上欧洲"
	cfg := &config.Config{Environments: []config.Environment{env}, DefaultTimeoutMS: 5000, ClientIDPrefix: "buoy-test"}
	runner := &Runner{Cfg: cfg, Creds: creds.Chain{}}
	rep := runner.Run(context.Background(), &suite.Suite{
		Cases: []suite.Case{makeCase("case-1", "req", "res", `{"v":1}`, nil)},
	}, RunOptions{})
	cr := rep.Cases[0]
	if cr.EnvID != "e7f3a9" || cr.EnvName != "线上欧洲" || cr.EnvDisplay() != "线上欧洲" {
		t.Fatalf("结果应带上 id 和名字，得到 id=%q name=%q", cr.EnvID, cr.EnvName)
	}
	if !strings.Contains(cr.Note, "线上欧洲") || strings.Contains(cr.Note, "e7f3a9") {
		t.Errorf("受保护的说明应写名字、不写 id: %q", cr.Note)
	}
}

// 配置里没写 defaultTimeoutMs 时等待步骤用兜底时长：broker 正常回包，这一格
// 就该通过，而不是还没等就超时。
func TestMissingDefaultTimeoutStillWaits(t *testing.T) {
	h, p := testbroker.Start(t)
	startEchoForRun(t, h, p, "zreq", "zres", "5")
	cfg := &config.Config{Environments: []config.Environment{makeTarget("e", h, p, false)}}
	rep := (&Runner{Cfg: cfg, Creds: creds.Chain{}}).Run(context.Background(),
		&suite.Suite{Cases: []suite.Case{makeCase("c", "zreq", "zres", `{"v":1}`, nil)}}, RunOptions{})
	if st := rep.Cases[0].Status; st != Pass {
		t.Fatalf("没写默认超时时应照常等回包并通过，得到 %s", st)
	}
}

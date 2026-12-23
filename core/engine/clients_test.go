package engine

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/mqttx/testbroker"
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

// twoClients is cfg's environment tgt-a with a second client, cl-b, on its
// endpoint; each carries its own sn (b only when withSN).
func twoClients(cfg *config.Config, withSN bool) {
	cfg.Clients[0].Params = map[string]string{"sn": "SN-A"}
	b := config.Client{ID: "cl-b", Protocol: "5", Endpoints: []string{cfg.Environments[0].Endpoint}}
	if withSN {
		b.Params = map[string]string{"sn": "SN-B"}
	}
	cfg.Clients = append(cfg.Clients, b)
	cfg.Environments[0].Clients = append(cfg.Environments[0].Clients, "cl-b")
}

func TestRunProducesOneCaseRunPerClient(t *testing.T) {
	reqTopic, resTopic := "ps/req/a", "ps/res/a"
	host, port := testbroker.Start(t)
	startEchoForRun(t, host, port, reqTopic, resTopic, "5")
	s := &suite.Suite{Cases: []suite.Case{caseWithRequiredSN("case-1", reqTopic, resTopic)}}
	cfg := tcfg(config.Config{DefaultTimeoutMS: 5000, ClientIDPrefix: "buoy-test"}, makeTarget("tgt-a", host, port, false))
	twoClients(cfg, true)
	rep := (&Runner{Cfg: cfg}).Run(context.Background(), s, RunOptions{})
	if len(rep.Cases) != 2 {
		t.Fatalf("len(rep.Cases) = %d, want 2", len(rep.Cases))
	}
	seen := map[string]bool{}
	for _, cr := range rep.Cases {
		if cr.Status != Pass {
			t.Errorf("%s: status %s", cr.Client, cr.Status)
		}
		seen[cr.Client] = true
	}
	if !seen["cl-tgt-a"] || !seen["cl-b"] {
		t.Fatalf("clients = %v, want cl-tgt-a and cl-b", seen)
	}
}

func TestEventsCarryClient(t *testing.T) {
	reqTopic, resTopic := "ps/req/b", "ps/res/b"
	host, port := testbroker.Start(t)
	startEchoForRun(t, host, port, reqTopic, resTopic, "5")
	s := &suite.Suite{Cases: []suite.Case{caseWithRequiredSN("case-1", reqTopic, resTopic)}}
	cfg := tcfg(config.Config{DefaultTimeoutMS: 5000, ClientIDPrefix: "buoy-test"}, makeTarget("tgt-a", host, port, false))
	twoClients(cfg, true)

	var mu sync.Mutex
	var all, finished []Event
	rep := (&Runner{Cfg: cfg}).Run(context.Background(), s, RunOptions{
		OnEvent: func(ev Event) {
			mu.Lock()
			defer mu.Unlock()
			all = append(all, ev)
			if ev.Kind == CaseFinished {
				finished = append(finished, ev)
			}
		},
	})
	// 每一条「属于某一格」的事件都必须带 Client：少了它，消费方会把两个
	// 客户端的进度画到同一格上。
	for _, ev := range all {
		switch ev.Kind {
		case TargetStarted, TargetFinished:
			continue
		}
		if ev.Client == "" {
			t.Fatalf("%s event for %s/%s has empty Client", ev.Kind, ev.EnvID, ev.CaseID)
		}
	}
	if len(finished) != len(rep.Cases) {
		t.Fatalf("CaseFinished events = %d, want %d", len(finished), len(rep.Cases))
	}
	for _, ev := range finished {
		if ev.Case == nil || ev.Case.Client != ev.Client {
			t.Fatalf("event Client = %q but CaseRun = %+v", ev.Client, ev.Case)
		}
	}
}

// 一个客户端没给必填参数：只有它那一格阻塞，别的客户端照跑。
func TestMissingRequiredInputBlocksOnlyThatCell(t *testing.T) {
	reqTopic, resTopic := "ps/req/c", "ps/res/c"
	host, port := testbroker.Start(t)
	startEchoForRun(t, host, port, reqTopic, resTopic, "5")
	s := &suite.Suite{Cases: []suite.Case{caseWithRequiredSN("case-1", reqTopic, resTopic)}}
	cfg := tcfg(config.Config{DefaultTimeoutMS: 5000, ClientIDPrefix: "buoy-test"}, makeTarget("tgt-a", host, port, false))
	twoClients(cfg, false)
	rep := (&Runner{Cfg: cfg}).Run(context.Background(), s, RunOptions{})

	by := map[string]CaseRun{}
	for _, cr := range rep.Cases {
		by[cr.Client] = cr
	}
	if a := by["cl-tgt-a"]; a.Status != Pass {
		t.Fatalf("cl-tgt-a status = %s, want pass (note=%q)", a.Status, a.Note)
	}
	b := by["cl-b"]
	if b.Status != Blocked || !strings.Contains(b.Note, "sn") || len(b.Steps) != 0 {
		t.Fatalf("cl-b = %s note=%q steps=%d, want blocked on sn", b.Status, b.Note, len(b.Steps))
	}
	if rep.Summary.Blocked != 1 || rep.Summary.Passed != 1 {
		t.Fatalf("summary = %+v, want 1 passed / 1 blocked", rep.Summary)
	}
}

// 环境没挂客户端：匿名跑一遍，Client 为空。
func TestEnvWithoutClientsRunsOnceAnonymous(t *testing.T) {
	reqTopic, resTopic := "ps/req/d", "ps/res/d"
	host, port := testbroker.Start(t)
	startEchoForRun(t, host, port, reqTopic, resTopic, "3.1.1")
	s := &suite.Suite{Cases: []suite.Case{makeCase("case-1", reqTopic, resTopic, `{"v":1}`, nil)}}
	cfg := tcfg(config.Config{DefaultTimeoutMS: 5000, ClientIDPrefix: "buoy-test"}, makeTarget("tgt-a", host, port, false))
	cfg.Environments[0].Clients = nil
	rep := (&Runner{Cfg: cfg}).Run(context.Background(), s, RunOptions{})
	if len(rep.Cases) != 1 || rep.Cases[0].Client != "" || rep.Cases[0].Status != Pass {
		t.Fatalf("cases = %+v, want one anonymous pass", rep.Cases)
	}
}

// 结果带上客户端当时的角色：归因按它分组，之后改角色不影响这份结果。
func TestRunCarriesClientRole(t *testing.T) {
	reqTopic, resTopic := "ps/req/r", "ps/res/r"
	host, port := testbroker.Start(t)
	startEchoForRun(t, host, port, reqTopic, resTopic, "5")
	s := &suite.Suite{Cases: []suite.Case{caseWithRequiredSN("case-1", reqTopic, resTopic)}}
	cfg := tcfg(config.Config{DefaultTimeoutMS: 5000, ClientIDPrefix: "buoy-test"}, makeTarget("tgt-a", host, port, false))
	twoClients(cfg, true)
	cfg.Clients[0].Role = "设备"

	events := map[string]string{}
	rep := (&Runner{Cfg: cfg}).Run(context.Background(), s, RunOptions{OnEvent: func(ev Event) {
		if ev.Kind == CaseFinished {
			events[ev.Client] = ev.Case.ClientRole
		}
	}})
	want := map[string]string{"cl-tgt-a": "设备", "cl-b": ""}
	if len(rep.Cases) != 2 || len(events) != 2 {
		t.Fatalf("cases = %d, events = %d, want 2 and 2", len(rep.Cases), len(events))
	}
	for _, cr := range rep.Cases {
		if cr.ClientRole != want[cr.Client] {
			t.Errorf("%s: ClientRole = %q, want %q", cr.Client, cr.ClientRole, want[cr.Client])
		}
		if events[cr.Client] != want[cr.Client] {
			t.Errorf("%s: 事件里的 ClientRole = %q, want %q", cr.Client, events[cr.Client], want[cr.Client])
		}
	}
}

func TestBlockedRunCarriesClientRole(t *testing.T) {
	s := &suite.Suite{Cases: []suite.Case{makeCase("case-1", "a", "b", "{}", nil)}}
	cfg := tcfg(config.Config{}, makeTarget("tgt-a", "h", 1, true))
	twoClients(cfg, true)
	cfg.Clients[0].Role = "设备"
	rep := (&Runner{Cfg: cfg}).Run(context.Background(), s, RunOptions{})
	if cr := rep.Cases[0]; cr.Status != Blocked || cr.ClientRole != "设备" {
		t.Errorf("status = %s, ClientRole = %q, want blocked 设备", cr.Status, cr.ClientRole)
	}
}

func TestPanicRunCarriesClientRole(t *testing.T) {
	s := &suite.Suite{Cases: []suite.Case{makeCase("case-1", "a", "b", "{}", nil)}}
	cfg := tcfg(config.Config{}, makeTarget("tgt-a", "h", 1, false))
	twoClients(cfg, true)
	cfg.Clients[0].Name, cfg.Clients[0].Role, cfg.Clients[0].Username = "甲", "设备", "u"
	rep := (&Runner{Cfg: cfg, Passwords: panicPasswords{}}).Run(context.Background(), s, RunOptions{})
	if cr := rep.Cases[0]; cr.Status != Error || cr.ClientName != "甲" || cr.ClientRole != "设备" {
		t.Errorf("status = %s, client = %q, role = %q, want error 甲 设备", cr.Status, cr.ClientName, cr.ClientRole)
	}
}

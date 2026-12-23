package engine

import (
	"context"
	"testing"

	"github.com/morn/buoy/core/assert"
	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/mqttx/testbroker"
	"github.com/morn/buoy/core/suite"
)

// echoSNCase publishes {"sn": "{{params.sn}}"} and asserts the echo carries want.
// sn is declared with default D, so the case is the bottom layer of the
// resolution order (spec §7.11).
func echoSNCase(id, req, res, want string) suite.Case {
	return suite.Case{
		ID:     id,
		Inputs: []suite.Input{{Name: "sn", Label: "sn", Default: "D"}},
		Steps: []suite.Step{{
			Name:    "send",
			Publish: suite.Publish{Topic: req, Payload: `{"sn":"{{params.sn}}"}`, Codec: "json"},
			Wait:    suite.Wait{Mode: "subscribe", Topic: res, TimeoutMS: intPtr(3000)},
			Assertions: []assert.Assertion{
				{Path: "body.sn", Kind: assert.Equals, Expected: want},
			},
		}},
	}
}

func TestRunCaseEnvParamsLayering(t *testing.T) {
	host, port := testbroker.Start(t)
	startEchoResponder(t, host, port, "layer/req", "layer/res", "5")
	cfg := &config.Config{DefaultTimeoutMS: 5000, ClientIDPrefix: "buoy-test"}
	runner := &Runner{Cfg: cfg}

	env := func(params map[string]string) tenv {
		return tenv{ID: "e", Params: params,
			Connect: config.ConnectParams{Host: host, Port: port, Protocol: "5"}}
	}
	cases := []struct {
		name        string
		env, client map[string]string
		want        string
	}{
		{"客户端的值最高", map[string]string{"sn": "E"}, map[string]string{"sn": "C"}, "C"},
		{"其次环境共用参数", map[string]string{"sn": "E"}, nil, "E"},
		{"最后用例默认值", nil, nil, "D"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := add(runner.Cfg, env(c.env))
			runner.Cfg.Clients[0].Params = c.client
			cr := runner.runCase(context.Background(), e, echoSNCase("c", "layer/req", "layer/res", c.want), e.Clients[0], nil)
			if cr.Status != Pass {
				t.Fatalf("status = %s, want pass (steps: %v)", cr.Status, stepErrors(cr.Steps))
			}
		})
	}
}

func TestRunUnlockIsPerEnvironment(t *testing.T) {
	host, port := testbroker.Start(t)
	startEchoForRun(t, host, port, "ul/req", "ul/res", "5")
	cfg := tcfg(config.Config{DefaultTimeoutMS: 5000, ClientIDPrefix: "buoy-test"}, makeTarget("a", host, port, true), makeTarget("b", host, port, true))
	for i := range cfg.Clients {
		cfg.Clients[i].Params = map[string]string{"sn": "X"}
	}
	runner := &Runner{Cfg: cfg}
	rep := runner.Run(context.Background(), &suite.Suite{Cases: []suite.Case{caseWithRequiredSN("c1", "ul/req", "ul/res")}},
		RunOptions{Unlock: []string{"a"}})
	got := map[string]Status{}
	for _, cr := range rep.Cases {
		got[cr.EnvID] = cr.Status
	}
	if got["a"] == Blocked || got["a"] == "" {
		t.Errorf("a 已解锁，不该阻塞: %v", got)
	}
	if got["b"] != Blocked {
		t.Errorf("b 未解锁，应当阻塞: %v", got)
	}
}

// 进程环境变量只能用 {{sysenv.X}} 取：{{params.X}} 不会拿它兜底。
func TestSysEnvIsExplicit(t *testing.T) {
	t.Setenv("BUOY_ONLY_IN_PROCESS", "leak")
	host, port := testbroker.Start(t)
	startEchoResponder(t, host, port, "se/req", "se/res", "5")
	cfg := &config.Config{DefaultTimeoutMS: 5000}
	runner := &Runner{Cfg: cfg}
	env := tenv{ID: "e", Connect: config.ConnectParams{Host: host, Port: port, Protocol: "5"}}
	c := suite.Case{ID: "c", Steps: []suite.Step{{
		Name:    "send",
		Publish: suite.Publish{Topic: "se/req", Payload: `{"v":"{{params.BUOY_ONLY_IN_PROCESS}}"}`, Codec: "json"},
		Wait:    suite.Wait{Mode: "subscribe", Topic: "se/res", TimeoutMS: intPtr(1000)},
	}}}
	cr := runner.runCase(context.Background(), add(cfg, env), c, "cl-e", nil)
	if cr.Status == Pass {
		t.Fatal("{{params.X}} 不应取到进程环境变量")
	}
}

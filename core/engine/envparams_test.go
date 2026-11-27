package engine

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/morn/buoy/core/assert"
	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/creds"
	"github.com/morn/buoy/core/mqttx/testbroker"
	"github.com/morn/buoy/core/paramset"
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
	runner := &Runner{Cfg: &config.Config{DefaultTimeoutMS: 5000, ClientIDPrefix: "buoy-test"}, Creds: noopCreds{}}

	env := func(params map[string]string) config.Environment {
		return config.Environment{ID: "e", Params: params,
			Connect: config.ConnectParams{Host: host, Port: port, Protocol: "5"}}
	}
	cases := []struct {
		name string
		env  config.Environment
		set  paramset.Set
		want string
	}{
		{"参数集按环境的值最高", env(map[string]string{"sn": "E"}),
			paramset.Set{Params: map[string]string{"sn": "S"}, Environments: map[string]map[string]string{"e": {"sn": "X"}}}, "X"},
		{"其次参数集共用值", env(map[string]string{"sn": "E"}),
			paramset.Set{Params: map[string]string{"sn": "S"}}, "S"},
		{"其次环境共用参数", env(map[string]string{"sn": "E"}), paramset.Set{}, "E"},
		{"最后用例默认值", env(nil), paramset.Set{}, "D"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			cr := runner.runCase(context.Background(), c.env, echoSNCase("c", "layer/req", "layer/res", c.want), c.set, nil)
			if cr.Status != Pass {
				t.Fatalf("status = %s, want pass (steps: %v)", cr.Status, stepErrors(cr.Steps))
			}
		})
	}
}

func TestRunSkipsNotApplicable(t *testing.T) {
	host, port := testbroker.Start(t)
	startEchoForRun(t, host, port, "na/req", "na/res", "5")
	cfg := &config.Config{
		Environments:     []config.Environment{makeTarget("env-a", host, port, false), makeTarget("env-b", host, port, false)},
		DefaultTimeoutMS: 5000, ClientIDPrefix: "buoy-test",
	}
	runner := &Runner{Cfg: cfg, Creds: creds.Chain{}}
	var events []Event
	rep := runner.Run(context.Background(), &suite.Suite{Cases: []suite.Case{caseWithRequiredSN("c1", "na/req", "na/res")}},
		RunOptions{
			ParamSets: []paramset.Set{{ID: "s", Environments: map[string]map[string]string{"env-a": {"sn": "A"}}}},
			OnEvent:   func(e Event) { events = append(events, e) },
		})
	if len(rep.Cases) != 1 || rep.Cases[0].EnvID != "env-a" {
		t.Fatalf("cases = %+v, want only env-a", rep.Cases)
	}
	if rep.Summary.Total != 1 {
		t.Errorf("Summary.Total = %d, want 1", rep.Summary.Total)
	}
	for _, e := range events {
		if e.Kind == CaseFinished && e.EnvID == "env-b" {
			t.Errorf("不适用的格子不该发 CaseFinished: %+v", e)
		}
	}
}

func TestRunCaseConnectTemplate(t *testing.T) {
	host, port, ids := testbroker.StartWithClientIDs(t)
	runner := &Runner{Cfg: &config.Config{DefaultTimeoutMS: 300, ClientIDPrefix: "buoy-test"}, Creds: noopCreds{}}
	env := config.Environment{ID: "e", Connect: config.ConnectParams{
		Host: host, Port: port, Protocol: "5", ClientID: "{{params.sn}}-buoy"}}
	c := suite.Case{ID: "c", Steps: []suite.Step{{Name: "s",
		Wait: suite.Wait{Mode: "subscribe", Topic: "nothing", TimeoutMS: intPtr(50)}}}}
	runner.runCase(context.Background(), env, c, paramset.Set{Params: map[string]string{"sn": "SN1"}}, nil)
	if !slices.Contains(ids.All(), "SN1-buoy") {
		t.Errorf("broker 看到的 client id = %v，应含 SN1-buoy", ids.All())
	}
}

func TestRunCaseConnectParamMissingBlocks(t *testing.T) {
	runner := &Runner{Cfg: &config.Config{DefaultTimeoutMS: 300}, Creds: noopCreds{}}
	env := config.Environment{ID: "e", Connect: config.ConnectParams{
		Host: "127.0.0.1", Port: deadPort(t), Protocol: "5", ClientID: "{{params.sn}}-buoy"}}
	c := suite.Case{ID: "c", Steps: []suite.Step{{Name: "s", Wait: suite.Wait{Mode: "subscribe", Topic: "x"}}}}
	cr := runner.runCase(context.Background(), env, c, paramset.Set{}, nil)
	if cr.Status != Blocked || cr.Connection.Dialed {
		t.Fatalf("status=%s dialed=%v, want blocked & not dialed", cr.Status, cr.Connection.Dialed)
	}
	if !strings.Contains(cr.Note, "sn") || !strings.Contains(cr.Note, "e") {
		t.Errorf("Note = %q，应点名环境和参数", cr.Note)
	}
}

// 凭据别名渲染成空串时绝不能匿名连上去：那会让一个本该带身份的用例报绿。
func TestRunCaseEmptyRenderedCredentialRefBlocks(t *testing.T) {
	host, port := testbroker.Start(t)
	runner := &Runner{Cfg: &config.Config{DefaultTimeoutMS: 300}, Creds: noopCreds{}}
	env := config.Environment{ID: "e", Connect: config.ConnectParams{
		Host: host, Port: port, Protocol: "5", CredentialRef: "{{params.account}}"}}
	c := suite.Case{ID: "c", Steps: []suite.Step{{Name: "s", Wait: suite.Wait{Mode: "subscribe", Topic: "x"}}}}
	cr := runner.runCase(context.Background(), env, c, paramset.Set{Params: map[string]string{"account": ""}}, nil)
	if cr.Status != Blocked || cr.Connection.Dialed {
		t.Fatalf("status=%s dialed=%v, want blocked & not dialed", cr.Status, cr.Connection.Dialed)
	}
	if !strings.Contains(cr.Note, "account") {
		t.Errorf("Note = %q，应点名参数 account", cr.Note)
	}
}

func TestRunCaseCredentialRefTemplateResolves(t *testing.T) {
	host, port := testbroker.StartWithAuth(t, "alice", "pw", nil)
	runner := &Runner{Cfg: &config.Config{DefaultTimeoutMS: 300},
		Creds: &staticCreds{creds: map[string]creds.Credential{"dev-us-01": {Username: "alice", Password: "pw"}}}}
	env := config.Environment{ID: "e", Connect: config.ConnectParams{
		Host: host, Port: port, Protocol: "5", CredentialRef: "{{params.account}}"}}
	c := suite.Case{ID: "c", Steps: []suite.Step{{Name: "s",
		Wait: suite.Wait{Mode: "subscribe", Topic: "x", TimeoutMS: intPtr(50)}}}}
	cr := runner.runCase(context.Background(), env, c, paramset.Set{Params: map[string]string{"account": "dev-us-01"}}, nil)
	if !cr.Connection.Connected {
		t.Fatalf("应当用 dev-us-01 的凭据连上: %+v", cr.Connection)
	}
}

func TestRunUnlockIsPerEnvironment(t *testing.T) {
	host, port := testbroker.Start(t)
	startEchoForRun(t, host, port, "ul/req", "ul/res", "5")
	cfg := &config.Config{
		Environments:     []config.Environment{makeTarget("a", host, port, true), makeTarget("b", host, port, true)},
		DefaultTimeoutMS: 5000, ClientIDPrefix: "buoy-test",
	}
	runner := &Runner{Cfg: cfg, Creds: creds.Chain{}}
	rep := runner.Run(context.Background(), &suite.Suite{Cases: []suite.Case{caseWithRequiredSN("c1", "ul/req", "ul/res")}},
		RunOptions{ParamSets: []paramset.Set{{ID: "s", Params: map[string]string{"sn": "X"}}}, Unlock: []string{"a"}})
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
	runner := &Runner{Cfg: &config.Config{DefaultTimeoutMS: 5000}, Creds: noopCreds{}}
	env := config.Environment{ID: "e", Connect: config.ConnectParams{Host: host, Port: port, Protocol: "5"}}
	c := suite.Case{ID: "c", Steps: []suite.Step{{
		Name:    "send",
		Publish: suite.Publish{Topic: "se/req", Payload: `{"v":"{{params.BUOY_ONLY_IN_PROCESS}}"}`, Codec: "json"},
		Wait:    suite.Wait{Mode: "subscribe", Topic: "se/res", TimeoutMS: intPtr(1000)},
	}}}
	cr := runner.runCase(context.Background(), env, c, paramset.Set{}, nil)
	if cr.Status == Pass {
		t.Fatal("{{params.X}} 不应取到进程环境变量")
	}
}

// 凭据别名不论因为什么渲染成空串（这里是 sysenv 里设了却为空的变量），都不能
// 匿名连上去。
func TestRunCaseCredentialRefEmptyViaSysEnvBlocks(t *testing.T) {
	t.Setenv("BUOY_EMPTY_ACCT", "")
	host, port := testbroker.Start(t)
	runner := &Runner{Cfg: &config.Config{DefaultTimeoutMS: 300}, Creds: noopCreds{}}
	env := config.Environment{ID: "e", Connect: config.ConnectParams{
		Host: host, Port: port, Protocol: "5", CredentialRef: "{{sysenv.BUOY_EMPTY_ACCT}}"}}
	c := suite.Case{ID: "c", Steps: []suite.Step{{Name: "s", Wait: suite.Wait{Mode: "subscribe", Topic: "x"}}}}
	cr := runner.runCase(context.Background(), env, c, paramset.Set{}, nil)
	if cr.Status != Blocked || cr.Connection.Dialed {
		t.Fatalf("status=%s dialed=%v, want blocked & not dialed", cr.Status, cr.Connection.Dialed)
	}
}

// 连接参数只取第 2–4 层（spec §7.11）：用例给 account 的默认值不能变成连接身份。
func TestConnectParamsIgnoreCaseDefaults(t *testing.T) {
	host, port := testbroker.Start(t)
	runner := &Runner{Cfg: &config.Config{DefaultTimeoutMS: 300}, Creds: noopCreds{}}
	env := config.Environment{ID: "e", Connect: config.ConnectParams{
		Host: host, Port: port, Protocol: "5", CredentialRef: "{{params.account}}"}}
	c := suite.Case{ID: "c", Inputs: []suite.Input{{Name: "account", Label: "account", Default: "guest"}},
		Steps: []suite.Step{{Name: "s", Wait: suite.Wait{Mode: "subscribe", Topic: "x"}}}}
	cr := runner.runCase(context.Background(), env, c, paramset.Set{}, nil)
	if cr.Status != Blocked || cr.Connection.Dialed {
		t.Fatalf("status=%s dialed=%v note=%q, want blocked & not dialed", cr.Status, cr.Connection.Dialed, cr.Note)
	}
}

// 健康检查没有参数集，渲染不了带参数的凭据别名：匿名探连通，而不是拿模板原文
// 当别名去查、必然报「凭证未找到」。
func TestCheckTemplatedCredentialRefDialsAnonymously(t *testing.T) {
	host, port := testbroker.Start(t)
	cfg := &config.Config{DefaultTimeoutMS: 1000, Environments: []config.Environment{{ID: "e",
		Connect: config.ConnectParams{Host: host, Port: port, Protocol: "5", CredentialRef: "{{params.account}}"}}}}
	runner := &Runner{Cfg: cfg, Creds: noopCreds{}}
	res := runner.Check(context.Background(), nil)
	if len(res) != 1 || res[0].Status != Pass {
		t.Fatalf("check = %+v, want one pass", res)
	}
}

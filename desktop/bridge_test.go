package main

import (
	"github.com/morn/buoy/core/config"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/morn/buoy/core/engine"
	"github.com/morn/buoy/core/message"
	"github.com/morn/buoy/core/paramset"
	"github.com/morn/buoy/core/suite"
)

// bridgeApp is the matrix with one param set s1 (sn per env) and every
// environment connecting as client cl-sn, whose client ID reads it.
func bridgeApp(t *testing.T) (*app, *ui.Tester) {
	t.Helper()
	a, tt := drawerApp(t)
	a.lib.ParamSets = []paramset.Set{{ID: "s1", Name: "固件 2.1",
		Environments: map[string]map[string]string{"alpha": {"sn": "SN7"}, "beta": {"sn": "SN8"}, "gamma": {"sn": "SN9"}}}}
	cfg := a.lib.Cfg.Clone()
	cl := config.Client{ID: "cl-sn", Name: "设备", Protocol: "5", ClientID: "{{params.sn}}-buoy"}
	for i := range cfg.Environments {
		e := &cfg.Environments[i]
		e.Client = cl.ID
		if !slices.Contains(cl.Endpoints, e.Endpoint) {
			cl.Endpoints = append(cl.Endpoints, e.Endpoint)
		}
	}
	cfg.Clients = append(cfg.Clients, cl)
	a.lib.Cfg = cfg
	a.selectedSets = nil
	tt.Frame()
	return a, tt
}

func TestOpenInWorkbenchFromEnv(t *testing.T) {
	a, _ := bridgeApp(t)
	if blocked := a.openInWorkbench("alpha", "s1"); blocked != "" {
		t.Fatal(blocked)
	}
	s := a.conn.cur()
	alpha, _ := a.lib.Cfg.Environment("alpha")
	if a.section != "connect" || s.form.Client != "cl-sn" || s.form.Endpoint != alpha.Endpoint ||
		s.form.ScopeEnv != "alpha" || s.form.ScopeSet != "s1" || a.conn.isSaved(s.id) {
		t.Errorf("section %q form %+v saved %v", a.section, s.form, a.conn.isSaved(s.id))
	}
	if got := composedClientID(t, a, s); got != "SN7-buoy" {
		t.Errorf("client ID = %q, want SN7-buoy", got)
	}
}

// composedClientID is the client ID s would connect with now.
func composedClientID(t *testing.T, a *app, s *connSession) string {
	t.Helper()
	s.liveForm = s.form
	o, err := a.sessionOptions(s)
	if err != nil {
		t.Fatalf("sessionOptions: %v", err)
	}
	return o.ClientID
}

func TestOpenInWorkbenchLensNotApplicable(t *testing.T) {
	a, tt := bridgeApp(t)
	a.lib.ParamSets[0].Environments = map[string]map[string]string{"beta": {"sn": "SN8"}}
	before := len(a.conn.ids())
	openHeadMenu(t, tt, "alpha")
	if err := tt.Click(msgOpenInWorkbench()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.section != "reports" || a.drawerEnv != "alpha" || !tt.HasText(msgSetNotApplicable("固件 2.1", "alpha")) {
		t.Errorf("应留在矩阵并说明: section %q drawer %q; %q", a.section, a.drawerEnv, tt.Texts())
	}
	if len(a.conn.ids()) != before {
		t.Error("不该建会话")
	}
}

func TestOpenInWorkbenchNoLensPicksInDrawer(t *testing.T) {
	a, tt := bridgeApp(t)
	a.lib.ParamSets = append(a.lib.ParamSets, paramset.Set{ID: "s2", Name: "固件 2.2",
		Environments: map[string]map[string]string{"alpha": {"sn": "X1"}}})
	tt.Frame()
	openHeadMenu(t, tt, "alpha")
	if err := tt.Click(msgOpenInWorkbench()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.section != "reports" || a.drawerEnv != "alpha" {
		t.Fatalf("没有透镜应在抽屉里选: section %q drawer %q", a.section, a.drawerEnv)
	}
	tt.SetSize(1300, 1800)
	tt.Frame()
	if err := tt.Click(msgPickSetToOpen()); err != nil {
		t.Fatalf("抽屉里应有参数集选择: %v; %q", err, tt.Texts())
	}
	tt.Frame()
	if err := tt.Click("固件 2.2"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.section != "connect" {
		t.Fatalf("section %q", a.section)
	}
	if got := composedClientID(t, a, a.conn.cur()); got != "X1-buoy" {
		t.Errorf("clientID %q", got)
	}
}

// 受保护环境打开的会话也受保护：保护跟着接入点走，发布要本轮解锁。
func TestOpenProtectedEnvIsProtected(t *testing.T) {
	a, _ := bridgeApp(t)
	if blocked := a.openInWorkbench("gamma", "s1"); blocked != "" {
		t.Fatal(blocked)
	}
	if !a.connProtected(a.conn.cur().form) {
		t.Error("受保护环境打开的会话不受保护")
	}
	if blocked := a.openInWorkbench("alpha", "s1"); blocked != "" {
		t.Fatal(blocked)
	}
	if a.connProtected(a.conn.cur().form) {
		t.Error("不受保护的环境打开的会话却受保护")
	}
}

// reproApp has case c1 with two steps, the second waiting on a topic that
// reads sn, and a failed run of c1 / s1 / alpha.
func reproApp(t *testing.T, waitTopic string, steps []engine.StepRun, st engine.Status) (*app, *ui.Tester, cellKey) {
	t.Helper()
	a, tt := bridgeApp(t)
	cs := &a.lib.Suites[0].Cases[0]
	cs.ID = "c1"
	cs.Steps = []suite.Step{
		{Name: "上报", Wait: suite.Wait{Mode: "subscribe", Topic: "d/up/ack"}},
		{Name: "取配置", Wait: suite.Wait{Mode: "subscribe", Topic: waitTopic}},
	}
	k := cellKey{CaseID: "c1", ParamSetID: "s1", EnvID: "alpha"}
	a.runs = []engine.CaseRun{{EnvID: "alpha", CaseID: "c1", ParamSetID: "s1", Status: st, Steps: steps}}
	a.cells = map[cellKey]cellState{k: {Status: st}}
	return a, tt, k
}

func TestReproducePrefillsPublishAndSubscribe(t *testing.T) {
	a, _, k := reproApp(t, "d/{{params.sn}}/cfg", []engine.StepRun{
		{Name: "上报", Status: engine.Pass, Sent: &message.Message{Topic: "d/up", Raw: []byte("{}")}},
		{Name: "取配置", Status: engine.Fail, Sent: &message.Message{Topic: "d/SN7/cfg/get", Raw: []byte(`{"v":2}`)}},
	}, engine.Fail)
	if blocked := a.reproduce(a.shownReport(), k); blocked != "" {
		t.Fatal(blocked)
	}
	s := a.conn.cur()
	if s.pubTopic != "d/SN7/cfg/get" || s.pubBody != `{"v":2}` || len(s.wantSubs) != 1 || s.wantSubs[0].Topic != "d/SN7/cfg" || s.phase != connIdle {
		t.Errorf("pub %q %q subs %+v phase %v", s.pubTopic, s.pubBody, s.wantSubs, s.phase)
	}
}

func TestReproduceWithoutSentStep(t *testing.T) {
	a, _, k := reproApp(t, "d/{{params.sn}}/cfg", nil, engine.Error)
	if blocked := a.reproduce(a.shownReport(), k); blocked != "" {
		t.Fatal(blocked)
	}
	s := a.conn.cur()
	if s.pubTopic != "" || s.note != msgNothingSent() {
		t.Errorf("pub %q note %q", s.pubTopic, s.note)
	}
}

func TestReproduceKeepsUnrenderableTopic(t *testing.T) {
	a, _, k := reproApp(t, "d/{{steps.1.response.id}}", []engine.StepRun{
		{Name: "上报", Status: engine.Pass, Sent: &message.Message{Topic: "d/up", Raw: []byte("{}")}},
		{Name: "取配置", Status: engine.Timeout, Sent: &message.Message{Topic: "d/x", Raw: []byte("{}")}},
	}, engine.Timeout)
	if blocked := a.reproduce(a.shownReport(), k); blocked != "" {
		t.Fatal(blocked)
	}
	s := a.conn.cur()
	if len(s.wantSubs) != 0 || !strings.Contains(s.note, "d/{{steps.1.response.id}}") {
		t.Errorf("subs %+v note %q", s.wantSubs, s.note)
	}
}

func TestReproduceButtonOnlyOnFailures(t *testing.T) {
	a, tt, k := reproApp(t, "d/{{params.sn}}/cfg", []engine.StepRun{{Name: "上报", Status: engine.Pass}}, engine.Pass)
	a.selectedCell = &k
	tt.Frame()
	if tt.HasText(msgReproduce()) {
		t.Error("通过的格子不该有复现")
	}
	a.runs[0].Status = engine.Fail
	a.cells[k] = cellState{Status: engine.Fail}
	tt.Frame()
	if !tt.HasText(msgReproduce()) {
		t.Errorf("失败的格子应有复现: %q", tt.Texts())
	}
}

// 一个参数集都没有：直接用空参数集打开，不是一个点开是空的选择（review I1）。
func TestOpenInWorkbenchWithoutParamSets(t *testing.T) {
	a, tt := bridgeApp(t)
	cfg := a.lib.Cfg.Clone()
	for i := range cfg.Environments {
		cfg.Environments[i].Client = "" // 匿名：没有模板要参数
	}
	a.lib.Cfg = cfg
	a.lib.ParamSets = nil
	tt.Frame()
	openHeadMenu(t, tt, "alpha")
	if err := tt.Click(msgOpenInWorkbench()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	alpha, _ := cfg.Environment("alpha")
	if a.section != "connect" || a.conn.cur().form.Endpoint != alpha.Endpoint {
		t.Errorf("没有参数集应直接打开: section %q form %+v", a.section, a.conn.cur().form)
	}
}

// 抽屉里有没存的改动时从别的列头「在工作台打开」失败：原因不该写到正开着的
// 那个抽屉上；确认换过去后，原因出现在新环境的抽屉里（review I4）。
func TestOpenFailureNoteFollowsTheRightDrawer(t *testing.T) {
	a, tt := bridgeApp(t)
	a.lib.ParamSets[0].Environments = map[string]map[string]string{"beta": {"sn": "SN8"}}
	tt.SetSize(1300, 1600) // 菜单在抽屉开着时往下弹
	a.requestDrawer("beta")
	tt.Frame()
	a.envEdit.draft.name = "half-typed"
	// 直接调菜单项的动作：抽屉里也有一个同名按钮，按文字点会点到它。
	a.openInWorkbenchFromHead("alpha")
	tt.Frame()
	if a.drawerEnv != "beta" || a.drawerNote != "" || !a.delAsk.open {
		t.Fatalf("应先问，beta 的抽屉上不该有 alpha 的原因: drawer %q note %q ask %v", a.drawerEnv, a.drawerNote, a.delAsk.open)
	}
	a.delAsk.yes()
	tt.Frame()
	if a.drawerEnv != "alpha" || a.drawerNote != msgSetNotApplicable("固件 2.1", "alpha") {
		t.Errorf("确认后应在 alpha 的抽屉里说明: drawer %q note %q", a.drawerEnv, a.drawerNote)
	}
}

// 等待主题读的参数只来自用例声明的默认值：跑的时候渲染得出，复现也要渲染得出（review I3）。
func TestReproduceUsesCaseInputDefaults(t *testing.T) {
	a, _, k := reproApp(t, "d/{{params.region}}/cfg", []engine.StepRun{
		{Name: "上报", Status: engine.Pass, Sent: &message.Message{Topic: "d/up", Raw: []byte("{}")}},
		{Name: "取配置", Status: engine.Fail, Sent: &message.Message{Topic: "d/x", Raw: []byte("{}")}},
	}, engine.Fail)
	a.lib.Suites[0].Cases[0].Inputs = []suite.Input{{Name: "region", Label: "区域", Default: "cn"}}
	if blocked := a.reproduce(a.shownReport(), k); blocked != "" {
		t.Fatal(blocked)
	}
	s := a.conn.cur()
	if len(s.wantSubs) != 1 || s.wantSubs[0].Topic != "d/cn/cfg" {
		t.Errorf("subs %+v note %q", s.wantSubs, s.note)
	}
}

// 复现预填好的会话，切走再回来还在：它不是一条「没动过的空草稿」（review M3）。
func TestReproducedSessionSurvivesSwitchingAway(t *testing.T) {
	a, _, k := reproApp(t, "d/{{params.sn}}/cfg", []engine.StepRun{
		{Name: "上报", Status: engine.Pass, Sent: &message.Message{Topic: "d/up", Raw: []byte("{}")}},
		{Name: "取配置", Status: engine.Fail, Sent: &message.Message{Topic: "d/SN7/cfg/get", Raw: []byte(`{"v":2}`)}},
	}, engine.Fail)
	if blocked := a.reproduce(a.shownReport(), k); blocked != "" {
		t.Fatal(blocked)
	}
	id := a.conn.cur().id
	a.newConn() // 切到别的会话
	if a.conn.session(id) == nil {
		t.Fatal("复现的会话被当成空草稿丢了")
	}
	if s := a.conn.session(id); s.pubTopic != "d/SN7/cfg/get" {
		t.Errorf("预填没了: %q", s.pubTopic)
	}
}

// 客户端有用户名、本机却没存它的密码：会话照开，连接时说清楚去哪儿设
// （密码跟着客户端走，在连接信息页设），不悄悄用空密码去连。
func TestConnectWithoutClientPasswordSaysWhere(t *testing.T) {
	a, _ := bridgeApp(t)
	cfg := a.lib.Cfg.Clone()
	for i := range cfg.Clients {
		if cfg.Clients[i].ID == "cl-sn" {
			cfg.Clients[i].Username = "ops"
		}
	}
	a.lib.Cfg = cfg
	if blocked := a.openInWorkbench("alpha", "s1"); blocked != "" {
		t.Fatal(blocked)
	}
	s := a.conn.cur()
	a.connectStart(s, time.Now())
	if s.phase != connFailed || !strings.Contains(s.failReason, "在连接信息页设置") {
		t.Errorf("没密码时 phase %v reason %q", s.phase, s.failReason)
	}
}

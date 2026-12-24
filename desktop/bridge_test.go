package main

import (
	"github.com/morn/buoy/core/config"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/morn/buoy/core/engine"
	"github.com/morn/buoy/core/message"
	"github.com/morn/buoy/core/suite"
)

// bridgeApp is the matrix with clients cl-a (client ID A-buoy, sn SN7) and
// cl-b (B-buoy, sn SN8) allowed everywhere: alpha is tested as cl-a then
// cl-b, the others as cl-a.
func bridgeApp(t *testing.T) (*app, *ui.Tester) {
	t.Helper()
	a, tt := drawerApp(t)
	cfg := a.lib.Cfg.Clone()
	ca := config.Client{ID: "cl-a", Name: "设备 A", Protocol: "5", ClientID: "A-buoy", Params: map[string]string{"sn": "SN7"}}
	cb := config.Client{ID: "cl-b", Name: "设备 B", Protocol: "5", ClientID: "B-buoy", Params: map[string]string{"sn": "SN8"}}
	for i := range cfg.Environments {
		e := &cfg.Environments[i]
		e.Clients = []string{ca.ID}
		if e.ID == "alpha" {
			e.Clients = append(e.Clients, cb.ID)
		}
		if !slices.Contains(ca.Endpoints, e.Endpoint) {
			ca.Endpoints = append(ca.Endpoints, e.Endpoint)
			cb.Endpoints = append(cb.Endpoints, e.Endpoint)
		}
	}
	cfg.Clients = append(cfg.Clients, ca, cb)
	a.lib.Cfg = cfg
	tt.Frame()
	return a, tt
}

// 从环境的一个客户端打开：会话就是 那个客户端 @ 环境的接入点，没有别的。
func TestOpenInWorkbenchFromEnv(t *testing.T) {
	a, _ := bridgeApp(t)
	if blocked := a.openInWorkbench("alpha", "cl-b"); blocked != "" {
		t.Fatal(blocked)
	}
	s := a.conn.cur()
	alpha, _ := a.lib.Cfg.Environment("alpha")
	want := connParams{ID: s.form.ID, Client: "cl-b", Endpoint: alpha.Endpoint}
	if a.section != "connect" || s.form != want || a.conn.isSaved(s.id) {
		t.Errorf("section %q form %+v saved %v", a.section, s.form, a.conn.isSaved(s.id))
	}
	if got := composedClientID(t, a, s); got != "B-buoy" {
		t.Errorf("client ID = %q, want B-buoy", got)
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

// 列头菜单没有格子可依：用环境的默认（第一个）客户端。
func TestOpenInWorkbenchFromHeadUsesDefaultClient(t *testing.T) {
	a, tt := bridgeApp(t)
	openHeadMenu(t, tt, "alpha")
	if err := tt.Click(msgOpenInWorkbench()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.section != "connect" || a.conn.cur().form.Client != "cl-a" {
		t.Errorf("应以默认客户端打开: section %q form %+v", a.section, a.conn.cur().form)
	}
}

// 抽屉里，有几个客户端的环境列出它们（默认在前）让人选。
func TestOpenInWorkbenchDrawerPicksClient(t *testing.T) {
	a, tt := bridgeApp(t)
	a.requestDrawer("alpha")
	tt.SetSize(1300, 1800)
	tt.Frame()
	if err := tt.Click(msgPickClientToOpen()); err != nil {
		t.Fatalf("抽屉里应有客户端选择: %v; %q", err, tt.Texts())
	}
	tt.Frame()
	if !tt.HasText(msgDefaultMark("设备 A")) {
		t.Errorf("默认客户端应标出来; %q", tt.Texts())
	}
	// 用键盘选第二项：表单里的客户端列表也写着「设备 B」，按文字点会点到它。
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if a.section != "connect" {
		t.Fatalf("section %q", a.section)
	}
	if got := composedClientID(t, a, a.conn.cur()); got != "B-buoy" {
		t.Errorf("clientID %q", got)
	}
}

// 受保护环境打开的会话也受保护：保护跟着接入点走，发布要本轮解锁。
func TestOpenProtectedEnvIsProtected(t *testing.T) {
	a, _ := bridgeApp(t)
	if blocked := a.openInWorkbench("gamma", "cl-a"); blocked != "" {
		t.Fatal(blocked)
	}
	if !a.connProtected(a.conn.cur().form) {
		t.Error("受保护环境打开的会话不受保护")
	}
	if blocked := a.openInWorkbench("alpha", "cl-a"); blocked != "" {
		t.Fatal(blocked)
	}
	if a.connProtected(a.conn.cur().form) {
		t.Error("不受保护的环境打开的会话却受保护")
	}
}

// reproApp has case c1 with two steps, the second waiting on a topic that
// reads sn, and a failed run of c1 on alpha as cl-a.
func reproApp(t *testing.T, waitTopic string, steps []engine.StepRun, st engine.Status) (*app, *ui.Tester, cellKey) {
	t.Helper()
	a, tt := bridgeApp(t)
	cs := &a.lib.Suites[0].Cases[0]
	cs.ID = "c1"
	cs.Steps = []suite.Step{
		{Name: "上报", Wait: suite.Wait{Mode: "subscribe", Topic: "d/up/ack"}},
		{Name: "取配置", Wait: suite.Wait{Mode: "subscribe", Topic: waitTopic}},
	}
	k := cellKey{CaseID: "c1", EnvID: "alpha", Client: "cl-a"}
	a.runs = []engine.CaseRun{{EnvID: "alpha", CaseID: "c1", Client: "cl-a", Status: st, Steps: steps}}
	a.cells = map[cellKey]cellState{k: {Status: st}}
	return a, tt, k
}

func TestReproducePrefillsPublishAndSubscribe(t *testing.T) {
	a, _, k := reproApp(t, "d/{{params.sn}}/cfg", []engine.StepRun{
		{Name: "上报", Status: engine.Pass, Sent: &message.Message{Topic: "d/up", Raw: []byte("{}")}},
		{Name: "取配置", Status: engine.Fail, Sent: &message.Message{Topic: "d/SN7/cfg/get", Raw: []byte(`{"v":2}`)}},
	}, engine.Fail)
	if blocked := a.reproduce(a.currentReport(), k); blocked != "" {
		t.Fatal(blocked)
	}
	s := a.conn.cur()
	if s.pubTopic != "d/SN7/cfg/get" || s.pubBody != `{"v":2}` || len(s.wantSubs) != 1 || s.wantSubs[0].Topic != "d/SN7/cfg" || s.phase != connIdle {
		t.Errorf("pub %q %q subs %+v phase %v", s.pubTopic, s.pubBody, s.wantSubs, s.phase)
	}
}

// 复现 B 那一格：会话以 B 连，订阅的主题按 B 自己的参数渲染；会话里没有
// 任何「范围」，只有客户端和接入点。
func TestReproduceOpensTheCellsClient(t *testing.T) {
	a, _, k := reproApp(t, "d/{{params.sn}}/cfg", []engine.StepRun{
		{Name: "上报", Status: engine.Pass, Sent: &message.Message{Topic: "d/up", Raw: []byte("{}")}},
		{Name: "取配置", Status: engine.Fail, Sent: &message.Message{Topic: "d/SN8/cfg/get", Raw: []byte("{}")}},
	}, engine.Fail)
	k.Client = "cl-b"
	a.runs[0].Client = "cl-b"
	a.cells = map[cellKey]cellState{k: {Status: engine.Fail}}
	if blocked := a.reproduce(a.currentReport(), k); blocked != "" {
		t.Fatal(blocked)
	}
	s := a.conn.cur()
	alpha, _ := a.lib.Cfg.Environment("alpha")
	if s.form != (connParams{ID: s.form.ID, Client: "cl-b", Endpoint: alpha.Endpoint}) {
		t.Errorf("form %+v, want cl-b @ alpha 的接入点", s.form)
	}
	if len(s.wantSubs) != 1 || s.wantSubs[0].Topic != "d/SN8/cfg" {
		t.Errorf("应按 B 的 sn 订阅: %+v", s.wantSubs)
	}
	if got := composedClientID(t, a, s); got != "B-buoy" {
		t.Errorf("client ID %q, want B-buoy", got)
	}
}

func TestReproduceWithoutSentStep(t *testing.T) {
	a, _, k := reproApp(t, "d/{{params.sn}}/cfg", nil, engine.Error)
	if blocked := a.reproduce(a.currentReport(), k); blocked != "" {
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
	if blocked := a.reproduce(a.currentReport(), k); blocked != "" {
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

// 没列客户端的环境：匿名打开，不是一个点开是空的选择。
func TestOpenInWorkbenchAnonymousEnv(t *testing.T) {
	a, tt := bridgeApp(t)
	cfg := a.lib.Cfg.Clone()
	for i := range cfg.Environments {
		cfg.Environments[i].Clients = nil
	}
	a.lib.Cfg = cfg
	tt.Frame()
	openHeadMenu(t, tt, "alpha")
	if err := tt.Click(msgOpenInWorkbench()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	alpha, _ := cfg.Environment("alpha")
	if f := a.conn.cur().form; a.section != "connect" || f != (connParams{ID: f.ID, Endpoint: alpha.Endpoint}) {
		t.Errorf("应匿名直接打开: section %q form %+v", a.section, a.conn.cur().form)
	}
}

// 抽屉里有没存的改动时从别的列头「在工作台打开」失败：原因不该写到正开着的
// 那个抽屉上；确认换过去后，原因出现在新环境的抽屉里（review I4）。
func TestOpenFailureNoteFollowsTheRightDrawer(t *testing.T) {
	a, tt := bridgeApp(t)
	// alpha 的默认客户端已经不在了：打不开。
	cfg := a.lib.Cfg.Clone()
	cfg.Environments[0].Clients = []string{"cl-ghost"}
	a.lib.Cfg = cfg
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
	if a.drawerEnv != "alpha" || a.drawerNote != msgClientGone() {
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
	if blocked := a.reproduce(a.currentReport(), k); blocked != "" {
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
	if blocked := a.reproduce(a.currentReport(), k); blocked != "" {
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

// 客户端有用户名、没有密码：密码框里写明不带密码，连接就按显示的来。
func TestConnectWithoutClientPasswordSaysSo(t *testing.T) {
	a, _ := bridgeApp(t)
	cfg := a.lib.Cfg.Clone()
	for i := range cfg.Clients {
		if cfg.Clients[i].ID == "cl-a" {
			cfg.Clients[i].Username = "ops"
		}
	}
	a.lib.Cfg = cfg
	if blocked := a.openInWorkbench("alpha", "cl-a"); blocked != "" {
		t.Fatal(blocked)
	}
	s := a.conn.cur()
	if got := a.passwordHint(s.form); got != msgWbPasswordNone() {
		t.Errorf("没说不带密码: %q", got)
	}
	s.liveForm = s.form
	if o, err := a.sessionOptions(s); err != nil || o.ConnectParams.Username != "ops" || o.Password != "" {
		t.Errorf("err=%v options=%+v", err, o)
	}
}

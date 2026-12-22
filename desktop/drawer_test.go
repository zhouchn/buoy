package main

import (
	"github.com/morn/buoy/core/creds"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/engine"
	"github.com/morn/buoy/core/paramset"
)

func drawerApp(t *testing.T) (*app, *ui.Tester) {
	t.Helper()
	a := envApp(t, paramset.Set{ID: "s"})
	a.section = "reports"
	return a, ui.NewTester(a.view, 1300, 900)
}

func TestDrawerShowsEnvAndSaves(t *testing.T) {
	a, tt := drawerApp(t)
	a.drawerEnv = "alpha"
	tt.Frame()
	if !tt.HasText(msgEnvEndpoint()) {
		t.Fatalf("抽屉里应有连接表单: %q", tt.Texts())
	}
	a.envEdit.draft.timeout = "4321"
	tt.Frame()
	if err := tt.Click(msgSaveEnv()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if e := loadEnvs(t, a)[0]; e.TimeoutMS == nil || *e.TimeoutMS != 4321 {
		t.Errorf("没存上: %+v", e)
	}
	if a.drawerEnv != "alpha" {
		t.Error("保存后抽屉应仍开着")
	}
}

func TestDrawerUnlockOnlyThere(t *testing.T) {
	a, tt := drawerApp(t)
	if tt.HasText(msgUnlockThisRun()) {
		t.Fatal("抽屉关着时不该有解锁")
	}
	a.drawerEnv = "gamma"
	tt.Frame()
	if !tt.HasText(msgUnlockThisRun()) {
		t.Errorf("受保护环境的抽屉里应有解锁: %q", tt.Texts())
	}
}

func TestDrawerClosesWhenEnvDeleted(t *testing.T) {
	a, tt := drawerApp(t)
	a.drawerEnv = "alpha"
	tt.Frame()
	if err := a.deleteEnv("alpha"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.drawerEnv != "" {
		t.Errorf("环境删了抽屉应关: %q", a.drawerEnv)
	}
}

func TestEscClosesDrawer(t *testing.T) {
	a, tt := drawerApp(t)
	a.drawerEnv = "alpha"
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.drawerEnv != "" {
		t.Errorf("Esc 应关抽屉: %q", a.drawerEnv)
	}
}

func TestAddColumnPrefillsRegion(t *testing.T) {
	a, tt := drawerApp(t)
	a.requestNewEnv("ep-alpha") // north 组的第一个接入点
	tt.Frame()
	if a.drawerEnv != newEnvDrawer || a.envEdit.draft.endpoint != "ep-alpha" {
		t.Fatalf("drawerEnv %q endpoint %q", a.drawerEnv, a.envEdit.draft.endpoint)
	}
	tt.Frame()
	if err := tt.Click(msgSaveNewEnv()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	envs := loadEnvs(t, a)
	last := envs[len(envs)-1]
	if a.lib.Cfg.EnvEndpoint(last).Tags["region"] != "north" || a.drawerEnv != last.ID {
		t.Errorf("新环境 %+v，drawerEnv %q", last, a.drawerEnv)
	}
}

func TestRegionPlusOpensNewEnvDrawer(t *testing.T) {
	a, tt := drawerApp(t)
	if err := tt.Click(msgNewEnvIn("north")); err != nil {
		t.Fatalf("区域旁应有新建按钮: %v; %q", err, tt.Texts())
	}
	tt.Frame()
	if a.drawerEnv != newEnvDrawer || a.envEdit.draft.endpoint != "ep-alpha" {
		t.Errorf("drawerEnv %q endpoint %q", a.drawerEnv, a.envEdit.draft.endpoint)
	}
}

// 去别的页转一圈再回来，抽屉里没存的改动还在（review #4）。
func TestDrawerEditSurvivesLeavingTheMatrix(t *testing.T) {
	a, tt := drawerApp(t)
	a.requestDrawer("alpha")
	tt.Frame()
	a.envEdit.draft.timeout = "123"
	a.section = "cases" // 去别的页转一圈
	tt.Frame()
	a.section = "reports"
	tt.Frame()
	if a.envEdit.draft.timeout != "123" {
		t.Errorf("抽屉里没存的改动丢了: %q", a.envEdit.draft.timeout)
	}
}

// 有没存的改动时换列头、关抽屉都先问一句（review #4）。
func TestDrawerAsksBeforeDroppingEdits(t *testing.T) {
	a, tt := drawerApp(t)
	a.requestDrawer("alpha")
	tt.Frame()
	a.envEdit.draft.timeout = "123"
	a.requestDrawer("beta")
	if !a.delAsk.open || a.drawerEnv != "alpha" || a.delAsk.verb != msgDiscard() {
		t.Fatalf("应先问一句: ask %+v drawer %q", a.delAsk, a.drawerEnv)
	}
	a.delAsk.yes()
	tt.Frame()
	if a.drawerEnv != "beta" || a.envEdit.draft.timeout == "123" {
		t.Errorf("确认后应换成 beta: %q %q", a.drawerEnv, a.envEdit.draft.timeout)
	}
}

// 新建到一半按 Esc 不会一键丢掉（review #4）。
func TestEscOnDirtyNewEnvAsks(t *testing.T) {
	a, tt := drawerApp(t)
	a.requestNewEnv("ep-alpha")
	tt.Frame()
	a.envEdit.draft.timeout = "123"
	tt.Frame()
	tt.Key(0, ui.KeyEscape) // 第一下给正在起名的输入框：收起起名
	tt.Frame()
	tt.Key(0, ui.KeyEscape) // 第二下才到抽屉
	tt.Frame()
	if a.drawerEnv != newEnvDrawer || !a.delAsk.open {
		t.Errorf("Esc 应先问: drawer %q ask %v", a.drawerEnv, a.delAsk.open)
	}
}

// 在抽屉里就能给新环境起名、给已有环境改名（review #3）。
func TestDrawerNamesNewEnv(t *testing.T) {
	a, tt := drawerApp(t)
	a.requestNewEnv("ep-alpha")
	tt.Frame()
	tt.Type("美西预发")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if err := tt.Click(msgSaveNewEnv()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	envs := loadEnvs(t, a)
	if last := envs[len(envs)-1]; last.Name != "美西预发" {
		t.Errorf("新环境的名字 = %q", last.Name)
	}
}

func TestLensValuesLayers(t *testing.T) {
	e := config.Environment{ID: "e1", Endpoint: "ep", Client: "cl-shared", Params: map[string]string{"topicPrefix": "cn"}}
	cfg := &config.Config{
		Endpoints: []config.Endpoint{{ID: "ep", Host: "h", Port: 1}},
		Clients: []config.Client{
			{ID: "cl-shared", Name: "共用", Protocol: "5", Username: "shared", Endpoints: []string{"ep"}},
			{ID: "cl-dev", Name: "开发", Protocol: "5", Username: "dev", Endpoints: []string{"ep"}},
		},
		Environments: []config.Environment{e},
	}
	a := &app{lib: &Library{Cfg: cfg, Passwords: creds.ClientPasswords{Key: testMasterKey}}}
	set := paramset.Set{ID: "s", Params: map[string]string{"fw": "2.1"},
		Environments: map[string]map[string]string{"e1": {"sn": "SN1"}},
		ClientsByEnv: map[string]string{"e1": "cl-dev"}}
	got := map[string]lensValue{}
	for _, v := range a.lensValues(e, set) {
		got[v.Label] = v
	}
	want := map[string]lensValue{
		// 客户端按层取，这个环境点名的「开发」赢；它有用户名，跟着一行密码状态。
		msgClientRowLabel(): {msgClientRowLabel(), "开发", msgFromThisEnv(), false},
		msgPasswordLabel():  {msgPasswordLabel(), pwNone.String(), "", true},
		"fw":                {"fw", "2.1", msgFromAllEnvs(), true},
		"sn":                {"sn", "SN1", msgFromThisEnv(), false},
		"topicPrefix":       {"topicPrefix", "cn", msgFromEnv(), true},
	}
	for k, w := range want {
		if got[k] != w {
			t.Errorf("%s = %+v, want %+v", k, got[k], w)
		}
	}
}

func lensDrawerApp(t *testing.T) (*app, *ui.Tester) {
	t.Helper()
	a, tt := drawerApp(t)
	a.lib.ParamSets = []paramset.Set{{ID: "s1", Name: "固件 2.1", Params: map[string]string{"fw": "2.1"}}}
	a.setLens("s1")
	return a, tt
}

func TestDrawerShowsLensSection(t *testing.T) {
	a, tt := lensDrawerApp(t)
	a.lib.ParamSets[0].Params["fw"] = "lens-only-77" // 界面别处不会出现的值
	a.requestDrawer("alpha")
	tt.Frame()
	if !tt.HasText(msgLensSection("固件 2.1")) || !tt.HasText("lens-only-77") {
		t.Errorf("抽屉应有透镜一段: %q", tt.Texts())
	}
}

func TestDrawerLensNotApplicable(t *testing.T) {
	a, tt := lensDrawerApp(t)
	a.lib.ParamSets[0].Environments = map[string]map[string]string{"beta": {}}
	a.requestDrawer("alpha")
	tt.Frame()
	if !tt.HasText(msgLensNotApplicable()) {
		t.Errorf("透镜不在 alpha 上跑: %q", tt.Texts())
	}
}

func TestDrawerLensProtectedSkipsShared(t *testing.T) {
	a, tt := lensDrawerApp(t)
	cfg := a.lib.Cfg.Clone()
	cfg.Clients = append(cfg.Clients, config.Client{ID: "cl-qa", Name: "qa", Protocol: "5", Endpoints: []string{"ep-alpha", "ep-gamma"}})
	a.lib.Cfg = cfg
	a.lib.ParamSets[0].Client = "cl-qa"
	a.requestDrawer("gamma")
	tt.Frame()
	// 只看「本参数集的值」那一段：表单里的默认客户端也是 cl-gamma。
	gamma, _ := a.lib.Cfg.Environment("gamma")
	var client lensValue
	for _, v := range a.lensValues(gamma, a.lib.ParamSets[0]) {
		if v.Label == msgClientRowLabel() {
			client = v
		}
	}
	if client.Value != "cl-gamma" || client.From != msgFromEnv() {
		t.Errorf("受保护环境的客户端应来自环境层: %+v", client)
	}
	if tt.HasText("qa") {
		t.Errorf("受保护环境不吃「所有环境」层的身份: %q", tt.Texts())
	}
}

func TestDrawerShowsRunCounts(t *testing.T) {
	a, tt := lensDrawerApp(t)
	a.cells = map[cellKey]cellState{
		{CaseID: "c1", ParamSetID: "s1", EnvID: "alpha"}: {Status: engine.Pass},
		{CaseID: "c2", ParamSetID: "s1", EnvID: "alpha"}: {Status: engine.Fail},
		{CaseID: "c1", ParamSetID: "s1", EnvID: "beta"}:  {Status: engine.Fail},
	}
	a.requestDrawer("alpha")
	tt.Frame()
	if want := msgSummaryCounts(engine.Summary{Total: 2, Passed: 1, Failed: 1}); !tt.HasText(want) {
		t.Errorf("抽屉应有这一列的计数 %q: %q", want, tt.Texts())
	}
}

func TestEditInParamViewSwitches(t *testing.T) {
	a, tt := lensDrawerApp(t)
	tt.SetSize(1300, 1800) // 按钮在抽屉底部：窗口拉高，不用先滚动
	a.requestDrawer("alpha")
	tt.Frame()
	if err := tt.Click(msgEditInParamView()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.matrixMode != modeParams {
		t.Error("应切到参数视图")
	}
}

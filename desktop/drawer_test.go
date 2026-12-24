package main

import (
	"github.com/morn/buoy/core/creds"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/engine"
)

func drawerApp(t *testing.T) (*app, *ui.Tester) {
	t.Helper()
	a := envApp(t)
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
	if tt.HasText(msgSaveEnv()) || tt.HasText(msgDiscardEnv()) {
		t.Error("没改动时不该有保存、放弃")
	}
	a.envEdit.draft.timeout = "4321"
	tt.Frame()
	if !tt.HasText(msgDiscardEnv()) {
		t.Error("改了应能放弃")
	}
	shoot(t, tt, "drawer-edited")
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
	e := config.Environment{ID: "e1", Endpoint: "ep", Clients: []string{"cl-shared", "cl-dev"},
		Params: map[string]string{"topicPrefix": "cn", "sn": "SN0"}}
	cfg := &config.Config{
		Endpoints: []config.Endpoint{{ID: "ep", Host: "h", Port: 1}},
		Clients: []config.Client{
			{ID: "cl-shared", Name: "共用", Protocol: "5", Endpoints: []string{"ep"}},
			{ID: "cl-dev", Name: "开发", Protocol: "5", Username: "dev", Endpoints: []string{"ep"},
				Params: map[string]string{"sn": "SN1"}},
		},
		Environments: []config.Environment{e},
	}
	a := &app{lib: &Library{Cfg: cfg, Passwords: creds.ClientPasswords{Key: testMasterKey}}}
	got := map[string]lensValue{}
	for _, v := range a.lensValues(e, "cl-dev", msgFromCell()) {
		got[v.Label] = v
	}
	want := map[string]lensValue{
		// 客户端有用户名，跟着一行密码状态；它自己的 sn 盖过环境的。
		msgLensClient():    {msgLensClient(), "开发", msgFromCell(), false},
		msgPasswordLabel(): {msgPasswordLabel(), pwNone.String(), "", true},
		"sn":               {"sn", "SN1", msgFromClient(), false},
		"topicPrefix":      {"topicPrefix", "cn", msgFromEnv(), true},
	}
	if len(got) != len(want) {
		t.Errorf("got %+v", got)
	}
	for k, w := range want {
		if got[k] != w {
			t.Errorf("%s = %+v, want %+v", k, got[k], w)
		}
	}
}

// 抽屉的透镜：没选格子时看默认客户端；选了这一列 B 的格子，看 B。
func TestDrawerLensFollowsSelectedCell(t *testing.T) {
	a, tt := drawerApp(t)
	cfg := a.lib.Cfg.Clone()
	cfg.Clients = append(cfg.Clients, config.Client{ID: "cl-b", Name: "设备 B", Protocol: "5",
		Endpoints: []string{"ep-alpha"}, Params: map[string]string{"sn": "b-only-77"}})
	cfg.Environments[0].Clients = []string{"cl-v5", "cl-b"}
	a.lib.Cfg = cfg
	a.requestDrawer("alpha")
	tt.Frame()
	if !tt.HasText(msgLensSection("cl-v5")) || tt.HasText("b-only-77") {
		t.Errorf("没选格子应看默认客户端: %q", tt.Texts())
	}
	a.selectedCell = &cellKey{CaseID: "c1", EnvID: "alpha", Client: "cl-b"}
	tt.Frame()
	if !tt.HasText(msgLensSection("设备 B")) || !tt.HasText("b-only-77") || !tt.HasText(msgFromCell()) {
		t.Errorf("选了 B 的格子应看 B: %q", tt.Texts())
	}
}

// 一个环境的计数是它所有客户端那几列加起来。
func TestDrawerShowsRunCounts(t *testing.T) {
	a, tt := drawerApp(t)
	a.cells = map[cellKey]cellState{
		{CaseID: "c1", EnvID: "alpha", Client: "cl-v5"}:  {Status: engine.Pass},
		{CaseID: "c1", EnvID: "alpha", Client: "cl-b"}:   {Status: engine.Fail},
		{CaseID: "c1", EnvID: "beta", Client: "cl-v311"}: {Status: engine.Fail},
	}
	a.requestDrawer("alpha")
	tt.Frame()
	if want := msgSummaryCounts(engine.Summary{Total: 2, Passed: 1, Failed: 1}); !tt.HasText(want) {
		t.Errorf("抽屉应有这一列的计数 %q: %q", want, tt.Texts())
	}
}

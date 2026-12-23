package main

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/creds"
)

func clientCfg() *config.Config {
	return &config.Config{
		Endpoints: []config.Endpoint{
			{ID: "ep-us", Name: "美国", Host: "us", Port: 1883},
			{ID: "ep-eu", Name: "欧洲", Host: "eu", Port: 1883},
		},
		Clients:      []config.Client{{ID: "dev", Name: "开发", Protocol: "5", Endpoints: []string{"ep-us", "ep-eu"}}},
		Environments: []config.Environment{{ID: "e1", Name: "美国开发", Endpoint: "ep-us", Clients: []string{"dev"}}},
	}
}

func TestClientFormNewEndpointAutoAllowed(t *testing.T) {
	a := catalogApp(t, clientCfg())
	a.newClient()
	a.catalog.cl.name = "固件"
	a.clientNewEndpoint()
	ne := &a.catalog.cl.newEP
	if !ne.open {
		t.Fatal("+ 新建接入点 应打开接入点表单")
	}
	ne.name, ne.d.host = "亚太", "ap.example.com"
	if !a.commitEndpoint(ne) {
		t.Fatalf("存接入点失败: %s", ne.err)
	}
	ep := a.lib.Cfg.Endpoints[len(a.lib.Cfg.Endpoints)-1]
	if !a.catalog.cl.allowed[ep.ID] {
		t.Errorf("新接入点 %s 应自动勾上: %v", ep.ID, a.catalog.cl.allowed)
	}
	if a.catalog.cl.newEP.open {
		t.Error("存好后接入点表单应收起")
	}
}

// 还没有任何接入点时，新建客户端先引导新建一个。
func TestNewClientWithoutEndpointsOpensEndpointForm(t *testing.T) {
	a := catalogApp(t, &config.Config{})
	a.newClient()
	if !a.catalog.cl.newEP.open {
		t.Error("没有接入点时应先打开接入点表单")
	}
}

func TestClientFormIDReadonlyAfterSave(t *testing.T) {
	a := catalogApp(t, clientCfg())
	a.newClient()
	a.catalog.cl.name = "FW Test"
	a.catalog.cl.allowed = map[string]bool{"ep-us": true}
	if got := a.clientID(); got != "fw-test" {
		t.Errorf("预填 ID = %q", got)
	}
	if !a.saveClient() {
		t.Fatalf("保存失败: %s", a.catalog.cl.err)
	}
	a.catalog.cl.id, a.catalog.cl.idEdited = "changed", true
	a.catalog.cl.name = "FW Test 2"
	if !a.saveClient() {
		t.Fatalf("再存失败: %s", a.catalog.cl.err)
	}
	if _, ok := a.lib.Cfg.Client("fw-test"); !ok {
		t.Errorf("保存过的客户端 ID 不能改: %+v", a.lib.Cfg.Clients)
	}
	if _, ok := a.lib.Cfg.Client("changed"); ok {
		t.Error("ID 被改了")
	}
}

func TestClientRemoveAllowedInUseRejected(t *testing.T) {
	a := catalogApp(t, clientCfg())
	a.openClient("dev")
	a.catalog.cl.allowed["ep-us"] = false
	if a.saveClient() {
		t.Fatal("环境还在用 dev 连 ep-us，不该能去掉")
	}
	if !strings.Contains(a.catalog.cl.err, "美国") {
		t.Errorf("错误 = %q，应原样说出校验结果", a.catalog.cl.err)
	}
	if cl, _ := a.lib.Cfg.Client("dev"); !slices.Contains(cl.Endpoints, "ep-us") {
		t.Error("存失败却改了内存里的配置")
	}
}

func TestClientPasswordSealedOnSave(t *testing.T) {
	a := catalogApp(t, clientCfg())
	a.openClient("dev")
	a.catalog.cl.d.username = "alice"
	a.catalog.cl.pw = "s3cret"
	if !a.saveClient() {
		t.Fatalf("保存失败: %s", a.catalog.cl.err)
	}
	data, err := os.ReadFile(filepath.Join(a.lib.Dir, config.ConfigFile))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "enc:v1:") || strings.Contains(string(data), "s3cret") {
		t.Errorf("buoy.yaml = %s", data)
	}
	cl, _ := a.lib.Cfg.Client("dev")
	if pw, err := (creds.ClientPasswords{Key: testMasterKey}).Get(cl); err != nil || pw != "s3cret" {
		t.Errorf("解出来 = %q %v", pw, err)
	}
	if a.passwordState(cl) != pwSet {
		t.Errorf("状态 = %v", a.passwordState(cl))
	}
}

func TestClientDeleteBlockedWhenUsed(t *testing.T) {
	a := catalogApp(t, clientCfg())
	a.catalog.tab = catClients
	a.catalog.selClient = "dev"
	a.openClient("dev")
	tt := catalogTester(a)
	tt.Frame()
	_ = tt.Click(msgDeleteClient())
	tt.Frame()
	if a.delAsk.open {
		t.Error("被使用的客户端不该能删")
	}
	if !tt.HasText("被 1 个环境、0 个工作台连接使用") {
		t.Errorf("表单顶部应写使用情况: %q", tt.Texts())
	}
}

// 中文名得到的随机 ID：表单里显示的就是保存下来的，一帧一帧不变（review I1）。
func TestNewClientIDStableForChineseName(t *testing.T) {
	a := catalogApp(t, clientCfg())
	a.newClient()
	a.catalog.cl.name = "生产设备"
	a.catalog.cl.allowed = map[string]bool{"ep-us": true}
	shown := a.clientID()
	if shown == "" || a.clientID() != shown {
		t.Fatalf("ID 每次不一样: %q %q", shown, a.clientID())
	}
	if !a.saveClient() {
		t.Fatal(a.catalog.cl.err)
	}
	if _, ok := a.lib.Cfg.Client(shown); !ok {
		t.Errorf("存下的 ID 不是显示的 %q: %+v", shown, a.lib.Cfg.Clients)
	}
}

// 客户端的参数在表单里改、存进 buoy.yaml，再打开时原样回到表单；名字
// 不合规的不存，标在参数那一栏。
func TestClientParamsRoundTrip(t *testing.T) {
	cfg := clientCfg()
	cfg.Clients[0].Params = map[string]string{"sn": "SN1"}
	a := catalogApp(t, cfg)
	a.catalog.tab, a.catalog.selClient = catClients, "dev"
	a.openClient("dev")
	tt := catalogTester(a)
	if got := a.catalog.cl.params; !slices.Equal(got, []paramDraft{{"sn", "SN1"}}) {
		t.Fatalf("表单应带出已有参数: %+v", got)
	}
	if err := tt.Click(msgAddParam()); err != nil {
		t.Fatalf("没有添加参数: %v", err)
	}
	tt.Frame()
	a.catalog.cl.params[1] = paramDraft{"region", "eu"}
	a.catalog.cl.params[0].value = "SN2"
	if !a.saveClient() {
		t.Fatalf("保存失败: %s", a.catalog.cl.err)
	}
	disk, err := config.LoadDir(a.lib.Dir)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"sn": "SN2", "region": "eu"}
	if cl, _ := disk.Client("dev"); !maps.Equal(cl.Params, want) {
		t.Errorf("buoy.yaml 里的参数 = %v, want %v", cl.Params, want)
	}
	a.openClient("dev")
	if got := a.catalog.cl.params; !slices.Equal(got, []paramDraft{{"region", "eu"}, {"sn", "SN2"}}) {
		t.Errorf("再打开应原样带回: %+v", got)
	}

	a.catalog.cl.params = append(a.catalog.cl.params, paramDraft{"bad key", "x"})
	if a.saveClient() || a.catalog.cl.errField != "params" {
		t.Errorf("坏名字应拒绝并标在参数栏: err %q field %q", a.catalog.cl.err, a.catalog.cl.errField)
	}
	if disk, _ := config.LoadDir(a.lib.Dir); !maps.Equal(disk.Clients[0].Params, want) {
		t.Errorf("拒绝时不该写文件: %v", disk.Clients[0].Params)
	}
}

// 连接信息页用同一排设置组按钮：设过什么写在按钮上，点一次就能改。
func TestClientFormOpensGroupInOneClick(t *testing.T) {
	a := wbPwApp(t)
	a.mock = newMockState()
	tt := ui.NewTester(a.view, 1000, 1400)
	a.showClient("dev")
	a.catalog.cl.d.willTopic = "lwt"
	tt.Frame()
	if err := tt.Click(msgGroupSet("遗嘱")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Will Delay") {
		t.Errorf("点一次没看到遗嘱的设置: %q", tt.Texts())
	}
}

// twoRoleCfg is clientCfg with a second client 运维 in the same environment.
func twoRoleCfg() *config.Config {
	cfg := clientCfg()
	cfg.Clients[0].Role = "设备"
	cfg.Clients = append(cfg.Clients, config.Client{ID: "ops", Name: "运维号", Protocol: "5", Role: "运维", Endpoints: []string{"ep-us"}})
	cfg.Environments[0].Clients = []string{"dev", "ops"}
	return cfg
}

func TestClientFormSavesRole(t *testing.T) {
	a := catalogApp(t, clientCfg())
	a.openClient("dev")
	a.catalog.cl.role = " 设备 "
	if !a.catalog.cl.changed() {
		t.Error("改了角色应算未保存的修改")
	}
	if !a.saveClient() {
		t.Fatalf("保存失败: %s", a.catalog.cl.err)
	}
	if cl, _ := a.lib.Cfg.Client("dev"); cl.Role != "设备" {
		t.Errorf("Role = %q, want 设备", cl.Role)
	}
	if e := a.catalog.cl; e.role != "设备" || e.changed() {
		t.Errorf("存好的表单 role = %q, changed = %v", e.role, e.changed())
	}
	a.openClient("dev")
	if e := a.catalog.cl; e.role != "设备" || e.changed() {
		t.Errorf("重新打开 role = %q, changed = %v", e.role, e.changed())
	}
}

func TestClientFormDuplicateRoleRejected(t *testing.T) {
	a := catalogApp(t, twoRoleCfg())
	a.openClient("ops")
	a.catalog.cl.role = "设备"
	if a.saveClient() {
		t.Fatal("同一环境里角色重复不该存得上")
	}
	if !strings.Contains(a.catalog.cl.err, "同一环境里角色不能重复") {
		t.Errorf("err = %q", a.catalog.cl.err)
	}
	if cl, _ := a.lib.Cfg.Client("ops"); cl.Role != "运维" {
		t.Errorf("没存上，配置却变成了 %q", cl.Role)
	}
}

func TestClientFormOffersExistingRoles(t *testing.T) {
	a := catalogApp(t, twoRoleCfg())
	a.catalog.tab = catClients
	a.openClient("dev")
	tt := catalogTester(a)
	tt.Frame()
	if err := tt.Click(msgPickRole()); err != nil {
		t.Fatalf("%v; %q", err, tt.Texts())
	}
	tt.Frame()
	if !tt.HasText("设备") || !tt.HasText("运维") {
		t.Fatalf("应列出已有的两个角色: %q", tt.Texts())
	}
	if err := tt.Click("运维"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.catalog.cl.role != "运维" {
		t.Errorf("role = %q, want 运维", a.catalog.cl.role)
	}
}

func TestClientFormWithoutRolesHasNoPicker(t *testing.T) {
	a := catalogApp(t, clientCfg())
	a.catalog.tab = catClients
	a.openClient("dev")
	tt := catalogTester(a)
	tt.Frame()
	if _, ok := tt.Find(msgPickRole()); ok || !tt.HasText(msgClientRole()) {
		t.Errorf("没有角色可选时只有输入框: %q", tt.Texts())
	}
}

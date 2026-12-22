package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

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
		Environments: []config.Environment{{ID: "e1", Name: "美国开发", Endpoint: "ep-us", Client: "dev"}},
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
	data, err := os.ReadFile(filepath.Join(a.lib.Dir, config.ClientsFile))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "enc:v1:") || strings.Contains(string(data), "s3cret") {
		t.Errorf("clients.yaml = %s", data)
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

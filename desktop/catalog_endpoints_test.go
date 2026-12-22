package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/creds"
)

// catalogApp is the app on the 连接信息 page over cfg, saving to a fresh
// directory.
func catalogApp(t *testing.T, cfg *config.Config) *app {
	t.Helper()
	return &app{section: "catalog", lib: &Library{Dir: t.TempDir(), Cfg: cfg,
		Passwords: creds.ClientPasswords{Key: testMasterKey}}}
}

// catalogTester draws the page as the window does: the section list on the
// left, the page on the right.
func catalogTester(a *app) *ui.Tester {
	return ui.NewTester(func(c *ui.Context) {
		a.tok = nil
		ui.Row(c).Fill().Children(func() {
			ui.Column(c).Width(260).FillHeight().Children(func() { a.sectionList(c) })
			ui.Column(c).Grow(1).FillHeight().Children(func() { a.main(c) })
		})
		a.deleteAskDialog(c)
	}, 1200, 900)
}

func taggedCfg() *config.Config {
	return &config.Config{Endpoints: []config.Endpoint{
		{ID: "ep-1", Name: "美国一", Host: "a", Port: 1883, Tags: config.Tags{"region": "us", "stage": "prod"}},
		{ID: "ep-2", Name: "美国二", Host: "b", Port: 1883, Tags: config.Tags{"region": "us"}},
		{ID: "ep-3", Name: "无标签", Host: "c", Port: 1883},
	}}
}

func TestCatalogGroupsByTag(t *testing.T) {
	a := catalogApp(t, taggedCfg())
	tt := catalogTester(a)
	tt.Frame()
	for _, want := range []string{"us (2)", "未打此 tag (1)", "美国一", "无标签"} {
		if !tt.HasText(want) {
			t.Errorf("没有 %q；看到 %q", want, tt.Texts())
		}
	}
}

func TestCatalogSwitchGroupKey(t *testing.T) {
	a := catalogApp(t, taggedCfg())
	tt := catalogTester(a)
	tt.Frame()
	if err := tt.Click("按 region 分组"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("stage"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("prod (1)") || !tt.HasText("未打此 tag (2)") {
		t.Errorf("按 stage 分组后看到 %q", tt.Texts())
	}
}

func TestEndpointDeleteBlockedWhenUsed(t *testing.T) {
	cfg := taggedCfg()
	cfg.Environments = []config.Environment{{ID: "e1", Name: "美国生产", Endpoint: "ep-1"}}
	a := catalogApp(t, cfg)
	a.openEndpoint("ep-1")
	tt := catalogTester(a)
	tt.Frame()
	tt.Frame()
	if !tt.HasText("美国生产") {
		t.Errorf("「被谁使用」里应列出环境：%q", tt.Texts())
	}
	_ = tt.Click(msgDeleteEndpoint())
	tt.Frame()
	if a.delAsk.open {
		t.Error("被使用的接入点不该能删")
	}
	if _, ok := a.lib.Cfg.Endpoint("ep-1"); !ok {
		t.Error("接入点被删了")
	}
}

func TestEndpointSaveWritesFile(t *testing.T) {
	a := catalogApp(t, &config.Config{})
	a.newEndpoint(nil)
	a.catalog.ep.name = "欧洲"
	a.catalog.ep.d.host = "eu.example.com"
	a.catalog.ep.tags = []tagRow{{key: "region", value: "eu"}}
	if !a.saveEndpoint() {
		t.Fatalf("保存失败: %s", a.catalog.ep.err)
	}
	data, err := os.ReadFile(filepath.Join(a.lib.Dir, config.EndpointsFile))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "eu.example.com") || !strings.Contains(string(data), "region: eu") {
		t.Errorf("endpoints.yaml = %s", data)
	}
	if len(a.lib.Cfg.Endpoints) != 1 || a.catalog.sel != a.lib.Cfg.Endpoints[0].ID {
		t.Errorf("保存后应选中新接入点: sel %q cfg %+v", a.catalog.sel, a.lib.Cfg.Endpoints)
	}
}

func TestEndpointTagEditorRejectsBadKey(t *testing.T) {
	a := catalogApp(t, &config.Config{})
	a.newEndpoint(nil)
	a.catalog.ep.name = "欧洲"
	a.catalog.ep.d.host = "eu.example.com"
	a.catalog.ep.tags = []tagRow{{key: "Bad Key", value: "eu"}}
	if a.saveEndpoint() {
		t.Fatal("坏的 tag 键不该能存")
	}
	if !strings.Contains(a.catalog.ep.err, "Bad Key") {
		t.Errorf("错误 = %q，应点名那个键", a.catalog.ep.err)
	}
	if _, err := os.Stat(filepath.Join(a.lib.Dir, config.EndpointsFile)); err == nil {
		t.Error("存失败却写了文件")
	}
}

// 在某个分组上点 +：新接入点带上这个分组的 tag。
func TestNewEndpointInGroupTakesItsTag(t *testing.T) {
	a := catalogApp(t, taggedCfg())
	a.newEndpoint(&config.TagCount{Value: "us"})
	if len(a.catalog.ep.tags) != 1 || a.catalog.ep.tags[0] != (tagRow{"region", "us"}) {
		t.Errorf("tags = %+v", a.catalog.ep.tags)
	}
}

// 参数集或工作台文件读不出来时，看不见它们的引用：删接入点、删客户端、缩
// 允许名单都可能留下悬空引用，一律不做，说明原因（review I3）。
func TestDeleteRefusedWhenRefsUnknown(t *testing.T) {
	a := catalogApp(t, taggedCfg())
	a.lib.WorkbenchErr = errors.New("workbench.yaml 坏了")
	a.deleteEndpoint("ep-3")
	if _, ok := a.lib.Cfg.Endpoint("ep-3"); !ok {
		t.Error("引用看不全时不该删接入点")
	}
	if !strings.Contains(a.catalog.ep.err, "workbench.yaml 坏了") {
		t.Errorf("应说明原因: %q", a.catalog.ep.err)
	}
}

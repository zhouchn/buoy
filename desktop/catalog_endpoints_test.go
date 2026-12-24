package main

import (
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/creds"
)

// catalogApp is the app on the 客户端 page over cfg, saving to a fresh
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

// 被别处用着的删不掉；展开的表单里写着改动还会影响谁，正看着的客户端不算。
func TestEndpointDeleteBlockedWhenUsed(t *testing.T) {
	cfg := listCfg()
	cfg.Environments = []config.Environment{{ID: "e1", Name: "美国生产", Endpoint: "ep-1", Clients: []string{"us"}}}
	a := catalogApp(t, cfg)
	a.openClient("us")
	a.openEndpoint("ep-1")
	tt := catalogTester(a)
	tt.Frame()
	tt.Frame()
	if !tt.HasText(msgEndpointShared()) || !tt.HasText("环境 · 美国生产") || !tt.HasText("客户端 · 运维后台") || tt.HasText("客户端 · 固件") {
		t.Errorf("应列出别的使用者：%q", tt.Texts())
	}
	shoot(t, tt, "catalog-endpoint-shared")
	if err := tt.Click(msgDeleteEndpoint()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.delAsk.open {
		t.Error("被使用的接入点不该能删")
	}
	if _, ok := a.lib.Cfg.Endpoint("ep-1"); !ok {
		t.Error("接入点被删了")
	}
}

// clicker clicks what is named and draws a frame.
func clicker(t *testing.T, tt *ui.Tester) func(string) {
	return func(name string) {
		t.Helper()
		if err := tt.Click(name); err != nil {
			t.Fatalf("%v: %q", err, tt.Texts())
		}
		tt.Frame()
	}
}

// 卡片只列选了的；下拉里是全部，连着勾几个菜单都不关，也能取消。
func TestEndpointCardListsAllowedOnly(t *testing.T) {
	a := catalogApp(t, listCfg())
	a.openClient("us") // 允许 ep-1、ep-3
	tt := catalogTester(a)
	tt.Frame()
	click := clicker(t, tt)
	if !tt.HasText("美国一") || !tt.HasText("无标签") || tt.HasText("美国二") || tt.HasText("欧洲一") {
		t.Errorf("应只列允许的: %q", tt.Texts())
	}
	if !tt.HasText(msgPicked(2, 4)) {
		t.Errorf("应写选了几个: %q", tt.Texts())
	}
	shoot(t, tt, "catalog-allowed")
	click(msgPickEndpoints())
	click("美国二")
	shoot(t, tt, "catalog-adding")
	click("欧洲一") // 菜单还开着才点得到
	if al := a.catalog.cl.allowed; !al["ep-2"] || !al["ep-4"] || !tt.HasText(msgPicked(4, 4)) {
		t.Errorf("连着选两个: %v %q", al, tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if tt.HasText(msgNewEndpoint()) {
		t.Error("Esc 应收起菜单")
	}
	click(msgDisallowEndpointOf("美国二"))
	click(msgDisallowEndpointOf("欧洲一"))
	if tt.HasText("美国二") || a.catalogDirty() {
		t.Errorf("移除后应回到原样: dirty=%v %q", a.catalogDirty(), tt.Texts())
	}
}

// 新客户端一个都没选：说清楚至少要选一个，选了就能存。
func TestNewClientOffersEndpoints(t *testing.T) {
	a := catalogApp(t, listCfg())
	a.newClient()
	tt := catalogTester(a)
	tt.Frame()
	if !tt.HasText(msgNoAllowedEndpoints()) {
		t.Errorf("应说要选一个: %q", tt.Texts())
	}
	shoot(t, tt, "catalog-new-client")
	click := clicker(t, tt)
	click(msgPickEndpoints())
	click("美国一")
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	click(msgSaveClient())
	if a.catalog.cl.of == "" || tt.HasText(msgNoAllowedEndpoints()) {
		t.Errorf("存好后: err=%q %q", a.catalog.cl.err, tt.Texts())
	}
}

// 新建在菜单最后一项：点了收起菜单、打开表单；存好就选上了。
func TestNewEndpointFromPicker(t *testing.T) {
	a := catalogApp(t, clientCfg())
	a.openClient("dev")
	tt := catalogTester(a)
	tt.SetSize(1200, 1600)
	tt.Frame()
	click := clicker(t, tt)
	click(msgPickEndpoints())
	click(msgNewEndpoint())
	if !a.catalog.ep.open || !tt.HasText(msgSaveEndpoint()) || a.dropdownState.Owner() != "" {
		t.Fatalf("新建表单没打开或菜单没收: %q", tt.Texts())
	}
	a.catalog.ep.name, a.catalog.ep.d.host = "新的", "new"
	click(msgSaveEndpoint())
	if tt.HasText(msgSaveEndpoint()) || !tt.HasText("新的") {
		t.Errorf("存好后应在已选里: err=%q %q", a.catalog.ep.err, tt.Texts())
	}
}

// 从别处跳来改一个没选的：临时列出来并写明没选；取消就不再列。
func TestEditingUnpickedEndpointShowsIt(t *testing.T) {
	a := catalogApp(t, listCfg())
	a.openClient("us")
	a.openEndpoint("ep-4")
	tt := catalogTester(a)
	tt.SetSize(1200, 1600)
	tt.Frame()
	if !tt.HasText("欧洲一") || !tt.HasText(msgNotPicked()) || !tt.HasText(msgPicked(2, 4)) {
		t.Errorf("应列出并写明没选: %q", tt.Texts())
	}
	shoot(t, tt, "catalog-unpicked")
	clicker(t, tt)(msgCancel())
	if tt.HasText("欧洲一") {
		t.Errorf("取消后还列着: %q", tt.Texts())
	}
}

// 移除正在改的接入点：表单和内容还在，写明没选。
func TestDisallowKeepsOpenForm(t *testing.T) {
	a := catalogApp(t, listCfg())
	a.openClient("us")
	a.openEndpoint("ep-1")
	tt := catalogTester(a)
	tt.SetSize(1200, 1600)
	tt.Frame()
	a.catalog.ep.name = "改了没存"
	clicker(t, tt)(msgDisallowEndpointOf("美国一"))
	if !tt.HasText(msgSaveEndpoint()) || !tt.HasText(msgNotPicked()) || a.catalog.ep.name != "改了没存" {
		t.Errorf("表单不见了: %q", tt.Texts())
	}
}

// 没人用的接入点在任何客户端里都找得到，能删；刚选用还没存的一起去掉。
func TestUnusedEndpointFoundAndDeleted(t *testing.T) {
	cfg := listCfg()
	cfg.Endpoints = append(cfg.Endpoints, config.Endpoint{ID: "ep-x", Name: "没人用", Host: "x", Port: 1883})
	a := catalogApp(t, cfg)
	a.openClient("us")
	tt := catalogTester(a)
	tt.Frame()
	click := clicker(t, tt)
	click(msgPickEndpoints())
	click("没人用")
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	click(msgEditEndpointOf("没人用"))
	if tt.HasText(msgEndpointShared()) {
		t.Error("没别人用，不该说共用")
	}
	click(msgDeleteEndpoint())
	if !a.delAsk.open {
		t.Fatal("没人用的应能删")
	}
	a.delAsk.yes()
	tt.Frame()
	if _, ok := a.lib.Cfg.Endpoint("ep-x"); ok || a.catalog.ep.open || a.catalogDirty() {
		t.Errorf("没删干净: open=%v dirty=%v", a.catalog.ep.open, a.catalogDirty())
	}
}

// 接入点多了菜单才有搜索框，只筛菜单；关了再开从头来。
func TestEndpointPickerSearch(t *testing.T) {
	cfg := listCfg()
	for i := range searchOver {
		cfg.Endpoints = append(cfg.Endpoints, config.Endpoint{ID: "x" + itoa(i), Name: "备用" + itoa(i), Host: "x", Port: 1883})
	}
	a := catalogApp(t, cfg)
	a.openClient("none") // 允许 ep-3
	tt := catalogTester(a)
	tt.Frame()
	click := clicker(t, tt)
	click(msgPickEndpoints())
	shoot(t, tt, "catalog-search")
	tt.Type("EU") // 打开就能打字
	tt.Frame()
	for name, want := range map[string]bool{"无标签": true, "欧洲一": true, "美国一": false, "备用0": false, msgNewEndpoint(): true} {
		if tt.HasText(name) != want {
			t.Errorf("搜 EU：%s 显示 = %v", name, !want)
		}
	}
	tt.Type("没有这个")
	tt.Frame()
	if !tt.HasText(msgNoEndpointMatch()) || !tt.HasText(msgNewEndpoint()) {
		t.Errorf("一个都没有时要说: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	click(msgPickEndpoints())
	if !tt.HasText("备用0") {
		t.Errorf("再打开应没有筛选: %q", tt.Texts())
	}
}

// 换到别的接入点之后，前一个还没回来的巡检结果不能写到这一个上。
func TestLateProbeResultDropped(t *testing.T) {
	a := catalogApp(t, listCfg())
	a.openClient("us")
	a.openEndpoint("ep-1")
	ch := make(chan string, 1)
	a.catalog.probe, a.catalog.probeCh = msgProbing(), ch
	a.openEndpoint("ep-2")
	ch <- "ep-1 连不上"
	a.drainProbe()
	if a.catalog.probe != "" {
		t.Errorf("ep-2 上写着 %q", a.catalog.probe)
	}
}

// 巡检先用正看着的客户端；它不允许时用第一个允许的，没有就匿名。
func TestProbeClientPrefersTheOneShown(t *testing.T) {
	cfg := listCfg()
	for _, x := range []struct{ prefer, ep, want string }{
		{"us", "ep-1", "us"}, {"none", "ep-1", "both"}, {"", "ep-4", "both"},
	} {
		if cl := probeClient(cfg, x.prefer, x.ep); cl == nil || cl.ID != x.want {
			t.Errorf("%+v: got %+v", x, cl)
		}
	}
	cfg.Clients = nil
	if cl := probeClient(cfg, "us", "ep-1"); cl != nil {
		t.Errorf("没有客户端时应匿名: %+v", cl)
	}
}

func TestEndpointSaveWritesFile(t *testing.T) {
	a := catalogApp(t, &config.Config{})
	a.newEndpoint()
	a.catalog.ep.name = "欧洲"
	a.catalog.ep.d.host = "eu.example.com"
	a.catalog.ep.tags = []tagRow{{key: "region", value: "eu"}}
	if !a.saveEndpoint() {
		t.Fatalf("保存失败: %s", a.catalog.ep.err)
	}
	data, err := os.ReadFile(filepath.Join(a.lib.Dir, config.ConfigFile))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "eu.example.com") || !strings.Contains(string(data), "region: eu") {
		t.Errorf("buoy.yaml = %s", data)
	}
	if len(a.lib.Cfg.Endpoints) != 1 || a.catalog.ep.open {
		t.Errorf("存好应收起: open %v cfg %+v", a.catalog.ep.open, a.lib.Cfg.Endpoints)
	}
}

func TestEndpointTagEditorRejectsBadKey(t *testing.T) {
	a := catalogApp(t, &config.Config{})
	a.newEndpoint()
	a.catalog.ep.name = "欧洲"
	a.catalog.ep.d.host = "eu.example.com"
	a.catalog.ep.tags = []tagRow{{key: "Bad Key", value: "eu"}}
	if a.saveEndpoint() {
		t.Fatal("坏的 tag 键不该能存")
	}
	if !strings.Contains(a.catalog.ep.err, "Bad Key") {
		t.Errorf("错误 = %q，应点名那个键", a.catalog.ep.err)
	}
	if _, err := os.Stat(filepath.Join(a.lib.Dir, config.ConfigFile)); err == nil {
		t.Error("存失败却写了文件")
	}
}

// 工作台文件读不出来时，看不见它的引用：删接入点、删客户端、缩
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

// 名字、地址再长，也不能把「编辑」挤出去：只有这里能改接入点。
func TestLongEndpointNameKeepsEdit(t *testing.T) {
	cfg := listCfg()
	name := strings.Repeat("特别长的名字", 8)
	cfg.Endpoints[1].Name, cfg.Endpoints[1].Host = name, "a-very-long-broker-hostname.us-west-2.example.com"
	a := catalogApp(t, cfg)
	a.openClient("both")
	tt := catalogTester(a)
	tt.SetSize(800, 900)
	tt.Frame()
	long, ok := tt.Find(msgEditEndpointOf(name))
	short, ok2 := tt.Find(msgEditEndpointOf("美国一"))
	if !ok || !ok2 || math.Abs(float64(long.X-short.X)) > 0.5 {
		t.Errorf("「编辑」被挤走: 长名字 %+v，短名字 %+v", long, short)
	}
	if b, ok := tt.Find(msgDisallowEndpointOf(name)); !ok || b.X+b.W > 800 {
		t.Errorf("「移除」被挤出画面: %+v", b)
	}
	shoot(t, tt, "catalog-long-name")
}

// 接入点的下拉和同一页的输入框一样宽，不独自铺满卡片。
func TestEndpointPickerAlignsWithFields(t *testing.T) {
	a := catalogApp(t, listCfg())
	a.openClient("us")
	tt := catalogTester(a)
	tt.Frame()
	if pick, ok := tt.Find(msgPickEndpoints()); !ok || pick.W != connFieldW {
		t.Errorf("下拉宽 %v，输入框宽 %v", pick.W, connFieldW)
	}
	shoot(t, tt, "catalog-picker-width")
	clicker(t, tt)(msgPickEndpoints())
	shoot(t, tt, "catalog-picker-open")
}

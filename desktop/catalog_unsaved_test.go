package main

import (
	"testing"

	"github.com/morn/buoy/core/config"
)

// 接入点改了没存就展开另一个：先问；取消留在原处、内容还在，放弃才换过去。
func TestSwitchingEndpointAsksAboutEdits(t *testing.T) {
	a := catalogApp(t, listCfg())
	a.openClient("us")
	a.openEndpoint("ep-1")
	tt := catalogTester(a)
	tt.SetSize(1200, 1600)
	tt.Frame()
	click := func(name string) {
		t.Helper()
		if err := tt.Click(name); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	a.catalog.ep.name = "改了没存"
	for _, other := range []string{msgEditEndpointOf("无标签"), msgNewEndpoint(), "运维后台"} {
		if other == msgNewEndpoint() {
			click(msgPickEndpoints())
		}
		click(other)
		if !a.delAsk.open || a.catalog.selClient != "us" || a.catalog.ep.of != "ep-1" || a.catalog.ep.name != "改了没存" {
			t.Fatalf("点 %s 没问就换了: ask=%v ep=%+v", other, a.delAsk.open, a.catalog.ep)
		}
		a.delAsk = deleteAsk{}
		tt.Frame()
	}
	click(msgEditEndpointOf("无标签"))
	a.delAsk.yes()
	tt.Frame()
	if a.catalog.ep.of != "ep-3" || a.catalog.ep.changed() {
		t.Errorf("放弃后没换过去: of=%q", a.catalog.ep.of)
	}
}

// 客户端同理。
func TestSwitchingClientAsksAboutEdits(t *testing.T) {
	cfg := clientCfg()
	cfg.Clients = append(cfg.Clients, config.Client{ID: "qa", Name: "测试员", Protocol: "5", Endpoints: []string{"ep-us"}})
	a := catalogApp(t, cfg)
	a.openClient("dev")
	tt := catalogTester(a)
	tt.Frame()
	a.catalog.cl.pw = "new-secret"
	if err := tt.Click("测试员"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.delAsk.open || a.catalog.selClient != "dev" || a.catalog.cl.pw != "new-secret" {
		t.Errorf("没问就换了: ask=%v sel=%q", a.delAsk.open, a.catalog.selClient)
	}
}

// 只是打开、画出来、改回原值、刚存过，都不算有修改：不该多问一句。
func TestUntouchedFormsAreNotDirty(t *testing.T) {
	a := catalogApp(t, clientCfg())
	tt := catalogTester(a)
	for _, open := range []func(){
		func() { a.openEndpoint("ep-us") },
		a.newEndpoint,
		func() { a.openClient("dev") },
		a.newClient,
	} {
		open()
		tt.Frame()
		tt.Frame()
		if a.catalogDirty() {
			t.Errorf("没动过却算改了: ep=%+v cl=%+v", a.catalog.ep, a.catalog.cl)
		}
	}
	a.openClient("dev")
	a.catalog.cl.allowed["ep-eu"] = false
	if !a.catalogDirty() {
		t.Error("去掉一个允许的接入点应算修改")
	}
	a.catalog.cl.allowed["ep-eu"] = true
	if a.catalogDirty() {
		t.Error("改回原值不算修改")
	}
	a.catalog.cl.pw = "x"
	a.catalog.cl.tags = append(a.catalog.cl.tags, tagRow{"biz", "a"})
	if !a.saveClient() || a.catalogDirty() {
		t.Errorf("存过了还算有修改: %q", a.catalog.cl.err)
	}
	a.catalog.cl.tags[0].value = "b"
	if !a.catalogDirty() {
		t.Error("存过之后再改标签应算修改")
	}
}

// 从别处点「编辑原接入点」：正在改的就是它，回去接着改；是别的，先问。
func TestShowEndpointKeepsEdits(t *testing.T) {
	a := catalogApp(t, listCfg())
	a.openClient("us")
	a.openEndpoint("ep-1")
	a.catalog.ep.name = "改了没存"
	a.section = "connect"
	a.showEndpoint("ep-1")
	if a.delAsk.open || a.section != "catalog" || a.catalog.ep.name != "改了没存" {
		t.Errorf("回到同一个却丢了修改: ask=%v name=%q", a.delAsk.open, a.catalog.ep.name)
	}
	a.section = "connect"
	a.showEndpoint("ep-2")
	if !a.delAsk.open || a.section != "connect" || a.catalog.ep.of != "ep-1" {
		t.Errorf("没问就换了: ask=%v section=%q of=%q", a.delAsk.open, a.section, a.catalog.ep.of)
	}
}

// 跳到接入点时落在哪个客户端：正看着的允许它就不换，连没存的修改也留着；不然
// 换到第一个允许的；谁都不允许就留在原处；一个客户端都没有就开新的。
func TestShowEndpointPicksClient(t *testing.T) {
	cfg := listCfg()
	cfg.Endpoints = append(cfg.Endpoints, config.Endpoint{ID: "ep-x", Name: "没人用", Host: "x", Port: 1883})
	for _, x := range []struct{ from, ep, want string }{
		{"us", "ep-1", "us"}, {"us", "ep-4", "both"}, {"us", "ep-x", "us"}, {"", "ep-3", "none"}, {"", "ep-x", "both"},
	} {
		a := catalogApp(t, cfg)
		a.section = "reports"
		if x.from != "" {
			a.openClient(x.from)
			if x.want == x.from {
				a.catalog.cl.name = "改了没存"
			}
		}
		a.showEndpoint(x.ep)
		if a.delAsk.open || a.section != "catalog" || a.catalog.selClient != x.want || a.catalog.ep.of != x.ep {
			t.Errorf("%+v: ask=%v 客户端 %q 接入点 %q", x, a.delAsk.open, a.catalog.selClient, a.catalog.ep.of)
		}
		if x.from == x.want && a.catalog.cl.name != "改了没存" {
			t.Errorf("%+v: 客户端没存的修改丢了", x)
		}
		catalogTester(a).Frame()
		if a.catalog.ep.of != x.ep {
			t.Errorf("%+v: 画一帧后接入点表单没了", x)
		}
	}
	a := catalogApp(t, taggedCfg())
	a.showEndpoint("ep-1")
	if !a.catalog.cl.open || a.catalog.cl.of != "" || a.catalog.ep.of != "ep-1" {
		t.Errorf("没有客户端时: %+v", a.catalog)
	}
}

// 跳过来的接入点要滚进画面里，不是藏在长表单底下。
func TestShowEndpointScrollsIntoView(t *testing.T) {
	a := catalogApp(t, listCfg())
	tt := catalogTester(a)
	tt.SetSize(1000, 420)
	a.showEndpoint("ep-1")
	tt.Frame()
	tt.Frame()
	shoot(t, tt, "catalog-reveal")
	b, ok := tt.Find(msgSaveEndpoint())
	if !ok {
		t.Fatalf("没有接入点表单: %q", tt.Texts())
	}
	if y := b.Y; y < 0 || y > 420 {
		t.Errorf("保存按钮在 y=%v，画面外", y)
	}
}

// ⌘R：有没存的修改先问；重新载入后还是原来的分页、条目和分组方式。
func TestReloadAsksAndKeepsPlace(t *testing.T) {
	a := wbPwApp(t)
	t.Setenv("BUOY_DATA_DIR", a.lib.Dir)
	id := a.lib.Cfg.Clients[1].ID
	a.section = "catalog"
	a.showClient(id)
	a.catalog.groupKey, a.catalog.flat = "stage", true
	a.catalog.cl.name = "改了没存"
	a.requestReload()
	if !a.delAsk.open || a.catalog.cl.name != "改了没存" {
		t.Fatal("没问就重新载入了")
	}
	a.delAsk.yes()
	if a.catalog.selClient != id || a.catalog.groupKey != "stage" || !a.catalog.flat {
		t.Errorf("重新载入后换了地方: %+v", a.catalog)
	}
	if a.catalogDirty() {
		t.Error("放弃的修改还在")
	}
}

// 客户端表单开着时，工作台保存连接放宽了它的允许名单：表单跟着变，再存不会
// 报错，也不会把刚允许的接入点去掉；没存的修改留着。
func TestClientFormTakesAllowListGrowth(t *testing.T) {
	for _, edited := range []bool{false, true} {
		a := wbApp(t, wbCfg())
		a.section = "catalog"
		a.openClient("us-only")
		if edited {
			a.catalog.cl.name = "改了名"
		}
		a.section = "connect"
		s := a.conn.cur()
		a.pickClient(s, "us-only")
		a.typeEndpoint(s)
		typeAddr(a, s, "eu.example", "1883")
		a.saveConn()
		a.saveConn()
		if cl, _ := a.lib.Cfg.Client("us-only"); !cl.Allows("ep-eu") {
			t.Fatalf("前置条件：工作台应放宽名单: %q", s.formErr)
		}
		a.section = "catalog"
		catalogTester(a).Frame()
		if !a.catalog.cl.allowed["ep-eu"] || a.catalogDirty() != edited {
			t.Errorf("edited=%v: allowed=%v dirty=%v", edited, a.catalog.cl.allowed, a.catalogDirty())
		}
		if !a.saveClient() {
			t.Errorf("edited=%v: 存不了: %q", edited, a.catalog.cl.err)
		}
		cl, _ := a.lib.Cfg.Client("us-only")
		if !cl.Allows("ep-eu") || (edited && cl.Name != "改了名") {
			t.Errorf("edited=%v: 存下的不对: %+v", edited, cl)
		}
	}
}

// 使用者自己去掉的接入点不会被补回来。
func TestClientFormKeepsRemovedEndpoint(t *testing.T) {
	a := catalogApp(t, clientCfg())
	a.openClient("dev")
	a.catalog.cl.allowed["ep-eu"] = false
	catalogTester(a).Frame()
	if a.catalog.cl.allowed["ep-eu"] || !a.catalogDirty() {
		t.Error("去掉的接入点又回来了")
	}
}

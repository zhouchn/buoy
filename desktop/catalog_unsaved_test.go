package main

import (
	"testing"

	"github.com/morn/buoy/core/config"
)

// 接入点改了没存就点别的：先问；取消留在原处、内容还在，放弃才换过去。
func TestSwitchingEndpointAsksAboutEdits(t *testing.T) {
	a := catalogApp(t, taggedCfg())
	a.openEndpoint("ep-1")
	tt := catalogTester(a)
	tt.Frame()
	click := func(name string) {
		t.Helper()
		if err := tt.Click(name); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	a.catalog.ep.name = "改了没存"
	click("美国二")
	if !a.delAsk.open || a.catalog.sel != "ep-1" || a.catalog.ep.name != "改了没存" {
		t.Fatalf("没问就换了: ask=%v sel=%q name=%q", a.delAsk.open, a.catalog.sel, a.catalog.ep.name)
	}
	click("取消")
	if a.catalog.ep.of != "ep-1" || a.catalog.ep.name != "改了没存" {
		t.Fatalf("取消后内容没了: %q %q", a.catalog.ep.of, a.catalog.ep.name)
	}
	click("美国二")
	// 页面上也有一个「放弃修改」，按文字找到的是它：隔着确认框点不到。
	click(msgDiscard())
	if !a.delAsk.open || a.catalog.ep.name != "改了没存" {
		t.Fatalf("隔着确认框点到了页面: ask=%v name=%q", a.delAsk.open, a.catalog.ep.name)
	}
	a.delAsk.yes()
	tt.Frame()
	if a.catalog.sel != "ep-2" || a.catalog.ep.of != "ep-2" {
		t.Errorf("放弃后没换过去: sel=%q of=%q", a.catalog.sel, a.catalog.ep.of)
	}
}

// 客户端同理。
func TestSwitchingClientAsksAboutEdits(t *testing.T) {
	cfg := clientCfg()
	cfg.Clients = append(cfg.Clients, config.Client{ID: "qa", Name: "测试员", Protocol: "5", Endpoints: []string{"ep-us"}})
	a := catalogApp(t, cfg)
	a.catalog.tab = catClients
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
		func() { a.catalog.tab = catEndpoints; a.openEndpoint("ep-us") },
		func() { a.newEndpoint(nil) },
		func() { a.catalog.tab = catClients; a.openClient("dev") },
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
	a := catalogApp(t, taggedCfg())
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

// 在客户端表单里新建接入点，不碰接入点页上改到一半的内容。
func TestInlineNewEndpointKeepsEndpointForm(t *testing.T) {
	a := catalogApp(t, clientCfg())
	a.openEndpoint("ep-us")
	a.catalog.ep.name = "改了没存"
	a.openClient("dev")
	a.clientNewEndpoint()
	if a.catalog.ep.name != "改了没存" || !a.catalog.cl.newEP.open {
		t.Errorf("接入点页的修改没了: %+v", a.catalog.ep)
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
	if a.catalog.tab != catClients || a.catalog.selClient != id || a.catalog.groupKey != "stage" || !a.catalog.flat {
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
		a.section, a.catalog.tab = "catalog", catClients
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
	a.catalog.tab = catClients
	a.openClient("dev")
	a.catalog.cl.allowed["ep-eu"] = false
	catalogTester(a).Frame()
	if a.catalog.cl.allowed["ep-eu"] || !a.catalogDirty() {
		t.Error("去掉的接入点又回来了")
	}
}

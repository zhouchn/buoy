package main

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/morn/buoy/core/config"
)

// 打开连接信息页就显示列表里的第一个；侧栏收着也一样。切到客户端同理。
func TestCatalogOpensOnTheFirstEntry(t *testing.T) {
	a := wbPwApp(t)
	a.mock = newMockState()
	a.section = "catalog"
	tt := ui.NewTester(a.view, 1000, 900)
	tt.Frame()
	first := a.endpointGroups()[0].eps[0].ID
	if !a.catalog.ep.open || a.catalog.sel != first || a.catalog.ep.of != first {
		t.Errorf("接入点: sel %q open %v, want %q", a.catalog.sel, a.catalog.ep.open, first)
	}
	a.catalog.tab = catClients
	tt.Frame()
	if want := a.lib.Cfg.Clients[0].ID; !a.catalog.cl.open || a.catalog.selClient != want {
		t.Errorf("客户端: sel %q open %v, want %q", a.catalog.selClient, a.catalog.cl.open, want)
	}
}

// 正在填的新条目不能被默认选中换掉；选过的表单没了（在客户端里新建接入点会清掉
// 它），回来还是原来那个，不是空白，也不是第一个。
func TestCatalogShowKeepsWhatIsBeingEdited(t *testing.T) {
	a := wbPwApp(t)
	a.mock = newMockState()
	a.section = "catalog"
	tt := ui.NewTester(a.view, 1000, 900)
	a.newEndpoint(nil)
	a.catalog.ep.name = "写到一半"
	tt.Frame()
	if a.catalog.ep.of != "" || a.catalog.ep.name != "写到一半" {
		t.Errorf("新条目被换掉了: %+v", a.catalog.ep)
	}
	last := a.lib.Cfg.Endpoints[len(a.lib.Cfg.Endpoints)-1].ID
	for _, id := range []string{a.lib.Cfg.Endpoints[0].ID, last} {
		a.openEndpoint(id)
		a.clientNewEndpoint()
		tt.Frame()
		if !a.catalog.ep.open || a.catalog.ep.of != id {
			t.Errorf("回来后显示 %q, want %q", a.catalog.ep.of, id)
		}
	}
}

// 一个都没有时，页面中间就有新建按钮；筛选不到时说清楚是筛选的缘故。
func TestCatalogEmptyOffersCreate(t *testing.T) {
	a := wbApp(t, &config.Config{})
	a.mock = newMockState()
	a.section = "catalog"
	tt := ui.NewTester(a.view, 1000, 900)
	tt.Frame()
	if !tt.HasText(msgNoEndpoints()) {
		t.Fatalf("没有空状态: %q", tt.Texts())
	}

	b := wbPwApp(t)
	b.mock = newMockState()
	b.section = "catalog"
	b.catalog.filter = "没有这个"
	tb := ui.NewTester(b.view, 1000, 900)
	tb.Frame()
	if !tb.HasText(msgNoEndpointMatch()) {
		t.Errorf("没说是筛选的缘故: %q", tb.Texts())
	}
}

// 接入点少时左栏没有筛选框，多了才出现。
func TestCatalogListStaysPlainUntilNeeded(t *testing.T) {
	cfg := &config.Config{Endpoints: []config.Endpoint{
		{ID: "e0", Name: "甲", Host: "a", Port: 1883, Tags: config.Tags{"region": "us"}},
		{ID: "e1", Name: "乙", Host: "b", Port: 1883},
	}}
	a := catalogApp(t, cfg)
	tt := catalogTester(a)
	tt.Frame()
	if _, ok := tt.Find(msgFilterHint()); ok {
		t.Error("两个接入点不需要筛选框")
	}
	for i := 2; i < searchOver; i++ {
		cfg.Endpoints = append(cfg.Endpoints, config.Endpoint{ID: "e" + itoa(i), Name: "丙" + itoa(i), Host: "c", Port: 1883,
			Tags: config.Tags{"stage": "prod"}})
	}
	tt.Frame()
	if a.showsFilter() {
		t.Errorf("%d 个还不用筛选", len(cfg.Endpoints))
	}
	cfg.Endpoints = append(cfg.Endpoints, config.Endpoint{ID: "last", Name: "丁", Host: "d", Port: 1883})
	tt.Frame()
	if _, ok := tt.Find(msgFilterHint()); !ok {
		t.Errorf("%d 个应有筛选框", len(cfg.Endpoints))
	}
}

// 直接输标签的值就能筛，不用记 key:value 的写法；没有匹配的组不留空标题，
// 组上的数是筛出来的数。
func TestCatalogFilterMatchesTagValues(t *testing.T) {
	a := catalogApp(t, taggedCfg())
	a.catalog.filter = "prod"
	tt := catalogTester(a)
	tt.Frame()
	if !tt.HasText("us (1)") || !tt.HasText("美国一") || tt.HasText("美国二") || tt.HasText("未分组 (1)") {
		t.Errorf("按 prod 筛选后看到 %q", tt.Texts())
	}
}

// 一个标签都没打时，不说「未分组」，就叫接入点。
func TestCatalogWithoutTagsIsOnePlainList(t *testing.T) {
	a := catalogApp(t, &config.Config{Endpoints: []config.Endpoint{{ID: "e", Name: "甲", Host: "a", Port: 1883}}})
	tt := catalogTester(a)
	tt.Frame()
	if tt.HasText("未分组 (1)") || !tt.HasText("甲") {
		t.Errorf("看到 %q", tt.Texts())
	}
	if _, ok := tt.Find(msgGroupingNow(msgNoGrouping())); ok {
		t.Error("没有标签可选，不该有分组图标")
	}
}

// 选「不分组」：全部排成一列，在这里新建的不带标签；再选标签又分回去。
func TestCatalogUngrouped(t *testing.T) {
	a := catalogApp(t, taggedCfg())
	tt := catalogTester(a)
	pick := func(icon, item string) {
		t.Helper()
		tt.Frame()
		if err := tt.Click(icon); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if !tt.HasText(msgGrouping()) {
			t.Error("菜单没写这是分组方式")
		}
		if err := tt.Click(item); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	pick(msgGroupingNow("region"), msgNoGrouping())
	if gs := a.endpointGroups(); len(gs) != 1 || len(gs[0].eps) != 3 || gs[0].tag != nil || tt.HasText("us (2)") {
		t.Errorf("没有排成一列: %+v; %q", gs, tt.Texts())
	}
	pick(msgGroupingNow(msgNoGrouping()), "stage")
	if !tt.HasText("prod (1)") {
		t.Errorf("没分回去: %q", tt.Texts())
	}
}

// 记下的分组标签已经没有接入点在用：回到默认的 region，不是一整列。
func TestCatalogGroupKeyGoneFallsBack(t *testing.T) {
	a := catalogApp(t, taggedCfg())
	a.applyPrefs(uiPrefs{EndpointGroupBy: "早就删了"})
	if a.groupKey() != "region" || !a.grouped() {
		t.Errorf("分组 = %q、分着组 %v，want region、true", a.groupKey(), a.grouped())
	}
}

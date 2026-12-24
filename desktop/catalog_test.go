package main

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/morn/buoy/core/config"
)

// listCfg is four clients over three endpoints: 只连美国的、两边都连的、只连没
// 标签的，各有各的角色或没有。
func listCfg() *config.Config {
	cfg := taggedCfg()
	cfg.Endpoints = append(cfg.Endpoints, config.Endpoint{ID: "ep-4", Name: "欧洲一", Host: "eu.example", Port: 8883, Tags: config.Tags{"region": "eu"}})
	cfg.Clients = []config.Client{
		{ID: "both", Name: "运维后台", Protocol: "5", Role: "运维", Endpoints: []string{"ep-1", "ep-2", "ep-4"}},
		{ID: "none", Name: "裸机", Protocol: "5", Endpoints: []string{"ep-3"}},
		{ID: "us", Name: "固件", Protocol: "5", Role: "设备", Endpoints: []string{"ep-1", "ep-3"}, Tags: config.Tags{"biz": "charging"}},
	}
	return cfg
}

// groupsOf is the client list as shown, group by group.
func groupsOf(a *app) map[string][]string {
	out := map[string][]string{}
	for _, g := range a.clientGroups() {
		for _, cl := range g.clients {
			out[g.value] = append(out[g.value], cl.ID)
		}
	}
	return out
}

// 打开客户端页就显示列表里的第一个客户端。
func TestCatalogOpensOnTheFirstEntry(t *testing.T) {
	a := wbPwApp(t)
	a.mock = newMockState()
	a.section = "catalog"
	tt := ui.NewTester(a.view, 1000, 900)
	tt.Frame()
	shoot(t, tt, "catalog-window")
	if want := a.clientGroups()[0].clients[0].ID; !a.catalog.cl.open || a.catalog.selClient != want {
		t.Errorf("sel %q open %v, want %q", a.catalog.selClient, a.catalog.cl.open, want)
	}
}

// 正在填的新客户端不能被默认选中换掉。
func TestCatalogShowKeepsWhatIsBeingEdited(t *testing.T) {
	a := catalogApp(t, listCfg())
	a.newClient()
	a.catalog.cl.name = "写到一半"
	catalogTester(a).Frame()
	if a.catalog.cl.of != "" || a.catalog.cl.name != "写到一半" {
		t.Errorf("新客户端被换掉了: %+v", a.catalog.cl)
	}
}

// 一个都没有时，页面中间就有新建按钮；筛选不到时说清楚是筛选的缘故，右边的
// 内容还在。
func TestCatalogEmptyOffersCreate(t *testing.T) {
	a := catalogApp(t, &config.Config{})
	tt := catalogTester(a)
	tt.Frame()
	if !tt.HasText(msgNoClients()) || tt.HasText(msgNoClientMatch()) {
		t.Fatalf("空状态不对: %q", tt.Texts())
	}

	b := catalogApp(t, listCfg())
	b.catalog.filter = "没有这个"
	tb := catalogTester(b)
	tb.Frame()
	if !tb.HasText(msgNoClientMatch()) || !b.catalog.cl.open {
		t.Errorf("没说是筛选的缘故，或右边空了: %q", tb.Texts())
	}
}

// 侧栏只列客户端：没有接入点的名字，也没有分页。
func TestCatalogSidebarListsOnlyClients(t *testing.T) {
	a := catalogApp(t, listCfg())
	tt := ui.NewTester(func(c *ui.Context) { a.tok = nil; a.catalogList(c) }, 260, 900)
	tt.Frame()
	for _, want := range []string{"按 region 分组", "us (1)", "eu、us (1)", "未分组 (1)", "固件", "运维后台", "裸机"} {
		if !tt.HasText(want) {
			t.Errorf("没有 %q: %q", want, tt.Texts())
		}
	}
	if tt.HasText("美国一") || tt.HasText("接入点") {
		t.Errorf("侧栏里还有接入点: %q", tt.Texts())
	}
}

func TestClientGroups(t *testing.T) {
	a := catalogApp(t, listCfg())
	for _, x := range []struct {
		key  string
		flat bool
		want []string // 组的顺序
	}{
		{"", false, []string{"eu、us", "us", ""}},
		{"stage", false, []string{"prod", ""}},
		{groupByRole, false, []string{"设备", "运维", ""}},
		{"早就删了", false, []string{"eu、us", "us", ""}}, // 回到默认的
		{"", true, []string{""}},
	} {
		a.catalog.groupKey, a.catalog.flat = x.key, x.flat
		var got []string
		n := 0
		for _, g := range a.clientGroups() {
			got = append(got, g.value)
			n += len(g.clients)
		}
		if !slices.Equal(got, x.want) || n != 3 {
			t.Errorf("%q flat=%v: 组 %q 共 %d 个，want %q 共 3 个", x.key, x.flat, got, n, x.want)
		}
	}
}

// 列表标题说的是怎么分组；右边的标题是正看着的客户端，存了才改。
func TestCatalogTitles(t *testing.T) {
	a := catalogApp(t, listCfg())
	for _, x := range []struct {
		key  string
		flat bool
		want string
	}{{"", false, "按 region 分组"}, {groupByRole, false, "按测试角色分组"}, {"", true, "全部客户端"}} {
		a.catalog.groupKey, a.catalog.flat = x.key, x.flat
		if got := a.listTitle(true); got != x.want {
			t.Errorf("%q flat=%v: %q, want %q", x.key, x.flat, got, x.want)
		}
	}
	a.catalog.selClient = "both"
	if got := a.pageTitle(); got != "运维后台" { // 页面还没画过
		t.Errorf("标题 = %q", got)
	}
	a.catalog.cl.name = "改了没存"
	if got := a.pageTitle(); got != "运维后台" {
		t.Errorf("没存就改了标题: %q", got)
	}
	a.newClient()
	if got := a.pageTitle(); got != msgNewClient() {
		t.Errorf("新客户端的标题 = %q", got)
	}
	if got := catalogApp(t, &config.Config{}).pageTitle(); got != "客户端" {
		t.Errorf("一个都没有时 = %q", got)
	}
}

// 从菜单里选分组方式，画面跟着变。
func TestCatalogPickGrouping(t *testing.T) {
	a := catalogApp(t, listCfg())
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
	if tt.HasText("us (1)") || !tt.HasText("固件") {
		t.Errorf("没有排成一列: %q", tt.Texts())
	}
	pick(msgGroupingNow(msgNoGrouping()), "stage")
	if !tt.HasText("prod (2)") {
		t.Errorf("没分回去: %q", tt.Texts())
	}
}

// 没有标签也没有角色：一列，不说「未分组」，也没有分组图标。
func TestCatalogWithoutTagsIsOnePlainList(t *testing.T) {
	a := catalogApp(t, clientCfg())
	tt := catalogTester(a)
	tt.Frame()
	if tt.HasText("未分组 (1)") || !tt.HasText("开发") {
		t.Errorf("看到 %q", tt.Texts())
	}
	if _, ok := tt.Find(msgGroupingNow(msgNoGrouping())); ok {
		t.Error("没得选，不该有分组图标")
	}
}

func TestClientFilter(t *testing.T) {
	a := catalogApp(t, listCfg())
	for f, want := range map[string][]string{
		"":               {"both", "none", "us"},
		"固件":             {"us"},
		"运维":             {"both"},
		"CHARG":          {"us"},
		"us":             {"both", "us"},
		"eu.example":     {"both"},
		"eu.example:888": {"both"},
		"无标签":            {"none", "us"},
		"region: eu":     {"both"},
		"biz:charging":   {"us"},
		"region:":        nil,
		"没有这个":           nil,
	} {
		a.catalog.filter = f
		var got []string
		for _, cl := range a.lib.Cfg.Clients {
			if a.clientMatches(cl) {
				got = append(got, cl.ID)
			}
		}
		if !slices.Equal(got, want) {
			t.Errorf("筛选 %q = %q, want %q", f, got, want)
		}
	}
	// 组上的数是筛出来的数，没有匹配的组不留空标题。
	a.catalog.filter = "固件"
	if g := groupsOf(a); len(g) != 1 || len(g["us"]) != 1 {
		t.Errorf("筛选后的组 = %v", g)
	}
}

// 客户端少时没有筛选框，超过 searchOver 个才出现。
func TestCatalogListStaysPlainUntilNeeded(t *testing.T) {
	cfg := listCfg()
	a := catalogApp(t, cfg)
	tt := catalogTester(a)
	for len(cfg.Clients) <= searchOver {
		tt.Frame()
		if _, ok := tt.Find(msgFilterHint()); ok {
			t.Errorf("%d 个不需要筛选框", len(cfg.Clients))
		}
		id := "c" + itoa(len(cfg.Clients))
		cfg.Clients = append(cfg.Clients, config.Client{ID: id, Name: id, Protocol: "5", Endpoints: []string{"ep-1"}})
	}
	tt.Frame()
	if _, ok := tt.Find(msgFilterHint()); !ok {
		t.Errorf("%d 个应有筛选框", len(cfg.Clients))
	}
	shoot(t, tt, "catalog-filter")
}

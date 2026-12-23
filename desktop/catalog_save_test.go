package main

import "testing"

// 连接信息页的两个表单：没改动时保存点不了，存好了说一声「已保存」，再改或
// 换一个条目就收起。
func TestCatalogSaveFeedback(t *testing.T) {
	for _, f := range []struct {
		tab         int
		save        string
		open, other func(a *app)
		name        func(a *app) *string
	}{
		{catEndpoints, msgSaveEndpoint(), func(a *app) { a.openEndpoint("ep-us") }, func(a *app) { a.openEndpoint("ep-eu") },
			func(a *app) *string { return &a.catalog.ep.name }},
		{catClients, msgSaveClient(), func(a *app) { a.openClient("dev") }, func(a *app) { a.newClient() },
			func(a *app) *string { return &a.catalog.cl.name }},
	} {
		t.Run(f.save, func(t *testing.T) {
			a := catalogApp(t, clientCfg())
			a.catalog.tab = f.tab
			f.open(a)
			tt := catalogTester(a)
			tt.Frame()
			save := func() {
				t.Helper()
				if err := tt.Click(f.save); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
			}
			wantSaved := func(when string, want bool) {
				t.Helper()
				if got := tt.HasText(msgSaved()); got != want {
					t.Errorf("%s：「已保存」显示 = %v，应为 %v", when, got, want)
				}
			}
			// 存一次就换一份配置：没换说明按钮点不了。
			wantSaves := func(when string, want bool) {
				t.Helper()
				before := a.lib.Cfg
				save()
				if got := a.lib.Cfg != before; got != want {
					t.Errorf("%s：点保存写了配置 = %v，应为 %v", when, got, want)
				}
			}
			wantSaves("刚打开", false)
			wantSaved("刚打开", false)

			*f.name(a) = "改名"
			tt.Frame()
			wantSaves("改了", true)
			wantSaved("存好后", true)
			wantSaves("存好后再点", false)
			wantSaved("存好后再点", true)
			shoot(t, tt, "catalog-saved-"+itoa(f.tab))

			*f.name(a) = "又改"
			tt.Frame()
			wantSaved("又改了", false)
			*f.name(a) = "改名"
			tt.Frame()
			wantSaved("改回去", false)

			*f.name(a) = "第三次"
			tt.Frame()
			save()
			wantSaved("再存", true)
			f.other(a)
			tt.Frame()
			wantSaved("换了条目", false)
		})
	}
}

// 新条目没改过也能存；存不下时只有原因，没有「已保存」。
func TestCatalogSaveNewAndFailed(t *testing.T) {
	a := catalogApp(t, clientCfg())
	a.newEndpoint(nil)
	tt := catalogTester(a)
	tt.Frame()
	if err := tt.Click(msgSaveEndpoint()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.catalog.ep.err == "" || tt.HasText(msgSaved()) {
		t.Errorf("没填地址：err=%q texts=%q", a.catalog.ep.err, tt.Texts())
	}
}

// 表单里还开着没存的新接入点时，存客户端也要有反馈，而那个接入点仍算没存。
func TestClientSavedWithInlineEndpointOpen(t *testing.T) {
	a := catalogApp(t, clientCfg())
	a.catalog.tab = catClients
	a.openClient("dev")
	a.clientNewEndpoint()
	a.catalog.cl.newEP.name = "没存的接入点"
	a.catalog.cl.name = "改名"
	tt := catalogTester(a)
	tt.Frame()
	if err := tt.Click(msgSaveClient()); err != nil {
		t.Fatal(err)
	}
	// 不另外画一帧：点完就该看得到，不用等鼠标再动一下。
	if !tt.HasText(msgSaved()) || !a.catalogDirty() {
		t.Errorf("saved=%v dirty=%v", tt.HasText(msgSaved()), a.catalogDirty())
	}
}

// 放弃修改：回到存着的样子，不用再问，也不写配置；没改动时点不了，新条目没有
// 这个按钮。
func TestCatalogDiscard(t *testing.T) {
	a := catalogApp(t, clientCfg())
	cfg := a.lib.Cfg
	tt := catalogTester(a)
	discard := func() {
		t.Helper()
		tt.Frame()
		if err := tt.Click(msgDiscard()); err != nil {
			t.Fatal(err)
		}
	}

	a.openEndpoint("ep-us")
	a.catalog.probe = "连得上"
	discard()
	if a.catalog.probe == "" {
		t.Error("没改动时也能点放弃修改")
	}
	a.catalog.ep.name, a.catalog.ep.d.host = "改了", ""
	if a.saveEndpoint() {
		t.Fatal("没有地址却存下了")
	}
	discard()
	if e := a.catalog.ep; e.of != "ep-us" || e.name != "美国" || e.d.host != "us" || e.err != "" || e.changed() {
		t.Errorf("接入点没回到原样: %+v", e)
	}

	a.catalog.tab = catClients
	a.openClient("dev")
	a.catalog.cl.name, a.catalog.cl.pw = "改了", "secret"
	a.catalog.cl.allowed["ep-eu"] = false
	discard()
	if e := a.catalog.cl; e.of != "dev" || e.name != "开发" || e.pw != "" || !e.allowed["ep-eu"] || e.changed() {
		t.Errorf("客户端没回到原样: %+v", e)
	}
	// 只在里面新建接入点填了一半，也能放弃。
	a.clientNewEndpoint()
	a.catalog.cl.newEP.name = "填了一半"
	discard()
	if a.catalog.cl.newEP.open || a.catalogDirty() {
		t.Error("填了一半的新接入点还在")
	}
	if a.delAsk.open || a.lib.Cfg != cfg {
		t.Errorf("放弃修改不该再问或写配置: ask=%v", a.delAsk.open)
	}

	a.catalog.cl.name = "看画面"
	tt.Frame()
	shoot(t, tt, "catalog-discard")
	a.newClient()
	tt.Frame()
	if tt.HasText(msgDiscard()) {
		t.Error("新客户端没有存着的样子可回")
	}
}

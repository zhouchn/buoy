package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// 客户端表单：没改动时没有保存按钮，存好了说一声「已保存」，再改或换一个就收起。
func TestCatalogSaveFeedback(t *testing.T) {
	a := catalogApp(t, clientCfg())
	a.openClient("dev")
	tt := catalogTester(a)
	tt.Frame()
	save := func() {
		t.Helper()
		if err := tt.Click(msgSaveClient()); err != nil {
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
	wantButtons := func(when string, want bool) {
		t.Helper()
		if s, d := tt.HasText(msgSaveClient()), tt.HasText(msgDiscard()); s != want || d != want {
			t.Errorf("%s：保存 %v、放弃 %v，应为 %v", when, s, d, want)
		}
	}
	wantButtons("刚打开", false)
	wantSaved("刚打开", false)

	a.catalog.cl.name = "改名"
	tt.Frame()
	wantButtons("改了", true)
	before := a.lib.Cfg
	save()
	if a.lib.Cfg == before {
		t.Error("点保存没写配置")
	}
	wantButtons("存好后", false)
	wantSaved("存好后", true)
	shoot(t, tt, "catalog-saved")

	a.catalog.cl.name = "又改"
	tt.Frame()
	wantSaved("又改了", false)
	a.catalog.cl.name = "改名"
	tt.Frame()
	wantSaved("改回去", false)
	wantButtons("改回去", false)

	a.catalog.cl.name = "第三次"
	tt.Frame()
	save()
	wantSaved("再存", true)
	a.newClient()
	tt.Frame()
	wantSaved("换了条目", false)
}

// 接入点表单：没改动时保存点不了；存好就收起，行上是新名字。
func TestEndpointSaveClosesForm(t *testing.T) {
	a := catalogApp(t, clientCfg())
	a.openClient("dev")
	a.openEndpoint("ep-us")
	tt := catalogTester(a)
	tt.Frame()
	before := a.lib.Cfg
	click := func() {
		t.Helper()
		if err := tt.Click(msgSaveEndpoint()); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	click()
	if a.lib.Cfg != before || !a.catalog.ep.open {
		t.Error("没改动也能存")
	}
	a.catalog.ep.name = "北美"
	tt.Frame()
	click()
	if a.catalog.ep.open || !tt.HasText("北美") || a.catalogDirty() {
		t.Errorf("存好后: open=%v dirty=%v %q", a.catalog.ep.open, a.catalogDirty(), tt.Texts())
	}
}

// 新条目没改过也能存；存不下时只有原因，没有「已保存」。
func TestCatalogSaveNewAndFailed(t *testing.T) {
	a := catalogApp(t, clientCfg())
	a.openClient("dev")
	a.newEndpoint()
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
	a.openClient("dev")
	a.newEndpoint()
	a.catalog.ep.name = "没存的接入点"
	a.catalog.cl.name = "改名"
	tt := catalogTester(a)
	tt.SetSize(1200, 1200) // 展开的表单把按钮推下去了
	tt.Frame()
	if err := tt.Click(msgSaveClient()); err != nil {
		t.Fatal(err)
	}
	// 不另外画一帧：点完就该看得到，不用等鼠标再动一下。
	if !tt.HasText(msgSaved()) || !a.catalogDirty() {
		t.Errorf("saved=%v dirty=%v", tt.HasText(msgSaved()), a.catalogDirty())
	}
}

// 放弃修改：回到存着的样子，不用再问，也不写配置；新条目没有这个按钮。
func TestCatalogDiscard(t *testing.T) {
	a := catalogApp(t, clientCfg())
	cfg := a.lib.Cfg
	tt := catalogTester(a)
	tt.SetSize(1200, 1200) // 展开的表单把按钮推下去了
	discard := func() {
		t.Helper()
		tt.Frame()
		if err := tt.Click(msgDiscard()); err != nil {
			t.Fatal(err)
		}
	}

	a.openClient("dev")
	a.catalog.cl.name, a.catalog.cl.pw = "改了", "secret"
	a.catalog.cl.allowed["ep-eu"] = false
	discard()
	if e := a.catalog.cl; e.of != "dev" || e.name != "开发" || e.pw != "" || !e.allowed["ep-eu"] || e.changed() {
		t.Errorf("客户端没回到原样: %+v", e)
	}
	// 只在里面新建接入点填了一半：它自己有取消，客户端没什么可存、可放弃的。
	a.newEndpoint()
	a.catalog.ep.name = "填了一半"
	tt.Frame()
	if tt.HasText(msgSaveClient()) || tt.HasText(msgDiscard()) {
		t.Errorf("客户端没改，不该有它的按钮: %q", tt.Texts())
	}
	if err := tt.Click(msgCancel()); err != nil {
		t.Fatal(err)
	}
	if a.catalog.ep.open || a.catalogDirty() {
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

// 改了没存：导航的「客户端」和那个客户端旁各有一个圆点，切到别的页还在，放弃后
// 没有；只改了里面的接入点也算。
func TestUnsavedDots(t *testing.T) {
	a := wbPwApp(t)
	a.mock = newMockState()
	a.section = "catalog"
	tt := ui.NewTester(a.view, 1000, 1000)
	tt.Frame()
	want := func(when string, n int) {
		t.Helper()
		got := 0
		for _, s := range tt.Texts() {
			if s == msgUnsaved() {
				got++
			}
		}
		if got != n {
			t.Errorf("%s：%d 个圆点，应为 %d: %q", when, got, n, tt.Texts())
		}
	}
	want("没改", 0)
	label, _ := tt.Find(msgClientName()) // 标签和输入框同名，点标签右边的框
	tt.ClickAt(label.X+connLabelW+60, label.Y+label.H/2)
	tt.Type("x") // 不另外画一帧：打完字就该有
	want("改了名称", 2)
	shoot(t, tt, "catalog-unsaved")
	a.section = "reports"
	tt.Frame()
	want("切到矩阵", 1)
	a.section = "catalog"
	a.openClient(a.catalog.selClient)
	tt.Frame()
	want("放弃后", 0)
	a.newEndpoint()
	a.catalog.ep.name = "填了一半"
	tt.Frame()
	want("只改了接入点", 2)
}

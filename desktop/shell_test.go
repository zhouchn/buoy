package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestSidebarSwitchesSection(t *testing.T) {
	a := &app{lib: testLibrary(t), section: "reports"}
	a.mock = newMockState()
	a.conn = testConnState(t)
	tt := ui.NewTester(a.view, 960, 640)
	if err := tt.Click("用例"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.section != "cases" {
		t.Errorf("section %q, want cases", a.section)
	}
}

// 数据还没载入时「工作台」也画得出来：表单在，只是还没有接入点可选，
// 它就这么说，而不是崩掉或空白。
func TestConnectSectionWorksWithoutLibrary(t *testing.T) {
	a := &app{section: "connect"}
	tt := ui.NewTester(a.view, 960, 640)
	if !tt.HasText("连接") || !tt.HasText(msgPickEndpointFirst()) {
		t.Errorf("连接页没渲染出来，texts %q", tt.Texts())
	}
	// 侧栏仍在，不是只剩一个按钮的引导屏。
	if _, ok := tt.Find("矩阵"); !ok {
		t.Errorf("没有数据时侧栏消失了，texts %q", tt.Texts())
	}
}

// C1：reload 必须让上一轮彻底闭嘴，而且这件事不能依赖界面的状态。
//
// 这条守的是 reload 真的把代次推进交给了 setLibrary，并且 a.running 为 false
// （界面以为没在跑，而引擎那一轮其实还在收尾）时同样推进。
func TestReloadSupersedesRunGenerationEvenWhenNotRunning(t *testing.T) {
	first := testLibrary(t)
	second := testLibrary(t)

	api := &API{}
	api.setLibrary(first)

	api.mu.Lock()
	before := api.runID
	api.mu.Unlock()

	a := &app{lib: first, api: api, running: false}
	t.Setenv("BUOY_DATA_DIR", second.Dir)
	a.reload()

	api.mu.Lock()
	after := api.runID
	report := api.lastReport
	api.mu.Unlock()

	if after == before {
		t.Errorf("重新载入没有推进代次 (runID 仍是 %d)：上一轮仍然说得上话", before)
	}
	if report != nil {
		t.Error("重新载入之后还留着旧数据那一轮的报告")
	}
}

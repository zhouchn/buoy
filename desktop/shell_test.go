package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestSidebarSwitchesSection(t *testing.T) {
	a := &app{ws: testWorkspace(t), section: "results"}
	tt := ui.NewTester(a.view, 960, 640)
	if err := tt.Click("参数集"); err != nil {
		t.Fatal(err)
	}
	if a.section != "paramsets" {
		t.Errorf("section %q, want paramsets", a.section)
	}
}

func TestConnectSectionIsNotImplemented(t *testing.T) {
	a := &app{ws: testWorkspace(t), section: "connect"}
	tt := ui.NewTester(a.view, 960, 640)
	if !tt.HasText("尚未实现") {
		t.Errorf("texts %q", tt.Texts())
	}
}

// C1：openWorkspace 不能把「要不要让上一轮闭嘴」挂在 a.running 上。
//
// a.running 是界面的旗子，而不是引擎的状态：取消之后它立刻翻成 false，可那一轮
// 还要把当前步骤走完才会收尾。把取消条件写成 `if a.running` 时，正在收尾的那
// 一轮根本不会被取消，它的报告会落在新工作区上。工作区切换本身就是代次推进。
func TestOpenWorkspaceSupersedesRunGenerationEvenWhenNotRunning(t *testing.T) {
	first := testWorkspace(t)
	second := testWorkspace(t)

	api := &API{}
	api.setWorkspace(first, first.Dir)

	api.mu.Lock()
	before := api.runID
	api.mu.Unlock()

	a := &app{ws: first, api: api, running: false}
	a.openWorkspace(second.Dir)

	api.mu.Lock()
	after := api.runID
	report := api.lastReport
	api.mu.Unlock()

	if after == before {
		t.Errorf("切换工作区没有推进代次 (runID 仍是 %d)：上一轮仍然说得上话", before)
	}
	if report != nil {
		t.Error("新工作区继承了上一个工作区的报告")
	}
}

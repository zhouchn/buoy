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

// C1：openWorkspace 必须让上一轮彻底闭嘴，而且这件事不能依赖界面的状态。
//
// 这条守的是 openWorkspace 真的把代次推进交给了 setWorkspace，并且 a.running
// 为 false（界面以为没在跑，而引擎那一轮其实还在收尾）时同样推进。它守不住
// 「`if a.running` 的判断不要回来」——取消与代次推进已经搬进 setWorkspace，
// 那个判断就算回来也不会让这条失败；真正守住那件事的是
// TestSwitchingWorkspaceSupersedesTheRunInFlight，它跑的是真实的一轮。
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

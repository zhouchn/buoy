package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

// 没有工作区时，侧栏仍在、打开入口仍在。
//
// 这条曾经断言的是相反的事（整窗换成引导屏、侧栏不出现）。那个设计在第一次
// 真的开窗时就被推翻了：它把「连接」也挡在了工作区后面，而那一项按设计与
// targets.yaml 无关，正是开发最先要用的东西。
func TestNoWorkspaceKeepsSidebarAndOffersToOpenOne(t *testing.T) {
	a := &app{}
	tt := ui.NewTester(a.view, 960, 640)
	if !tt.HasText(msgOpenWorkspace()) {
		t.Errorf("没有打开工作区的入口，texts: %q", tt.Texts())
	}
	if _, found := tt.Find("巡检结果"); !found {
		t.Errorf("侧栏不该消失，texts: %q", tt.Texts())
	}
	if _, found := tt.Find("连接"); !found {
		t.Errorf("「连接」必须随时可达，texts: %q", tt.Texts())
	}
}

func TestBadSuiteYAMLStillOpensWorkspaceAndShowsWarning(t *testing.T) {
	dir := t.TempDir()
	suitesDir := filepath.Join(dir, "suites")
	if err := os.MkdirAll(suitesDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(suitesDir, "good.yaml"), `
name: good-suite
cases:
  - id: c1
    name: 正常用例
    steps:
      - name: step1
        publish:
          topic: t/1
          payload: "{}"
        wait:
          mode: subscribe
          topic: t/1/reply
`)
	writeFile(t, filepath.Join(suitesDir, "broken.yaml"), `not: valid: yaml: [`)

	ws, warnings, err := OpenWorkspace(dir)
	if err != nil {
		t.Fatalf("OpenWorkspace should succeed despite bad suite: %v", err)
	}
	if len(ws.Suites) != 1 {
		t.Fatalf("expected 1 good suite, got %d", len(ws.Suites))
	}
	if len(warnings) == 0 {
		t.Fatal("expected at least one warning for the broken suite file")
	}

	a := &app{ws: ws, warnings: warnings, section: "results"}
	tt := ui.NewTester(a.view, 960, 640)
	if !tt.HasText("broken.yaml") {
		t.Errorf("expected warning mentioning broken.yaml, texts: %q", tt.Texts())
	}
	// The good suite's case still reaches the matrix: a broken file next to
	// it must not cost the user the cases that did load.
	if !tt.HasText("正常用例") {
		t.Errorf("expected the good suite's case row, texts: %q", tt.Texts())
	}
}

func TestSwitchingWorkspaceReloadsParamSets(t *testing.T) {
	dirA := t.TempDir()
	writeFile(t, filepath.Join(dirA, "paramsets.yaml"), `
param_sets:
  - id: ps-a
    name: "参数集 A"
    values:
      key: val-a
`)

	dirB := t.TempDir()
	writeFile(t, filepath.Join(dirB, "paramsets.yaml"), `
param_sets:
  - id: ps-b
    name: "参数集 B"
    values:
      key: val-b
`)

	a := &app{}
	a.openWorkspace(dirA)
	if a.ws == nil {
		t.Fatal("ws should not be nil after opening A")
	}
	if len(a.ws.ParamSets) != 1 || a.ws.ParamSets[0].ID != "ps-a" {
		t.Fatalf("expected param set ps-a, got %v", a.ws.ParamSets)
	}

	a.openWorkspace(dirB)
	if a.ws == nil {
		t.Fatal("ws should not be nil after switching to B")
	}
	if len(a.ws.ParamSets) != 1 || a.ws.ParamSets[0].ID != "ps-b" {
		t.Fatalf("expected param set ps-b after switch, got %v", a.ws.ParamSets)
	}
	for _, ps := range a.ws.ParamSets {
		if ps.ID == "ps-a" {
			t.Error("param set from previous workspace should not be present after switch")
		}
	}
}

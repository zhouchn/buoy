package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestNoWorkspaceShowsGuideWithoutSidebar(t *testing.T) {
	a := &app{}
	tt := ui.NewTester(a.view, 960, 640)
	if !tt.HasText("打开工作区") {
		t.Errorf("expected guide screen with '打开工作区', texts: %q", tt.Texts())
	}
	if _, found := tt.Find("巡检结果"); found {
		t.Error("sidebar item '巡检结果' should not appear when no workspace is open")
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

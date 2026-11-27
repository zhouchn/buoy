package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

// 还没载入数据时（无头测试里直接构造的 app），侧栏照常在，「连接」照常可达。
func TestNoLibraryKeepsSidebar(t *testing.T) {
	a := &app{}
	tt := ui.NewTester(a.view, 960, 640)
	for _, it := range sidebarItems {
		if _, found := tt.Find(it.label); !found {
			t.Errorf("侧栏缺少「%s」，texts: %q", it.label, tt.Texts())
		}
	}
}

func TestBadSuiteYAMLStillLoadsAndShowsWarning(t *testing.T) {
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

	lib, warnings, err := LoadLibrary(dir)
	if err != nil {
		t.Fatalf("LoadLibrary should succeed despite bad suite: %v", err)
	}
	if len(lib.Suites) != 1 {
		t.Fatalf("expected 1 good suite, got %d", len(lib.Suites))
	}
	if len(warnings) == 0 {
		t.Fatal("expected at least one warning for the broken suite file")
	}

	a := &app{lib: lib, warnings: warnings, section: "reports"}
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

// 在编辑器里改了 paramsets.yaml，「重新载入」之后界面读到的是新文件。
func TestReloadPicksUpEditedParamSets(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("BUOY_DATA_DIR", dir)
	writeFile(t, filepath.Join(dir, "paramsets.yaml"), `
param_sets:
  - id: ps-a
    name: "参数集 A"
    params:
      key: val-a
`)

	a := &app{}
	a.reload()
	if a.lib == nil || len(a.lib.ParamSets) != 1 || a.lib.ParamSets[0].ID != "ps-a" {
		t.Fatalf("expected param set ps-a, got %+v", a.lib)
	}

	writeFile(t, filepath.Join(dir, "paramsets.yaml"), `
param_sets:
  - id: ps-b
    name: "参数集 B"
    params:
      key: val-b
`)
	a.reload()
	if len(a.lib.ParamSets) != 1 || a.lib.ParamSets[0].ID != "ps-b" {
		t.Fatalf("expected param set ps-b after reload, got %v", a.lib.ParamSets)
	}
}

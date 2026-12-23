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

// 在编辑器里改了 clients.yaml，「重新载入」之后界面读到的是新文件。
func TestReloadPicksUpEditedClients(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("BUOY_DATA_DIR", dir)
	write := func(sn string) {
		writeFile(t, filepath.Join(dir, "endpoints.yaml"), "endpoints:\n  - id: ep\n    host: h\n    port: 1883\n")
		writeFile(t, filepath.Join(dir, "clients.yaml"),
			"clients:\n  - id: dev\n    protocol: \"5\"\n    endpoints: [ep]\n    params: {sn: "+sn+"}\n")
	}
	write("SN-A")
	a := &app{}
	a.reload()
	if cl, ok := a.lib.Cfg.Client("dev"); !ok || cl.Params["sn"] != "SN-A" {
		t.Fatalf("expected client dev with sn SN-A, got %+v (%v)", cl, a.warnings)
	}
	write("SN-B")
	a.reload()
	if cl, _ := a.lib.Cfg.Client("dev"); cl.Params["sn"] != "SN-B" {
		t.Fatalf("expected sn SN-B after reload, got %+v", cl)
	}
}

package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestOpenWorkspaceLoadsTargetsAndSuites(t *testing.T) {
	dir := t.TempDir()

	// Write a targets.yaml with two targets.
	writeFile(t, filepath.Join(dir, "targets.yaml"), `
targets:
  - id: alpha
    labels:
      region: north
    broker:
      host: broker-alpha.local
      port: 1883
      protocol: "5"
  - id: beta
    labels:
      region: south
    broker:
      host: broker-beta.local
      port: 1883
      protocol: "3.1.1"
defaultTimeoutMs: 5000
`)

	// Write one suite file.
	suitesDir := filepath.Join(dir, "suites")
	if err := os.MkdirAll(suitesDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(suitesDir, "basic.yaml"), `
name: basic-suite
cases:
  - id: c1
    name: case one
    steps:
      - name: step1
        publish:
          topic: t/1
          payload: "{}"
        wait:
          mode: subscribe
          topic: t/1/reply
`)

	ws, warnings, err := OpenWorkspace(dir)
	if err != nil {
		t.Fatalf("OpenWorkspace failed: %v", err)
	}
	if len(warnings) != 0 {
		t.Errorf("unexpected warnings: %v", warnings)
	}
	if ws.Dir != dir {
		t.Errorf("Dir = %q, want %q", ws.Dir, dir)
	}
	if got := len(ws.Cfg.Targets); got != 2 {
		t.Errorf("target count = %d, want 2", got)
	}
	if got := len(ws.Suites); got != 1 {
		t.Errorf("suite count = %d, want 1", got)
	}
	if ws.Suites[0].Name != "basic-suite" {
		t.Errorf("suite name = %q, want %q", ws.Suites[0].Name, "basic-suite")
	}
}

func TestOpenWorkspacePartialFailure(t *testing.T) {
	dir := t.TempDir()

	// No targets.yaml — that's fine, we're testing suite partial failure.
	suitesDir := filepath.Join(dir, "suites")
	if err := os.MkdirAll(suitesDir, 0o755); err != nil {
		t.Fatal(err)
	}

	// Two good suites.
	writeFile(t, filepath.Join(suitesDir, "good1.yaml"), `
name: good-one
cases:
  - id: g1
    name: good case 1
    steps:
      - name: s1
        publish:
          topic: t/x
          payload: "{}"
        wait:
          mode: subscribe
          topic: t/x/reply
`)
	writeFile(t, filepath.Join(suitesDir, "good2.yaml"), `
name: good-two
cases:
  - id: g2
    name: good case 2
    steps:
      - name: s1
        publish:
          topic: t/y
          payload: "{}"
        wait:
          mode: subscribe
          topic: t/y/reply
`)

	// One broken suite.
	writeFile(t, filepath.Join(suitesDir, "broken.yaml"), `not: valid: yaml: [`)

	ws, warnings, err := OpenWorkspace(dir)
	if err != nil {
		t.Fatalf("OpenWorkspace should not fail entirely: %v", err)
	}
	if len(warnings) != 1 {
		t.Fatalf("want 1 warning, got %d: %v", len(warnings), warnings)
	}
	if got := len(ws.Suites); got != 2 {
		t.Errorf("suite count = %d, want 2 (good ones loaded despite broken file)", got)
	}
}

func TestOpenWorkspaceEmptyDir(t *testing.T) {
	dir := t.TempDir()

	ws, warnings, err := OpenWorkspace(dir)
	if err != nil {
		t.Fatalf("empty dir should not error: %v", err)
	}
	if len(warnings) != 0 {
		t.Errorf("unexpected warnings: %v", warnings)
	}
	if got := len(ws.Cfg.Targets); got != 0 {
		t.Errorf("target count = %d, want 0", got)
	}
	if got := len(ws.Suites); got != 0 {
		t.Errorf("suite count = %d, want 0", got)
	}
}

func TestOpenWorkspaceMissingTargetsFile(t *testing.T) {
	dir := t.TempDir()

	// Create a suites dir with one suite, but no targets.yaml.
	suitesDir := filepath.Join(dir, "suites")
	if err := os.MkdirAll(suitesDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(suitesDir, "s.yaml"), `
name: lonely-suite
cases:
  - id: ls1
    name: lonely case
    steps:
      - name: s1
        publish:
          topic: t/z
          payload: "{}"
        wait:
          mode: subscribe
          topic: t/z/reply
`)

	ws, warnings, err := OpenWorkspace(dir)
	if err != nil {
		t.Fatalf("missing targets.yaml should not error: %v", err)
	}
	if len(warnings) != 0 {
		t.Errorf("unexpected warnings: %v", warnings)
	}
	if got := len(ws.Cfg.Targets); got != 0 {
		t.Errorf("target count = %d, want 0", got)
	}
	if got := len(ws.Suites); got != 1 {
		t.Errorf("suite count = %d, want 1", got)
	}
}

// writeFile is a test helper that writes content to path.
func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadLibraryLoadsTargetsAndSuites(t *testing.T) {
	dir := t.TempDir()

	// Write a environments.yaml with two targets.
	writeFile(t, filepath.Join(dir, "environments.yaml"), `
environments:
  - id: alpha
    labels:
      region: north
    connect:
      host: broker-alpha.local
      port: 1883
      protocol: "5"
  - id: beta
    labels:
      region: south
    connect:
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

	lib, warnings, err := LoadLibrary(dir)
	if err != nil {
		t.Fatalf("LoadLibrary failed: %v", err)
	}
	if len(warnings) != 0 {
		t.Errorf("unexpected warnings: %v", warnings)
	}
	if lib.Dir != dir {
		t.Errorf("Dir = %q, want %q", lib.Dir, dir)
	}
	if got := len(lib.Cfg.Environments); got != 2 {
		t.Errorf("target count = %d, want 2", got)
	}
	if got := len(lib.Suites); got != 1 {
		t.Errorf("suite count = %d, want 1", got)
	}
	if lib.Suites[0].Name != "basic-suite" {
		t.Errorf("suite name = %q, want %q", lib.Suites[0].Name, "basic-suite")
	}
}

func TestLoadLibraryPartialFailure(t *testing.T) {
	dir := t.TempDir()

	// No environments.yaml — that's fine, we're testing suite partial failure.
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

	lib, warnings, err := LoadLibrary(dir)
	if err != nil {
		t.Fatalf("LoadLibrary should not fail entirely: %v", err)
	}
	if len(warnings) != 1 {
		t.Fatalf("want 1 warning, got %d: %v", len(warnings), warnings)
	}
	if got := len(lib.Suites); got != 2 {
		t.Errorf("suite count = %d, want 2 (good ones loaded despite broken file)", got)
	}
}

func TestLoadLibraryEmptyDir(t *testing.T) {
	dir := t.TempDir()

	lib, warnings, err := LoadLibrary(dir)
	if err != nil {
		t.Fatalf("empty dir should not error: %v", err)
	}
	if len(warnings) != 0 {
		t.Errorf("unexpected warnings: %v", warnings)
	}
	if got := len(lib.Cfg.Environments); got != 0 {
		t.Errorf("target count = %d, want 0", got)
	}
	if got := len(lib.Suites); got != 0 {
		t.Errorf("suite count = %d, want 0", got)
	}
}

func TestLoadLibraryMissingTargetsFile(t *testing.T) {
	dir := t.TempDir()

	// Create a suites dir with one suite, but no environments.yaml.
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

	lib, warnings, err := LoadLibrary(dir)
	if err != nil {
		t.Fatalf("missing environments.yaml should not error: %v", err)
	}
	if len(warnings) != 0 {
		t.Errorf("unexpected warnings: %v", warnings)
	}
	if got := len(lib.Cfg.Environments); got != 0 {
		t.Errorf("target count = %d, want 0", got)
	}
	if got := len(lib.Suites); got != 1 {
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

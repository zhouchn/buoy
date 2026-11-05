package main

import (
	"os"
	"path/filepath"
	"testing"
)

// testWorkspace writes a minimal but non-empty workspace into a temp dir and
// opens it: two targets in different regions, and two cases in one suite.
// Desktop-layer tests that need "a workspace with something in it" use this
// rather than hand-rolling fixtures.
func testWorkspace(t *testing.T) *Workspace {
	t.Helper()
	dir := t.TempDir()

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

	suitesDir := filepath.Join(dir, "suites")
	if err := os.MkdirAll(suitesDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(suitesDir, "basic.yaml"), `
name: basic-suite
cases:
  - id: c1
    name: 上报一次
    steps:
      - name: 上报
        publish:
          topic: t/1
          payload: "{}"
        wait:
          mode: subscribe
          topic: t/1/reply
  - id: c2
    name: 再上报一次
    steps:
      - name: 上报
        publish:
          topic: t/2
          payload: "{}"
        wait:
          mode: subscribe
          topic: t/2/reply
`)

	ws, _, err := OpenWorkspace(dir)
	if err != nil {
		t.Fatalf("OpenWorkspace(%s) failed: %v", dir, err)
	}
	return ws
}

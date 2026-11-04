package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAPIOpenReturnsView(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "targets.yaml"), `
targets:
  - id: north
    labels:
      region: arctic
    broker:
      host: b.local
      port: 1883
      protocol: "5"
defaultTimeoutMs: 3000
`)
	suitesDir := filepath.Join(dir, "suites")
	if err := os.MkdirAll(suitesDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(suitesDir, "flow.yaml"), `
name: flow
cases:
  - id: f1
    name: flow case
    steps:
      - name: s1
        publish:
          topic: t/f
          payload: "{}"
        wait:
          mode: subscribe
          topic: t/f/reply
`)

	api := &API{}
	view := api.Open(dir)

	if view.Name != filepath.Base(dir) {
		t.Errorf("Name = %q, want %q", view.Name, filepath.Base(dir))
	}
	if len(view.Targets) != 1 {
		t.Fatalf("target count = %d, want 1", len(view.Targets))
	}
	if view.Targets[0].ID != "north" {
		t.Errorf("target ID = %q, want %q", view.Targets[0].ID, "north")
	}
	if len(view.Suites) != 1 {
		t.Fatalf("suite count = %d, want 1", len(view.Suites))
	}
	if view.Suites[0].CaseCount != 1 {
		t.Errorf("CaseCount = %d, want 1", view.Suites[0].CaseCount)
	}
}

func TestAPIRecentTracksOpened(t *testing.T) {
	api := &API{}

	dir1 := t.TempDir()
	dir2 := t.TempDir()

	api.Open(dir1)
	api.Open(dir2)

	recent := api.Recent()
	if len(recent) < 2 {
		t.Fatalf("recent count = %d, want >= 2", len(recent))
	}
	// Most recent first.
	if recent[0] != dir2 {
		t.Errorf("recent[0] = %q, want %q", recent[0], dir2)
	}
	if recent[1] != dir1 {
		t.Errorf("recent[1] = %q, want %q", recent[1], dir1)
	}

	// Re-opening dir1 moves it to front.
	api.Open(dir1)
	recent = api.Recent()
	if recent[0] != dir1 {
		t.Errorf("after re-open: recent[0] = %q, want %q", recent[0], dir1)
	}
}

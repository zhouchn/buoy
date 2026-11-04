package main

import (
	"testing"
)

func TestCheckIncludesProtectedTargets(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir+"/targets.yaml", `
targets:
  - id: open-1
    labels:
      region: north
    broker:
      host: 127.0.0.1
      port: 19999
      protocol: "5"
  - id: guarded-1
    labels:
      region: north
    protected: true
    broker:
      host: 127.0.0.1
      port: 19999
      protocol: "5"
defaultTimeoutMs: 1000
connectTimeoutMs: 500
`)

	api := &API{}
	api.Open(dir)

	results, err := api.Check([]string{"open-1", "guarded-1"})
	if err != nil {
		t.Fatalf("Check returned error: %v", err)
	}
	if len(results) != 2 {
		t.Fatalf("got %d results, want 2", len(results))
	}

	// Protected target must appear in results and be genuinely probed (not blocked).
	found := false
	for _, r := range results {
		if r.TargetID == "guarded-1" {
			found = true
			if r.Status == "blocked" {
				t.Error("protected target was blocked; health check should probe it regardless")
			}
		}
	}
	if !found {
		t.Error("guarded-1 not in results")
	}
}

func TestCheckBeforeWorkspaceOpen(t *testing.T) {
	api := &API{}
	_, err := api.Check(nil)
	if err == nil {
		t.Fatal("Check should return an error before workspace is open")
	}
}

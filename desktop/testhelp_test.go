package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/morn/buoy/core/engine"
	"github.com/morn/buoy/core/paramset"
	"github.com/morn/buoy/core/suite"
)

// testLibrary writes a minimal but non-empty library into a temp dir and
// opens it: two targets in different regions, and two cases in one suite.
// Desktop-layer tests that need "a library with something in it" use this
// rather than hand-rolling fixtures.
func testLibrary(t *testing.T) *Library {
	t.Helper()
	dir := t.TempDir()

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

	lib, _, err := LoadLibrary(dir)
	if err != nil {
		t.Fatalf("LoadLibrary(%s) failed: %v", dir, err)
	}
	return lib
}

// openAt points the data directory at dir, loads it and hands it to api, the
// way app.reload does, and returns it with its load warnings.
func openAt(t *testing.T, api *API, dir string) (*Library, []string) {
	t.Helper()
	t.Setenv("BUOY_DATA_DIR", dir)
	lib, warnings, err := LoadLibrary(dir)
	if err != nil {
		t.Fatalf("load %s: %v", dir, err)
	}
	api.setLibrary(lib)
	return lib, warnings
}

// launchCases starts a run of the cases caseIDs on the environments envIDs
// through API.launch, as app.startRun does; params, when not nil, is the
// one parameter set the cells run with.
func launchCases(t *testing.T, api *API, sink runSink, caseIDs, envIDs []string, params map[string]string, unlock []string) error {
	t.Helper()
	api.mu.Lock()
	lib := api.lib
	api.mu.Unlock()
	var cases []suite.Case
	for _, id := range caseIDs {
		c, ok := lib.FindCase(id)
		if !ok {
			t.Fatalf("no case %q in the library", id)
		}
		cases = append(cases, c)
	}
	opts := engine.RunOptions{EnvIDs: envIDs, Unlock: unlock}
	if params != nil {
		opts.ParamSets = []paramset.Set{{Params: params}}
	}
	return api.launch(&suite.Suite{Cases: cases}, opts, sink)
}

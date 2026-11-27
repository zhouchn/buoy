package main

import (
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/morn/buoy/core/engine"
	"github.com/morn/buoy/core/mqttx/testbroker"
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

// testConnState is the 连接 page with three saved connections, as the
// skeleton's seeded ones were: 本地 broker and 预发 欧洲 on a real in-process
// broker, 已下线的 broker on a port nobody listens on. Their IDs are their
// first names; 预发 欧洲 has a saved password.
func testConnState(t *testing.T) connState {
	t.Helper()
	host, port := testbroker.Start(t)
	m := newConnState()
	t.Cleanup(func() { m.rt.pool.Shutdown(2 * time.Second) })
	at := func(cn connParams, p int) connParams {
		cn.port = strconv.Itoa(p)
		cn.ID = cn.Name
		return cn
	}
	m.saved = []connParams{
		at(newConnParams("本地 broker", host, transMQTT, "", "buoy-local"), port),
		at(newConnParams("预发 欧洲", host, transMQTT, "dev", "buoy-scratch"), port),
		at(newConnParams("已下线的 broker", "127.0.0.1", transMQTT, "dev", "buoy-gone"), closedPort(t)),
	}
	m.sel = m.saved[0].ID
	m.secrets["预发 欧洲"] = "stg-9f3k2-secret"
	return m
}

// closedPort is a local port nothing listens on: connecting is refused at once.
func closedPort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	return port
}

// waitUntil runs frames until cond holds, or fails after 5s.
func waitUntil(t *testing.T, tt *ui.Tester, cond func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); !cond(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("5s 内没等到; texts %q", tt.Texts())
		}
		tt.Frame()
	}
	tt.Frame()
}

// connectNow connects the connection shown and waits until it has settled:
// connected, or failed.
func connectNow(t *testing.T, a *app, tt *ui.Tester) {
	t.Helper()
	s := a.conn.cur()
	a.connectStart(s, time.Now())
	waitUntil(t, tt, func() bool { return s.phase != connConnecting })
}

// recordCount is how many messages s's stream holds.
func recordCount(s *connSession) int {
	if s.stream == nil {
		return 0
	}
	return len(s.stream.Records())
}

// hasTopic reports whether s's stream has a message on topic.
func hasTopic(s *connSession, topic string) bool {
	if s.stream == nil {
		return false
	}
	for _, r := range s.stream.Records() {
		if r.Topic == topic {
			return true
		}
	}
	return false
}

// useBroker points the connection shown at the fixture's broker (the one 本地
// broker is on): a new connection's form has no address to connect to.
func useBroker(a *app) {
	m := a.conn.cur()
	m.form.host, m.form.port = a.conn.saved[0].host, a.conn.saved[0].port
}

// gate forwards connections to target until held: then new connections are
// accepted and left hanging, so a connect stays at 连接中.
type gate struct {
	l      net.Listener
	mu     sync.Mutex
	held   bool
	conns  []net.Conn
	target string
}

func newGate(t *testing.T, target string) (*gate, int) {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	g := &gate{l: l, target: target}
	go g.serve()
	t.Cleanup(func() {
		l.Close()
		g.mu.Lock()
		for _, c := range g.conns {
			c.Close()
		}
		g.mu.Unlock()
	})
	return g, l.Addr().(*net.TCPAddr).Port
}

func (g *gate) hold() { g.mu.Lock(); g.held = true; g.mu.Unlock() }

func (g *gate) serve() {
	for {
		c, err := g.l.Accept()
		if err != nil {
			return
		}
		g.mu.Lock()
		g.conns = append(g.conns, c)
		held := g.held
		g.mu.Unlock()
		if held {
			continue
		}
		b, err := net.Dial("tcp", g.target)
		if err != nil {
			c.Close()
			continue
		}
		g.mu.Lock()
		g.conns = append(g.conns, b)
		g.mu.Unlock()
		go func() { io.Copy(b, c); b.Close() }()
		go func() { io.Copy(c, b); c.Close() }()
	}
}

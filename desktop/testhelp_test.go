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

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/creds"
	"github.com/morn/buoy/core/engine"
	"github.com/morn/buoy/core/mqttx/testbroker"
	"github.com/morn/buoy/core/suite"
)

// testLibrary writes a minimal but non-empty library into a temp dir and
// opens it: two targets in different regions, and two cases in one suite.
// Desktop-layer tests that need "a library with something in it" use this
// rather than hand-rolling fixtures.
func testLibrary(t *testing.T) *Library {
	t.Helper()
	dir := t.TempDir()

	writeFile(t, filepath.Join(dir, "buoy.yaml"), `
endpoints:
  - id: ep-alpha
    host: broker-alpha.local
    port: 1883
    tags: {region: north}
  - id: ep-beta
    host: broker-beta.local
    port: 1883
    tags: {region: south}
clients:
  - id: cl-v5
    protocol: "5"
    endpoints: [ep-alpha]
  - id: cl-v311
    protocol: "3.1.1"
    endpoints: [ep-beta]
environments:
  - id: alpha
    endpoint: ep-alpha
    clients: [cl-v5]
  - id: beta
    endpoint: ep-beta
    clients: [cl-v311]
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
// through API.launch, as app.startRun does.
func launchCases(t *testing.T, api *API, sink runSink, caseIDs, envIDs []string, unlock []string) error {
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
	return api.launch(&suite.Suite{Cases: cases}, opts, sink)
}

// testConnState is the 连接 page with three saved connections, as the
// skeleton's seeded ones were: 本地 broker and 预发 欧洲 on a real in-process
// broker, 已下线的 broker on a port nobody listens on. Their IDs are their
// first names. Tests that connect need the library they point into: use
// testConnFixture.
func testConnState(t *testing.T) connState {
	t.Helper()
	m, _ := testConnFixture(t)
	return m
}

// testConnFixture is testConnState with the library its connections point
// into: endpoint ep-local on the in-process broker and ep-gone on a closed
// port; client cl-local (anonymous, client ID buoy-local), cl-scratch (user
// dev with a saved password, client ID buoy-scratch) and cl-gone (user dev,
// client ID buoy-gone). The library has no directory: nothing is saved.
func testConnFixture(t *testing.T) (connState, *Library) {
	t.Helper()
	host, port := testbroker.Start(t)
	pws := creds.ClientPasswords{Key: testMasterKey}
	seal := func(plain string) string {
		s, err := pws.Seal(plain)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	cfg := &config.Config{
		Endpoints: []config.Endpoint{
			{ID: "ep-local", Name: "本地", Host: host, Port: port},
			{ID: "ep-gone", Name: "已下线", Host: "127.0.0.1", Port: closedPort(t)},
		},
		Clients: []config.Client{
			{ID: "cl-local", Name: "本地客户端", Protocol: "5", ClientID: "buoy-local", Endpoints: []string{"ep-local"}},
			{ID: "cl-scratch", Name: "预发客户端", Protocol: "5", ClientID: "buoy-scratch", Username: "dev",
				Password: seal("stg-9f3k2-secret"), Endpoints: []string{"ep-local"}},
			{ID: "cl-gone", Name: "下线客户端", Protocol: "5", ClientID: "buoy-gone", Username: "dev",
				Password: seal("gone-secret"), Endpoints: []string{"ep-gone"}},
		},
	}
	m := newConnState()
	t.Cleanup(func() { m.rt.pool.Shutdown(2 * time.Second) })
	m.saved = []connParams{
		{ID: "本地 broker", Name: "本地 broker", Client: "cl-local", Endpoint: "ep-local"},
		{ID: "预发 欧洲", Name: "预发 欧洲", Client: "cl-scratch", Endpoint: "ep-local"},
		{ID: "已下线的 broker", Name: "已下线的 broker", Client: "cl-gone", Endpoint: "ep-gone"},
	}
	m.sel = m.saved[0].ID
	lib := &Library{Cfg: cfg, Passwords: pws, KeyProtected: true}
	lib.Workbench = m.workbench()
	return m, lib
}

// pointAt adds an endpoint for 127.0.0.1:port to a's library and points
// connection s at it, the client allowed to connect there.
func pointAt(a *app, s *connSession, port int) {
	id := "ep-" + strconv.Itoa(port)
	a.lib.Cfg.Endpoints = append(a.lib.Cfg.Endpoints, config.Endpoint{ID: id, Host: "127.0.0.1", Port: port})
	for i := range a.lib.Cfg.Clients {
		if a.lib.Cfg.Clients[i].ID == s.form.Client {
			a.lib.Cfg.Clients[i].Endpoints = append(a.lib.Cfg.Clients[i].Endpoints, id)
		}
	}
	s.form.Endpoint = id
}

// endpointPort is the port of the endpoint connection s points at.
func endpointPort(a *app, s *connSession) string {
	ep, _ := a.lib.Cfg.Endpoint(s.form.Endpoint)
	return strconv.Itoa(ep.Port)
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
	a.conn.cur().form.Endpoint = a.conn.saved[0].Endpoint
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

// testEnv is one environment of a test fixture written by writeConfig. It
// gets an endpoint of its own (ep-<ID>, with Tags and Protected) and, unless
// Protocol is "" (the built-in anonymous MQTT 3.1.1 default), a client of
// its own (cl-<ID>) with that protocol.
type testEnv struct {
	ID, Name  string
	Host      string
	Port      int
	Protocol  string
	Tags      config.Tags
	Protected bool
	Params    map[string]string
}

// writeConfig writes settings (its timeouts, prefix and the like; its
// endpoints, clients and environments are ignored) with envs to dir in the
// new format (buoy.yaml).
func writeConfig(t *testing.T, dir string, settings config.Config, envs ...testEnv) {
	t.Helper()
	cfg := settings
	cfg.Endpoints, cfg.Clients, cfg.Environments = nil, nil, nil
	for _, e := range envs {
		ep := config.Endpoint{ID: "ep-" + e.ID, Host: e.Host, Port: e.Port, Tags: e.Tags, Protected: e.Protected}
		cfg.Endpoints = append(cfg.Endpoints, ep)
		env := config.Environment{ID: e.ID, Name: e.Name, Endpoint: ep.ID, Params: e.Params}
		if e.Protocol != "" {
			env.Clients = []string{"cl-" + e.ID}
			cfg.Clients = append(cfg.Clients, config.Client{ID: env.Clients[0], Protocol: e.Protocol, Endpoints: []string{ep.ID}})
		}
		cfg.Environments = append(cfg.Environments, env)
	}
	if err := config.Save(dir, &cfg); err != nil {
		t.Fatalf("write config to %s: %v", dir, err)
	}
}

// protect marks environment e's endpoint in cfg protected: protection is the
// endpoint's now, not the environment's.
func protect(cfg *config.Config, e config.Environment) {
	for i := range cfg.Endpoints {
		if cfg.Endpoints[i].ID == e.Endpoint {
			cfg.Endpoints[i].Protected = true
		}
	}
}

// testEnvsAs makes every environment of the library in dir tested as cls in
// turn, in that order: the clients replace the file's, each allowed on every
// endpoint.
func testEnvsAs(t *testing.T, dir string, cls ...config.Client) {
	t.Helper()
	cfg, err := config.LoadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var eps, ids []string
	for _, ep := range cfg.Endpoints {
		eps = append(eps, ep.ID)
	}
	cfg.Clients = nil
	for _, cl := range cls {
		cl.Endpoints = eps
		cfg.Clients = append(cfg.Clients, cl)
		ids = append(ids, cl.ID)
	}
	for i := range cfg.Environments {
		cfg.Environments[i].Clients = ids
	}
	if err := config.Save(dir, cfg); err != nil {
		t.Fatal(err)
	}
}

// stillTester is a tester with less motion asked for: 抽屉一开就到位，不用
// 等它滑完再点。看动画本身的测试自己用 ui.NewTester。
func stillTester(view func(*ui.Context), w, h int) *ui.Tester {
	tt := ui.NewTester(view, w, h)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	return tt
}

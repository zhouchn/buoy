package main

import (
	"net"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/engine"
	"github.com/morn/buoy/core/mqttx/testbroker"
)

// envEndpoint is the endpoint environment id of cfg connects to, to change
// in place. Each fixture environment has an endpoint of its own.
func envEndpoint(t *testing.T, cfg *config.Config, id string) *config.Endpoint {
	t.Helper()
	e, ok := cfg.Environment(id)
	if !ok {
		t.Fatalf("没有环境 %s", id)
	}
	for i := range cfg.Endpoints {
		if cfg.Endpoints[i].ID == e.Endpoint {
			return &cfg.Endpoints[i]
		}
	}
	t.Fatalf("环境 %s 的接入点 %s 不在", id, e.Endpoint)
	return nil
}

// pointEnv makes environment id of a's library connect to host:port.
func pointEnv(t *testing.T, a *app, id, host string, port int) {
	t.Helper()
	ep := envEndpoint(t, a.lib.Cfg, id)
	ep.Host, ep.Port = host, port
}

// waitHealth drains until none of ids is being checked, or fails after 5s.
func waitHealth(t *testing.T, a *app, ids ...string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		a.drainHealth()
		done := true
		for _, id := range ids {
			if h, ok := a.health[id]; !ok || h.Checking {
				done = false
			}
		}
		if done {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("巡检 5 秒没回来: %+v", a.health)
}

func TestHealthCheckFillsResults(t *testing.T) {
	a := &app{lib: testLibrary(t)}
	host, port := testbroker.Start(t)
	pointEnv(t, a, "alpha", host, port)
	pointEnv(t, a, "beta", "127.0.0.1", 1)
	a.startHealthCheck([]string{"alpha", "beta"}, time.Now())
	waitHealth(t, a, "alpha", "beta")
	if !a.health["alpha"].Result.Connected {
		t.Errorf("alpha 应连上: %+v", a.health["alpha"])
	}
	if b := a.health["beta"].Result; b.Status != engine.Error || b.Error == "" {
		t.Errorf("beta 应失败并给原因: %+v", b)
	}
}

func TestHealthCheckDoesNotBlockTheView(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() { // 只接不答：端口通，CONNACK 永远不来
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			t.Cleanup(func() { c.Close() })
		}
	}()
	a := &app{lib: testLibrary(t), section: "reports"}
	a.mock = newMockState()
	a.conn = testConnState(t)
	a.lib.Cfg.ConnectTimeoutMS = 2000
	pointEnv(t, a, "alpha", "127.0.0.1", l.Addr().(*net.TCPAddr).Port)
	tt := ui.NewTester(a.view, 1100, 700)
	a.startHealthCheck([]string{"alpha"}, time.Now())
	start := time.Now()
	tt.Frame()
	if d := time.Since(start); d > 200*time.Millisecond {
		t.Errorf("巡检挡住了界面 %v", d)
	}
	if !a.health["alpha"].Checking {
		t.Error("应在检查中")
	}
}

func TestHealthResultForDeletedEnvIsDropped(t *testing.T) {
	a := &app{lib: testLibrary(t)}
	pointEnv(t, a, "beta", "127.0.0.1", 1)
	a.startHealthCheck([]string{"beta"}, time.Now())
	// 照产品代码的规矩换一份新的 Cfg，不原地改：巡检的 goroutine 还在读旧的。
	cfg := a.lib.Cfg.Clone()
	cfg.Environments = nil
	for _, e := range a.lib.Cfg.Environments {
		if e.ID != "beta" {
			cfg.Environments = append(cfg.Environments, e)
		}
	}
	a.lib.Cfg = cfg
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && len(a.healthCh) == 0 {
		time.Sleep(10 * time.Millisecond)
	}
	a.drainHealth()
	if _, ok := a.health["beta"]; ok {
		t.Errorf("被删环境的结果应丢弃: %+v", a.health["beta"])
	}
}

func TestHealthStale(t *testing.T) {
	now := time.Now()
	a := &app{lib: &Library{Cfg: &config.Config{Environments: []config.Environment{{ID: "a"}, {ID: "b"}, {ID: "c"}, {ID: "d"}}}}}
	a.health = map[string]envHealth{
		"a": {At: now.Add(-time.Minute)},
		"b": {At: now.Add(-6 * time.Minute)},
		"d": {Checking: true},
	}
	got := a.healthStale(now, []string{"a", "b", "c", "d"})
	sort.Strings(got)
	if strings.Join(got, ",") != "b,c" {
		t.Errorf("healthStale = %v", got)
	}
}

func TestToolbarHasHealthCheckOnMatrixOnly(t *testing.T) {
	a := &app{lib: testLibrary(t), section: "reports"}
	a.mock = newMockState()
	a.conn = testConnState(t)
	tt := ui.NewTester(a.view, 1100, 700)
	if !tt.HasText(msgHealthCheck()) {
		t.Errorf("矩阵页工具栏应有巡检: %q", tt.Texts())
	}
	a.section = "cases"
	tt.Frame()
	if tt.HasText(msgHealthCheck()) {
		t.Error("用例页不该有巡检")
	}
}

func TestAutoHealthCheckOnOpen(t *testing.T) {
	autoHealthCheckEnabled = true
	t.Cleanup(func() { autoHealthCheckEnabled = false })
	a := &app{lib: testLibrary(t), section: "reports"}
	a.mock = newMockState()
	a.conn = testConnState(t)
	for _, e := range a.lib.Cfg.Environments {
		pointEnv(t, a, e.ID, "127.0.0.1", 1)
	}
	tt := ui.NewTester(a.view, 1100, 700)
	for _, e := range a.lib.Cfg.Environments {
		if _, ok := a.health[e.ID]; !ok {
			t.Fatalf("进矩阵应自动巡检 %s", e.ID)
		}
	}
	var ids []string
	for _, e := range a.lib.Cfg.Environments {
		ids = append(ids, e.ID)
	}
	waitHealth(t, a, ids...)
	tt.Frame()
	for _, e := range a.lib.Cfg.Environments {
		if a.health[e.ID].Checking {
			t.Errorf("刚巡检过不该再发起: %s", e.ID)
		}
	}
}

// 自动巡检只在进入矩阵时触发，停在矩阵上不会每 5 分钟又拨一遍（review #5）。
func TestAutoHealthCheckOnlyOnEnteringMatrix(t *testing.T) {
	autoHealthCheckEnabled = true
	t.Cleanup(func() { autoHealthCheckEnabled = false })
	a := &app{lib: testLibrary(t), section: "reports"}
	a.mock = newMockState()
	a.conn = testConnState(t)
	old := time.Now().Add(-6 * time.Minute)
	a.health = map[string]envHealth{}
	for _, e := range a.lib.Cfg.Environments {
		a.health[e.ID] = envHealth{At: old}
	}
	tt := ui.NewTester(a.view, 1100, 700)
	if !a.anyChecking() {
		t.Fatal("进入矩阵应巡检过期的环境")
	}
	for id := range a.health {
		a.health[id] = envHealth{At: old}
	}
	tt.Frame()
	if a.anyChecking() {
		t.Error("一直停在矩阵上不该再自动巡检")
	}
	a.section = "cases"
	tt.Frame()
	a.section = "reports"
	tt.Frame()
	if !a.anyChecking() {
		t.Error("离开再回到矩阵应再巡检过期的")
	}
}

func TestAutoHealthCheckDisabledFlag(t *testing.T) {
	a := &app{lib: testLibrary(t), section: "reports"}
	a.mock = newMockState()
	a.conn = testConnState(t)
	ui.NewTester(a.view, 1100, 700)
	if len(a.health) != 0 {
		t.Errorf("测试里关掉自动巡检后不该拨号: %+v", a.health)
	}
}

// 改了连接参数的环境，旧地址的巡检结论作废——在途的那份回来也不算（review #1）。
func TestEditedEnvForgetsOldHealth(t *testing.T) {
	a := envApp(t)
	pointEnv(t, a, "alpha", "127.0.0.1", 1)
	a.health = map[string]envHealth{"beta": {Result: engine.ConnResult{EnvID: "beta", Connected: true}, At: time.Now()}}
	a.startHealthCheck([]string{"alpha"}, time.Now()) // 在途

	cfg := a.lib.Cfg.Clone()
	envEndpoint(t, cfg, "alpha").Port = 18830
	envEndpoint(t, cfg, "beta").Host = "moved.local"
	if err := a.saveEnvs(cfg); err != nil {
		t.Fatal(err)
	}
	if _, ok := a.health["beta"]; ok {
		t.Error("beta 改了地址，旧的「可连」应作废")
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && len(a.healthCh) == 0 {
		time.Sleep(10 * time.Millisecond)
	}
	a.drainHealth()
	if h, ok := a.health["alpha"]; ok && !h.Checking {
		t.Errorf("旧地址的在途结论不该落到改过的 alpha 上: %+v", h)
	}
}

// hungListener accepts connections and never answers them: a broker that
// takes the TCP connection and then hangs.
func hungListener(t *testing.T) (string, int) {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var conns []net.Conn
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			conns = append(conns, c)
		}
	}()
	t.Cleanup(func() {
		l.Close()
		for _, c := range conns {
			c.Close()
		}
	})
	addr := l.Addr().(*net.TCPAddr)
	return "127.0.0.1", addr.Port
}

// 一个接了连接就不吭声的 broker：巡检不能永远「检查中」，到连接期限要说失败。
func TestHungCheckEndsInFailure(t *testing.T) {
	a := &app{lib: testLibrary(t)}
	host, port := hungListener(t)
	pointEnv(t, a, "alpha", host, port)
	a.lib.Cfg.ConnectTimeoutMS = 300
	a.startHealthCheck([]string{"alpha"}, time.Now())
	waitHealth(t, a, "alpha")
	h := a.health["alpha"]
	if h.Result.Connected || h.Result.Error == "" {
		t.Errorf("挂住的巡检应以失败收场: %+v", h.Result)
	}
	if _, color := a.healthLine("alpha"); color != statusColor(a.t().Status, engine.Error) {
		t.Error("列头应是失败色")
	}
}

// 重新载入时还在拨号的巡检要放掉：旧通道没人读，第 9 批起的 goroutine 会
// 永远堵在发送上；它们问的也是旧配置。
func TestReloadReleasesInFlightChecks(t *testing.T) {
	a := &app{lib: testLibrary(t)}
	t.Setenv("BUOY_DATA_DIR", a.lib.Dir)
	host, port := hungListener(t)
	a.lib.Cfg.ConnectTimeoutMS = 60_000
	var ids []string
	a.lib.Cfg.Endpoints = append(a.lib.Cfg.Endpoints, config.Endpoint{ID: "ep-hung", Host: host, Port: port})
	a.lib.Cfg.Clients = append(a.lib.Cfg.Clients, config.Client{ID: "cl-hung", Protocol: "5", Endpoints: []string{"ep-hung"}})
	for i := 0; i < 10; i++ {
		id := "hung-" + strconv.Itoa(i)
		ids = append(ids, id)
		a.lib.Cfg.Environments = append(a.lib.Cfg.Environments, config.Environment{ID: id, Endpoint: "ep-hung", Clients: []string{"cl-hung"}})
	}
	base := runtime.NumGoroutine()
	for _, id := range ids { // 一批一个：10 批，比通道的缓冲（8）多
		a.startHealthCheck([]string{id}, time.Now())
	}
	time.Sleep(100 * time.Millisecond) // 让它们都拨上、挂住
	a.reload()
	deadline := time.Now().Add(3 * time.Second)
	for runtime.NumGoroutine() > base+2 {
		if time.Now().After(deadline) {
			t.Fatalf("重新载入后在途巡检没放掉: goroutine %d，起点 %d", runtime.NumGoroutine(), base)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// 角色不影响能不能连上：只改角色，巡检结论还作数。
func TestRoleChangeKeepsHealth(t *testing.T) {
	prev := matrixLibrary(t).Cfg
	next := prev.Clone()
	next.Clients[0].Role = "设备"
	if got := connectChanged(prev, next); len(got) != 0 {
		t.Errorf("connectChanged = %v, want none", got)
	}
}

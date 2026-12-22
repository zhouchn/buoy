package main

import (
	"github.com/morn/buoy/core/creds"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/engine"
	"github.com/morn/buoy/core/paramset"
	"github.com/morn/buoy/core/plan"
)

// hoverText hovers the element shown as label and reports whether want
// appears (a tooltip).
func hoverText(t *testing.T, tt *ui.Tester, label, want string) bool {
	t.Helper()
	r, ok := tt.Find(label)
	if !ok {
		t.Fatalf("找不到 %q; texts %q", label, tt.Texts())
	}
	tt.Move(r.X+r.W/2, r.Y+r.H/2)
	tt.Advance(2 * time.Second)
	tt.Frame()
	return tt.HasText(want)
}

// 列头悬停显示完整地址（spec §5.2），不是又一遍名字。
func TestEnvHeadTooltipIsAddress(t *testing.T) {
	a, tt := matrixApp(t)
	e, _ := a.lib.Cfg.Environment("alpha")
	if !hoverText(t, tt, msgEnvHeaderLabel(e.DisplayName(), false), "mqtt://broker-alpha.local:1883") {
		t.Errorf("悬停应显示地址; texts %q", tt.Texts())
	}
	cfg := a.lib.Cfg.Clone()
	ep := envEndpoint(t, cfg, "beta")
	ep.Transport, ep.Path = config.TransportWSS, "/mqtt"
	a.lib.Cfg = cfg
	tt.Move(0, 0)
	tt.Frame()
	b, _ := cfg.Environment("beta")
	if !hoverText(t, tt, msgEnvHeaderLabel(b.DisplayName(), false), "wss://broker-beta.local:1883/mqtt") {
		t.Errorf("ws 地址带路径; texts %q", tt.Texts())
	}
}

// 受保护的列解锁后列头看得出来：🔓，读屏说本轮已解锁。
func TestUnlockedProtectedHeadIsMarked(t *testing.T) {
	a, tt := matrixApp(t)
	cfg := a.lib.Cfg.Clone()
	protect(cfg, cfg.Environments[0])
	a.lib.Cfg = cfg
	tt.Frame()
	name := matrixColumnLabel(cfg, cfg.Environments[0])
	if !tt.HasText("🔒 "+name) || tt.HasText("🔓 "+name) {
		t.Fatalf("未解锁应是 🔒: %q", tt.Texts())
	}
	a.unlocked = map[string]bool{"alpha": true}
	tt.Frame()
	if !tt.HasText("🔓 " + name) {
		t.Errorf("解锁后应是 🔓: %q", tt.Texts())
	}
	if _, ok := tt.Find(msgEnvHeaderLabel(cfg.Environments[0].DisplayName(), true)); !ok {
		t.Error("读屏标签应说本轮已解锁")
	}
}

// 抽屉贴窗口右缘，不在内容区的 16px 内边距里；矩阵不画进抽屉底下。
func TestDrawerFlushRight(t *testing.T) {
	const w, h = 1100, 720
	a, _ := matrixApp(t)
	tt := ui.NewTester(a.view, w, h)
	a.drawerEnv = "alpha"
	tt.Frame()
	r, ok := tt.Find(msgDrawerLabel())
	if !ok {
		t.Fatalf("找不到抽屉; texts %q", tt.Texts())
	}
	if right := r.X + r.W; right < w-0.5 || right > w+0.5 {
		t.Errorf("抽屉右缘 %.1f，窗口宽 %d", right, w)
	}
}

// 透镜段：「这个环境」那一层给的值照常，回落来的（所有环境、环境自己）淡显。
func TestLensFallbackMuted(t *testing.T) {
	e := config.Environment{ID: "alpha", Endpoint: "ep", Client: "cl-env", Params: map[string]string{"own": "1", "shared": "e"}}
	cfg := &config.Config{
		Endpoints:    []config.Endpoint{{ID: "ep", Host: "h", Port: 1}},
		Clients:      []config.Client{{ID: "cl-env", Protocol: "5", Username: "env-user", Endpoints: []string{"ep"}}},
		Environments: []config.Environment{e},
	}
	a := &app{lib: &Library{Cfg: cfg, Passwords: creds.ClientPasswords{Key: testMasterKey}}}
	set := paramset.Set{ID: "s", Params: map[string]string{"shared": "all"},
		Environments: map[string]map[string]string{"alpha": {"here": "x"}}}
	got := map[string]bool{}
	for _, v := range a.lensValues(e, set) {
		got[v.Label] = v.Muted
	}
	// 客户端回落到环境的默认客户端：淡显；它的密码状态也淡显。
	want := map[string]bool{"here": false, "shared": true, "own": true, msgClientRowLabel(): true, msgPasswordLabel(): true}
	for k, m := range want {
		if got[k] != m {
			t.Errorf("%s: Muted = %v，要 %v (%v)", k, got[k], m, got)
		}
	}
}

// lensTexts is the texts of the drawer's lens section.
func lensTexts(tt *ui.Tester, set paramset.Set) []string {
	var out []string
	in := false
	for _, s := range tt.Texts() {
		switch {
		case s == msgLensSection(paramSetLabel(set)):
			in = true
		case s == msgEditInParamView():
			in = false
		case in:
			out = append(out, s)
		}
	}
	return out
}

func hasIn(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}

// 密码跟着客户端走：用到的客户端有用户名才有密码一行，写它的状态；没有
// 用户名就没有这一行，不说「未设置」误导人去设。
func TestLensPasswordRowFollowsUsername(t *testing.T) {
	a, tt := drawerApp(t)
	cfg := a.lib.Cfg.Clone()
	cfg.Clients = append(cfg.Clients, config.Client{ID: "cl-fleet", Protocol: "5", Username: "fleet", Endpoints: []string{"ep-alpha"}})
	a.lib.Cfg = cfg
	set := paramset.Set{ID: "s", Client: "cl-fleet"}
	a.lib.ParamSets = []paramset.Set{set}
	a.drawerEnv = "alpha"
	tt.Frame()
	if l := lensTexts(tt, set); !hasIn(l, msgPasswordLabel()) || !hasIn(l, pwNone.String()) {
		t.Fatalf("有用户名没密码应显示密码行「未设置」: %q", l)
	}
	sealed, err := a.lib.Passwords.Seal("pw")
	if err != nil {
		t.Fatal(err)
	}
	cfg.Clients[len(cfg.Clients)-1].Password = sealed
	tt.Frame()
	if l := lensTexts(tt, set); !hasIn(l, pwSet.String()) {
		t.Errorf("存了密码应显示已设置: %q", l)
	}
	// 不指定客户端：alpha 默认的 cl-v5 没有用户名。
	a.lib.ParamSets = []paramset.Set{{ID: "s"}}
	tt.Frame()
	if l := lensTexts(tt, paramset.Set{ID: "s"}); hasIn(l, msgPasswordLabel()) || hasIn(l, pwNone.String()) {
		t.Errorf("没有用户名不该有密码一行: %q", l)
	}
}

// 抽屉里的本轮计数说是哪一份报告的。
func TestDrawerCountsNameTheReport(t *testing.T) {
	a, tt := drawerApp(t)
	a.cells = map[cellKey]cellState{{CaseID: "c1", ParamSetID: "s", EnvID: "alpha"}: {Status: engine.Pass}}
	a.drawerEnv = "alpha"
	tt.Frame()
	rep := a.shownReport()
	found := false
	for _, s := range tt.Texts() {
		if strings.HasPrefix(s, rep.Label) && strings.Contains(s, "通过 1") {
			found = true
		}
	}
	if !found {
		t.Errorf("计数行应以报告名 %q 开头: %q", rep.Label, tt.Texts())
	}
}

// 换到不含那一列的计划：连接层下钻跟着收起。
func TestSelectedConnClearedWhenColumnLeaves(t *testing.T) {
	a, tt := matrixApp(t)
	a.selectedConn = "alpha"
	tt.Frame()
	a.lib.Plans = []plan.Plan{{ID: "p", Name: "只有 beta", Envs: []string{"beta"}}}
	a.selectedPlan = "p"
	tt.Frame()
	if a.selectedConn != "" {
		t.Errorf("alpha 不在矩阵里了，下钻还开着: %q", a.selectedConn)
	}
}

package main

import (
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
	cfg.Environments[1].Connect.Transport = config.TransportWSS
	cfg.Environments[1].Connect.Path = "/mqtt"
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
	cfg.Environments[0].Protected = true
	a.lib.Cfg = cfg
	tt.Frame()
	name := matrixColumnLabel(cfg.Environments[0])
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
	e := config.Environment{ID: "alpha", Params: map[string]string{"own": "1", "shared": "e"},
		Connect: config.ConnectParams{Username: "env-user"}}
	set := paramset.Set{ID: "s", Params: map[string]string{"shared": "all"},
		Environments: map[string]map[string]string{"alpha": {"here": "x"}}}
	got := map[string]bool{}
	for _, v := range lensValues(e, set) {
		got[v.Label] = v.Muted
	}
	want := map[string]bool{"here": false, "shared": true, "own": true, msgEnvUsername(): true, msgEnvClientID(): true}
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

// 身份三行：密码跟着用户名走；匿名时说不用密码，不说「未设置」误导人去设。
func TestLensPasswordRowFollowsUsername(t *testing.T) {
	a, tt := drawerApp(t)
	withKeychain(a)
	set := paramset.Set{ID: "s", Connect: paramset.Identity{Username: "fleet"}}
	a.lib.ParamSets = []paramset.Set{set}
	a.drawerEnv = "alpha"
	tt.Frame()
	if l := lensTexts(tt, set); !hasIn(l, msgPasswordLabel()) || !hasIn(l, msgPasswordUnsetCell()) {
		t.Fatalf("有用户名没密码应显示密码行「未设置」: %q", l)
	}
	if err := a.setPassword(paramset.SetPasswordKey("s"), "pw", false); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if l := lensTexts(tt, set); !hasIn(l, msgPasswordSetCell()) {
		t.Errorf("存了密码应显示已设置: %q", l)
	}
	a.lib.ParamSets = []paramset.Set{{ID: "s"}}
	tt.Frame()
	if l := lensTexts(tt, paramset.Set{ID: "s"}); !hasIn(l, msgNoPasswordNeeded()) || hasIn(l, msgPasswordUnsetCell()) {
		t.Errorf("匿名应说不用密码: %q", l)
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

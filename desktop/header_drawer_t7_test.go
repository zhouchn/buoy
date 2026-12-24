package main

import (
	"github.com/morn/buoy/core/creds"
	"image/color"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/engine"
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

// 抽屉是浮层：右边和底边露出页面，矩阵不因为它开着就挪位。高跟着内容走，
// 窗口矮了就停在底边的留白上。
func TestDrawerFloats(t *testing.T) {
	const w, h = 1100, 400
	a, _ := matrixApp(t)
	tt := stillTester(a.view, w, h)
	head := msgEnvHeaderLabel("beta", false)
	before, _ := tt.Find(head)
	a.drawerEnv = "alpha"
	tt.Frame()
	r, ok := tt.Find(msgDrawerLabel())
	if !ok {
		t.Fatalf("找不到抽屉; texts %q", tt.Texts())
	}
	if gx, gy := w-(r.X+r.W), h-(r.Y+r.H); gx < pagePad-0.5 || gx > pagePad+0.5 || gy < pagePad-0.5 || gy > pagePad+0.5 {
		t.Errorf("抽屉离右边 %.1f、底边 %.1f，都应是 %d", gx, gy, pagePad)
	}
	tt.SetSize(w, 900)
	tt.Frame()
	if r, _ := tt.Find(msgDrawerLabel()); r.H < 400 || r.Y+r.H > 850 {
		t.Errorf("窗口高时抽屉应只有内容那么高: %+v", r)
	}
	if after, ok := tt.Find(head); !ok || after != before {
		t.Errorf("开了抽屉，列头从 %+v 挪到 %+v", before, after)
	}
}

// 透镜段：客户端自己给的值照常，回落到环境的淡显；没选格子时客户端是
// 默认的，照常显示。
func TestLensFallbackMuted(t *testing.T) {
	e := config.Environment{ID: "alpha", Endpoint: "ep", Clients: []string{"cl-env"}, Params: map[string]string{"own": "1", "shared": "e"}}
	cfg := &config.Config{
		Endpoints: []config.Endpoint{{ID: "ep", Host: "h", Port: 1}},
		Clients: []config.Client{{ID: "cl-env", Protocol: "5", Username: "env-user", Endpoints: []string{"ep"},
			Params: map[string]string{"shared": "dev", "here": "x"}}},
		Environments: []config.Environment{e},
	}
	a := &app{lib: &Library{Cfg: cfg, Passwords: creds.ClientPasswords{Key: testMasterKey}}}
	got := map[string]bool{}
	id, from := a.lensClient(e)
	for _, v := range a.lensValues(e, id, from) {
		got[v.Label] = v.Muted
	}
	want := map[string]bool{"here": false, "shared": false, "own": true, msgLensClient(): false, msgPasswordLabel(): true}
	for k, m := range want {
		if got[k] != m {
			t.Errorf("%s: Muted = %v，要 %v (%v)", k, got[k], m, got)
		}
	}
}

// lensTexts is the texts of the drawer's lens section, which ends the
// drawer's scrolling part but for 在工作台打开.
func lensTexts(tt *ui.Tester, client string) []string {
	var out []string
	in := false
	for _, s := range tt.Texts() {
		switch {
		case s == msgLensSection(client):
			in = true
		case s == msgOpenInWorkbench():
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
	cfg.Environments[0].Clients = []string{"cl-fleet", "cl-v5"}
	a.lib.Cfg = cfg
	a.drawerEnv = "alpha"
	tt.Frame()
	if l := lensTexts(tt, "cl-fleet"); !hasIn(l, msgPasswordLabel()) || !hasIn(l, pwNone.String()) {
		t.Fatalf("有用户名没密码应显示密码行「未设置」: %q", l)
	}
	sealed, err := a.lib.Passwords.Seal("pw")
	if err != nil {
		t.Fatal(err)
	}
	cfg.Clients[len(cfg.Clients)-1].Password = sealed
	tt.Frame()
	if l := lensTexts(tt, "cl-fleet"); !hasIn(l, pwSet.String()) {
		t.Errorf("存了密码应显示已设置: %q", l)
	}
	// 选了 cl-v5 那一列的格子：它没有用户名。
	a.selectedCell = &cellKey{CaseID: "c1", EnvID: "alpha", Client: "cl-v5"}
	tt.Frame()
	if l := lensTexts(tt, "cl-v5"); len(l) == 0 || hasIn(l, msgPasswordLabel()) || hasIn(l, pwNone.String()) {
		t.Errorf("没有用户名不该有密码一行: %q", l)
	}
}

// 抽屉里的本轮计数说是哪一份报告的。
func TestDrawerCountsNameTheReport(t *testing.T) {
	a, tt := drawerApp(t)
	a.cells = map[cellKey]cellState{{CaseID: "c1", EnvID: "alpha", Client: "cl-v5"}: {Status: engine.Pass}}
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

// 本来放得下的矩阵，开了抽屉也不会变得能横向滚：不冒出滚动条。
func TestDrawerAddsNoScroll(t *testing.T) {
	a, tt := drawerApp(t)
	a.requestDrawer("alpha")
	tt.Frame()
	head := msgEnvHeaderLabel("alpha", false)
	before, ok := tt.Find(head)
	if !ok {
		t.Fatalf("找不到列头; texts %q", tt.Texts())
	}
	tt.Scroll(before.X+20, before.Y+20, 5000, 0)
	tt.Frame()
	if after, _ := tt.Find(head); after != before {
		t.Errorf("矩阵横向滚动了: %+v → %+v", before, after)
	}
}

// 点矩阵的空白处关掉抽屉；点抽屉自己不关，点另一个列头换过去，没存的修改
// 先问。
func TestClickOutsideClosesDrawer(t *testing.T) {
	a, tt := drawerApp(t)
	open := func() ui.Rect {
		a.requestDrawer("alpha")
		tt.Frame()
		d, ok := tt.Find(msgDrawerLabel())
		if !ok {
			t.Fatalf("找不到抽屉; texts %q", tt.Texts())
		}
		return d
	}
	click := func(x, y float32) { tt.ClickAt(x, y); tt.Frame() }

	d := open()
	click(d.X+d.W/2, d.Y+d.H-5)
	if a.drawerEnv != "alpha" {
		t.Error("点抽屉自己的空白处不该关")
	}
	click(d.X-60, d.Y+d.H-60)
	if a.drawerEnv != "" {
		t.Error("点矩阵的空白处应关掉")
	}

	open()
	if err := tt.Click(msgEnvHeaderLabel("beta", false)); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.drawerEnv != "beta" {
		t.Errorf("点另一个列头应换过去: %q", a.drawerEnv)
	}

	open()
	conn, ok := tt.Find(msgConnCellLabel("beta", msgNoCheck(), ""))
	if !ok {
		t.Fatalf("找不到连接层的格子; texts %q", tt.Texts())
	}
	click(conn.X+conn.W/2, conn.Y+conn.H/2)
	if a.drawerEnv != "" || a.selectedConn != "beta" {
		t.Errorf("点别的格子应关抽屉、开详情: drawer %q conn %q", a.drawerEnv, a.selectedConn)
	}

	open()
	a.envEdit.draft.timeout = "123"
	tt.Frame()
	click(d.X-60, d.Y+d.H-60)
	if a.drawerEnv != "alpha" || !a.delAsk.open {
		t.Errorf("有没存的修改应先问: drawer %q ask %v", a.drawerEnv, a.delAsk.open)
	}
}

// 抽屉从窗口右边滑进来、滑出去；滑出去的是带着内容的抽屉，不是一块空板，
// 也不再接点击。
func TestDrawerSlides(t *testing.T) {
	const w = 1300
	a, _ := drawerApp(t)
	tt := ui.NewTester(a.view, w, 900)
	tt.Frame()
	left := func() float32 {
		r, ok := tt.Find(msgDrawerLabel())
		if !ok {
			t.Fatalf("找不到抽屉; texts %q", tt.Texts())
		}
		return r.X
	}
	rest := float32(w - pagePad - drawerWidth)

	a.requestDrawer("alpha")
	tt.Frame()
	if x := left(); x < w {
		t.Errorf("刚打开应在窗口外: x=%.1f", x)
	}
	tt.Advance(60 * time.Millisecond)
	if x := left(); x <= rest || x >= w {
		t.Errorf("途中应在窗口边和落点之间: x=%.1f", x)
	}
	tt.Advance(time.Second)
	if x := left(); x != rest {
		t.Errorf("应停在 %.1f: x=%.1f", rest, x)
	}

	settled := tt.Image()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.drawerEnv != "" {
		t.Fatal("Esc 应关抽屉")
	}
	tt.Advance(40 * time.Millisecond)
	// 量标题那一块有没有深色的字：空板没有。
	dark := func(img interface{ RGBAAt(x, y int) color.RGBA }) (n int) {
		for x := int(rest); x < w; x++ {
			for y := 55; y < 85; y++ {
				if p := img.RGBAAt(x, y); p.R < 90 {
					n++
				}
			}
		}
		return n
	}
	if was, now := dark(settled), dark(tt.Image()); was == 0 || now == 0 {
		t.Errorf("滑出去时应带着内容: 深色像素 %d → %d", was, now)
	}
	tt.Advance(time.Second)
	if n := dark(tt.Image()); n != 0 {
		t.Errorf("滑完应什么都不剩: 深色像素 %d", n)
	}
}

// 系统要求减弱动态效果时不滑，直接出现。
func TestDrawerReduceMotion(t *testing.T) {
	a, tt := drawerApp(t) // stillTester
	a.requestDrawer("alpha")
	tt.Frame()
	if r, ok := tt.Find(msgDrawerLabel()); !ok || r.X != 1300-pagePad-drawerWidth {
		t.Errorf("应直接到位: %+v", r)
	}
}

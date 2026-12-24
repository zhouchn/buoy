package main

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/engine"
)

// env adds to cfg an environment id on an endpoint of its own tagged with
// region and, as the old labels.env was converted, env = stage.
func env(cfg *config.Config, id, region, stage string) {
	tags := config.Tags{}
	if region != "" {
		tags["region"] = region
	}
	if stage != "" {
		tags["env"] = stage
	}
	cfg.Endpoints = append(cfg.Endpoints, config.Endpoint{ID: "ep-" + id, Host: "h", Port: 1, Tags: tags})
	cfg.Environments = append(cfg.Environments, config.Environment{ID: id, Endpoint: "ep-" + id})
}

func TestGroupEnvs(t *testing.T) {
	cfg := &config.Config{}
	env(cfg, "us-stg", "us", "staging")
	env(cfg, "cn-prod", "cn", "prod")
	env(cfg, "us-prod", "us", "prod")
	env(cfg, "lab", "", "")
	env(cfg, "cn-stg", "cn", "staging")
	gs := groupEnvs(cfg, cfg.Environments)
	var got []string
	for _, g := range gs {
		var ids []string
		for _, e := range g.Envs {
			ids = append(ids, e.ID)
		}
		got = append(got, g.Value+":"+strings.Join(ids, "/"))
	}
	if want := "us:us-prod/us-stg,cn:cn-prod/cn-stg,:lab"; strings.Join(got, ",") != want {
		t.Errorf("groupEnvs = %s, want %s", strings.Join(got, ","), want)
	}
}

func matrixApp(t *testing.T) (*app, *ui.Tester) {
	t.Helper()
	a := &app{lib: matrixLibrary(t), section: "reports"}
	a.conn = testConnState(t)
	return a, stillTester(a.view, 1200, 800)
}

func TestUnlabeledEnvGoesToUngrouped(t *testing.T) {
	a, tt := matrixApp(t)
	a.lib.Cfg.Endpoints = append(a.lib.Cfg.Endpoints, config.Endpoint{ID: "ep-lab", Host: "h", Port: 1})
	a.lib.Cfg.Environments = append(a.lib.Cfg.Environments, config.Environment{ID: "lab", Endpoint: "ep-lab"})
	tt.Frame()
	if !tt.HasText(msgUngrouped()) || !tt.HasText("lab") {
		t.Errorf("没有标签的环境应进「未分组」并显示名字: %q", tt.Texts())
	}
}

func TestHeaderShowsHealth(t *testing.T) {
	a, tt := matrixApp(t)
	now := time.Now()
	a.health = map[string]envHealth{
		"alpha": {Result: engine.ConnResult{EnvID: "alpha", Connected: true, Elapsed: 42 * time.Millisecond}, At: now},
		"beta":  {Result: engine.ConnResult{EnvID: "beta", Status: engine.Error, Error: "拒绝连接\n细节"}, At: now},
	}
	tt.Frame()
	for _, want := range []string{msgConnUp() + " · 42 ms", msgConnDown(), msgConnLayer()} {
		if !tt.HasText(want) {
			t.Errorf("缺 %q: %q", want, tt.Texts())
		}
	}
	a.health["alpha"] = envHealth{Checking: true}
	tt.Frame()
	if !tt.HasText(msgChecking()) {
		t.Errorf("检查中的列应写 %q", msgChecking())
	}
}

func TestClickHeaderOpensDrawerTarget(t *testing.T) {
	a, tt := matrixApp(t)
	if err := tt.Click("alpha"); err != nil {
		t.Fatal(err)
	}
	if a.drawerEnv != "alpha" {
		t.Errorf("drawerEnv = %q", a.drawerEnv)
	}
}

func TestClickRowHeaderGoesToCase(t *testing.T) {
	a, tt := matrixApp(t)
	if err := tt.Click("上报一次"); err != nil {
		t.Fatal(err)
	}
	if a.section != "cases" || a.caseTitle() != "上报一次" {
		t.Errorf("section %q 用例 %q", a.section, a.caseTitle())
	}
}

// 列头写环境自己的名字、阶段和主机；连通性只在连接层一行说一次。
func TestHeaderNamesEnvAndHost(t *testing.T) {
	a, tt := matrixApp(t)
	a.lib.Cfg.Endpoints = append(a.lib.Cfg.Endpoints, config.Endpoint{ID: "ep-x", Host: "x.example.com", Port: 1883, Tags: map[string]string{"stage": "prod"}})
	a.lib.Cfg.Environments = append(a.lib.Cfg.Environments, config.Environment{ID: "线上甲", Endpoint: "ep-x"})
	a.health = map[string]envHealth{"线上甲": {Result: engine.ConnResult{Connected: true, Elapsed: 42 * time.Millisecond}, At: time.Now()}}
	tt.Frame()
	wantTexts(t, tt, "线上甲", "prod", "x.example.com")
	n := 0
	for _, s := range tt.Texts() {
		if strings.Contains(s, "42 ms") && !strings.HasPrefix(s, msgConnLayer()+" · ") { // 后者是读屏标签
			n++
		}
	}
	if n != 1 {
		t.Errorf("时延出现 %d 次，want 1: %q", n, tt.Texts())
	}
}

func TestManyEnvsScrollNotClip(t *testing.T) {
	const w, h = 1100, 720
	a := &app{lib: matrixLibrary(t), section: "reports"}
	a.conn = testConnState(t)
	for i := 0; i < 10; i++ {
		a.lib.Cfg.Environments = append(a.lib.Cfg.Environments,
			// ep-alpha is tagged region 欧洲.
			config.Environment{ID: fmt.Sprintf("extra-%02d", i), Endpoint: "ep-alpha"})
	}
	tt := stillTester(a.view, w, h)
	// 网格比窗口宽时只能在自己里面横向滚：宽度一旦漏出去，整个内容区被撑宽，
	// 靠右的东西——工具栏的「跑一轮」、抽屉——就被推到窗口外（b78307b 修过的
	// 那次）。像素检查测不出来：纵向 Scroll 会把溢出裁掉，右侧内边距照样干净。
	for _, drawer := range []string{"", "alpha"} {
		a.drawerEnv = drawer
		tt.Frame()
		if r, ok := tt.Find(msgStartRun()); !ok || r.X+r.W > w-8 {
			t.Errorf("[抽屉 %q] 「跑一轮」被推出了窗口: %+v", drawer, r)
		}
		if drawer == "" {
			continue
		}
		r, ok := tt.Find(msgDrawerLabel())
		if !ok || r.X+r.W > w-pagePad+0.5 || r.X < w-pagePad-drawerWidth-0.5 {
			t.Errorf("抽屉没在窗口右边留出 %v: %+v", pagePad, r)
		}
	}
	if !tt.HasText("extra-09") {
		t.Errorf("最后一列应在（可滚动到）: %q", tt.Texts())
	}
}

func TestEmptyMatrixInvitesNewEnv(t *testing.T) {
	a, tt := matrixApp(t)
	cfg := a.lib.Cfg.Clone()
	cfg.Environments = nil
	a.lib.Cfg = cfg
	tt.Frame()
	if !tt.HasText(msgNoEnvsHero()) {
		t.Fatalf("没有环境时应邀请新建: %q", tt.Texts())
	}
	if err := tt.Click(msgNewEnv()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.drawerEnv != newEnvDrawer {
		t.Errorf("drawerEnv = %q", a.drawerEnv)
	}
}

// 列头、行头用键盘够得着：Tab 到列头按空格就开抽屉（review #6）。
func TestHeaderReachableByKeyboard(t *testing.T) {
	a, tt := matrixApp(t)
	label := msgEnvHeaderLabel("alpha", false)
	for i := 0; i < 60 && !tt.Focused(label); i++ {
		tt.Key(0, ui.KeyTab)
		tt.Frame()
	}
	if !tt.Focused(label) {
		t.Fatal("Tab 到不了 alpha 的列头")
	}
	tt.Key(0, ui.KeySpace)
	tt.Frame()
	if a.drawerEnv != "alpha" {
		t.Errorf("空格应打开抽屉: %q", a.drawerEnv)
	}
}

func manyEnvApp(t *testing.T) (*app, *ui.Tester) {
	t.Helper()
	a := &app{lib: matrixLibrary(t), section: "reports"}
	a.conn = testConnState(t)
	for i := 0; i < 10; i++ {
		a.lib.Cfg.Environments = append(a.lib.Cfg.Environments,
			// ep-alpha is tagged region 欧洲.
			config.Environment{ID: fmt.Sprintf("extra-%02d", i), Endpoint: "ep-alpha"})
	}
	return a, stillTester(a.view, 1100, 720)
}

func TestRowHeadersStayWhenScrolledSideways(t *testing.T) {
	_, tt := manyEnvApp(t)
	head, ok := tt.Find("上报一次")
	if !ok {
		t.Fatal("没有行头")
	}
	col0, _ := tt.Find("环境 alpha，点开看详情")
	// 在格子区上横向滚
	tt.Scroll(col0.X+col0.W/2, head.Y+head.H/2, 800, 0)
	tt.Advance(time.Second) // 滚动可能带动画
	tt.Frame()
	head2, _ := tt.Find("上报一次")
	col02, _ := tt.Find("环境 alpha，点开看详情")
	// 滚出可视区的元素 Find 回来宽度是 0：行头必须还整个看得见。
	if head2.X != head.X || head2.W < head.W-1 {
		t.Errorf("行头跟着滚走了: %v → %v", head.X, head2.X)
	}
	if col02.X >= col0.X && col02.W >= col0.W-1 {
		t.Errorf("列应被滚走: %v → %v", col0.X, col02.X)
	}
}

func TestGridRowsAligned(t *testing.T) {
	a, tt := matrixApp(t)
	_ = a
	for _, pair := range [][2]string{
		{msgConnLayer(), msgConnCellLabel("alpha", msgNoCheck(), "")},
		{"上报一次", "上报一次 · alpha · 常规设备 · 待定"},
		{"第三次上报", "第三次上报 · beta · 边界设备 · 待定"},
	} {
		h, ok1 := tt.Find(pair[0])
		cell, ok2 := tt.Find(pair[1])
		if !ok1 || !ok2 {
			t.Fatalf("找不到 %v", pair)
		}
		if d := (h.Y + h.H/2) - (cell.Y + cell.H/2); d > 1 || d < -1 {
			t.Errorf("%s 与格子不在一行: 中线差 %.1f", pair[0], d)
		}
	}
}

func openHeadMenu(t *testing.T, tt *ui.Tester, id string) {
	t.Helper()
	if err := tt.RightClick(msgEnvHeaderLabel(id, false)); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
}

func TestHeadMenuItems(t *testing.T) {
	_, tt := drawerApp(t)
	openHeadMenu(t, tt, "alpha")
	for _, want := range []string{msgOpenInWorkbench(), msgCheckColumn(), msgCopyEnv(), msgDeleteEnvButton()} {
		if !tt.HasText(want) {
			t.Errorf("列头菜单缺 %q: %q", want, tt.Texts())
		}
	}
}

func TestHeadMenuCheckColumn(t *testing.T) {
	a, tt := drawerApp(t)
	openHeadMenu(t, tt, "alpha")
	if err := tt.Click(msgCheckColumn()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.health["alpha"].Checking {
		t.Error("应巡检 alpha")
	}
	if _, ok := a.health["beta"]; ok {
		t.Error("别的列不该动")
	}
}

func TestHeadMenuCopyEnv(t *testing.T) {
	a, tt := drawerApp(t)
	openHeadMenu(t, tt, "alpha")
	if err := tt.Click(msgCopyEnv()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	alpha, _ := a.lib.Cfg.Environment("alpha")
	if a.drawerEnv != newEnvDrawer || a.envEdit.draft.name != msgCopyName("alpha") ||
		a.envEdit.draft.endpoint != alpha.Endpoint || !slices.Equal(a.envEdit.draft.clients, alpha.Clients) {
		t.Errorf("drawer %q name %q endpoint %q clients %q", a.drawerEnv, a.envEdit.draft.name, a.envEdit.draft.endpoint, a.envEdit.draft.clients)
	}
}

func TestDrawerHasNoDeleteButton(t *testing.T) {
	a, tt := drawerApp(t)
	tt.SetSize(1300, 1800)
	a.requestDrawer("alpha")
	tt.Frame()
	if tt.HasText(msgDeleteEnvButton()) {
		t.Error("删除环境应在列头菜单，不在抽屉里")
	}
}

// 列头菜单用键盘也打得开：Tab 到列头，按菜单键或 Shift+F10（review I2）。
func TestHeadMenuByKeyboard(t *testing.T) {
	for _, key := range []struct {
		mods ui.Modifiers
		key  ui.Key
	}{{0, ui.KeyContextMenu}, {ui.Shift, ui.KeyF10}} {
		_, tt := drawerApp(t)
		label := msgEnvHeaderLabel("alpha", false)
		for i := 0; i < 80 && !tt.Focused(label); i++ {
			tt.Key(0, ui.KeyTab)
			tt.Frame()
		}
		if !tt.Focused(label) {
			t.Fatal("Tab 到不了 alpha 的列头")
		}
		tt.Key(key.mods, key.key)
		tt.Frame()
		if !tt.HasText(msgCopyEnv()) {
			t.Errorf("按 %v 应打开列头菜单: %q", key.key, tt.Texts())
		}
	}
}

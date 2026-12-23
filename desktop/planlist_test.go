package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/morn/buoy/core/engine"
	"github.com/morn/buoy/core/plan"
)

// findInSidebar is where label is drawn, which must be in the sidebar.
// Tester.Find returns the first match, and the sidebar is built before the
// toolbar, so a label both carry (「全部」) is found in the sidebar first.
func findInSidebar(t *testing.T, tt *ui.Tester, a *app, label string) ui.Rect {
	t.Helper()
	r, ok := tt.Find(label)
	if !ok || r.X >= a.sidebarW() {
		t.Fatalf("侧栏里没有 %q (found %v at %v); texts %q", label, ok, r, tt.Texts())
	}
	return r
}

// 矩阵侧栏下半部分：计划组（「全部」在最前）在最近运行组之上。
func TestMatrixSidebarListsPlansThenRuns(t *testing.T) {
	lib, _ := planLibrary(t)
	a := &app{lib: lib, section: "reports"}
	a.mock = newMockState()
	a.conn = testConnState(t)
	tt := ui.NewTester(a.view, 1200, 700)
	title := findInSidebar(t, tt, a, msgPlansTitle())
	all := findInSidebar(t, tt, a, "全部")
	smoke := findInSidebar(t, tt, a, "冒烟")
	runs := findInSidebar(t, tt, a, msgReportListTitle())
	if !(title.Y < all.Y && all.Y < smoke.Y && smoke.Y < runs.Y) {
		t.Errorf("顺序不对: 计划 %v 全部 %v 冒烟 %v 最近运行 %v", title, all, smoke, runs)
	}
}

// 改一个计划写回文件时，别的计划里指向不存在用例的 ID 原样留着：
// 丢掉它们会让只列了坏 ID 的计划在下次载入时变成「全部」。
func TestSavePlansKeepsUnknownReferences(t *testing.T) {
	lib, _ := planLibrary(t) // typo: cases [nope]
	a := &app{lib: lib, section: "reports"}
	ps := slices.Clone(lib.Plans)
	ps[0].Name = "冒烟 2"
	if !a.savePlans(ps) {
		t.Fatalf("saveErr %q", a.plans.saveErr)
	}
	back, _, err := plan.Load(lib.Dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(back) != 2 || back[1].ID != "typo" || !reflect.DeepEqual(back[1].Cases, []string{"nope"}) {
		t.Errorf("typo 写回成 %+v", back)
	}
}

// 计划文件读不出：照常打开、警告里有路径，计划只读，文件一个字节不动。
func TestUnreadablePlansFileIsReadOnly(t *testing.T) {
	dir := matrixLibrary(t).Dir
	path := filepath.Join(dir, "plans.yaml")
	writeFile(t, path, "plans: [ {{{\n")
	lib, warnings, err := LoadLibrary(dir)
	if err != nil {
		t.Fatal(err)
	}
	if lib.PlansErr == nil || !strings.Contains(strings.Join(warnings, "\n"), path) {
		t.Fatalf("PlansErr %v warnings %v", lib.PlansErr, warnings)
	}
	a := &app{lib: lib}
	if a.plansWritable() || a.savePlans([]plan.Plan{{ID: "x"}}) {
		t.Error("读不出的计划文件不该能写")
	}
	if b, _ := os.ReadFile(path); string(b) != "plans: [ {{{\n" {
		t.Errorf("文件被改了: %q", b)
	}
}

// planMenuLabels is the items of the plan menu that shows, in order.
func planMenuLabels(tt *ui.Tester) []string {
	items := map[string]bool{msgRenamePlan(): true, msgDeletePlan(): true}
	var out []string
	in := false
	for _, s := range tt.Texts() {
		switch {
		case s == msgPlanMenuTitle():
			in = true
		case in && items[s] && (len(out) == 0 || out[len(out)-1] != s):
			out = append(out, s)
		}
	}
	return out
}

func loadPlans(t *testing.T, a *app) []plan.Plan {
	t.Helper()
	ps, _, err := plan.Load(a.lib.Dir)
	if err != nil {
		t.Fatal(err)
	}
	return ps
}

func planApp(t *testing.T) (*app, *ui.Tester) {
	t.Helper()
	lib, _ := planLibrary(t)
	a := &app{lib: lib, section: "reports", api: &API{}}
	a.mock = newMockState()
	a.conn = testConnState(t)
	return a, ui.NewTester(a.view, 1200, 700)
}

// 计划的行菜单：重命名、删除。「全部」是内置的，没有菜单。
func TestPlanRowMenu(t *testing.T) {
	a, tt := planApp(t)
	if err := tt.RightClick("冒烟"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := strings.Join(planMenuLabels(tt), ","); got != "重命名,删除" {
		t.Errorf("菜单 %q; texts %q", got, tt.Texts())
	}
	a.plans.menu.Close()
	tt.Frame()
	if err := tt.RightClick("全部"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.plans.menu.Owner() != "" || len(planMenuLabels(tt)) != 0 {
		t.Errorf("「全部」不该有菜单: owner %q", a.plans.menu.Owner())
	}
}

func TestRenamePlanInPlace(t *testing.T) {
	a, tt := planApp(t)
	if err := tt.RightClick("冒烟"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click(msgRenamePlan()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.plans.rename != "smoke" {
		t.Fatalf("没有进入改名: %q", a.plans.rename)
	}
	replaceText(tt, "快速冒烟")
	if a.plans.rename != "" {
		t.Errorf("改完没收起: %q", a.plans.rename)
	}
	if ps := loadPlans(t, a); ps[0].Name != "快速冒烟" {
		t.Errorf("文件里 %+v", ps[0])
	}
	findInSidebar(t, tt, a, "快速冒烟")
}

// 改名撞上已有的名字（包括内置的「全部」）：挂错误、不写文件、不收起。
func TestRenamePlanRejectsTakenName(t *testing.T) {
	for _, taken := range []string{"拼错", "全部"} {
		a, _ := planApp(t)
		a.startPlanRename("smoke")
		a.plans.renameDraft = taken
		a.commitPlanRename()
		if a.plans.renameEdit.err != msgPlanNameTaken() || a.plans.rename != "smoke" {
			t.Errorf("[%s] err %q rename %q", taken, a.plans.renameEdit.err, a.plans.rename)
		}
		if ps := loadPlans(t, a); ps[0].Name != "冒烟" {
			t.Errorf("[%s] 文件被改了: %+v", taken, ps[0])
		}
	}
}

// 删掉正在选中的计划：先问，答了才删；选中退回「全部」。运行中不出菜单。
func TestDeleteSelectedPlanFallsBackToAll(t *testing.T) {
	a, tt := planApp(t)
	a.selectPlan("smoke")
	tt.Frame()
	if err := tt.RightClick("冒烟"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click(msgDeletePlan()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.delAsk.open || len(loadPlans(t, a)) != 2 {
		t.Fatalf("删除前应先问: open %v plans %d", a.delAsk.open, len(loadPlans(t, a)))
	}
	if err := tt.Click("删除"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	ps := loadPlans(t, a)
	if len(ps) != 1 || ps[0].ID != "typo" {
		t.Fatalf("文件里 %+v", ps)
	}
	if a.selectedPlan != "" || a.currentPlan().ID != "" {
		t.Errorf("选中应退回全部: %q", a.selectedPlan)
	}

	// 运行中：右键不开菜单。
	a.running = true
	tt.Frame()
	if err := tt.RightClick("拼错"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.plans.menu.Owner() != "" {
		t.Errorf("运行中开了菜单: %q", a.plans.menu.Owner())
	}
}

// 计划文件读不出：列表只读，不开菜单，并说明原因。
func TestPlanMenuHiddenWhenFileUnreadable(t *testing.T) {
	a, tt := planApp(t)
	a.lib.PlansErr = errors.New("坏")
	tt.Frame()
	if err := tt.RightClick("冒烟"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.plans.menu.Owner() != "" {
		t.Errorf("只读时开了菜单: %q", a.plans.menu.Owner())
	}
	if !tt.HasText(msgPlansReadOnly()) {
		t.Errorf("没有说明只读; texts %q", tt.Texts())
	}
}

// ⌘ 点列头是多选，不开抽屉；再点一次取消；不按 ⌘ 照旧开抽屉。
func TestCmdClickColumnHeadPicksInsteadOfDrawer(t *testing.T) {
	a, tt := planApp(t)
	head := msgEnvHeaderLabel("alpha", false)
	if err := tt.ClickWith(ui.Cmd, head); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.pick.envs["alpha"] || a.drawerEnv != "" {
		t.Fatalf("⌘ 点列头: pick %v drawer %q", a.pick.envs, a.drawerEnv)
	}
	if err := tt.ClickWith(ui.Cmd, head); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.pick.envs["alpha"] {
		t.Errorf("再 ⌘ 点一次应取消选中")
	}
	if err := tt.Click(head); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.drawerEnv != "alpha" || !a.pick.empty() {
		t.Errorf("普通点击: drawer %q pick %+v", a.drawerEnv, a.pick)
	}
}

// ⌘ 点行头选的是这条用例，不跳用例页。
func TestCmdClickRowHeadPicksInsteadOfJump(t *testing.T) {
	a, tt := planApp(t)
	if err := tt.ClickWith(ui.Cmd, "上报一次"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.pick.cases["c1"] || a.section != "reports" {
		t.Errorf("pick %v section %q", a.pick.cases, a.section)
	}
	if !tt.HasText(msgPickSummary(1, 0)) {
		t.Errorf("没有选择提示; texts %q", tt.Texts())
	}
}

// 同一条用例 ⌘ 点两下是选了又取消；没选列时环境沿用当前计划（全部 → 空
// 列表）。存好就选中新计划并进入改名。
func TestSavePickDedupesCasesAndFillsUnpickedAxis(t *testing.T) {
	a, tt := planApp(t)
	for _, row := range []string{"上报一次", "上报一次"} {
		if err := tt.ClickWith(ui.Cmd, row); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	// 第二下取消了第一下——行头选的是用例。
	if a.pick.cases["c1"] {
		t.Fatalf("点两下应是取消: %v", a.pick.cases)
	}
	a.togglePickCase("c1")
	a.savePickAsPlan()
	ps := loadPlans(t, a)
	last := ps[len(ps)-1]
	if !reflect.DeepEqual(last.Cases, []string{"c1"}) || last.Envs != nil || last.Name != msgNewPlanName() {
		t.Fatalf("存出 %+v", last)
	}
	if a.selectedPlan != last.ID || a.plans.rename != last.ID || !a.pick.empty() {
		t.Errorf("selected %q rename %q pick %+v", a.selectedPlan, a.plans.rename, a.pick)
	}

	// 当前计划是冒烟（环境只有 alpha）：只选用例，环境沿用 alpha；名字不撞。
	a.cancelPlanRename()
	a.selectPlan("smoke")
	a.togglePickCase("c1")
	a.savePickAsPlan()
	ps = loadPlans(t, a)
	last = ps[len(ps)-1]
	if !reflect.DeepEqual(last.Envs, []string{"alpha"}) || last.Name != msgNewPlanName()+" 2" {
		t.Errorf("存出 %+v", last)
	}
}

// 工具栏计划下拉的末尾：选择为空时灰掉，有选择时存出一个计划。
func TestSavePickFromToolbarMenu(t *testing.T) {
	a, tt := planApp(t)
	a.sidebarHidden = true // 侧栏的计划列表也有「全部」
	tt.Frame()
	if err := tt.Click("全部"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText(msgSavePickAsPlan()) {
		t.Fatalf("下拉里没有 %q; texts %q", msgSavePickAsPlan(), tt.Texts())
	}
	_ = tt.Click(msgSavePickAsPlan())
	tt.Frame()
	if len(a.lib.Plans) != 2 {
		t.Fatalf("没选东西也存了: %+v", a.lib.Plans)
	}
	// 点灰掉的项菜单不收起：Esc 关掉再重开。
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	a.togglePickEnv("beta")
	tt.Frame()
	if err := tt.Click("全部"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click(msgSavePickAsPlan()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(a.lib.Plans) != 3 || !reflect.DeepEqual(a.lib.Plans[2].Envs, []string{"beta"}) {
		t.Errorf("plans %+v", a.lib.Plans)
	}
}

// 计划文件读不出：选了也存不了，文件不动。
func TestSavePickBlockedWhenPlansUnreadable(t *testing.T) {
	dir := matrixLibrary(t).Dir
	path := filepath.Join(dir, "plans.yaml")
	writeFile(t, path, "plans: [ {{{\n")
	lib, _, err := LoadLibrary(dir)
	if err != nil {
		t.Fatal(err)
	}
	a := &app{lib: lib, section: "reports"}
	a.togglePickEnv("alpha")
	if a.canSavePick() {
		t.Error("读不出的计划文件不该能存")
	}
	a.savePickAsPlan()
	if b, _ := os.ReadFile(path); string(b) != "plans: [ {{{\n" {
		t.Errorf("文件被改了: %q", b)
	}
}

// 换计划清掉选择：选中的行列可能不在新范围里。
func TestPickClearedWhenPlanChanges(t *testing.T) {
	a, _ := planApp(t)
	a.togglePickEnv("beta")
	a.selectPlan("smoke")
	if !a.pick.empty() {
		t.Errorf("换计划后还有选择: %+v", a.pick)
	}
}

// 计划很多时计划列表自己滚，最近运行仍在窗口里：它是回到本次运行的捷径。
func TestManyPlansKeepRecentRunsVisible(t *testing.T) {
	a, tt := planApp(t)
	for i := 0; i < 30; i++ {
		a.lib.Plans = append(a.lib.Plans, plan.Plan{ID: fmt.Sprintf("p%d", i), Name: fmt.Sprintf("计划%d", i)})
	}
	tt.Frame()
	runs := findInSidebar(t, tt, a, msgReportListTitle())
	if runs.Y+runs.H > 700 {
		t.Errorf("「最近运行」被挤出窗口: %v", runs)
	}
	cur := findInSidebar(t, tt, a, msgCurrentRun()+" · 全部")
	if cur.Y+cur.H > 700 {
		t.Errorf("「本次运行」被挤出窗口: %v", cur)
	}
}

// 存成计划时没选的那一维取自矩阵正画着的计划：跑过冒烟之后侧栏换到「全部」，
// 矩阵仍是冒烟那一轮（只有 c1），⌘ 点一列存出的计划只该有 c1。
func TestSavePickFillsFromTheShownPlan(t *testing.T) {
	a, _ := planApp(t)
	a.selectPlan("smoke")
	a.beginRun()
	a.running = false
	a.cells = map[cellKey]cellState{{CaseID: "c1", Client: "cl-a", EnvID: "alpha"}: {Status: engine.Pass}}
	a.selectPlan("")
	if a.shownReport().Plan.ID != "smoke" {
		t.Fatalf("前提：矩阵仍画冒烟，得到 %q", a.shownReport().Plan.ID)
	}
	a.togglePickEnv("alpha")
	a.savePickAsPlan()
	ps := loadPlans(t, a)
	last := ps[len(ps)-1]
	if !reflect.DeepEqual(last.Cases, []string{"c1"}) {
		t.Errorf("存出 %+v，用例应取自矩阵画着的冒烟", last)
	}
}

// replaceText selects what the focused input holds and types s over it.
func replaceText(tt *ui.Tester, s string) {
	tt.TypeKey(ui.Cmd, ui.KeyA, "")
	tt.Key(0, ui.KeyBackspace)
	tt.Frame()
	if s != "" {
		tt.Type(s)
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
}

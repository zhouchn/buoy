package main

import (
	"errors"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/morn/buoy/core/paramset"
	"github.com/morn/buoy/core/plan"
)

// paramViewApp is the matrix with two parameter sets.
func paramViewApp(t *testing.T) (*app, *ui.Tester) {
	t.Helper()
	a := &app{lib: testLibrary(t), section: "reports"}
	a.mock = newMockState()
	a.conn = testConnState(t)
	a.lib.ParamSets = []paramset.Set{
		{ID: "s1", Name: "固件 2.1", Params: map[string]string{"fw": "2.1"}},
		{ID: "s2", Name: "固件 2.2", Params: map[string]string{"fw": "2.2"}},
	}
	return a, ui.NewTester(a.view, 1300, 900)
}

func TestViewToggleOnlyOnMatrix(t *testing.T) {
	a, tt := paramViewApp(t)
	if !tt.HasText(msgViewResults()) || !tt.HasText(msgViewParams()) {
		t.Fatalf("矩阵页应有视图切换: %q", tt.Texts())
	}
	a.section = "cases"
	tt.Frame()
	if tt.HasText(msgViewParams()) {
		t.Error("用例页不该有视图切换")
	}
}

func TestLensIsTheSingleSelectedSet(t *testing.T) {
	a, _ := paramViewApp(t)
	if _, ok := a.lensSet(); ok {
		t.Error("全选时没有透镜")
	}
	a.selectedSets = map[string]bool{"s2": true}
	if s, ok := a.lensSet(); !ok || s.ID != "s2" {
		t.Errorf("lensSet = %v %v", s.ID, ok)
	}
}

func TestParamViewShowsLensTable(t *testing.T) {
	a, tt := paramViewApp(t)
	a.selectedSets = map[string]bool{"s1": true}
	a.matrixMode = modeParams
	tt.Frame()
	if !tt.HasText("fw") || !tt.HasText(msgClientRowLabel()) {
		t.Errorf("参数视图应是 s1 的表: %q", tt.Texts())
	}
	if tt.HasText("待定") {
		t.Error("参数视图里不该有结果格子")
	}
}

func TestParamViewWithoutLensHints(t *testing.T) {
	a, tt := paramViewApp(t)
	a.matrixMode = modeParams
	tt.Frame()
	if !tt.HasText(msgPickOneSet()) {
		t.Errorf("没有透镜时应提示: %q", tt.Texts())
	}
}

func TestParamViewHeaderOpensDrawer(t *testing.T) {
	a, tt := paramViewApp(t)
	a.selectedSets = map[string]bool{"s1": true}
	a.matrixMode = modeParams
	tt.Frame()
	alpha, _ := a.lib.Cfg.Environment("alpha")
	if err := tt.Click(envHeaderLabel(a.lib.Cfg, alpha)); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.drawerEnv != "alpha" || a.section != "reports" {
		t.Errorf("drawer %q section %q", a.drawerEnv, a.section)
	}
}

func lensApp(t *testing.T) (*app, *ui.Tester) {
	t.Helper()
	a, tt := paramViewApp(t)
	a.setLens("s1")
	a.matrixMode = modeParams
	tt.Frame()
	return a, tt
}

func TestNewSetBecomesLens(t *testing.T) {
	a, tt := lensApp(t)
	if err := tt.Click(msgNewParamSet()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	s, ok := a.lensSet()
	if len(a.lib.ParamSets) != 3 || !ok || s.ID == "s1" || s.ID == "s2" || a.matrixMode != modeParams {
		t.Errorf("新建后应成为透镜: sets %d lens %v %v mode %d", len(a.lib.ParamSets), s.ID, ok, a.matrixMode)
	}
}

func TestCopySetBecomesLens(t *testing.T) {
	a, tt := lensApp(t)
	if err := tt.Click(msgCopyParamSet()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if s, ok := a.lensSet(); !ok || s.Name != msgCopyName("固件 2.1") {
		t.Errorf("复制后应成为透镜: %+v %v", s, ok)
	}
}

func TestDeleteLensSetFallsBack(t *testing.T) {
	a, tt := lensApp(t)
	if err := tt.Click(msgDeleteParamSet()); err != nil {
		t.Fatal(err)
	}
	if !a.delAsk.open {
		t.Fatal("删除应先问")
	}
	a.delAsk.yes()
	tt.Frame()
	for _, s := range a.lib.ParamSets {
		if s.ID == "s1" {
			t.Fatal("s1 应已删除")
		}
	}
	// 删的是透镜：选择清空回到全选；只剩 s2 一个，它就成了透镜。
	if lens, ok := a.lensSet(); len(a.selectedSets) != 0 || !ok || lens.ID != "s2" || !tt.HasText("固件 2.2") {
		t.Errorf("删了透镜应换成剩下的那个: sel %v lens %v %v", a.selectedSets, lens.ID, ok)
	}
}

func TestRenameLensInPlace(t *testing.T) {
	a, tt := lensApp(t)
	if err := tt.Click("固件 2.1"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.TypeKey(ui.Cmd, ui.KeyA, "")
	tt.Type("固件 2.3")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	sets, _, err := paramset.Load(a.lib.Dir)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, s := range sets {
		if s.ID == "s1" && s.Name == "固件 2.3" {
			found = true
		}
	}
	if !found {
		t.Errorf("改名没存上: %+v", sets)
	}
}

func TestPickerNewSetOpensParamView(t *testing.T) {
	a, tt := paramViewApp(t)
	a.selectedSets = map[string]bool{"s1": true, "s2": false}
	tt.Frame()
	if err := tt.Click(a.paramSetSummary()); err != nil { // 「已选 1 组」，和计划的「全部」分开
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click(msgNewParamSet()); err != nil {
		t.Fatalf("下拉末尾应有新建: %v; %q", err, tt.Texts())
	}
	tt.Frame()
	if s, ok := a.lensSet(); a.matrixMode != modeParams || !ok || s.ID == "s1" || s.ID == "s2" {
		t.Errorf("mode %d lens %v %v", a.matrixMode, s.ID, ok)
	}
}

// 三个参数集里删掉透镜：剩下两个、没有透镜，视图退回提示（Review Focus 2）。
func TestDeleteLensOfThreeShowsHint(t *testing.T) {
	a, tt := lensApp(t)
	a.lib.ParamSets = append(a.lib.ParamSets, paramset.Set{ID: "s3", Name: "固件 2.3"})
	tt.Frame()
	a.deleteParamSet("s1")
	tt.Frame()
	if _, ok := a.lensSet(); ok || !tt.HasText(msgPickOneSet()) {
		t.Errorf("应退回提示: %q", tt.Texts())
	}
}

// 计划只含 alpha 时参数视图仍画全部环境：参数集的数据跨所有环境，只拿一部分
// 列去改会悄悄改掉它在别的环境上跑不跑（review C1）。
func TestParamViewShowsAllEnvsUnderNarrowPlan(t *testing.T) {
	a, tt := lensApp(t)
	a.lib.Plans = []plan.Plan{{ID: "p", Name: "只 alpha", Envs: []string{"alpha"}}}
	a.selectedPlan = "p"
	tt.Frame()
	for _, e := range a.lib.Cfg.Environments {
		if _, ok := tt.Find(envHeaderLabel(a.lib.Cfg, e)); !ok {
			t.Errorf("参数视图缺 %s 列: %q", e.ID, tt.Texts())
		}
	}
	// 直接改一格 alpha 的值：beta 仍要在这个参数集里跑。
	ids := envIDs(a.paramViewEnvs())
	set, _ := a.lensSet()
	next := set.WithEnvValue("fw", "alpha", "9", ids)
	if !next.Applies("beta") {
		t.Error("改了 alpha 的值，beta 不该被挤出这个参数集")
	}
}

// 透镜是在下拉里取消勾选其他几个得来的：删掉它不能留下「已选 0 组」（review I1）。
func TestDeleteLensPickedByUnticking(t *testing.T) {
	a, tt := paramViewApp(t)
	a.lib.ParamSets = append(a.lib.ParamSets, paramset.Set{ID: "s3", Name: "固件 2.3"})
	a.toggleParamSet("s2")
	a.toggleParamSet("s3")
	if s, ok := a.lensSet(); !ok || s.ID != "s1" {
		t.Fatalf("前置：透镜应是 s1，得到 %v %v", s.ID, ok)
	}
	a.deleteParamSet("s1")
	tt.Frame()
	if sets, ok := a.runParamSets(); !ok || len(sets) != 2 {
		t.Errorf("删了透镜应回到全选，得到 %d 组 ok=%v", len(sets), ok)
	}
}

// 提示文字不再指向已删的「环境」页（review I2）。
func TestNoEnvironmentsHintPointsToMatrix(t *testing.T) {
	if strings.Contains(msgNoEnvironments(), "侧栏") {
		t.Errorf("还在叫人去侧栏「环境」: %q", msgNoEnvironments())
	}
}

// 参数集文件读不出来、或保存失败时，不管走到哪条分支都要说出来（review I3）。
func TestParamViewShowsErrorsOnEveryBranch(t *testing.T) {
	a, tt := paramViewApp(t)
	a.matrixMode = modeParams
	a.paramSets.saveErr = "保存参数集失败: 磁盘满了"
	tt.Frame() // 全选：没有透镜，走提示分支
	if !tt.HasText("保存参数集失败: 磁盘满了") {
		t.Errorf("没透镜时保存错误也要显示: %q", tt.Texts())
	}
	a.paramSets.saveErr = ""
	a.lib.ParamSets = nil
	a.lib.ParamSetsErr = errors.New("坏了")
	tt.Frame()
	if !tt.HasText(msgParamSetsUnreadable()) {
		t.Errorf("读不出来时不该只说「还没有参数集」: %q", tt.Texts())
	}
}

package main

import (
	"errors"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/engine"
	"github.com/morn/buoy/core/paramset"
	"github.com/morn/buoy/core/suite"
)

// untemplateGamma makes gamma's client read no parameter: its connection no
// longer needs sn or account.
func untemplateGamma(a *app) {
	for i := range a.lib.Cfg.Clients {
		if a.lib.Cfg.Clients[i].ID == "cl-gamma" {
			a.lib.Cfg.Clients[i].ClientID, a.lib.Cfg.Clients[i].Username = "", ""
		}
	}
}

// paramSetApp is an app on the matrix's 参数 view over testLibrary (alpha, beta) plus
// a protected gamma, with one parameter set selected.
func paramSetApp(t *testing.T, set paramset.Set) *app {
	t.Helper()
	lib := testLibrary(t)
	lib.Cfg.Endpoints = append(lib.Cfg.Endpoints, config.Endpoint{ID: "ep-gamma", Host: "broker-gamma.local",
		Port: 8883, Transport: "mqtts", Protected: true, Tags: config.Tags{"region": "east"}})
	lib.Cfg.Clients = append(lib.Cfg.Clients, config.Client{ID: "cl-gamma", Protocol: "5",
		ClientID: "{{params.sn}}-buoy", Username: "{{params.account}}", Endpoints: []string{"ep-gamma"}})
	lib.Cfg.Environments = append(lib.Cfg.Environments, config.Environment{ID: "gamma", Endpoint: "ep-gamma", Client: "cl-gamma"})
	lib.ParamSets = []paramset.Set{set}
	// 参数集是矩阵的「参数」视图，看的是透镜（第 2 期删掉了「参数集」页）。
	a := &app{lib: lib, section: "reports", paramSetSel: set.ID, matrixMode: modeParams}
	a.mock = newMockState()
	a.conn = testConnState(t)
	if set.ID != "" {
		a.setLens(set.ID)
	}
	return a
}

func TestParamSetTableColumns(t *testing.T) {
	a := paramSetApp(t, paramset.Set{ID: "s", Name: "固件 2.1",
		Environments: map[string]map[string]string{"alpha": {"sn": "SN1"}, "beta": {"sn": "SN2"}}})
	tt := ui.NewTester(a.view, 1200, 700)
	for _, e := range a.lib.Cfg.Environments {
		if _, ok := tt.Find(envHeaderLabel(a.lib.Cfg, e)); !ok {
			t.Errorf("缺少列头 %q; texts %q", envHeaderLabel(a.lib.Cfg, e), tt.Texts())
		}
	}
	// 参数集没列 gamma：那一列写「不适用」，一行一格。
	n := 0
	for _, s := range tt.Texts() {
		if s == msgNotApplicable() {
			n++
		}
	}
	if n != 1 {
		t.Errorf("不适用的列应有 1 格「%s」（只有 sn 一行），得到 %d; texts %q", msgNotApplicable(), n, tt.Texts())
	}
	for _, v := range []string{"SN1", "SN2"} {
		if !tt.HasText(v) {
			t.Errorf("缺少值 %q", v)
		}
	}
}

func TestParamSetTableSharedRow(t *testing.T) {
	a := paramSetApp(t, paramset.Set{ID: "s", Params: map[string]string{"fw": "2.1"}})
	tt := ui.NewTester(a.view, 1200, 700)
	if !tt.HasText("fw") {
		t.Errorf("共用行应写参数名; texts %q", tt.Texts())
	}
	// 横跨靠合并单元格表达：值那一格和三列加中间两道竖线一样宽，不再贴
	// 「所有环境」字样解释。
	r, ok := tt.Find(msgEditCell("fw", ""))
	if !ok || r.W != sharedWidth(3) {
		t.Errorf("共用值应占满三列（宽 %.0f），得到 %+v", sharedWidth(3), r)
	}
	// 客户端下拉的读屏名「所有环境的客户端」不算：这里说的是值旁边贴的标签。
	for _, x := range tt.Texts() {
		if x == msgFromAllEnvs() {
			t.Errorf("不该再贴「所有环境」; texts %q", tt.Texts())
		}
	}
	// 共用值是横跨所有列的一格，只显示一次，不是每列各抄一份。
	n := 0
	for _, s := range tt.Texts() {
		if s == "2.1" {
			n++
		}
	}
	if n != 1 {
		t.Errorf("共用值应只显示一次，得到 %d 次", n)
	}
}

// 点参数集表格的列头，在矩阵右侧的抽屉里打开那个环境；受保护的环境在那里解锁。
func TestHeaderOpensEnvDrawerAndUnlock(t *testing.T) {
	a := paramSetApp(t, paramset.Set{ID: "s"})
	tt := ui.NewTester(a.view, 1200, 900)
	gamma := a.lib.Cfg.Environments[2]
	if err := tt.Click(envHeaderLabel(a.lib.Cfg, gamma)); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.section != "reports" || a.drawerEnv != "gamma" {
		t.Fatalf("应在矩阵的抽屉里打开 gamma，得到 section=%q drawer=%q", a.section, a.drawerEnv)
	}
	d := a.envEdit.draft
	if d.endpoint != "ep-gamma" || d.client != "cl-gamma" {
		t.Errorf("表单没装上 gamma 的值: %+v", d)
	}
	if err := tt.Click(msgUnlockThisRun()); err != nil {
		t.Fatalf("受保护环境应有「%s」: %v; texts %q", msgUnlockThisRun(), err, tt.Texts())
	}
	tt.Frame()
	if !a.unlocked["gamma"] {
		t.Error("点了本轮解锁，a.unlocked[gamma] 仍为 false")
	}
	a.requestDrawer("alpha")
	tt.Frame()
	if tt.HasText(msgUnlockThisRun()) {
		t.Error("不受保护的环境不该有解锁开关")
	}
}

// 计划页预检按环境算：参数集没列的环境不计格子；按环境给的值（以及环境共用
// 参数）补上的必填参数不算阻塞。
func TestPlanPreflightIsPerEnvironment(t *testing.T) {
	lib := testLibrary(t)
	for _, s := range lib.Suites {
		for i := range s.Cases {
			s.Cases[i].Inputs = []suite.Input{{Name: "sn", Label: "sn", Required: true}}
		}
	}
	lib.Cfg.Environments[1].Params = map[string]string{"sn": "FROM-ENV"} // beta
	lib.ParamSets = []paramset.Set{{ID: "s", Environments: map[string]map[string]string{
		"alpha": {"sn": "SN1"}, "beta": {}}}}
	lib.Cfg.Environments = append(lib.Cfg.Environments, config.Environment{ID: "gamma"})
	a := &app{lib: lib, section: "reports"}
	a.mock = newMockState()
	a.conn = testConnState(t)
	tt := ui.NewTester(a.view, 1200, 700)
	want := msgPlanPreflight(2, 1, 3, 4) // 2 条用例 × (alpha, beta) 适用
	if !tt.HasText(want) {
		t.Errorf("缺少预检 %q; texts %q", want, tt.Texts())
	}
	if tt.HasText("会因缺少必填参数而阻塞") {
		t.Errorf("alpha 由参数集、beta 由环境共用参数给了 sn，不该有阻塞; texts %q", tt.Texts())
	}
}

// 解锁只管下一轮：跑过之后清掉，再点跑一轮不会再打受保护环境。
func TestUnlockIsConsumedByTheRun(t *testing.T) {
	lib := testLibrary(t)
	protect(lib.Cfg, lib.Cfg.Environments[0])
	var opts engine.RunOptions
	a := &app{lib: lib, section: "reports", api: &API{},
		unlocked:       map[string]bool{"alpha": true},
		testLaunchHook: func(_ []suite.Case, o engine.RunOptions) { opts = o }}
	a.startRun()
	if len(opts.Unlock) != 1 {
		t.Fatalf("第一轮应带上 alpha 的解锁: %v", opts.Unlock)
	}
	if len(a.unlocked) != 0 {
		t.Errorf("跑过之后解锁应当清掉: %v", a.unlocked)
	}
}

// loadSets reads back what the page saved.
func loadSets(t *testing.T, a *app) []paramset.Set {
	t.Helper()
	sets, _, err := paramset.Load(a.lib.Dir)
	if err != nil {
		t.Fatal(err)
	}
	return sets
}

// anySetHasKey reports whether a set gives k, on disk or in memory.
func anySetHasKey(t *testing.T, a *app, k string) bool {
	t.Helper()
	for _, s := range append(loadSets(t, a), a.lib.ParamSets...) {
		if s.HasKey(k) {
			return true
		}
	}
	return false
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

func TestNewParamSetIsSavedAndNamedInPlace(t *testing.T) {
	a := paramSetApp(t, paramset.Set{ID: "s", Name: "固件 2.1"})
	tt := ui.NewTester(a.view, 1200, 700)
	if err := tt.Click(msgNewParamSet()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(a.lib.ParamSets) != 2 || a.paramSetSel != a.lib.ParamSets[1].ID {
		t.Fatalf("新建后应有 2 个参数集并选中新的，得到 %+v，选中 %q", a.lib.ParamSets, a.paramSetSel)
	}
	if a.paramSets.rename == "" {
		t.Fatal("新建后名字应进入原地编辑")
	}
	replaceText(tt, "固件 3.0")
	sets := loadSets(t, a)
	if len(sets) != 2 || sets[1].Name != "固件 3.0" {
		t.Fatalf("文件里应有改好名的新参数集，得到 %+v", sets)
	}
}

func TestEditPerEnvCellSaves(t *testing.T) {
	a := paramSetApp(t, paramset.Set{ID: "s",
		Environments: map[string]map[string]string{"alpha": {"sn": "SN1"}, "beta": {"sn": "SN2"}}})
	tt := ui.NewTester(a.view, 1200, 700)
	if err := tt.Click(msgEditCell("sn", "alpha")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	replaceText(tt, "SN9")
	if got := loadSets(t, a)[0].Environments["alpha"]["sn"]; got != "SN9" {
		t.Fatalf("alpha 的 sn 应存成 SN9，得到 %q", got)
	}
	if !tt.HasText("SN9") {
		t.Errorf("表格里应显示新值; texts %q", tt.Texts())
	}

	// 删光回车：这一格没有值了，不是存成空串。
	if err := tt.Click(msgEditCell("sn", "beta")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	replaceText(tt, "")
	if _, ok := loadSets(t, a)[0].Environments["beta"]["sn"]; ok {
		t.Fatal("删光后 beta 不该再有 sn")
	}
}

func TestAddParamStartsSharedThenFillsValue(t *testing.T) {
	a := paramSetApp(t, paramset.Set{ID: "s"})
	tt := ui.NewTester(a.view, 1200, 700)
	if err := tt.Click(msgAddParam()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Type("1fw")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if a.paramSets.keyEdit.err != msgBadParamKey() {
		t.Fatalf("数字开头的参数名应被拒，错误是 %q", a.paramSets.keyEdit.err)
	}
	replaceText(tt, "fw")
	// 名字定了直接进值的输入框。
	tt.Type("2.1")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	got := loadSets(t, a)[0]
	if got.Params["fw"] != "2.1" || got.Environments != nil {
		t.Fatalf("应存成共用的 fw=2.1，得到 %+v", got)
	}
}

// 名字回车还没落盘；值那一格 Esc，整行作废。原先名字一回车就存了 fw: ""，
// 空串排在环境参数和用例默认值之上，放弃填值反倒把它们悄悄盖成了空。
func TestAddParamAbandonedLeavesNothing(t *testing.T) {
	a := paramSetApp(t, paramset.Set{ID: "s"})
	tt := ui.NewTester(a.view, 1200, 700)
	if err := tt.Click(msgAddParam()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Type("fw")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if anySetHasKey(t, a, "fw") {
		t.Fatal("只定了名字不该落盘")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if anySetHasKey(t, a, "fw") {
		t.Fatal("值那一格 Esc 后不该留下 fw")
	}
	if tt.HasText("fw") {
		t.Errorf("作废的参数不该还在表里; texts %q", tt.Texts())
	}
}

// 值留空回车，和 Esc 一样：没给值就不加这个参数。
func TestAddParamEmptyValueLeavesNothing(t *testing.T) {
	a := paramSetApp(t, paramset.Set{ID: "s"})
	tt := ui.NewTester(a.view, 1200, 700)
	if err := tt.Click(msgAddParam()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Type("fw")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if anySetHasKey(t, a, "fw") {
		t.Fatal("值留空不该存成空串")
	}
}

// 连续录入：值回车后接着出下一个参数名的框，一路键盘到底；名字框留空回车
// 就收。
func TestAddParamsOneAfterAnotherWithEnter(t *testing.T) {
	a := paramSetApp(t, paramset.Set{ID: "s"})
	tt := ui.NewTester(a.view, 1200, 700)
	if err := tt.Click(msgAddParam()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	for _, kv := range [][2]string{{"fw", "2.1"}, {"sn", "SN1"}, {"region", "eu"}} {
		tt.Type(kv[0])
		tt.Key(0, ui.KeyEnter)
		tt.Frame()
		tt.Type(kv[1])
		tt.Key(0, ui.KeyEnter)
		tt.Frame()
	}
	if !a.paramSets.adding {
		t.Fatal("值回车后应接着出下一个参数名的框")
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if a.paramSets.adding || a.paramSets.pending != "" {
		t.Fatal("名字框留空回车应收起")
	}
	got := loadSets(t, a)[0].Params
	if got["fw"] != "2.1" || got["sn"] != "SN1" || got["region"] != "eu" {
		t.Fatalf("三个参数都应存下，得到 %v", got)
	}
}

// Tab 和回车一样往前走：名字 → 值 → 下一个名字。Esc 收起。
func TestAddParamsOneAfterAnotherWithTab(t *testing.T) {
	a := paramSetApp(t, paramset.Set{ID: "s"})
	tt := ui.NewTester(a.view, 1200, 700)
	if err := tt.Click(msgAddParam()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	for _, kv := range [][2]string{{"fw", "2.1"}, {"sn", "SN1"}} {
		tt.Type(kv[0])
		tt.Key(0, ui.KeyTab)
		tt.Frame()
		tt.Type(kv[1])
		tt.Key(0, ui.KeyTab)
		tt.Frame()
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.paramSets.adding {
		t.Fatal("名字框 Esc 应收起")
	}
	got := loadSets(t, a)[0].Params
	if got["fw"] != "2.1" || got["sn"] != "SN1" {
		t.Fatalf("两个参数都应存下，得到 %v", got)
	}
}

// 填着值点了表里别的格子：这个值照样存下（点别处 = 提交），但不再接着出
// 下一个名字框——人已经去改别处了。
func TestAddParamClickElsewhereSavesAndStops(t *testing.T) {
	a := paramSetApp(t, paramset.Set{ID: "s", Params: map[string]string{"m": "1"}})
	tt := ui.NewTester(a.view, 1200, 700)
	if err := tt.Click(msgAddParam()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Type("fw")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	tt.Type("2.1")
	if err := tt.Click(msgEditCell("m", "")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := loadSets(t, a)[0].Params; got["fw"] != "2.1" {
		t.Fatalf("点别处应存下 fw=2.1，得到 %v", got)
	}
	if a.paramSets.adding {
		t.Error("点别处后不该再出名字框")
	}
}

// hoverRow points at parameter k's row, which shows its 共用 / 按环境 switch.
func hoverRow(t *testing.T, tt *ui.Tester, k string) {
	t.Helper()
	r, ok := tt.Find(k)
	if !ok {
		t.Fatalf("表里没有参数 %s; texts %q", k, tt.Texts())
	}
	tt.Move(r.X+r.W/2, r.Y+r.H/2)
	tt.Frame()
}

// 共用 → 按环境：值抄到每个环境，接着打开第一个环境那格；Tab 依次走过各
// 环境，最后一格 Tab 收起。
func TestModeSwitchSharedToPerEnvThenTabs(t *testing.T) {
	a := paramSetApp(t, paramset.Set{ID: "s", Params: map[string]string{"fw": "2.1"}})
	tt := ui.NewTester(a.view, 1400, 700)
	hoverRow(t, tt, "fw")
	if err := tt.Click(msgMakePerEnv()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	got := loadSets(t, a)[0]
	if _, ok := got.Params["fw"]; ok {
		t.Fatalf("改成按环境后不该再有共用的 fw，得到 %+v", got)
	}
	for _, env := range []string{"alpha", "beta", "gamma"} {
		if got.Environments[env]["fw"] != "2.1" {
			t.Fatalf("%s 应抄到 2.1，得到 %+v", env, got.Environments)
		}
	}
	if c := a.paramSets.cell; c == nil || *c != (cellRef{key: "fw", env: "alpha"}) {
		t.Fatalf("应接着编辑 alpha 那格，得到 %+v", c)
	}
	tt.TypeKey(ui.Cmd, ui.KeyA, "")
	tt.Type("2.2")
	tt.Key(0, ui.KeyTab)
	tt.Frame()
	if v := loadSets(t, a)[0].Environments["alpha"]["fw"]; v != "2.2" {
		t.Fatalf("alpha 应存成 2.2，得到 %q", v)
	}
	if c := a.paramSets.cell; c == nil || *c != (cellRef{key: "fw", env: "beta"}) {
		t.Fatalf("Tab 应走到 beta，得到 %+v", c)
	}
	tt.Key(0, ui.KeyTab)
	tt.Frame()
	tt.Key(0, ui.KeyTab)
	tt.Frame()
	if a.paramSets.cell != nil {
		t.Fatalf("最后一格 Tab 应收起，得到 %+v", a.paramSets.cell)
	}
}

// 按环境 → 共用：各环境值一样才能切；不一样时开关不可点，说明为什么。
func TestModeSwitchPerEnvToShared(t *testing.T) {
	same := paramset.Set{ID: "s", Environments: map[string]map[string]string{
		"alpha": {"fw": "2.1"}, "beta": {"fw": "2.1"}, "gamma": {"fw": "2.1"}}}
	a := paramSetApp(t, same)
	tt := ui.NewTester(a.view, 1400, 700)
	hoverRow(t, tt, "fw")
	if err := tt.Click(msgMakeShared()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := loadSets(t, a)[0]; got.Params["fw"] != "2.1" {
		t.Fatalf("应合成共用的 fw=2.1，得到 %+v", got)
	}

	differ := paramset.Set{ID: "s", Environments: map[string]map[string]string{
		"alpha": {"fw": "2.1"}, "beta": {"fw": "2.2"}, "gamma": {"fw": "2.1"}}}
	a = paramSetApp(t, differ)
	tt = ui.NewTester(a.view, 1400, 700)
	hoverRow(t, tt, "fw")
	if err := tt.Click(msgMakeShared()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if _, ok := a.lib.ParamSets[0].Params["fw"]; ok {
		t.Fatal("各环境值不一样时不该合成共用")
	}
	if !tt.HasText(msgCannotMakeShared()) {
		t.Errorf("应说明为什么不能切; texts %q", tt.Texts())
	}
}

// 新参数填值时也能切到按环境：已填的值抄到各环境，Tab 逐个填，最后一格
// 回车连名字一起存，接着出下一个名字框。
func TestNewParamPerEnv(t *testing.T) {
	a := paramSetApp(t, paramset.Set{ID: "s"})
	tt := ui.NewTester(a.view, 1400, 700)
	if err := tt.Click(msgAddParam()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Type("sn")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if err := tt.Click(msgMakePerEnv()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if anySetHasKey(t, a, "sn") {
		t.Fatal("切模式不该先落盘")
	}
	tt.Type("SN1")
	tt.Key(0, ui.KeyTab)
	tt.Frame()
	tt.Type("SN2")
	tt.Key(0, ui.KeyTab)
	tt.Frame()
	if anySetHasKey(t, a, "sn") {
		t.Fatal("没填完不该落盘")
	}
	tt.Type("SN3")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	got := loadSets(t, a)[0]
	if got.Environments["alpha"]["sn"] != "SN1" || got.Environments["beta"]["sn"] != "SN2" ||
		got.Environments["gamma"]["sn"] != "SN3" {
		t.Fatalf("应按环境存下 SN1/SN2/SN3，得到 %+v", got.Environments)
	}
	if !a.paramSets.adding {
		t.Error("存完应接着出下一个名字框")
	}
}

// 新参数按环境填，Esc 整行作废。
func TestNewParamPerEnvEscDropsAll(t *testing.T) {
	a := paramSetApp(t, paramset.Set{ID: "s"})
	tt := ui.NewTester(a.view, 1400, 700)
	if err := tt.Click(msgAddParam()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Type("sn")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if err := tt.Click(msgMakePerEnv()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Type("SN1")
	tt.Key(0, ui.KeyTab)
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if anySetHasKey(t, a, "sn") || a.paramSets.pending != "" {
		t.Fatal("Esc 应整行作废")
	}
}

func TestAppliesCheckboxTurnsColumnOff(t *testing.T) {
	a := paramSetApp(t, paramset.Set{ID: "s", Params: map[string]string{"fw": "2.1"}})
	tt := ui.NewTester(a.view, 1200, 700)
	gamma := a.lib.Cfg.Environments[2]
	if err := tt.Click(msgAppliesLabel(gamma.DisplayName())); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	got := loadSets(t, a)[0]
	if got.Applies("gamma") || !got.Applies("alpha") || !got.Applies("beta") {
		t.Fatalf("应只关掉 gamma，得到 %+v", got.Environments)
	}
}

// 参数集文件读不出来时这一页只读：一保存就会把原来的参数集冲掉。
func TestUnreadableParamSetsFileIsReadOnly(t *testing.T) {
	a := paramSetApp(t, paramset.Set{ID: "s", Params: map[string]string{"fw": "2.1"}})
	a.lib.ParamSetsErr = errors.New("坏了")
	tt := ui.NewTester(a.view, 1200, 700)
	if _, ok := tt.Find(msgNewParamSet()); ok {
		t.Error("读不出来时不该有新建")
	}
	if _, ok := tt.Find(msgAddParam()); ok {
		t.Error("读不出来时不该能加参数")
	}
	if !tt.HasText(msgParamSetsUnreadable()) {
		t.Errorf("应说明为什么只读; texts %q", tt.Texts())
	}
}

func TestDeleteParamSetAsksFirst(t *testing.T) {
	a := paramSetApp(t, paramset.Set{ID: "s", Name: "固件 2.1"})
	a.askDeleteParamSet(a.lib.ParamSets[0])
	tt := ui.NewTester(a.view, 1200, 700)
	if !tt.HasText(msgDeleteParamSetAsk("固件 2.1")) || !tt.HasText(msgCannotUndo()) {
		t.Fatalf("应先问; texts %q", tt.Texts())
	}
	if err := tt.Click("删除"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(loadSets(t, a)) != 0 || len(a.lib.ParamSets) != 0 {
		t.Fatal("确认后应删掉")
	}
}

// 用例声明的参数参数集还没给时也列出来：淡显默认值，必填没默认的写「必填，未填」；
// 点一下填了就成了参数集的共用值。
func TestDeclaredParamsAreListedWithWhatWillBeUsed(t *testing.T) {
	a := paramSetApp(t, paramset.Set{ID: "s"})
	a.lib.Suites[0].Cases[0].Inputs = []suite.Input{{Name: "fw", Default: "2.0"}, {Name: "sn", Required: true}}
	untemplateGamma(a) // gamma 的连接不再要 sn、account
	tt := ui.NewTester(a.view, 1400, 700)
	for _, s := range []string{"fw", "2.0", msgFromDefault(), "sn", msgRequiredMissing()} {
		if !tt.HasText(s) {
			t.Errorf("缺少 %q; texts %q", s, tt.Texts())
		}
	}
	if err := tt.Click(msgEditCell("sn", "")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Type("SN1")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if got := loadSets(t, a)[0].Params["sn"]; got != "SN1" {
		t.Fatalf("sn 应存成共用值 SN1，得到 %q", got)
	}
}

// 环境共用参数给的值在那一列淡显，各列不同就按列画。
func TestFallbackFromEnvParamsIsPerColumn(t *testing.T) {
	a := paramSetApp(t, paramset.Set{ID: "s"})
	a.lib.Suites[0].Cases[0].Inputs = []suite.Input{{Name: "topicPrefix"}}
	a.lib.Cfg.Environments[0].Params = map[string]string{"topicPrefix": "north"}
	tt := ui.NewTester(a.view, 1400, 700)
	if !tt.HasText("north") || !tt.HasText(msgFromEnv()) {
		t.Errorf("alpha 那一格应淡显环境给的 north; texts %q", tt.Texts())
	}
	if _, ok := tt.Find(msgEditCell("topicPrefix", "alpha")); !ok {
		t.Error("各环境的值不同时应按列画")
	}
}

func TestCopyParamSet(t *testing.T) {
	a := paramSetApp(t, paramset.Set{ID: "s", Name: "固件 2.1", Params: map[string]string{"fw": "2.1"}})
	a.copyParamSet(a.lib.ParamSets[0])
	sets := loadSets(t, a)
	if len(sets) != 2 || sets[1].Name != "固件 2.1 副本" || sets[1].Params["fw"] != "2.1" || sets[1].ID == "s" {
		t.Fatalf("复制应得到带全部值的新参数集，得到 %+v", sets)
	}
	if a.paramSetSel != sets[1].ID || a.paramSets.rename != sets[1].ID {
		t.Error("复制后应选中副本并进入改名")
	}
}

// 步骤里直接读 {{params.x}}、没声明成 input 的参数也列成一行，不用人自己起
// 名字；什么都没给时写明「步骤会出错」——渲染时找不到这个键，那一步就出错。
func TestStepOnlyParamIsListedAndWarned(t *testing.T) {
	a := paramSetApp(t, paramset.Set{ID: "s"})
	a.lib.Suites[0].Cases[0].Steps[0].Publish.Topic = "{{params.topicPrefix}}/1"
	untemplateGamma(a)
	tt := ui.NewTester(a.view, 1400, 700)
	for _, s := range []string{"topicPrefix", msgStepWillFail()} {
		if !tt.HasText(s) {
			t.Errorf("缺少 %q; texts %q", s, tt.Texts())
		}
	}
	if tt.HasText(msgUnusedParam()) {
		t.Errorf("用例读的参数不该标没用到; texts %q", tt.Texts())
	}
}

// 点开一格没给值的参数，输入框从到时候会用的值开始，在它上面改；原样提交
// 不写进参数集——那个值本来就会用，写进去只是把默认值冻住。
func TestFallbackCellStartsFromWhatWillBeUsed(t *testing.T) {
	a := paramSetApp(t, paramset.Set{ID: "s"})
	a.lib.Suites[0].Cases[0].Inputs = []suite.Input{{Name: "fw", Default: "2.0"}}
	untemplateGamma(a)
	tt := ui.NewTester(a.view, 1400, 700)
	if err := tt.Click(msgEditCell("fw", "")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.paramSets.cellDraft != "2.0" {
		t.Fatalf("输入框应从默认值 2.0 开始，得到 %q", a.paramSets.cellDraft)
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if a.lib.ParamSets[0].HasKey("fw") {
		t.Fatalf("原样提交不该写进参数集，得到 %+v", a.lib.ParamSets[0])
	}
	if err := tt.Click(msgEditCell("fw", "")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Type("1")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if got := loadSets(t, a)[0].Params["fw"]; got != "2.01" {
		t.Fatalf("在默认值上改应存成 2.01，得到 %q", got)
	}
}

// 按列的一格同理：从环境给的值开始，原样提交不写。
func TestPerEnvFallbackCellStartsFromEnvValue(t *testing.T) {
	a := paramSetApp(t, paramset.Set{ID: "s"})
	a.lib.Suites[0].Cases[0].Inputs = []suite.Input{{Name: "topicPrefix"}}
	a.lib.Cfg.Environments[0].Params = map[string]string{"topicPrefix": "north"}
	tt := ui.NewTester(a.view, 1400, 700)
	if err := tt.Click(msgEditCell("topicPrefix", "alpha")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.paramSets.cellDraft != "north" {
		t.Fatalf("输入框应从环境给的 north 开始，得到 %q", a.paramSets.cellDraft)
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if a.lib.ParamSets[0].HasKey("topicPrefix") {
		t.Fatalf("原样提交不该写进参数集，得到 %+v", a.lib.ParamSets[0])
	}
}

// 参数集的「所有环境」值盖过某个环境的环境参数时，那一格要标出来：表格里只剩
// 一格 cn，alpha 原来的 north 被盖掉了却看不见。值一样就不算盖，不标。
func TestSharedValueMarksTheEnvParamItOverrides(t *testing.T) {
	a := paramSetApp(t, paramset.Set{ID: "s", Params: map[string]string{"topicPrefix": "cn"}})
	a.lib.Suites[0].Cases[0].Inputs = []suite.Input{{Name: "topicPrefix"}}
	a.lib.Cfg.Environments[0].Params = map[string]string{"topicPrefix": "north"}
	a.lib.Cfg.Environments[1].Params = map[string]string{"topicPrefix": "cn"}
	tt := ui.NewTester(a.view, 1400, 700)
	want := msgOverridesEnvParams([]string{envOverride(a.lib.Cfg.Environments[0], "north")})
	if !tt.HasText(want) {
		t.Fatalf("应标出 %q; texts %q", want, tt.Texts())
	}

	a.lib.Cfg.Environments[0].Params["topicPrefix"] = "cn"
	tt.Frame()
	if tt.HasText(want) {
		t.Errorf("值一样不算盖过，不该标; texts %q", tt.Texts())
	}
}

// 悬停出现的 共用 / 按环境 开关比一格矮：这一行不长高，下面的行不跳。
func TestModeSwitchDoesNotShiftRows(t *testing.T) {
	a := paramSetApp(t, paramset.Set{ID: "s", Params: map[string]string{"fw": "2.1", "sn": "1"}})
	tt := ui.NewTester(a.view, 1400, 700)
	before, _ := tt.Find(msgAddParam())
	hoverRow(t, tt, "fw")
	if !tt.HasText(msgMakePerEnv()) {
		t.Fatalf("悬停应显出开关; texts %q", tt.Texts())
	}
	after, _ := tt.Find(msgAddParam())
	if before.Y != after.Y {
		t.Errorf("悬停后下面的行跳了: %.1f → %.1f", before.Y, after.Y)
	}
}

// 行尾的 × 直接删掉这个参数，各环境的值一起没了。
func TestRemoveParamWithCross(t *testing.T) {
	a := paramSetApp(t, paramset.Set{ID: "s", Params: map[string]string{"fw": "2.1"},
		Environments: map[string]map[string]string{"alpha": {"sn": "1"}, "beta": {"sn": "2"}, "gamma": {"sn": "3"}}})
	tt := ui.NewTester(a.view, 1400, 700)
	hoverRow(t, tt, "sn")
	if err := tt.Click(msgRemoveParam("sn")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	got := loadSets(t, a)[0]
	if got.HasKey("sn") || got.Params["fw"] != "2.1" {
		t.Fatalf("应只删掉 sn，得到 %+v", got)
	}
}

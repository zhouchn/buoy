# 主界面改版 · 第 4 期：计划进侧栏、「看哪一份」进工具栏 Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 计划成为矩阵侧栏下半部分的列表（可改名、删除、从 ⌘ 多选存成新计划），报告选择器「看哪一份 ▾」进工具栏，删掉计划页和「旧页面」组——侧栏只剩矩阵、工作台、用例三项。

**Architecture:** 计划第一次被写回磁盘，所以先把数据层补齐：`core/plan` 加 `Save` / `NewID`，`Load` 和 `paramset.Load` 一样把读不出、解析不了的文件当错误返回（`Library.PlansErr`），此时界面只读，不许把文件冲掉；`Library.Plans` 改成**文件里的原样**，`checkPlans` 只出警告不改列表——否则改个名字写回去就把引用了已删用例的 ID 一起删了，只剩坏 ID 的列表还可能被丢空、变成「全部」。界面上沿用现有部件：侧栏行菜单 `rowmenu.go`、就地改名 `inPlaceInput`、删除确认 `askDelete`、工具栏下拉 `PopoverMenuButton`。

**Tech Stack:** Go，mygo/ui v0.7.3（`Element.ClickModifiers()`、`ui.Cmd`、`Tester.ClickWith`），core/plan，gopkg.in/yaml.v3。

**Spec:** `docs/superpowers/specs/2026-11-25-main-ui-redesign-design.md`（§4.1 侧栏表、§5.1 工具栏、§5.6 计划与历史、§9 第 4 期）；`docs/superpowers/2026-11-26-remaining-work.md` 第 1 项（完成标准）。

**本期不做：** 计划的用例 / 环境范围的编辑（除了「存成计划」新建一个）；环境改名、删除时同步改 `plans.yaml`（删环境时已有的「哪些计划用到它」提示不动）；报告存档仍是 mock（第 6 项）。

## Global Constraints

- 用户可见文字集中在各文件顶部的 `msgXxx()`，中文。
- 内部 section ID 不变：`reports` 就是矩阵。删除计划页后 `grep -rn '"plans"' desktop/*.go | grep -v _test` 不再有界面代码命中（`plans.yaml` 的文件名、yaml 标签之类数据层的不算）。
- 「全部」永远在计划列表最前，ID 为空、不可改名不可删；`plans.yaml` 读不出时计划列表只读（不出菜单、不能存成计划），并在列表下说明原因。
- 运行中计划列表只读：不许切换（现有规则，同工具栏）、不出行菜单、不能存成计划。「看哪一份」运行中照样能切（现有侧栏列表就允许）。
- 按「跑一轮」总跳回本次运行（§7.8，现有 `showCurrentReport`，不改）。
- ⌘ 用 `ui.Cmd`（macOS 是 Command，别处是 Ctrl），判断写 `el.ClickModifiers()&ui.Cmd != 0`。
- 每个任务结束跑 `go test ./desktop/ ./core/plan/`；最后跑 `go test ./... && go vet ./... && go test -race ./desktop/`。
- **不提交**（使用者本期决定：工作区里还有前几期没提交的改动；整期做完再问）。每个任务的 Commit 步骤改为在 ledger 记一行。

## Review Focus

1. **`plans.yaml` 里有计划引用了已删的用例（例如 `cases: [c1, nope]` 或只有 `[nope]`），然后在界面里给另一个计划改名**：写回的文件里 `nope` 还在，只引用 `nope` 的计划没有变成「全部」。→ Task 1 `TestSavePlansKeepsUnknownReferences`
2. **`plans.yaml` 写坏了（YAML 解析失败）**：应用照常打开、警告里有路径；计划列表只有「全部」、没有菜单，「存成计划」灰掉；文件内容一个字节没变。→ Task 1 `TestUnreadablePlansFileIsReadOnly`、Task 5 `TestSavePickBlockedWhenPlansUnreadable`
3. **删掉正在选中的计划**：选中退回「全部」，矩阵按全部画；正在跑的那一轮不受影响（它画的是 `runPlan`）。→ Task 4 `TestDeleteSelectedPlanFallsBackToAll`
4. **改名成已有的名字（包括「全部」）或留空**：撞名就挂错误、不写文件；留空等于不改。→ Task 4 `TestRenamePlanRejectsTakenName`
5. **⌘ 点同一条用例在不同参数集下的两行**：存出的计划里这条用例只出现一次；没选任何列时环境沿用当前计划的环境（当前是「全部」就写空列表＝全部）。→ Task 5 `TestSavePickDedupesCasesAndFillsUnpickedAxis`

---

### Task 1: 计划能写回磁盘（数据层）

**Files:**
- Modify: `core/plan/plan.go`（`Load` 签名、加 `Save`、`NewID`、`msgSaveFailed`）
- Modify: `core/plan/plan_test.go`
- Modify: `desktop/library.go`（`PlansErr`；`checkPlans` 只返回警告）
- Create: `desktop/planlist.go`（本期计划界面的家：`planEditing`、`plansWritable`、`savePlans`；Task 2、4、5 往里加）
- Modify: `desktop/app.go`（`plans planEditing` 字段）
- Test: `desktop/planlist_test.go`

**Interfaces:**
- Produces:
  - `func plan.Load(dir string) ([]Plan, []string, error)`——文件不存在：`nil, nil, nil`；读不出 / 解析失败：`nil, nil, err`（错误文字沿用 `msgLoadRead` / `msgLoadParse`，含路径）；缺 id、重复 id 仍是警告。
  - `func plan.Save(dir string, plans []Plan) error`——整份覆盖 `dir/plans.yaml`，同目录临时文件 + 改名（照 `paramset.Save`）。失败文字 `msgSaveFailed(err)`：「计划没有存上：%v」。
  - `func plan.NewID(plans []Plan) string`——`"plan-N"`，N 从 `len(plans)+1` 起找第一个没被占的（照 `paramset.NewID`）。
  - `Library.PlansErr error`；`Library.Plans` 是文件原样。
  - `func (l *Library) checkPlans(plans []plan.Plan) []string`——只出警告（文字不变）。
  - `type planEditing struct { saveErr string; menu rowMenu; rename, renameDraft string; renameEdit inPlaceEdit }`，`app.plans planEditing`
  - `func (a *app) plansWritable() bool`——`a.lib != nil && a.lib.PlansErr == nil`
  - `func (a *app) savePlans(ps []plan.Plan) bool`——不可写返回 false；`plan.Save` 失败把错误放进 `a.plans.saveErr`、返回 false、`a.lib.Plans` 不变；成功清 `saveErr`、`a.lib.Plans = ps`。不走 reload（理由同 `saveParamSets`）。

- [ ] **Step 1: 写 core 的失败测试**（`core/plan/plan_test.go`）

```go
func TestSaveRoundTrip(t *testing.T) {
	dir := t.TempDir()
	in := []Plan{{ID: "smoke", Name: "冒烟", Cases: []string{"c1"}, Envs: []string{"alpha"}}, {ID: "full", Name: "全量"}}
	if err := Save(dir, in); err != nil { t.Fatal(err) }
	out, warnings, err := Load(dir)
	if err != nil || len(warnings) != 0 { t.Fatalf("err %v warnings %v", err, warnings) }
	if !reflect.DeepEqual(out, in) { t.Errorf("got %+v, want %+v", out, in) }
}

func TestLoadBadYAMLIsAnError(t *testing.T) { // 取代 TestLoadBadYAMLWarnsWithPath
	dir := t.TempDir()
	path := write(t, dir, "plans: [ {{{\n")
	plans, warnings, err := Load(dir)
	if err == nil || !strings.Contains(err.Error(), path) || len(plans) != 0 || len(warnings) != 0 {
		t.Errorf("plans %v warnings %v err %v", plans, warnings, err)
	}
}

func TestNewIDSkipsTaken(t *testing.T) {
	if got := NewID([]Plan{{ID: "plan-2"}, {ID: "x"}}); got != "plan-3" { t.Errorf("NewID = %q, want plan-3", got) }
	if got := NewID(nil); got != "plan-1" { t.Errorf("NewID(nil) = %q", got) }
}
```

其余既有测试把 `Load` 的调用改成三个返回值。

- [ ] **Step 2: 跑，看它失败**——`go test ./core/plan/`，预期编译失败（`Save`、`NewID` 未定义，`Load` 返回值个数不对）。

- [ ] **Step 3: 实现 `Load` / `Save` / `NewID`**（`core/plan/plan.go`）。

- [ ] **Step 4: 写 desktop 的失败测试**（`desktop/planlist_test.go`）

```go
// 改一个计划写回文件时，别的计划里指向不存在用例的 ID 原样留着：
// 丢掉它们会让只列了坏 ID 的计划在下次载入时变成「全部」。
func TestSavePlansKeepsUnknownReferences(t *testing.T) {
	lib, _ := planLibrary(t) // typo: cases [nope]
	a := &app{lib: lib, section: "reports"}
	ps := slicesClone(lib.Plans)
	ps[0].Name = "冒烟 2"
	if !a.savePlans(ps) { t.Fatalf("saveErr %q", a.plans.saveErr) }
	back, _, err := plan.Load(lib.Dir)
	if err != nil { t.Fatal(err) }
	if back[1].ID != "typo" || !reflect.DeepEqual(back[1].Cases, []string{"nope"}) {
		t.Errorf("typo 写回成 %+v", back[1])
	}
}

func TestUnreadablePlansFileIsReadOnly(t *testing.T) {
	dir := matrixLibrary(t).Dir
	path := filepath.Join(dir, "plans.yaml")
	writeFile(t, path, "plans: [ {{{\n")
	lib, warnings, err := LoadLibrary(dir)
	if err != nil { t.Fatal(err) }
	if lib.PlansErr == nil || !strings.Contains(strings.Join(warnings, "\n"), path) {
		t.Fatalf("PlansErr %v warnings %v", lib.PlansErr, warnings)
	}
	a := &app{lib: lib}
	if a.plansWritable() || a.savePlans([]plan.Plan{{ID: "x"}}) { t.Error("读不出的计划文件不该能写") }
	if b, _ := os.ReadFile(path); string(b) != "plans: [ {{{\n" { t.Errorf("文件被改了: %q", b) }
}
```

`TestUnknownPlanReferenceWarnsAndNeverWidensToAll`（plans_test.go）原样应仍通过：`PlanCases` 本来就按存在与否过滤。

- [ ] **Step 5: 跑，看它失败**——`go test ./desktop/ -run 'TestSavePlans|TestUnreadablePlans'`，预期编译失败。

- [ ] **Step 6: 实现**：`library.go` 用三返回值的 `plan.Load`，错误进 `PlansErr` 和警告；`checkPlans` 改为只出警告（删掉「列表被丢空时保留原 ID」那段——不再丢，注释改为说明为什么不改列表）；`planlist.go` 放 `planEditing`、`plansWritable`、`savePlans`。

- [ ] **Step 7: 跑**——`go test ./core/plan/ ./desktop/`，全过。

- [ ] **Step 8: 记 ledger**（不提交）。

---

### Task 2: 矩阵侧栏下半部分＝计划 + 最近运行；删计划页与「旧页面」组

**Files:**
- Modify: `desktop/planlist.go`（`planList` 从 plans.go 搬来并改成矩阵侧栏的一组；`planPreflight` 从 `planDetail` 抽出）
- Delete: `desktop/plans.go`（`plansView`、`planDetail`、`planScopeList`、`msgPlansTitle` 以外的 `msgPlan*` 文案中不再用的；保留下来的 msg 搬进 planlist.go）
- Modify: `desktop/sidebar.go`（删 `legacyItems`、`msgLegacyGroup`、`isLegacy`、`allSectionItems`；`sidebarNav` 只画三项；`sectionList` 的 `reports` 分支改调 `matrixList`、删 `plans` 分支）
- Modify: `desktop/report.go`（`reportList` 改为 `matrixList` 的第二组，不再自己建 `ui.Sidebar` 的外框）
- Modify: `desktop/shell.go`（`pageTitle`、`main` 删 `plans` 分支；`sectionLabel` 只查 `sidebarItems`）
- Modify: `desktop/matrix.go`（`summaryBar` 在本次运行未跑时显示预检）
- Modify: `desktop/app.go`（删 `legacyOpen`）
- Test: `desktop/planlist_test.go`；迁移 `plans_test.go`、`sidebar_test.go`、`shell_test.go`、`envs_test.go`、`overflow_test.go`、`paramsets_test.go` 里依赖计划页 / 旧页面的测试

**Interfaces:**
- Consumes: Task 1 的 `planEditing`。
- Produces:
  - `func (a *app) matrixList(c *ui.Context)`——侧栏下半部分：先「计划」组（`planList`），再「最近运行」组（`reportList`）。两组各是一个 `ui.Sidebar`（选中各自独立：计划和报告同时都有一个「当前」），共享一次 `a.listGroups = 0` 以便组间距生效；计划那个不 Grow，最近运行那个 `Grow(1)`。
  - `func (a *app) planList(c *ui.Context)`——组标题 `msgPlansTitle()`（「计划」），没有 +（新计划只从选择存出来，Task 5）；项 ID 仍用 `allPlanItemID` 代表「全部」；运行中不改选中（现有）；`a.plans.saveErr` 非空时在组下用 `t.Danger` 小字写出；`a.lib.PlansErr` 非空时写 `msgPlansReadOnly()`：「计划文件读不出来，先只读，免得把文件里原来的计划冲掉」。
  - `type preflight struct{ Cases, Sets, Envs, Cells, Blocked int }`；`func (a *app) planPreflight(p plan.Plan) preflight`——就是现在 `planDetail` 里的那段计数，原样搬出。
  - `msgPlanPreflight` 文案改为「按选中的参数集，跑一轮是 %d 条用例 × %d 组参数 × %d 个环境 = %d 格」（「报告页」这个词已经没有了）。

- [ ] **Step 1: 写失败测试 / 迁移测试**

新测试（planlist_test.go）：

```go
// 矩阵侧栏下半部分：计划组（全部在最前）在最近运行组之上。
func TestMatrixSidebarListsPlansThenRuns(t *testing.T) {
	lib, _ := planLibrary(t)
	a := &app{lib: lib, section: "reports"}
	a.mock = newMockState()
	tt := ui.NewTester(a.view, 1200, 700)
	all, ok1 := tt.Find("全部")   // 工具栏「计划 全部」也叫全部：取侧栏里那个（X < sidebarW）
	smoke, ok2 := tt.Find("冒烟")
	runs, ok3 := tt.Find(msgReportListTitle())
	// 断言：三者都在侧栏（X < a.sidebarW()），且 all.Y < smoke.Y < runs.Y
}
```

（`Find` 返回第一个匹配；若工具栏里的「全部」先被找到，按 `Texts()` 顺序或给侧栏项断言 X 范围的辅助自己写一个 `findInSidebar(tt, a, label)`，放 planlist_test.go。）

迁移（行为不删，只换路径）：
- `TestClickingAPlanSelectsIt`：`section: "reports"`，点侧栏的「冒烟」（用 `findInSidebar` 的坐标 `ClickAt`），断言 `selectedPlan == "smoke"`。
- 新增 `TestPlanListLockedWhileRunning`：`a.running = true` 时点「冒烟」，`selectedPlan` 不变。
- `TestPlansPageShowsScopeAndPreflight` → `TestIdleMatrixShowsPreflight`：`section: "reports", selectedPlan: "smoke"`，`HasText(msgPlanPreflight(1, 2, 1, 2))`；`a.cells` 里放一格（已跑过）后不再显示预检。原测试里「全部要明说是全部」那条断言删掉，记一条 Ruling（见 Step 3 末）。
- `TestPlanPreflightIsPerEnvironment`（paramsets_test.go）：`section: "reports"`，其余不变。
- `TestSectionListFollowsTheSection`：删 `plans` 一行；+ 的位置基准从「旧页面」组换成导航最后一项「用例」。
- `TestLegacyPagesFoldedByDefault` → `TestSidebarHasNoLegacyGroup`：任何 section 下 `!tt.HasText("旧页面")`，且导航里只有三项文字。
- `TestNoPathLeadsToRemovedPages`：循环改为 `sidebarItems`，再加断言没有 `plans`。
- `TestEnvsIsALegacyPage`（envs_test.go）：删（它守的就是 `legacyItems` 的内容）。
- `shell_test.go TestSidebarSwitchesSection`：去掉 `legacyOpen`，改为点「用例」断言 `section == "cases"`。
- `overflow_test.go`：section 列表去掉 `plans`。

- [ ] **Step 2: 跑，看它失败**——`go test ./desktop/`，预期 `TestMatrixSidebarListsPlansThenRuns`、`TestIdleMatrixShowsPreflight`、`TestSidebarHasNoLegacyGroup` 失败，迁移后的点击测试失败。

- [ ] **Step 3: 实现**（按 Files 列表）。`summaryBar` 显示预检的条件：`rep.Live && !a.running && len(a.cells) == 0`，用 `a.planPreflight(rep.Plan)`；阻塞数 > 0 时再加一行 `msgPlanPreflightBlocked`（`t.Warning`）。Ruling：计划页的「全部（计划没有列出，即为全部）」说明不迁——矩阵画出的行列本身就是范围，「全部」这一项的名字已经说了。

- [ ] **Step 4: 跑**——`go test ./desktop/` 全过；`grep -rn '"plans"' desktop/*.go | grep -v _test` 无界面命中；`grep -rn 'legacy\|isLegacy\|旧页面' desktop/*.go | grep -v _test` 只剩与旧页面无关的（如 `TestEnvFormKeepsLegacyTLS` 的 TLS）。

- [ ] **Step 5: 记 ledger**。

---

### Task 3: 工具栏右侧「看哪一份 ▾」

**Files:**
- Modify: `desktop/report.go`（`reportPicker`、`msgReportPicker`）
- Modify: `desktop/shell.go`（`toolbar` 在巡检前放 `reportPicker`；矩阵页不画页标题）
- Test: `desktop/toolbar_test.go`

**Interfaces:**
- Produces: `func (a *app) reportPicker(c *ui.Context)`——`PopoverMenuButton(c.Key("report-picker"), shownReport().Label, …)`，按钮 `Label/Tooltip(msgReportPicker())`（「看哪一份」）；菜单项就是 `a.reports()` 的顺序（本次运行在前，存档按 `archivedReports` 的顺序＝新的在前），当前那份 `Checked`；选中调 `a.selectReport(id)`。`shownReport().State` 非空时按钮右边跟一个 `ui.Badge`（原来页标题旁的状态挪到这里）。

决定（Ruling，写进 ledger）：矩阵页工具栏不再画页标题——§5.1 的工具栏从「计划 ▾」开始，标题原来写的「本次运行 · 冒烟」现在由「看哪一份」按钮和「计划」按钮各说一半，留着就是同一句话说两遍，还挤掉运行控件的位置。`pageHeading` 在 `section == "reports"` 时直接返回；`pageTitle` 的 reports 分支删掉，`a.lib == nil` 时矩阵页标题回到 `sectionLabel("reports")`（「矩阵」——顺带消掉 deferred minor「没有库时矩阵页标题是『最近运行』」）。

- [ ] **Step 1: 写失败测试**（toolbar_test.go）

```go
// 「看哪一份」在工具栏右半边，按钮写的是正在看的那份；选一份存档就换过去，
// 下钻跟着清掉；按跑一轮跳回本次运行。
func TestToolbarReportPicker(t *testing.T) {
	a := &app{lib: matrixLibrary(t), section: "reports", api: &API{}}
	a.mock = newMockState()
	tt := ui.NewTester(a.view, 1200, 700)
	r, ok := tt.Find(msgReportPicker())
	// 断言 ok 且 r.X > a.sidebarW() + (1200-a.sidebarW())/2
	arch := a.archivedReports()
	// 断言 len(arch) > 0；记下 arch[0].ID
	a.selectedCell = &cellKey{CaseID: "c1"}
	// 打开菜单并选 arch[0].Label（tt.Click(msgReportPicker()) 后 tt.ChooseMenuItem(arch[0].Label)，
	// 或按 TestToolbarHasPlanPicker 一带已有的下拉测试写法）
	// 断言 a.shownReport().ID == arch[0].ID && a.selectedCell == nil
	// 菜单项顺序：tt.Menu() 的第一项是 a.currentReport().Label
	a.startRun() // 或 testLaunchHook 跳过真跑，照 runner_test 的写法
	// 断言 a.shownReport().ID == currentReportID
}

func TestMatrixToolbarHasNoPageTitle(t *testing.T) {
	lib, _ := planLibrary(t)
	a := &app{lib: lib, section: "reports", selectedPlan: "smoke"}
	a.mock = newMockState()
	tt := ui.NewTester(a.view, 1200, 700)
	// 断言：工具栏（X > a.sidebarW()）里 msgCurrentRun()+" · 冒烟" 恰好出现 1 次——就是「看哪一份」按钮；
	// 侧栏「最近运行」组里同名的那一项不算。
	// 断言：状态徽标 msgRunStateIdle() 在工具栏里（X > a.sidebarW()）。
}
```

（`TestToolbarReportPicker` 里的注释步骤由执行者照这个仓库已有下拉测试的写法落成代码；断言本身如上所列。）

- [ ] **Step 2: 跑，看它失败**——`go test ./desktop/ -run 'TestToolbarReportPicker|TestMatrixToolbarHasNoPageTitle'`。

- [ ] **Step 3: 实现**。工具栏顺序：`计划 ▾`、`参数集 ▾`、视图分段、`Spacer`、`看哪一份 ▾`、巡检、跑一轮（原来 `Spacer` 在 `planPicker` 前；标题没了，计划挪到最左，Spacer 挪到视图分段之后——即 §5.1「右侧：看哪一份、巡检、跑一轮」）。

- [ ] **Step 4: 跑**——`go test ./desktop/` 全过（`TestNoSectionIsClippedByTheWindowEdge` 会守住工具栏没被挤出窗口；如果失败，先看是不是最窄窗口下按钮放不下，记 Ruling 再定谁先省略）。

- [ ] **Step 5: 记 ledger**。

---

### Task 4: 计划的改名、删除（行菜单）

**Files:**
- Modify: `desktop/planlist.go`（`planItem`、`planMenu`、`planRenameRow`、`startPlanRename`、`commitPlanRename`、`cancelPlanRename`、`askDeletePlan`、`deletePlan`、`planNameTaken`）
- Test: `desktop/planlist_test.go`

**Interfaces:**
- Consumes: `savePlans`、`plansWritable`、`planEditing`（Task 1）；`planList`（Task 2）；`moreButton`、`rowMenuPopover`、`menuEntry`（rowmenu.go）；`inPlaceInput`、`sideRowBox`（inplace.go / mock_connect.go）；`askDelete`（confirm.go）。
- Produces:
  - `func (a *app) startPlanRename(id string)`——`a.plans.rename = id`，草稿为当前 `Label()`。Task 5 用它。
  - `func (a *app) deletePlan(id string) bool`
  - 文案：`msgRenamePlan()`「重命名」、`msgDeletePlan()`「删除」、`msgPlanName()`「计划名」、`msgPlanNameTaken()`「已经有叫这个名字的计划了」、`msgDeletePlanAsk(name)`「删除计划「%s」？」、`msgDeletePlanDetail()`「只删这个计划，用例和环境都还在」、`msgPlanMenuTitle()`「计划操作」、`msgPlanMore(name)`「更多操作 %s」。

行为：
- 每一项照 `mockConnItem` 的样子：悬停或菜单开着时出「⋯」（`moreButton`，key `plan-more-<id>`），右键同一份菜单，双击进改名。菜单两项：重命名、删除（`danger`）。「全部」、运行中、`!plansWritable()` 时：没有「⋯」、右键不开、双击不改名。
- 改名行用 `inPlaceInput(c, "plan-rename-"+id, label, &draft, sideRowBox(t), &edit, …)`：`editCommit` → `commitPlanRename`；`editCancel` / `editEmpty` → 收起不改。
- `commitPlanRename`：`TrimSpace` 后与其他计划的 `Label()` 或「全部」相同 → `renameEdit.err = msgPlanNameTaken()`、不写；否则改 `Name`、`savePlans`，成功才收起。
- `askDeletePlan(id)` → `askDelete(msgDeletePlanAsk(label), msgDeletePlanDetail(), func(){ a.deletePlan(id) })`；`deletePlan` 写回去掉那一项的列表，成功后若 `a.selectedPlan == id` 则 `a.selectPlan("")`。

- [ ] **Step 1: 写失败测试**

```go
func TestPlanRowMenu(t *testing.T) {
	// 右键「冒烟」→ menuLabels(tt) == "重命名,删除"；右键「全部」（侧栏那个）→ 没有菜单（a.plans.menu.owner == ""）
}

func TestRenamePlanInPlace(t *testing.T) {
	// 右键「冒烟」→ 点「重命名」→ tt.Key(ui.Cmd, ui.KeyA); tt.Type("快速冒烟"); tt.Key(0, ui.KeyEnter)
	// 断言：a.plans.rename == ""；plan.Load(lib.Dir) 里 smoke.Name == "快速冒烟"；侧栏 HasText("快速冒烟")
}

func TestRenamePlanRejectsTakenName(t *testing.T) {
	for _, taken := range []string{"拼错", "全部"} {
		// startPlanRename("smoke")；draft = taken；commitPlanRename()
		// 断言 a.plans.renameEdit.err == msgPlanNameTaken()；a.plans.rename == "smoke"；文件里 smoke.Name 仍是「冒烟」
	}
}

func TestDeleteSelectedPlanFallsBackToAll(t *testing.T) {
	// selectedPlan = "smoke"；右键「冒烟」→「删除」→ 弹窗出现、文件未变；点「del-ask-ok」那个按钮（文字「删除」）
	// 断言：文件里没有 smoke；a.selectedPlan == ""；a.currentPlan().ID == ""
	// 再一次：a.beginRun() 之后删除——不该能删（菜单不开），a.runPlan 不变
}

func TestPlanMenuHiddenWhenFileUnreadable(t *testing.T) {
	// 用 TestUnreadablePlansFileIsReadOnly 的库；但 plans.yaml 读不出时列表只有「全部」——
	// 所以这里直接构造：lib.Plans = []plan.Plan{{ID: "p", Name: "x"}}; lib.PlansErr = errors.New("坏")
	// 右键「x」→ 没有菜单；HasText(msgPlansReadOnly())
}
```

- [ ] **Step 2: 跑，看它失败**——`go test ./desktop/ -run 'TestPlanRowMenu|TestRenamePlan|TestDeleteSelectedPlan|TestPlanMenuHidden'`。

- [ ] **Step 3: 实现**（见上「行为」）。

- [ ] **Step 4: 跑**——`go test ./desktop/` 全过。

- [ ] **Step 5: 记 ledger**。

---

### Task 5: ⌘ 点列头 / 行头多选，「把当前选择存成计划…」

**Files:**
- Modify: `desktop/planlist.go`（`planPick`、`togglePickCase`、`togglePickEnv`、`savePickAsPlan`、`pickBar`）
- Modify: `desktop/matrixgrid.go`（行头、列头的点击分支；选中的描边）
- Modify: `desktop/shell.go`（`planPicker` 菜单末尾加一项；`selectPlan` 换计划时清选择）
- Modify: `desktop/matrix.go`（`summaryBar` 下面画 `pickBar`）
- Modify: `desktop/app.go`（`pick planPick` 字段）
- Test: `desktop/planlist_test.go`

**Interfaces:**
- Consumes: `savePlans`、`plansWritable`（Task 1）；`startPlanRename`（Task 4）；`plan.NewID`（Task 1）。
- Produces:
  - `type planPick struct{ cases, envs map[string]bool }`；`func (p planPick) empty() bool`
  - `func (a *app) togglePickCase(id string)`、`func (a *app) togglePickEnv(id string)`
  - `func (a *app) canSavePick() bool`——`!a.pick.empty() && a.plansWritable() && !a.running`
  - `func (a *app) savePickAsPlan()`
  - 文案：`msgSavePickAsPlan()`「把当前选择存成计划…」、`msgSavePickShort()`「存成计划…」、`msgNewPlanName()`「新计划」、`msgPickSummary(cases, envs int)`「已选 %d 条用例 · %d 个环境」、`msgClearPick()`「清除选择」。

行为：
- 列头（`envHeaderCard`）：`box.Clicked()` 时若 `box.ClickModifiers()&ui.Cmd != 0` → `togglePickEnv(e.ID)`，**不开抽屉**；否则照旧开抽屉。被选中的列头用 `t.Accent` 描边加 `t.Accent.Alpha(0.12)` 底（抽屉选中的那一列仍只是描边，两者能区分）。
- 行头：⌘ 点 → `togglePickCase(r.CaseID)`，**不跳用例页**；同一条用例的每一行（不同参数集）一起显示为选中（`t.Accent.Alpha(0.12)` 底）。
- 运行中 ⌘ 点什么也不做（存不了，选了也白选）。参数视图（`modeParams`）的列头不参与。
- `selectPlan(id)` 在 id 变了时清空 `a.pick`（选中的行列可能已不在新范围里）。
- `pickBar`：选择非空时在 `summaryBar` 下一行：`msgPickSummary(len(cases), len(envs))`、按钮 `msgSavePickShort()`（`Disabled(!a.canSavePick())`）、按钮 `msgClearPick()`。
- `planPicker` 菜单：计划各项之后 `m.Separator()`，再 `m.Item(msgSavePickAsPlan()).Disabled(!a.canSavePick())`，选中调 `savePickAsPlan`。
- `savePickAsPlan`：
  - 用例轴：选了用例 → 按库里的用例顺序（`a.lib.allCases()`）列出选中的 ID，每个一次；没选 → 用当前计划的 `Cases`（原样，可为空＝全部）。
  - 环境轴同理，按 `environments.yaml` 顺序；没选 → 当前计划的 `Envs`。
  - 名字 `msgNewPlanName()`，撞名加「 2」「 3」…（同 `newParamSet`）。ID `plan.NewID(a.lib.Plans)`。
  - 追加到 `a.lib.Plans` 末尾 `savePlans`；成功后 `selectPlan(新 ID)`（会清 pick）、`startPlanRename(新 ID)`；失败保留选择，错误在计划列表下（Task 2 已画 `saveErr`）。

- [ ] **Step 1: 写失败测试**

```go
func TestCmdClickColumnHeadPicksInsteadOfDrawer(t *testing.T) {
	// a := &app{lib: matrixLibrary(t), section: "reports"}；tt.ClickWith(ui.Cmd, msgEnvHeaderLabel("alpha 的显示名"))
	// 断言 a.pick.envs["alpha"] && a.drawerEnv == ""；再 ⌘ 点一次 → 取消选中
	// 不按 ⌘ 点 → a.drawerEnv == "alpha"，pick 不变
}

func TestCmdClickRowHeadPicksInsteadOfJump(t *testing.T) {
	// ⌘ 点「c1 · set-a」那一行的行头 → a.pick.cases["c1"] && a.section == "reports"
}

func TestSavePickDedupesCasesAndFillsUnpickedAxis(t *testing.T) {
	// planLibrary；selectedPlan = ""（全部）；⌘ 点 c1 在 set-a、set-b 两行的行头；不选列
	// a.savePickAsPlan()
	// 断言：plan.Load 后最后一个计划 Cases == []string{"c1"}，Envs == nil（全部）；Name == "新计划"
	// a.selectedPlan == 它的 ID；a.plans.rename == 它的 ID；a.pick.empty()
	// 再来一次（selectedPlan 是 smoke：Envs [alpha]）：⌘ 点 c2 的行头 → 存 → Envs == [alpha]，Name == "新计划 2"
}

func TestSavePickFromToolbarMenu(t *testing.T) {
	// 选择为空时 planPicker 菜单里「把当前选择存成计划…」是灰的（tt.Menu() 里能看到它；选它 lib.Plans 不变）
	// ⌘ 点一个列头后选它 → lib.Plans 多一个
}

func TestSavePickBlockedWhenPlansUnreadable(t *testing.T) {
	// TestUnreadablePlansFileIsReadOnly 的库；⌘ 点一个列头；canSavePick() == false；savePickAsPlan() 后文件未变
}

func TestPickClearedWhenPlanChanges(t *testing.T) {
	// ⌘ 点列头；selectPlan("smoke") → a.pick.empty()
}
```

- [ ] **Step 2: 跑，看它失败**——`go test ./desktop/ -run 'TestCmdClick|TestSavePick|TestPickCleared'`。

- [ ] **Step 3: 实现**（见上「行为」）。

- [ ] **Step 4: 跑全部验证**——`go test ./... && go vet ./... && go test -race ./desktop/`；`grep -rn '"plans"' desktop/*.go | grep -v _test` 只剩数据层。

- [ ] **Step 5: 记 ledger**；把交接文档 `docs/superpowers/2026-11-26-remaining-work.md` 第 2 项 deferred 表里本期已消掉的两条（「在旧页面上时『旧页面』组收不起来」「没有库时矩阵页标题是『最近运行』」）划掉。

---

## 收尾

派一个 Opus 审查整期（给它规格 §4.1、§5.1、§5.6 与本计划），按它的结论做一轮修复，每个修复先写失败测试；ledger 记 `Final:` 行。不提交，做完问使用者。

# 主界面改版 · 第 2 期：参数视图与旧页面退场 Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 参数集成为矩阵的「参数」视图，抽屉显示本参数集在这个环境的值与最近一轮的结果，连接层格子可下钻；删掉「环境」「参数集」两个旧页面。

**Architecture:** 参数视图复用现有的 `paramSetTable`（desktop/paramsets.go），只是列换成矩阵的列、所在页换成矩阵；「透镜」是工具栏参数集下拉里恰好选中一个的那个参数集。抽屉在第 1 期借旧环境页的 `a.envEdit`（`withDrawerEdit` 交换），旧页面删掉后抽屉直接持有它，交换去掉。行头冻结：网格拆成左侧固定的行头列和右侧横向滚动的格子区，二者在同一个纵向滚动里。

**Tech Stack:** Go 1.27，mygo/ui，core/paramset、core/engine。

**Spec:** `docs/superpowers/specs/2026-11-25-main-ui-redesign-design.md`（§5.1 视图切换、§5.3 连接层下钻、§5.4 第 1、3 段、§5.5、§9 第 2 期）。第 1 期计划 `docs/superpowers/plans/2026-11-25-main-ui-phase1-matrix.md` 的「本期不做」里划给第 2 期的几项也在这里。

**本期不做：** 列头冻结（纵向滚动时列头留在原处）——mygo 没有吸顶或共享滚动偏移的接口，做不出来；矩阵行数通常一屏放得下，先只冻结行头。〔计划的决定〕工作台的「连到」与两座桥（第 3 期）；计划进侧栏、「看哪一份」进工具栏（第 4 期）。

## Global Constraints

- 用户可见文字集中在各文件顶部的 `msgXxx()` 函数，中文。
- 「透镜」= 工具栏参数集下拉里**恰好选中一个**的参数集；选了多个或一个都没选时没有透镜（spec §5.1）。
- 视图切换只在矩阵页（`section == "reports"`）且已载入时出现：分段控件「结果 | 参数」，默认「结果」。
- 参数视图的列 = 矩阵当前计划的列，顺序同 `groupEnvs`；行 = 透镜参数集的身份三行 + 参数行（§7.11、§7.12 的编辑规则全部沿用 `paramSetTable`）。
- 参数集管理（新建、改名、复制、删除）放在参数视图表格上方一行：名字就地改、旁边「新建」「复制」「删除」；下拉末尾另有「新建参数集」。〔计划的决定：spec §5.5 说放在下拉每一项的 ⋯ 里，但 mygo 的下拉菜单项不能再挂菜单；放在参数视图里，用的地方就是改的地方。〕
- 抽屉「本参数集的值」一段只读，末尾一个「在参数视图里改」按钮切到参数视图。〔计划的决定：在 400 宽的抽屉里再做一套原地编辑，等于把参数表格抄第二份。〕
- 解锁仍只在抽屉里。
- 第 1 期定下的：内部 section ID 不改（`reports`、`connect`、`cases`、`plans`）；巡检在测试里默认关（`autoHealthCheckEnabled`）。

## Review Focus

1. **透镜参数集没有列出某个环境**（§7.11「不适用」）：参数视图那一列显示「不适用」；抽屉那一段写「这个参数集不在这个环境上跑」，不显示回落值。→ Task 3 `TestDrawerLensNotApplicable`
2. **参数视图开着时，透镜参数集被删掉**：视图退回「选一个参数集」的提示，下拉的选择里也去掉它，不 panic。→ Task 2 `TestDeleteLensSetFallsBack`
3. **受保护环境**：抽屉里的身份值不取参数集「所有环境」那一层（`paramset.Identify` 的规则），显示的就是环境层或按环境给的值。→ Task 3 `TestDrawerLensProtectedSkipsShared`
4. **巡检在拨号前就失败**（例如有用户名没密码，`Dialed == false`）：连接层下钻写出原因，不写「0ms 连接失败」。→ Task 4 `TestConnDetailNotDialed`
5. **删掉旧页面后从别处跳「环境」**：参数视图列头、身份行里「环境给的」之类的跳转都落到矩阵 + 抽屉，没有一处还把 section 设成 `envs`。→ Task 6 `TestNoPathLeadsToRemovedPages`

---

### Task 1: 透镜与「结果 | 参数」视图切换

**Files:**
- Create: `desktop/paramview.go`、`desktop/paramview_test.go`
- Modify: `desktop/shell.go`（`toolbar`：在参数集下拉之后加视图切换）、`desktop/matrix.go`（`matrixView` 按视图分支）、`desktop/app.go`（`app.matrixMode int`）、`desktop/paramsets.go:633`（`envHeaderButton` 的点击改为开抽屉）

**Interfaces:**
- Consumes: `a.runParamSets()`、`a.lib.ParamSets`、`paramSetTable(c, set, editable, envs)`、`a.paramSetsWritable()`、`a.paramSets`（`paramSetEditing`）、`matrixFromCells` 的 `m.Envs`、第 1 期的 `requestDrawer(id, "")`
- Produces:
  - `const (modeResults = 0; modeParams = 1)`，`app.matrixMode int`
  - `func (a *app) lensSet() (paramset.Set, bool)`——`runParamSets()` 恰好一个时返回它
  - `func (a *app) paramView(c *ui.Context, envs []config.Environment)`——有透镜：把 `a.paramSetSel` 设成透镜的 ID（`selectedParamSet` 读它），换参数集时调 `a.paramSets.stopTyping()` 并清 `added`（与 `paramSetsPage` 相同），然后 `ui.ScrollHorizontal` 包 `paramSetTable(c, lens, a.paramSetsWritable(), envs)`；没有透镜：`msgPickOneSet()`「在工具栏选一个参数集，这里就是它的值」
  - `func msgViewResults() string`「结果」、`func msgViewParams() string`「参数」
  - `envHeaderButton` 点击：`a.requestDrawer(e.ID, "")`（不再 `openEnv`）

- [ ] **Step 1: 写失败的测试**

```go
func TestViewToggleOnlyOnMatrix(t *testing.T)
// section=reports：HasText(msgViewResults()) 且 HasText(msgViewParams())；section=cases：都没有。

func TestLensIsTheSingleSelectedSet(t *testing.T)
// 库里两个参数集 s1、s2；默认（全选）lensSet 的 ok 为假；
// a.selectedSets = {"s2": true} → lensSet 返回 s2。

func TestParamViewShowsLensTable(t *testing.T)
// a.selectedSets = {"s1": true}，a.matrixMode = modeParams → 渲染后有 s1 的某个参数名与「用户名」行（msgEnvUsername()），
// 且没有任何结果格子的状态词「待定」。

func TestParamViewWithoutLensHints(t *testing.T)
// 全选时 modeParams → HasText(msgPickOneSet())。

func TestParamViewHeaderOpensDrawer(t *testing.T)
// modeParams + 透镜：tt.Click(envHeaderLabel(alpha)) → a.drawerEnv == "alpha" 且 a.section == "reports"。
```

- [ ] **Step 2: 跑测试确认失败**：`go test ./desktop/ -run 'TestViewToggle|TestLensIs|TestParamView' -v` → 编译失败

- [ ] **Step 3: 实现**——视图切换用现有 `a.segmented(c.Key("matrix-mode"), &a.matrixMode, msgViewResults(), msgViewParams())`；`matrixView` 在摘要条之后按 `a.matrixMode` 二选一：结果网格或 `paramView(c, m.Envs)`。

- [ ] **Step 4: 跑测试确认通过**：`go test ./desktop/` → PASS

- [ ] **Step 5: Commit**

```bash
git add desktop/paramview.go desktop/paramview_test.go desktop/shell.go desktop/matrix.go desktop/app.go desktop/paramsets.go
git commit -m "feat(desktop): 矩阵加参数视图，透镜参数集的表就在矩阵里"
```

---

### Task 2: 在参数视图里管理参数集

**Files:**
- Modify: `desktop/paramview.go`、`desktop/shell.go`（`paramSetPicker` 末尾加一项）
- Test: `desktop/paramview_test.go`

**Interfaces:**
- Consumes: Task 1 的 `lensSet`、`paramView`；现有 `newParamSet()`、`copyParamSet(ps)`、`startParamSetRename(ps)` / `commitParamSetRename(ps)`、`askDeleteParamSet(ps)`、`a.editableTitle`
- Produces:
  - `func (a *app) setLens(id string)`——`a.selectedSets = map[string]bool{id: true}`
  - 参数视图表格上方一行：透镜名（`editableTitle`，提交走 `commitParamSetRename`）、按钮 `msgNewParamSet()`、`msgCopyParamSet()`「复制」、`msgDeleteParamSet()`「删除」（走 `askDeleteParamSet`）
  - 新建或复制之后 `setLens(新 ID)` 并保持在参数视图；删除透镜之后 `a.selectedSets = nil`（回到全选）
  - `paramSetPicker` 的菜单末尾一项 `msgNewParamSet()`：新建、`setLens`、`a.matrixMode = modeParams`
  - 没有任何参数集时，参数视图显示 `msgNoParamSets()` 与一个「新建参数集」按钮

- [ ] **Step 1: 写失败的测试**

```go
func TestNewSetBecomesLens(t *testing.T)
// modeParams + 透镜 s1：点 msgNewParamSet() → 参数集多了一个，lensSet 返回新的那个，matrixMode 仍是 modeParams。

func TestCopySetBecomesLens(t *testing.T)
// 点「复制」→ 新的参数集名字是 msgCopyName(s1 名)，且是透镜。

func TestDeleteLensSetFallsBack(t *testing.T)
// 点「删除」并确认（a.delAsk.yes()）→ 参数集里没有 s1；a.selectedSets 为空；渲染后 HasText(msgPickOneSet()) 且不 panic。

func TestRenameLensInPlace(t *testing.T)
// 点透镜名进入改名，输入「固件 2.2」回车 → 参数集文件里 s1 的名字变了。

func TestPickerNewSetOpensParamView(t *testing.T)
// 结果视图里打开参数集下拉选「新建参数集」（tt.Click 下拉，再 tt.ChooseMenuItem 或点菜单项）→ matrixMode == modeParams 且透镜是新的。
```

- [ ] **Step 2: 跑测试确认失败**：`go test ./desktop/ -run 'TestNewSetBecomesLens|TestCopySetBecomesLens|TestDeleteLensSetFallsBack|TestRenameLensInPlace|TestPickerNewSet' -v` → FAIL

- [ ] **Step 3: 实现**

- [ ] **Step 4: 跑测试确认通过**：`go test ./desktop/` → PASS

- [ ] **Step 5: Commit**

```bash
git add desktop/paramview.go desktop/paramview_test.go desktop/shell.go
git commit -m "feat(desktop): 参数集的新建、改名、复制、删除放进参数视图"
```

---

### Task 3: 抽屉：本参数集的值、最近一轮的结果

**Files:**
- Modify: `desktop/drawer.go`
- Test: `desktop/drawer_test.go`

**Interfaces:**
- Consumes: Task 1 的 `lensSet`、`modeParams`；`paramset.Identify(e, set) paramset.Who`、`whoField(w, f)`（desktop/identity.go）、`set.For(envID)`、`set.Applies(envID)`；`a.shownReport()` 的 `Cells`；`msgSummaryCounts(engine.Summary)`
- Produces:
  - `type lensValue struct { Label, Value, From string }`
  - `func lensValues(e config.Environment, set paramset.Set) []lensValue`——先 Client ID、用户名（值与来源取自 `Identify`；没给时 Value 为 `msgAutoClientIDShort()`「自动生成」/ `msgAnonymousShort()`「匿名」，From 为空），再按键名排序的参数：键取 `e.Params` ∪ `set.Params` ∪ `set.Environments[e.ID]`；来源：按环境给的 →「这个环境」，参数集所有环境 →「所有环境」，环境参数 → `msgFromEnv()`
  - `func envRunSummary(cells map[cellKey]cellState, envID string) engine.Summary`——按状态数这一列的格子（不适用与待定不计）
  - 抽屉状态段加一行 `msgSummaryCounts(envRunSummary(...))`（本次运行还没跑时不显示）
  - 抽屉在连接段之后加「本参数集的值」一段：标题 `msgLensSection(name)`「参数集「{name}」在这里的值」；没有透镜写 `msgPickOneSet()`；透镜不适用写 `msgLensNotApplicable()`「这个参数集不在这个环境上跑」；末尾按钮 `msgEditInParamView()`「在参数视图里改」→ `a.matrixMode = modeParams`

- [ ] **Step 1: 写失败的测试**

```go
func TestLensValuesLayers(t *testing.T)
// 环境 e：Params{"topicPrefix":"cn"}，Connect.Username "shared"；
// set：Params{"fw":"2.1"}，Environments{e.ID:{"sn":"SN1"}}，ConnectByEnv{e.ID:{Username:"dev"}}。
// lensValues 依次含 {用户名, dev, 这个环境}、{fw, 2.1, 所有环境}、{sn, SN1, 这个环境}、{topicPrefix, cn, msgFromEnv()}。

func TestDrawerShowsLensSection(t *testing.T)
// 透镜 s1、抽屉开在 alpha → HasText(msgLensSection(s1 名)) 且有 s1 在 alpha 上的一个值。

func TestDrawerLensNotApplicable(t *testing.T)
// s1 的 Environments 只列 beta；抽屉开在 alpha → HasText(msgLensNotApplicable())。

func TestDrawerLensProtectedSkipsShared(t *testing.T)
// 受保护环境 gamma，环境层 Username "prod-ops"，参数集 Connect.Username "qa"（所有环境）→ 抽屉里用户名显示 prod-ops，没有 qa。

func TestDrawerShowsRunCounts(t *testing.T)
// 本次运行 cells：alpha 列一个 Pass、一个 Fail → 抽屉开在 alpha 时 HasText(msgSummaryCounts(Summary{Total:2,Passed:1,Failed:1}))。

func TestEditInParamViewSwitches(t *testing.T)
// 点 msgEditInParamView() → a.matrixMode == modeParams。
```

- [ ] **Step 2: 跑测试确认失败**：`go test ./desktop/ -run 'TestLensValues|TestDrawerShowsLens|TestDrawerLens|TestDrawerShowsRunCounts|TestEditInParamView' -v` → FAIL

- [ ] **Step 3: 实现**

- [ ] **Step 4: 跑测试确认通过**：`go test ./desktop/` → PASS

- [ ] **Step 5: Commit**

```bash
git add desktop/drawer.go desktop/drawer_test.go
git commit -m "feat(desktop): 抽屉显示透镜参数集在这个环境的值和最近一轮的结果"
```

---

### Task 4: 连接层下钻

**Files:**
- Create: `desktop/conndetail.go`、`desktop/conndetail_test.go`
- Modify: `desktop/matrixgrid.go`（`connLayerCell` 可点）、`desktop/matrix.go`（下钻区按选中项画）、`desktop/app.go`（`app.selectedConn string`）

**Interfaces:**
- Consumes: 第 1 期的 `a.health`、`envHealth`、`healthLine`
- Produces:
  - `app.selectedConn string`——选中的连接层格子的环境 ID；与 `a.selectedCell` 互斥（选一个就清另一个）；再点同一格收起
  - `connLayerCell` 改为 `ui.ButtonBase`（Tab 够得着），点击行为如上；`Label` 加上失败原因或时延（`msgConnCellLabel(env, word, detail)`）
  - `func (a *app) connDetailView(c *ui.Context, envID string)`——下钻区：环境名、`msgCheckedAgo`、结论一行；`Dialed == false` 时写 `msgNotDialed(reason)`「没有拨号：{reason}」；`Dialed && !Connected` 写 `msgDialFailed(elapsed, reason)`「{N}ms 后连接失败：{reason}」；连上写 `msgLatency`；`Result.Detail` 非空时在下面原样显示（等宽）；没有巡检记录写 `msgNoCheckYet()`「还没巡检过」+「巡检」按钮
  - 选中的环境被删掉 → 下钻区不画并清掉 `selectedConn`

- [ ] **Step 1: 写失败的测试**

```go
func TestConnCellOpensDetail(t *testing.T)
// health["beta"] = Dialed+!Connected，Error "拒绝连接"，Elapsed 12ms；点 beta 的连接层格子 → a.selectedConn == "beta"，
// HasText(msgDialFailed(12, "拒绝连接"))；再点一次 → selectedConn == ""。

func TestConnDetailNotDialed(t *testing.T)
// health["alpha"] = Dialed:false，Error "环境 alpha 的密码未设置" → HasText(msgNotDialed("环境 alpha 的密码未设置"))，没有「ms 后连接失败」。

func TestConnDetailAndCellExclusive(t *testing.T)
// 先选一个结果格子（a.selectedCell 非空），再点连接层格子 → selectedCell == nil；反之亦然。

func TestConnDetailEnvDeleted(t *testing.T)
// selectedConn = "alpha" 后换一份不含 alpha 的 Cfg（Clone 后替换）→ 渲染不 panic，selectedConn == ""。
```

- [ ] **Step 2: 跑测试确认失败**：`go test ./desktop/ -run 'TestConnCell|TestConnDetail' -v` → FAIL

- [ ] **Step 3: 实现**

- [ ] **Step 4: 跑测试确认通过**：`go test ./desktop/` → PASS

- [ ] **Step 5: Commit**

```bash
git add desktop/conndetail.go desktop/conndetail_test.go desktop/matrixgrid.go desktop/matrix.go desktop/app.go
git commit -m "feat(desktop): 点连接层格子看那次巡检的详情"
```

---

### Task 5: 横向滚动时冻结行头

**Files:**
- Modify: `desktop/matrixgrid.go`
- Test: `desktop/matrixgrid_test.go`

**Interfaces:**
- Consumes: 现有 `matrixGrid` 的四种行（区域、列头、连接层、用例）
- Produces: `matrixGrid` 改为一个 `ui.Row`：左边一列宽 `matrixRowHeaderWidth`、`Shrink(0)`，自上而下是左上角说明、空白（对齐列头卡片）、「连接层」、各行头；右边 `ui.ScrollHorizontal(c).Grow(1).MinWidth(0)` 里是同样四种行去掉行头的部分。两边每一行用同一个固定行高常量 `matrixRowHeight`（区域行 20、列头卡片行 44、其余 `cellHeight`），保证横向对齐。〔计划的决定：没有共享滚动偏移的接口，靠固定行高对齐。〕

- [ ] **Step 1: 写失败的测试**

```go
func TestRowHeadersStayWhenScrolledSideways(t *testing.T)
// 12 个环境、窗口 1100×720；记下行头「上报一次 · 常规参数」的 X；
// 在格子区上 tt.Wheel(x, y, -600, 0) 横向滚动后再 Find 同一行头 → X 不变；
// 而第一个环境的列头 X 变小（被滚走了）。

func TestGridRowsAligned(t *testing.T)
// 每一行：行头的 Y 中线与同一行第一个格子的 Y 中线相差不超过 1。
```

- [ ] **Step 2: 跑测试确认失败**：`go test ./desktop/ -run 'TestRowHeadersStay|TestGridRowsAligned' -v` → FAIL（现在行头跟着一起滚）

- [ ] **Step 3: 实现**

- [ ] **Step 4: 跑测试确认通过**：`go test ./desktop/` → PASS

- [ ] **Step 5: Commit**

```bash
git add desktop/matrixgrid.go desktop/matrixgrid_test.go
git commit -m "feat(desktop): 矩阵横向滚动时行头不动"
```

---

### Task 6: 删掉「环境」「参数集」旧页面

**Files:**
- Modify: `desktop/sidebar.go`（`legacyItems` 只剩 `{"plans", "计划"}`；`sectionList` 去掉 `envs`、`paramsets` 分支）、`desktop/shell.go`（`main` 与 `pageTitle` 去掉这两个分支）、`desktop/envs.go`（删 `envList`、`envItem`、`envsView`、`selectEnv` 中只为旧页面存在的部分、`openEnv` 改为 `section = "reports"` + `requestDrawer`；`envTitle` 只剩抽屉用）、`desktop/paramsets.go`（删 `paramSetList`、`paramSetItem`、`paramSetsView`、`paramSetsPage` 中已被 `paramView` 取代的部分）、`desktop/drawer.go`（删 `withDrawerEdit` 与 `app.drawerEdit`，抽屉直接用 `a.envEdit`）、`desktop/app.go`
- Test: `desktop/envs_test.go`、`desktop/envmodel_test.go`、`desktop/identity_test.go`、`desktop/paramsets_test.go`、`desktop/confirm_test.go`、`desktop/drawer_test.go`、`desktop/sidebar_test.go`、`desktop/health_test.go`

**Interfaces:**
- Consumes: Task 1–3 的全部
- Produces:
  - 测试辅助 `envApp(t, set)` 改为：`section = "reports"`，返回的 app 在测试里用 `a.requestDrawer(id, "")` 打开要测的环境；`paramSetApp(t, set)` 改为：`section = "reports"`、`matrixMode = modeParams`、`setLens(set.ID)`
  - 旧页面测试里「点侧栏某一项选环境」的步骤改为 `requestDrawer`；断言里的 `a.drawerEdit` 改回 `a.envEdit`；「点列头跳环境页」的断言改为「开抽屉」
  - `isLegacy`、「旧页面」组保留（只剩计划，第 4 期删）

- [ ] **Step 1: 写失败的测试**

```go
func TestNoPathLeadsToRemovedPages(t *testing.T)
// 断言 legacyItems 只剩 plans；
// 参数视图里点列头、身份行的「环境给的」跳转（若有）之后，a.section 都是 "reports"、a.drawerEnv 是那个环境；
// 用 grep 等价物：遍历 allSectionItems()，没有 "envs" 与 "paramsets"。
```

- [ ] **Step 2: 跑测试确认失败**：`go test ./desktop/ -run TestNoPathLeadsToRemovedPages -v` → FAIL

- [ ] **Step 3: 删页面、去掉交换、迁移测试**——先改两个测试辅助，再跑一遍看哪些测试编译不过或失败，逐个迁移；**不得删除任何断言所守的行为**，只换走到那个行为的路径。迁移中发现某个行为在新界面里确实没有了（例如旧页面独有的侧栏右键菜单），在 ledger 里记一条，并确认 spec 里它已有去处（列头菜单在第 3 期）。

- [ ] **Step 4: 跑测试确认通过**：`go test ./... && go vet ./... && go test -race ./desktop/` → 全部 PASS，race 无报告；`grep -rn '"envs"\|"paramsets"' desktop/*.go | grep -v _test` 无结果

- [ ] **Step 5: Commit**

```bash
git add desktop
git commit -m "refactor(desktop): 删掉环境、参数集旧页面，抽屉独占环境的编辑状态"
```

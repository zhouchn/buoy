# Buoy 桌面版 native UI 重写 Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 把 Buoy 桌面版从 React/webview 重写为 MyGo native UI，并引入「参数集」这个第三维度，使测试人员挑一个参数集点一次就能拿到用例 × 目标 × 参数集的完整结论。

**Architecture:** `core` 增加参数集维度（`core/paramset` 新包 + `engine` 的 `RunOptions`/`Event`/`CaseRun` 扩维），CLI 一并获得该概念。桌面层改为 MyGo `ui` 包的 immediate-mode 视图：一个 `app` 结构体持有全部状态，`view(c *ui.Context)` 每帧从状态重建界面。原 IPC 边界（`mygo.Bind` + 生成的 TS 客户端）整体消失，`desktop/api.go` 的领域逻辑退回成进程内普通 Go 调用。

**Tech Stack:** Go 1.x，`github.com/egoist/mygo` v0.7.3 的 `ui` 包（纯 Go、无 cgo、GPU 绘制），`ui.NewTester` 做无窗口测试。无前端工具链。

**Spec:** `docs/superpowers/specs/2026-11-05-buoy-desktop-ui-design.md`

## Global Constraints

- `core` 必须保持 Linux 可编译，不得引入 macOS-only 依赖。
- 纯 Go，无 cgo。
- 凭证：YAML 只写别名，macOS 上落 Keychain（`creds.Chain` / `creds.KeychainStore`，服务名 `com.buoy.desktop`）。
- 规模前提：十几个目标以内，不做连接池、限流、分批。
- 反目标：`QoS`、`retain`、`correlation-data` 这类词只允许出现在「用例」项里，不得出现在「巡检结果」「历史报告」「参数集」三项的任何界面文案中。
- 受保护目标的解锁**不持久化**，每轮重置。
- 泳道未知状态不得涂成通过色。

## Review Focus

规格隐含、但各任务测试不必然覆盖的五类输入，按「最可能咬到人」排序。每条已指派给拥有该代码的任务，并在那个任务里补了测试：

1. **参数集缺某条用例的必填参数** —— 那一格阻塞灰 + 原因，整轮其余格照常跑完。（Task 3）
2. **运行中点取消** —— 巡检会悬在黑洞主机上远超连接超时；取消必须在仍有目标在拨号时生效，且已完成的格保留。（Task 7）
3. **工作区里有坏掉的 YAML** —— 界面照常打开，坏文件名出现在警告里，其余用例可跑。（Task 5）
4. **受保护目标未解锁** —— 该格阻塞灰、无业务步骤，但连接段仍画得出来且可点开看原因。（Task 9）
5. **`core` 日后新增 Status 值** —— 矩阵格与泳道段都涂中性色，绝不涂成通过色。（Task 6）

---

## File Structure

**新建**
- `core/paramset/paramset.go` —— 参数集的数据模型与加载
- `desktop/app.go` —— 应用状态与根视图
- `desktop/shell.go` —— 侧栏骨架、工作区引导屏与切换
- `desktop/matrix.go` —— 巡检结果：矩阵视图
- `desktop/runner.go` —— 运行编排：事件 → 界面模型
- `desktop/lane.go` —— 下钻泳道
- `desktop/detail.go` —— 失败详情面板
- `desktop/targets.go` —— 「目标」项
- `desktop/paramsets.go` —— 「参数集」项
- `desktop/caseedit.go` —— 「用例」项（Split：YAML 侧 + 表单侧）
- `desktop/history.go` —— 历史报告

**修改**
- `core/engine/run.go`、`core/engine/event.go`、`core/engine/result.go`、`core/engine/runner.go` —— 扩参数集维度
- `cli/run.go` —— 暴露参数集
- `desktop/main.go` —— 换成 native window
- `desktop/api.go` —— 删 IPC 转译，保留领域逻辑
- `desktop/workspace.go` —— 加载参数集

**删除**（Task 16）
- `desktop/src/`、`desktop/index.html`、`desktop/vite.config.ts`、`desktop/tsconfig.json`、`desktop/package.json` 的前端依赖、`desktop/node_modules/`、`desktop/dist/`

---

### Task 1: native 外壳与侧栏骨架

规格 §10 要求先探路：`ui` 包在本项目从未跑过，本任务同时是探路与骨架交付。

**Files:**
- Create: `desktop/app.go`, `desktop/shell.go`
- Modify: `desktop/main.go`
- Test: `desktop/shell_test.go`

**Interfaces:**
- Produces: `type app struct` 持有全部界面状态；`func (a *app) view(c *ui.Context)` 根视图；`a.section string` 当前侧栏项，取值 `"connect" | "results" | "history" | "cases" | "targets" | "paramsets"`。

- [ ] **Step 1: 写失败测试** `desktop/shell_test.go`

```go
func TestSidebarSwitchesSection(t *testing.T) {
	a := &app{ws: testWorkspace(t), section: "results"}
	tt := ui.NewTester(a.view, 960, 640)
	if err := tt.Click("参数集"); err != nil { t.Fatal(err) }
	if a.section != "paramsets" { t.Errorf("section %q, want paramsets", a.section) }
}

func TestConnectSectionIsNotImplemented(t *testing.T) {
	a := &app{ws: testWorkspace(t), section: "connect"}
	tt := ui.NewTester(a.view, 960, 640)
	if !tt.HasText("尚未实现") { t.Errorf("texts %q", tt.Texts()) }
}
```

- [ ] **Step 2: 跑测试确认失败** —— `go test ./desktop -run TestSidebar -v`，预期 FAIL（`app` 未定义）

- [ ] **Step 3: 实现 `app` 与 `view`**

`desktop/app.go` 定义 `app` 结构体（本任务只需 `ws *Workspace`、`section string`）。
`desktop/shell.go` 的 `func (a *app) view(c *ui.Context)` 用 `ui.Row(c)` 放 `ui.Sidebar(c, &a.section, fn).Width(200)` 和主区；侧栏六项用 `ui.SidebarSection` + `ui.SidebarItem(c, id, nil, label)`，id 即上面的六个取值，label 依次为「连接 / 巡检结果 / 历史报告 / 用例 / 目标 / 参数集」。主区按 `a.section` 分派，本任务里除 `results` 外一律渲染 `ui.Text(c, "尚未实现")`。

- [ ] **Step 4: 跑测试确认通过** —— `go test ./desktop -run TestSidebar -v` 与 `-run TestConnect`，预期 PASS

- [ ] **Step 5: `desktop/main.go` 换成 native window**

去掉 `mygo.Bind`，`mygo.NewWindow` 的 `URL: "/"` 换成 `Content: ui.View(a.view)`，保留 `Title`、`Width: 960`、`Height: 640`、`MinWidth`、`MinHeight`、`StateKey: "main"`。手动 `go run ./desktop` 确认窗口打开、六项可点。

- [ ] **Step 6: 提交**

```bash
git add desktop/app.go desktop/shell.go desktop/shell_test.go desktop/main.go
git commit -m "feat(desktop): native 外壳与侧栏骨架"
```

---

### Task 2: 参数集数据模型

**Files:**
- Create: `core/paramset/paramset.go`
- Test: `core/paramset/paramset_test.go`

**Interfaces:**
- Produces:
  - `type Set struct { ID, Name string; Values map[string]string; Cases map[string]map[string]string }`
  - `func (s Set) For(caseID string) map[string]string` —— 合并全局 `Values` 与 `Cases[caseID]`，后者覆盖前者；返回新 map，不改 `s`
  - `func Load(dir string) ([]Set, []string, error)` —— 读 `dir/paramsets.yaml`，返回参数集、警告、致命错误；文件不存在返回空切片且无错误

YAML 形状：

```yaml
param_sets:
  - id: sn123
    name: 设备 SN123 · 固件 2.1
    values: {sn: SN123, fw: "2.1"}
    cases:
      ota: {bundle: ota-2.1.bin}
```

- [ ] **Step 1: 写失败测试** `core/paramset/paramset_test.go`

```go
func TestForMergesCaseOverrideOverGlobal(t *testing.T) {
	s := Set{Values: map[string]string{"sn": "SN123", "fw": "2.1"},
		Cases: map[string]map[string]string{"ota": {"fw": "9.9"}}}
	got := s.For("ota")
	if got["sn"] != "SN123" || got["fw"] != "9.9" { t.Errorf("got %v", got) }
	if s.Values["fw"] != "2.1" { t.Error("For 改写了 Values") }
}

func TestForUnknownCaseReturnsGlobalsOnly(t *testing.T)   // got["sn"]=="SN123"，长度 1
func TestLoadMissingFileIsNotAnError(t *testing.T)        // 空目录 → 零个 Set，err == nil
func TestLoadBadYAMLReturnsWarningNotError(t *testing.T)  // 坏文件 → warnings 含文件名，err == nil
```

- [ ] **Step 2: 跑测试确认失败** —— `go test ./core/paramset -v`，预期 FAIL

- [ ] **Step 3: 实现** —— `Load` 用 `gopkg.in/yaml.v3`，与 `desktop/workspace.go:loadSuites` 同样的「坏文件进 warnings、不中断」策略。

- [ ] **Step 4: 跑测试确认通过** —— `go test ./core/paramset -v`，预期 PASS

- [ ] **Step 5: 提交** —— `git commit -m "feat(core): 参数集数据模型"`

---

### Task 3: engine 扩参数集维度

本任务改的是现有接口本身，不是在旁边加一层。

**Files:**
- Modify: `core/engine/run.go:18-51`（`RunOptions`、`RunReport`）、`core/engine/event.go:47`（`Event`）、`core/engine/result.go:87`（`CaseRun`）、`core/engine/runner.go:207`
- Test: `core/engine/paramset_test.go`

**Interfaces:**
- Consumes: Task 2 的 `paramset.Set`、`Set.For(caseID)`
- Produces:
  - `RunOptions.ParamSets []paramset.Set` 取代 `RunOptions.Inputs`。空切片 = 一个匿名空参数集（`ID: ""`），使不认识参数集的调用方行为不变。
  - `Event.ParamSetID string`、`CaseRun.ParamSetID string`
  - `Run` 的循环变成 目标 × 用例 × 参数集；并发粒度不变（仍是每目标一个 goroutine，目标内串行）

**Blocked 的含义扩大**：原本只表示「受保护未解锁」，现在还表示「缺必填参数」。两者都由 `CaseRun.Note` 说明原因。`summarize` 不变。

- [ ] **Step 1: 写失败测试** `core/engine/paramset_test.go`

```go
func TestRunProducesOneCaseRunPerParamSet(t *testing.T)
// 2 参数集 × 1 用例 × 1 目标 → len(rep.Cases)==2，ParamSetID 互不相同

func TestEventsCarryParamSetID(t *testing.T)
// 收集 OnEvent，每条 CaseFinished 的 ParamSetID 非空且与其 CaseRun 一致

func TestMissingRequiredInputBlocksOnlyThatCell(t *testing.T)
// 参数集 A 给了 sn、参数集 B 没给（该用例 sn 为 required）
// → B 那格 Status==Blocked、Note 含 "sn"；A 那格 Status==Pass
// → rep.Summary.Total==2，整轮没有因为 B 而中止

func TestEmptyParamSetsBehavesAsSingleAnonymousSet(t *testing.T)
// RunOptions.ParamSets 为 nil → 结果与扩维前一致，ParamSetID==""
```

- [ ] **Step 2: 跑测试确认失败** —— `go test ./core/engine -run ParamSet -v`，预期编译失败

- [ ] **Step 3: 实现**

`runner.go:207` 的 `c.ResolveInputs(inputs)` 改为接收该参数集的 `set.For(c.ID)`；解析失败不再走 `connError`（那会记成 Error），改为返回一个 `Status: Blocked` 的 `CaseRun`，`Note` 用现有 `msgInputResolve` 文案。`run.go` 的 `blockedRun` 增加 `note string` 参数，供两种阻塞共用。

- [ ] **Step 4: 跑全部 core 测试** —— `go test ./core/...`，预期 PASS（既有测试若因 `RunOptions.Inputs` 消失而编译失败，一并改为 `ParamSets`）

- [ ] **Step 5: 提交** —— `git commit -m "feat(core): engine 扩参数集维度，缺参数记为阻塞"`

---

### Task 3b: core/report 的格子键扩到三元组

**插入任务**（执行期裁决，不在原计划里）。Task 3 把结果变成三维后，`core/report` 仍按
二维定位格子，于是：`findCase` 按 `(targetID, caseID)` 取**第一条**匹配 —— N 个参数集下
取到错的格；`Attribute` 的 `groupKey{caseID, stepIndex, stepName}` 跨目标分组时把不同
参数集的结果混进同一组 —— 同一个目标会在一组里同时以「通过」和「失败」出现，产出一条
根本不存在的跨环境差异。这正是规格点名的差异化能力（「同一时刻其他环境」），必须先于
Task 4（CLI 多参数集输出）和 Task 10（详情面板复制 Markdown）修对。

**Files:**
- Modify: `core/report/markdown.go:40-46`（`Selection`）、`:160`（`findCase`）、`core/report/attribute.go:60-66`（`groupKey`）、`:111`（`Attribute`）、`core/report/json.go:26`（`jsonCaseRun`）
- Test: `core/report/paramset_test.go`

**Interfaces:**
- Consumes: Task 3 的 `engine.CaseRun.ParamSetID`
- Produces:
  - `Selection` 增加 `ParamSetID string`
  - `findCase(rep, targetID, caseID, paramSetID string) *engine.CaseRun`
  - `groupKey` 增加 `paramSetID string`
  - `jsonCaseRun` 增加 `ParamSetID`（Task 15 要靠它从存档重建三维矩阵）

**归因的语义**：差异是「同一参数集下，一些目标通过而另一些失败」。跨参数集的差别不是
环境差异，是参数差异，不归 `Attribute` 管。连接层聚合键同样加上参数集（`(targetID,
paramSetID)`）：原有的「一个连不上的目标跑 N 条用例只报一条结论」的去重理由在一个
参数集内部照样成立。

- [ ] **Step 1: 写失败测试** `core/report/paramset_test.go`

```go
func TestFindCaseDistinguishesParamSets(t *testing.T)
// 同一 (target, case) 两个参数集，一个 Pass 一个 Fail
// → Markdown(sel{ParamSetID: "b"}) 渲染的是 b 那一格的失败，不是 a 的

func TestAttributeDoesNotTreatParamSetsAsTargetDivergence(t *testing.T)
// 两个目标 × 两个参数集，参数集 a 下全通过、参数集 b 下全失败
// → 零条 Divergence（全失败不是差异），且绝不出现「同一目标既通过又失败」

func TestAttributeFindsDivergenceWithinOneParamSet(t *testing.T)
// 参数集 b 下只有欧洲失败 → 一条 Divergence，失败方只有欧洲

func TestJSONCaseRunCarriesParamSetID(t *testing.T)
```

- [ ] **Step 2: 跑测试确认失败** —— `go test ./core/report -run ParamSet -v`，预期编译失败

- [ ] **Step 3: 实现**

- [ ] **Step 4: 跑全部测试** —— `go test ./...`，预期 PASS（既有 report 测试若因 `findCase` 签名变化而编译失败，一并改；`desktop/api.go` 构造 `Selection` 的地方补 `ParamSetID`，本轮传空串即可，Task 10 才给它真值）

- [ ] **Step 5: 提交** —— `git commit -m "fix(core): report 的格子键扩到 (目标,用例,参数集) 三元组"`

---

### Task 4: CLI 暴露参数集

**Files:**
- Modify: `cli/run.go:165`
- Test: `cli/run_test.go`

**Interfaces:**
- Consumes: Task 2 的 `paramset.Load`，Task 3 的 `RunOptions.ParamSets`
- Produces: `--param-set <id>` 旗标，可重复；不给则用工作区里全部参数集；`--input k=v` 保留，作用是**在所选参数集之上再覆盖**（CI 里临时改一个值）

- [ ] **Step 1: 写失败测试** —— `TestRunWithParamSetFlagSelectsOnlyThatSet`、`TestRunWithoutParamSetFlagUsesAll`、`TestInputFlagOverridesParamSetValue`

- [ ] **Step 2: 跑测试确认失败** —— `go test ./cli -run ParamSet -v`

- [ ] **Step 3: 实现**

- [ ] **Step 4: 跑测试确认通过** —— `go test ./cli/...`

- [ ] **Step 5: 提交** —— `git commit -m "feat(cli): --param-set"`

---

### Task 5: 工作区引导屏与切换

**Files:**
- Modify: `desktop/shell.go`, `desktop/workspace.go`
- Test: `desktop/workspace_ui_test.go`

**Interfaces:**
- Consumes: `OpenWorkspace(dir) (*Workspace, []string, error)`、`API.PickWorkspace()`、`API.Recent()`
- Produces: `Workspace.ParamSets []paramset.Set`；`a.ws == nil` 时 `view` 渲染引导屏而非侧栏

- [ ] **Step 1: 写失败测试**

```go
func TestNoWorkspaceShowsGuideWithoutSidebar(t *testing.T)
// a.ws == nil → HasText("打开工作区")，且 Find("巡检结果") 不存在

func TestBadSuiteYAMLStillOpensWorkspaceAndShowsWarning(t *testing.T)
// 工作区里放一个坏 suite → ws != nil，界面上出现该文件名，其余用例仍列出
// （Review Focus 第 3 条）

func TestSwitchingWorkspaceReloadsParamSets(t *testing.T)
// 切到另一个工作区 → a.ws.ParamSets 是新工作区的，不含旧的
```

（「切换工作区清空结果」的断言在 Task 7，那里才有结果模型。）

- [ ] **Step 2: 跑测试确认失败** —— `go test ./desktop -run Workspace -v`

- [ ] **Step 3: 实现** —— `OpenWorkspace` 顺带调 `paramset.Load`，坏文件并入现有 warnings 切片。引导屏用 `ui.Column(c).Fill().Center()`，一个 `ui.PrimaryButton(c, "打开工作区…")` 加最近打开列表。有工作区时工作区名显示在侧栏顶部，点击触发 `PickWorkspace`。

- [ ] **Step 4: 跑测试确认通过**

- [ ] **Step 5: 提交** —— `git commit -m "feat(desktop): 工作区引导屏与切换"`

---

### Task 6: 巡检结果矩阵

**Files:**
- Create: `desktop/matrix.go`
- Test: `desktop/matrix_test.go`

**Interfaces:**
- Produces:
  - `type cellKey struct { CaseID, ParamSetID, TargetID string }`
  - `type matrixModel struct { Rows []matrixRow; Targets []config.Target }`
  - `type matrixRow struct { CaseID, ParamSetID, Label string; Cells map[string]engine.Status }`
  - `func buildMatrix(ws *Workspace, runs []engine.CaseRun) matrixModel`
  - `func statusColor(t ui.Theme, s engine.Status) ui.Color` —— 已知状态各有其色；**未知状态返回中性色**
  - `func (a *app) matrixView(c *ui.Context)`
  - `a.matrixState ui.ListState` —— 表格的持久状态（选中行、列宽、排序）
  - `func (a *app) summaryBar(c *ui.Context)` —— 矩阵上方的摘要条：目标数 · 通过 / 失败 / 超时 / 错误 / 阻塞，数据取自 `engine.Summary`（规格 §7.7）

列用 `ui.Table(c, &a.matrixState, columns, len(rows), cell)`，第 0 列是行头「用例 · 参数集」，其余每目标一列，`TableColumn.Title` 用 `targetDisplay`，区域相同的列相邻。

- [ ] **Step 1: 写失败测试**

```go
func TestBuildMatrixRowsAreCasesTimesParamSets(t *testing.T)
// 3 用例 × 2 参数集 → 6 行，顺序稳定（用例外层、参数集内层）

func TestUnknownStatusGetsNeutralColorNotPass(t *testing.T)
// statusColor(theme, engine.Status("future")) != statusColor(theme, engine.Pass)
// （Review Focus 第 5 条）

func TestMatrixShowsBlockedReasonOnHoverText(t *testing.T)
// 阻塞格的无障碍文本含 Note 内容

func TestMatrixVocabularyHasNoProtocolJargon(t *testing.T)
// tt.Texts() 里不含 "QoS" / "retain" / "correlation"（Global Constraints）

func TestSummaryBarCountsMatchSummary(t *testing.T)
// 喂一份含各种状态的 runs → 摘要条文本里的数字与 engine.summarize 的结果一致
```

- [ ] **Step 2: 跑测试确认失败** —— `go test ./desktop -run Matrix -v`

- [ ] **Step 3: 实现**

- [ ] **Step 4: 跑测试确认通过**

- [ ] **Step 5: 提交** —— `git commit -m "feat(desktop): 巡检结果矩阵"`

---

### Task 7: 运行编排与逐格点亮

**Files:**
- Create: `desktop/runner.go`
- Modify: `desktop/api.go`（复用 `Run`/`Cancel` 的领域逻辑，去掉 IPC 形态）
- Test: `desktop/runner_test.go`

**Interfaces:**
- Consumes: Task 3 的 `engine.RunOptions.ParamSets`、`Event.ParamSetID`
- Produces:
  - `func (a *app) startRun()` —— 后台 goroutine 跑 `Runner.Run`，`OnEvent` 回调里更新 `a.cells` 并调 `ui.Services.Invalidate` 请求重绘
  - `func (a *app) cancelRun()`
  - `a.cells map[cellKey]cellState`，`cellState{Status engine.Status; Run *engine.CaseRun}`
  - `a.running bool`

事件回调由引擎持锁串行调用，因此回调里只更新模型、不做 I/O（见 `core/engine/event.go:63` 的注释）。

- [ ] **Step 1: 写失败测试**

```go
func TestCellsLightUpOnCaseFinished(t *testing.T)
// 喂一串事件 → 对应 cellKey 的 Status 变成事件里的值，未收到事件的格仍是零值

func TestCancelMidRunKeepsFinishedCells(t *testing.T)
// 启动 → 投喂两格完成 → cancelRun → a.running==false，那两格仍在，其余格未被填成通过
// （Review Focus 第 2 条）

func TestRunButtonBecomesCancelWhileRunning(t *testing.T)
// a.running==true → HasText("取消")，且不再有可点的"跑一轮"

func TestSwitchingWorkspaceClearsCells(t *testing.T)
// 先塞一份结果 → 切换工作区 → a.cells 为空、a.selectedCell 为零值
```

- [ ] **Step 2: 跑测试确认失败** —— `go test ./desktop -run Run -v`

- [ ] **Step 3: 实现** —— 沿用 `api.go` 现有的 `isCurrentRun(id)` 代次机制丢弃过期事件；取消用 `context.CancelFunc`。

- [ ] **Step 4: 跑测试确认通过**

- [ ] **Step 5: 提交** —— `git commit -m "feat(desktop): 运行编排与逐格点亮"`

---

### Task 8: 工具栏：参数集多选与跑一轮

**Files:**
- Modify: `desktop/shell.go`
- Test: `desktop/toolbar_test.go`

**Interfaces:**
- Produces: `a.selectedSets map[string]bool`（默认全选）；工具栏固定渲染，不随 `a.section` 变化

范围按规格 §7.3：**全部用例 × 全部目标**，不读任何运行范围配置。

- [ ] **Step 1: 写失败测试** —— `TestAllParamSetsSelectedByDefault`、`TestToolbarVisibleInEverySection`、`TestRunUsesAllCasesAndAllTargets`（断言传给 `RunOptions` 的 `TargetIDs` 为空切片 = 全部）

- [ ] **Step 2: 跑测试确认失败**

- [ ] **Step 3: 实现**

- [ ] **Step 4: 跑测试确认通过**

- [ ] **Step 5: 提交** —— `git commit -m "feat(desktop): 工具栏参数集多选与跑一轮"`

---

### Task 9: 下钻泳道

**Files:**
- Create: `desktop/lane.go`
- Test: `desktop/lane_test.go`

**Interfaces:**
- Consumes: Task 6 的 `cellKey`、`statusColor`
- Produces:
  - `type segment struct { StepIndex int; Width float32; Status engine.Status; Label string }`
  - `func layout(run engine.CaseRun, axis time.Duration, pxPerMs float32) []segment`
  - `func (a *app) laneView(c *ui.Context, k cellKey)`

段用 `ui.Box(c).Width(w).Background(statusColor(...)).Rounded(3)` 画，段内 `ui.Text` 显示步骤名（宽度不足则省略，无障碍文本仍带全名）。连接段 `StepIndex == -1`，**永远产出**。

- [ ] **Step 1: 写失败测试**

```go
func TestConnectionSegmentAlwaysPresent(t *testing.T)
// 一个 Steps 为空、Connection.Status==Error 的 CaseRun → len(segs)==1 且 segs[0].StepIndex==-1

func TestBlockedTargetStillHasClickableConnectionSegment(t *testing.T)
// Status==Blocked 的 CaseRun → 连接段铺满整条轴（它从未拨号，不按 Elapsed 画）
// （Review Focus 第 4 条）

func TestSegmentKeepsStepNameWhenColorIsStatus(t *testing.T)
// 全通过的 CaseRun → 每段 Label 是其步骤名，互不相同
```

- [ ] **Step 2: 跑测试确认失败** —— `go test ./desktop -run Lane -v`

- [ ] **Step 3: 实现** —— 移植 `desktop/src/lanes.ts` 的布局结论（连接段的两种来源、被阻塞目标不按 Elapsed 画），但不移植其渲染方式。

- [ ] **Step 4: 跑测试确认通过**

- [ ] **Step 5: 提交** —— `git commit -m "feat(desktop): 下钻泳道"`

---

### Task 10: 失败详情面板

**Files:**
- Create: `desktop/detail.go`
- Test: `desktop/detail_test.go`

**Interfaces:**
- Consumes: `core/report` 的 Markdown 生成、`engine.StepRun`
- Produces: `func (a *app) detailView(c *ui.Context, k cellKey, stepIndex int)`

三栏：发出报文 / 收到报文 / 断言明细。JSON 视图里断言失败的字段高亮；可切 hex/text 原始字节视图；一个「复制为 Markdown」按钮走 `core/report` 既有实现，保留「同一时刻其他环境」那一行结论。

- [ ] **Step 1: 写失败测试** —— `TestFailedAssertionFieldIsHighlighted`、`TestUndecodablePayloadFallsBackToRawView`、`TestCopyMarkdownIncludesOtherEnvironmentsLine`

- [ ] **Step 2: 跑测试确认失败**

- [ ] **Step 3: 实现**

- [ ] **Step 4: 跑测试确认通过**

- [ ] **Step 5: 提交** —— `git commit -m "feat(desktop): 失败详情面板"`

---

### Task 10b: 把两处判断收回 core

**插入任务**（执行期裁决，不在原计划里）。Task 10 暴露了两处「桌面层在复制 core 本该拥有的判断」，
两处的后果都是**两份判断迟早分叉**，而且都会在 Task 15（历史报告）落地时变成可见的错误。

**其一：`engine.ConnResult` 不记录「是否发生过拨号尝试」。**
引擎只在真拨过号时才发 `Connected` 事件，Task 10 因此按格留存了事件里的 `ConnResult` 作为判别依据。
但那份留存**只由实时事件流填充**：Task 15 从磁盘重建泳道时它是空的，于是每一格都会被当成「从未拨号」
按整条轴画满——正是 Task 10 必修 2 修掉的那个错，换个入口又回来了。
根因是这个事实只存在于**事件的有无**里，没有落在数据上。

**其二：`core/report` 没有导出差异结论的查询入口。**
`matchDivergence` 是未导出的，`report` 只把结论编进 Markdown。Task 10 为了在面板上显示
「同一时刻其他环境」，在 `desktop` 里重写了一份同名判定，连那句文案也有了两份。
面板上写的和粘进缺陷单的是两条独立代码路径——分叉时用户看到的是两句话。

**Files:**
- Modify: `core/engine/result.go`（`ConnResult`）、`core/engine/runner.go`（拨号尝试的三条路径）、`core/report/json.go`（持久化新字段）、`core/report/markdown.go`（导出查询入口）
- Modify: `desktop/lane.go`、`desktop/detail.go`、`desktop/runner.go`（改用 core 的判断，删掉桌面侧的副本）
- Test: `core/engine/dialed_test.go`、`core/report/match_test.go`

**Interfaces:**
- Produces:
  - `ConnResult.Dialed bool` —— 是否真的发起过拨号尝试。与 `Connected`（是否成功）是两件事：
    拨号失败是 `Dialed==true, Connected==false`；受保护未解锁、协议预检失败、参数渲染失败、
    凭证解析失败都是 `Dialed==false`。引擎里设置它的位置，就是现在决定发不发 `Connected` 事件的位置。
  - `func Match(divs []Divergence, sel Selection) *Divergence` —— 导出既有的 `matchDivergence`
  - `func CrossTargetLine(d *Divergence) string` —— 导出「同一时刻其他环境」那一行的渲染，
    供面板与 Markdown 共用（**文案只许有一份**，理由同 `TargetDisplay`）
- Consumes: 无

- [ ] **Step 1: 写失败测试**

```go
// core/engine/dialed_test.go
func TestDialFailureIsDialedButNotConnected(t *testing.T)
// 连不上的 broker → Dialed==true, Connected==false, Elapsed 非零

func TestBlockedTargetIsNotDialed(t *testing.T)
// 受保护未解锁 → Dialed==false

func TestPreDialFailureIsNotDialed(t *testing.T)
// 缺必填参数（Blocked）与协议预检失败 → Dialed==false

func TestDialedSurvivesJSONRoundTrip(t *testing.T)   // core/report
// 写出再读回，Dialed 保持；字段无 omitempty（与 param_set_id 同一裁决）

// core/report/match_test.go
func TestMatchFindsDivergenceForSelection(t *testing.T)
func TestMatchRespectsParamSetID(t *testing.T)
func TestCrossTargetLineIsIdenticalInPanelAndMarkdown(t *testing.T)
// 同一个 Divergence，CrossTargetLine 的输出与 Markdown 里那一行逐字相同
```

- [ ] **Step 2: 跑测试确认失败** —— `go test ./core/... -run 'Dialed|Match|CrossTarget' -v`，预期编译失败

- [ ] **Step 3: 实现** —— `desktop` 侧随之删掉按格留存的 `ConnResult` 副本与重写的 `matchDivergence`，
  `layout()` 改用 `conn.Dialed`，保持纯函数

- [ ] **Step 4: 跑全部测试** —— `go test ./...` 与 `go test ./desktop/ -race`，预期 PASS

- [ ] **Step 5: 提交** —— `git commit -m "fix(core): ConnResult 记录拨号尝试，导出差异结论查询入口"`

---

### Task 11: 「目标」项

**Files:**
- Create: `desktop/targets.go`
- Test: `desktop/targets_test.go`

**Interfaces:**
- Consumes: `API.SetCredential`、`API.CheckCredential`
- Produces: `func (a *app) targetsView(c *ui.Context)`；`a.unlocked map[string]bool`

- [ ] **Step 1: 写失败测试**

```go
func TestProtectedTargetAppearsAsBlockedCellWithoutDialog(t *testing.T)
// 受保护且未解锁 → 跑一轮后该列全是 Blocked，期间没有任何确认弹窗

func TestUnlockDoesNotPersistAcrossRuns(t *testing.T)
// 解锁 → 跑一轮 → a.unlocked 为空（Global Constraints）

func TestSetCredentialRefreshesOnlyThatTarget(t *testing.T)
// 写凭证后 credReady 变 true，而 a.selectedSets / a.cells 未被清空
// （现有实现靠整个 API.Open 重载来刷新，不得移植）
```

- [ ] **Step 2: 跑测试确认失败** —— `go test ./desktop -run Target -v`

- [ ] **Step 3: 实现** —— 刷新凭证状态走 `CheckCredential(alias)`，不重载工作区。

- [ ] **Step 4: 跑测试确认通过**

- [ ] **Step 5: 提交** —— `git commit -m "feat(desktop): 目标项"`

---

### Task 12: 「参数集」项

**Files:**
- Create: `desktop/paramsets.go`
- Test: `desktop/paramsets_test.go`

**Interfaces:**
- Consumes: Task 2 的 `paramset.Set`
- Produces: `func (a *app) paramSetsView(c *ui.Context)`；`func saveParamSets(dir string, sets []paramset.Set) error`

左列 `ui.List` 列参数集，右侧编辑：名字、全局键值表、按用例覆盖表。

- [ ] **Step 1: 写失败测试** —— `TestEditingGlobalValuePersistsToFile`、`TestCaseOverrideShownSeparatelyFromGlobals`、`TestDeletingParamSetInUseKeepsItsPastReports`

- [ ] **Step 2: 跑测试确认失败**

- [ ] **Step 3: 实现**

- [ ] **Step 4: 跑测试确认通过**

- [ ] **Step 5: 提交** —— `git commit -m "feat(desktop): 参数集项"`

---

### Task 13: 「用例」项 —— YAML 侧

规格 §7.4.1：客户端延后后用例只能从空白写起，**YAML 侧先于表单侧**。

**Files:**
- Create: `desktop/caseedit.go`
- Test: `desktop/caseedit_test.go`

**Interfaces:**
- Produces:
  - `func (a *app) caseEditView(c *ui.Context)` —— `ui.Split(c, &a.editSplit, formSide, yamlSide)`，本任务 `formSide` 先渲染占位
  - `a.yamlText string`、`a.yamlErr string`
  - `func saveCaseYAML(path string, text string) error`

- [ ] **Step 1: 写失败测试**

```go
func TestInvalidYAMLShowsErrorAndDoesNotSave(t *testing.T)
func TestSavingFileWithCommentsWarnsBeforeFirstSave(t *testing.T)
// 带注释的文件首次保存前出现提示；规格 §7.5「不允许无声发生」
func TestSaveRewritesWholeFile(t *testing.T)
// 保存后注释确实没了——这是已接受的损失，用测试把它钉成有意行为
```

- [ ] **Step 2: 跑测试确认失败** —— `go test ./desktop -run CaseEdit -v`

- [ ] **Step 3: 实现** —— `ui.TextArea(c, &a.yamlText)`，解析用 `suite` 既有的加载与 `Validate`。

- [ ] **Step 4: 跑测试确认通过**

- [ ] **Step 5: 提交** —— `git commit -m "feat(desktop): 用例 YAML 编辑"`

---

### Task 14: 「用例」项 —— 表单侧与双向同步

**Files:**
- Modify: `desktop/caseedit.go`
- Test: `desktop/caseform_test.go`

**Interfaces:**
- Consumes: Task 13 的 `a.yamlText`、`a.yamlErr`
- Produces:
  - `func stepIsEditable(raw map[string]any) bool` —— 该步骤是否能被表单无损表达
  - 同步单位是**一条用例**，不是整个 suite 文件

- [ ] **Step 1: 写失败测试**

```go
func TestUnrecognizedStepRendersReadOnly(t *testing.T)
// 步骤里有表单没做界面的键 → 该步卡片只读，且其原始内容在保存后逐字不变

func TestFormEditUpdatesYamlText(t *testing.T)
func TestUnparsableYamlKeepsLastGoodFormAndFlagsDesync(t *testing.T)
// YAML 正在输入时表单不闪空、不报错，显示「与左侧文本不同步」
// （规格 §7.5 配套规则）

func TestSyncUnitIsOneCaseNotWholeFile(t *testing.T)
// 一个文件里两条用例，改其一，另一条的内容不受影响
```

- [ ] **Step 2: 跑测试确认失败** —— `go test ./desktop -run CaseForm -v`

- [ ] **Step 3: 实现** —— 先把步骤解成 `map[string]any` 判定可编辑性，再决定渲染表单卡片还是只读块。

- [ ] **Step 4: 跑测试确认通过**

- [ ] **Step 5: 提交** —— `git commit -m "feat(desktop): 用例表单与双向同步"`

---

### Task 15: 历史报告

**Files:**
- Create: `desktop/history.go`
- Test: `desktop/history_test.go`

**Interfaces:**
- Consumes: `engine.RunReport`、Task 6 的 `buildMatrix`
- Produces:
  - `func saveReport(dir string, rep engine.RunReport) error`
  - `func listReports(dir string) ([]reportMeta, error)` —— 按时间倒序
  - `func (a *app) historyView(c *ui.Context)`

打开一份历史报告后，主区渲染的就是 Task 6 的矩阵与 Task 9 的泳道，只是数据来自文件。不做两份报告的并排对比。

- [ ] **Step 1: 写失败测试** —— `TestReportsListedNewestFirst`、`TestOpeningReportRendersSameMatrixAsLiveRun`、`TestCorruptReportFileIsSkippedNotFatal`

- [ ] **Step 2: 跑测试确认失败**

- [ ] **Step 3: 实现** —— 存储格式复用 `core/report` 的 JSON。

- [ ] **Step 4: 跑测试确认通过**

- [ ] **Step 5: 提交** —— `git commit -m "feat(desktop): 历史报告"`

---

### Task 16: 删除 React 前端与 IPC 转译层

放在最后，因为前面每一步都可以拿旧界面对照行为。

**Files:**
- Delete: `desktop/src/`, `desktop/index.html`, `desktop/vite.config.ts`, `desktop/tsconfig.json`, `desktop/dist/`, `desktop/node_modules/`, `desktop/bun.lock`
- Modify: `desktop/package.json`（只留 mygo-cli 打包所需）、`desktop/mygo.config.ts`（去掉 `devUrl` / `devCommand` / `buildCommand` / `frontendDist` / `bindings`）、`desktop/api.go`

**api.go 的收尾**：`WorkspaceView` / `TargetView` / `CaseView` / `InputView` / `SuiteView` 这些为 JSON 序列化而生的扁平结构，凡是已被 native 视图直接用 `core` 类型取代的，一律删除。**不保留任何只为「曾经是 IPC」而存在的转译函数**（规格 §9.1）。

- [ ] **Step 1: 删除文件并改配置**

- [ ] **Step 2: 确认构建与测试全绿**

Run: `go build ./... && go test ./...`
Expected: PASS，且 `rg -n "mygo.Bind|events\.run" desktop/` 无结果

- [ ] **Step 3: 手动验证**

`go run ./desktop`：引导屏 → 打开工作区 → 跑一轮 → 矩阵点亮 → 点一格看泳道 → 复制 Markdown → 翻历史报告。

- [ ] **Step 4: 提交**

```bash
git add -A desktop
git commit -m "chore(desktop): 删除 React 前端与 IPC 转译层"
```

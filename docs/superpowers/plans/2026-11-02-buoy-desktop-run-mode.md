# Buoy 桌面运行模式(M3)实现计划

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 交付一个 QA 不需要理解 MQTT 就能用的桌面运行模式:勾选目标、填几个参数、点运行,实时看到泳道,失败处一键复制可贴进缺陷单的报告。

**Architecture:** `core` 增加一条执行事件流(事件直接携带引擎产出的 `StepRun`/`CaseRun` 实值,因此实时视图与最终报告在构造上不可能不一致),外加 Markdown 报告渲染与 macOS Keychain 凭证后端;`desktop` 是 MyGo 外壳,Go 侧只做工作区加载与事件转发,React 前端把事件流折叠成视图状态。

**Tech Stack:** Go 1.27.3+ · MyGo 0.7.3(web frontend 模式)· React 19 + TypeScript + Vite + Bun · Vitest · 无新增 Go 依赖

**Spec:** `docs/superpowers/specs/2026-10-29-buoy-design.md`

## Global Constraints

- Go module 为 `github.com/morn/buoy`,Go 1.27.3+
- **`core/` 与 `cli/` 必须保持 Linux 可编译、零 GUI 依赖**。每个改动 `core` 的任务,提交前必须通过 `GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build ./core/... ./cli/...`
- **全程无 cgo**(`CGO_ENABLED=0`)。Keychain 访问通过 `os/exec` 调 `/usr/bin/security`,不得引入 cgo 绑定
- **不新增 Go 依赖**,除非任务正文明确写出。前端依赖不受此限
- 所有面向用户的字符串为**中文**,且集中在各包顶部的 `msgXxx()` 函数里(沿用 `core/suite`、`core/engine` 既有写法),不散落在逻辑中
- **区域 / 环境的取值一个都不许预置**:没有内置候选值、没有默认配置、没有示例值进入产品代码。设计文档中的「中国 / 美国 / 欧洲」只是举例
- **MQTT 术语不得出现在运行模式界面上**:QoS、retain、clean session、correlation-data、response-topic、订阅、topic 一概不露面。QA 看到的只有「等待回应」
- 每个任务走 TDD:先写失败测试 → 运行确认它失败 → 实现 → 运行确认通过 → 提交
- 提交前 `gofmt -l .` 无输出、`go vet ./...` 干净

## Review Focus

1. **事件流与最终报告不一致** —— 实时泳道显示某步通过、最终报告显示失败(或反之)。这是本项目反目标「报绿但数据是错的」在 GUI 上开的新口子,也是整份计划最危险的一处
2. **`OnEvent` 的并发调用** —— 回调从每个目标各自的 goroutine 触发。若引擎不串行化,前端状态会被并发写坏、事件乱序到达,泳道画出不存在的时序
3. **运行中关闭窗口或取消** —— goroutine 泄漏,或往已关闭的窗口 `Emit` 导致崩溃
4. **空工作区** —— 用户第一次打开,目标和用例都是空的。界面不能崩,也不能只给一片空白;必须说清楚下一步做什么
5. **勾选了受保护目标但没解锁** —— 必须在点运行之前就讲明白,而不是跑完甩一堆 `blocked` 结果

---

# Phase A —— core 前置(任务 1–4)

### Task 1: 执行事件流

引擎目前阻塞到全部目标跑完才返回 `RunReport`。九个目标跑一轮可能三十秒以上,期间界面没有任何东西可画——而泳道的价值恰恰是**看着差异发生**。

**关键约束:事件携带引擎刚产出的实值,不另建一套摘要结构。** 实时视图与最终报告渲染的是同一批 `StepRun`/`CaseRun`,因此二者在构造上不可能不一致(Review Focus 1)。

**Files:**
- Create: `core/engine/event.go`
- Modify: `core/engine/run.go`(`RunOptions` 增字段;`Run` 中发射事件)
- Modify: `core/engine/runner.go`(`RunCase` 逐步发射)
- Test: `core/engine/event_test.go`

**Interfaces:**
- Consumes: `CaseRun`、`StepRun`、`ConnResult`(`core/engine/result.go`,不改)
- Produces:
  ```go
  type EventKind string
  const (
      TargetStarted EventKind = "target_started"
      Connected     EventKind = "connected"
      StepFinished  EventKind = "step_finished"
      CaseFinished  EventKind = "case_finished"
      TargetFinished EventKind = "target_finished"
  )
  type Event struct {
      Kind      EventKind
      TargetID  string
      CaseID    string
      StepIndex int          // 仅 StepFinished 有意义，从 0 起
      Step      *StepRun     // 仅 StepFinished
      Case      *CaseRun     // 仅 CaseFinished
      Conn      *ConnResult  // 仅 Connected
  }
  ```
  `RunOptions` 增加 `OnEvent func(Event)`(nil 表示不发射)。

- [ ] **Step 1: 写失败测试**

`core/engine/event_test.go`,用 `core/mqttx/testbroker` 起两个目标各跑一条两步用例:

```go
func TestEventStreamFoldsToSameReport(t *testing.T) {
    // 收集事件（加锁），跑完后把 CaseFinished 事件里的 *CaseRun 取出，
    // 与 report.Cases 按 (TargetID, CaseID) 配对
    // 断言：数量相等，且每一对 reflect.DeepEqual 为 true
}

func TestEventOrderPerTarget(t *testing.T) {
    // 断言：同一 TargetID 内，事件顺序严格为
    // TargetStarted → Connected → StepFinished(0) → StepFinished(1) → CaseFinished → TargetFinished
    // 不同 Target 之间可交错
}

func TestOnEventNilDoesNotPanic(t *testing.T) {
    // RunOptions.OnEvent 为 nil 时 Run 正常返回
}

func TestOnEventCalledSerially(t *testing.T) {
    // 回调内用一个非原子的 int 自增 10000 次再自减回来，
    // 并用一个 bool 标记“进入时发现上一个还没退出”；
    // 跑多目标多用例后断言该标记为 false
}

func TestBlockedTargetStillEmitsCaseFinished(t *testing.T) {
    // 受保护且未解锁的目标：仍发 TargetStarted / CaseFinished / TargetFinished，
    // 不发 Connected（没有拨号），CaseFinished 里的 Status 为 Blocked
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./core/engine/ -run 'TestEvent|TestOnEvent|TestBlocked' -v`
Expected: 编译失败,`undefined: EventKind`

- [ ] **Step 3: 实现**

`core/engine/event.go` 定义上述类型,外加一个包内的串行化发射器:

```go
type emitter struct {
    mu sync.Mutex
    fn func(Event)
}
func (e *emitter) emit(ev Event)   // fn 为 nil 时直接返回；否则持锁调用
```

`Run` 在创建 goroutine 前构造一个 `*emitter`,传给每个目标的循环;`RunCase` 增加一个 `*emitter` 参数(未导出,`RunCase` 的公开签名不变——改为 `RunCase` 内部委托给一个带 emitter 的未导出方法)。

**持锁调用回调是有意的**:规模前提是十几个目标(设计文档 §5.6),锁争用可忽略,而换来的是「前端不需要自己加锁」这个对整个桌面层成立的保证。

- [ ] **Step 4: 运行测试确认通过**

Run: `go test -count=1 ./core/engine/`
Expected: PASS

- [ ] **Step 5: 确认 Linux 可编译并提交**

```bash
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build ./core/... ./cli/...
gofmt -l . && go vet ./...
git add core/engine/
git commit -m "feat(engine): 执行事件流，事件携带引擎实值"
```

---

### Task 2: 取消语义

桌面上「运行中」必须能停。`Run` 已经收 `ctx`,但**没有测试证明一次正在等待响应的步骤会被及时中断**——如果 `ctx` 取消只在步骤之间生效,用户点停之后还要等满一个超时窗口。

**Files:**
- Modify: `core/engine/runner.go`(若查出等待路径不响应 ctx)
- Modify: `core/verify/mqtt.go`(同上)
- Test: `core/engine/cancel_test.go`

**Interfaces:**
- Consumes: Task 1 的 `RunOptions.OnEvent`
- Produces: 无新导出符号。本任务交付的是**被测试钉死的行为**

- [ ] **Step 1: 写失败测试**

```go
func TestCancelDuringWaitReturnsPromptly(t *testing.T) {
    // 用例含一个 timeoutMs: 10000 的等待步骤，broker 永不回应
    // 起 goroutine 在 200ms 后 cancel
    // 断言：Run 在 2s 内返回（远小于 10s 超时）
}

func TestCancelledStepIsNotReportedAsPass(t *testing.T) {
    // 同上，断言该步骤的 Status 不是 Pass
    // ——取消必须留下痕迹，不能让一次被打断的运行看起来是通过的
}

func TestCancelEmitsTargetFinished(t *testing.T) {
    // 断言：每个已 TargetStarted 的目标，最终都有对应的 TargetFinished
    // ——否则前端的泳道会永远停在“运行中”
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./core/engine/ -run TestCancel -v -timeout 60s`
Expected: `TestCancelDuringWaitReturnsPromptly` 超时失败(或耗时 ~10s)

- [ ] **Step 3: 实现**

沿等待路径把 `ctx` 传下去,在 `select` 中与超时 timer、消息 channel 并列。取消时步骤状态取 `Error`,`Error` 文案走新增的 `msgCancelled(caseID, stepName string) string`。

- [ ] **Step 4: 运行测试确认通过**

Run: `go test -count=1 ./core/engine/ ./core/verify/ -timeout 120s`
Expected: PASS

- [ ] **Step 5: 提交**

```bash
git add core/ && git commit -m "feat(engine): 等待中的步骤响应 ctx 取消"
```

---

### Task 3: 可粘贴的 Markdown 失败报告

设计文档 §5.7 要求一键复制成可直接贴进缺陷单的文本,**最后一行「同一时刻其他环境是好的」是整个工具差异化最浓缩的体现**。归因数据已由 `report.Attribute` 算出,本任务只做渲染。

放在 `core/report` 而不是 `desktop`,因为 CLI 也该能输出它。

**Files:**
- Create: `core/report/markdown.go`
- Test: `core/report/markdown_test.go`

**Interfaces:**
- Consumes: `engine.RunReport`、`report.Divergence`、`report.Attribute`
- Produces:
  ```go
  // Markdown 渲染单个失败的可粘贴报告。
  // sel 指定要渲染哪一个失败；找不到时返回 ("", false)。
  type Selection struct {
      TargetID  string
      CaseID    string
      StepIndex int // -1 表示连接层失败
  }
  func Markdown(rep engine.RunReport, div []Divergence, sel Selection) (string, bool)
  ```

- [ ] **Step 1: 写失败测试**

表驱动,构造 `RunReport` 字面量(不起 broker)。必须覆盖:

```go
func TestMarkdownBusinessFailure(t *testing.T)
// 含环境（由 TargetLabels 渲染，不是 TargetID）、用例/步骤、发出与收到报文、
// 断言失败明细、以及归因行

func TestMarkdownIncludesDivergenceLine(t *testing.T)
// 一个目标失败、两个通过 → 输出含「仅 … 不一致」

func TestMarkdownOmitsDivergenceWhenAllFailed(t *testing.T)
// 全部目标都失败 → 不输出归因行（没有“其他环境正常”这回事，硬写就是误导）

func TestMarkdownConnectionFailure(t *testing.T)
// StepIndex = -1：渲染连接层失败，不得出现步骤/报文段落

func TestMarkdownNoReceivedMessage(t *testing.T)
// 超时未收到响应 → “收到”一栏写明未收到，而不是空白或 nil

func TestMarkdownSelectionNotFound(t *testing.T)
// 返回 ("", false)

func TestMarkdownLabelsFallBackToTargetID(t *testing.T)
// TargetLabels 为空时退回 TargetID，不输出空的「环境:」
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./core/report/ -run TestMarkdown -v`
Expected: 编译失败,`undefined: Markdown`

- [ ] **Step 3: 实现 `Markdown(rep, div, sel) (string, bool)`**

输出形状照抄设计文档 §5.7 的样例。所有固定文案(「环境」「用例」「发出」「收到」「断言失败」「同一时刻其他环境」)走 `msgXxx()` 函数。

- [ ] **Step 4: 运行测试确认通过**

Run: `go test -count=1 ./core/report/`
Expected: PASS

- [ ] **Step 5: 提交**

```bash
git add core/report/ && git commit -m "feat(report): 可粘贴的 Markdown 失败报告"
```

---

### Task 4: macOS Keychain 凭证后端

设计文档 §5.1 把 Keychain 列为桌面默认后端,但 `core/creds` 至今只有环境变量与文件两种。**没有它,运行模式是一个点了没反应的按钮。**

**约束:不得破坏 `core` 的 Linux 可编译性,且不得引入 cgo。** 实现走 `os/exec` 调用 `/usr/bin/security`。

**Files:**
- Create: `core/creds/keychain_darwin.go`
- Create: `core/creds/keychain_other.go`
- Test: `core/creds/keychain_darwin_test.go`

**Interfaces:**
- Consumes: `creds.Store` 接口、`creds.Credential`、`creds.NotFoundError`(`core/creds/store.go`,不改)
- Produces:
  ```go
  // NewKeychainStore 返回读写 macOS 登录钥匙串的 Store。
  // service 是钥匙串条目的服务名，别名作为账户名。
  // 非 darwin 平台返回一个所有操作都报“当前平台不支持”的 Store。
  func NewKeychainStore(service string) Store

  // Keychain 后端额外提供写入能力，供桌面端保存用户填写的凭证。
  type Writer interface {
      Set(alias string, c Credential) error
      Delete(alias string) error
  }
  ```

- [ ] **Step 1: 写失败测试**

`keychain_darwin_test.go` 带 `//go:build darwin`,并在 `TestMain` 里用一个随机 service 名以免污染开发机钥匙串,测试结束清理:

```go
func TestKeychainRoundTrip(t *testing.T)       // Set 后 Get 拿回同一份 Credential
func TestKeychainNotFound(t *testing.T)        // 未写入的别名返回 NotFoundError
func TestKeychainOverwrite(t *testing.T)       // 同别名二次 Set 覆盖而非报错
func TestKeychainDelete(t *testing.T)          // Delete 后 Get 返回 NotFoundError
func TestKeychainSpecialChars(t *testing.T)    // 密码含空格、引号、反斜杠、中文，round-trip 后一致
                                               // ——shell 转义错误会让密码静默变样，连不上还查不出原因
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./core/creds/ -run TestKeychain -v`
Expected: 编译失败,`undefined: NewKeychainStore`

- [ ] **Step 3: 实现**

`keychain_darwin.go`(`//go:build darwin`):用 `exec.Command("/usr/bin/security", "find-generic-password", ...)` 等子命令。**参数通过 `exec.Command` 的 argv 直接传递,绝不拼 shell 字符串**——这是 `TestKeychainSpecialChars` 存在的理由。

`keychain_other.go`(`//go:build !darwin`):同名构造函数,返回一个所有方法都报 `msgKeychainUnsupported()` 的 Store。

- [ ] **Step 4: 运行测试通过,并确认 Linux 仍可编译**

```bash
go test -count=1 ./core/creds/
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build ./core/... ./cli/...
GOOS=linux GOARCH=amd64 go vet ./core/creds/
```
Expected: 全部通过

- [ ] **Step 5: 提交**

```bash
git add core/creds/ && git commit -m "feat(creds): macOS Keychain 后端，纯 Go 无 cgo"
```

---

# Phase B —— 桌面(任务 5–10)

### Task 5: MyGo 外壳、工作区与绑定层

**Files:**
- Create: `desktop/main.go`、`desktop/api.go`、`desktop/workspace.go`
- Create: `desktop/mygo.config.ts`、`desktop/package.json`、`desktop/vite.config.ts`、`desktop/tsconfig.json`、`desktop/index.html`
- Create: `desktop/src/main.tsx`、`desktop/src/App.tsx`、`desktop/src/style.css`
- Test: `desktop/workspace_test.go`、`desktop/api_test.go`

**Interfaces:**
- Consumes: `config.Load`、`suite.Load`、`engine.Runner`、`creds.NewKeychainStore`(Task 4)、`engine.RunOptions.OnEvent`(Task 1)
- Produces:
  ```go
  // Workspace 是一个目录：targets.yaml + suites/*.yaml
  type Workspace struct { Dir string; Cfg *config.Config; Suites []*suite.Suite }
  func OpenWorkspace(dir string) (*Workspace, []string, error) // 第二返回值是逐文件的加载错误，可部分成功

  // API 是绑定给前端的方法集。
  type API struct{ ... }
  func (a *API) Open(dir string) WorkspaceView       // 打开并返回界面需要的全部快照
  func (a *API) Recent() []string                     // 最近打开过的工作区
  ```

**约定:** `WorkspaceView` 及其下所有类型的字段都带 `json:"..."` 标签,`mygo generate` 据此产出 `src/mygo.ts`。该文件**自动生成,任何任务都不得手改**。

- [ ] **Step 1: 写失败测试**

```go
func TestOpenWorkspaceLoadsTargetsAndSuites(t *testing.T)
func TestOpenWorkspacePartialFailure(t *testing.T)
// 一个坏 YAML + 两个好的 → 返回两个 Suite 和一条错误，不整体失败
// 这是 Review Focus 4 的一半：工作区有问题时界面要能开，并说清哪个文件坏了
func TestOpenWorkspaceEmptyDir(t *testing.T)
// 空目录 → 零 Target 零 Suite，error 为 nil（空工作区是合法状态，不是错误）
func TestOpenWorkspaceMissingTargetsFile(t *testing.T)
// 没有 targets.yaml → 零 Target，不报错
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./desktop/ -v`
Expected: 包不存在

- [ ] **Step 3: 实现 Go 侧 + 脚手架前端**

用 `bunx mygo-cli init` 在 `desktop/` 生成脚手架后改造为 React:`bun add react react-dom`、`bun add -d @vitejs/plugin-react vitest @types/react @types/react-dom`。

`main.go` 照 `spike-m0/shell-test/main.go` 的形状:`mygo.Bind(&API{})` + `mygo.App.WhenReady` 开窗(标题 `Buoy`,`StateKey: "main"`)。

`App.tsx` 本任务只需渲染工作区名与目标数量——真正的界面在 Task 6。

- [ ] **Step 4: 运行测试与构建**

```bash
go test -count=1 ./desktop/
cd desktop && bun run build:web
```
Expected: 均通过

- [ ] **Step 5: 确认 core 未被桌面层污染并提交**

```bash
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build ./core/... ./cli/...
git add desktop/ && git commit -m "feat(desktop): MyGo 外壳与工作区加载"
```

---

### Task 6: 运行模式界面

QA 的全部高频动作在这一屏完成:选用例 → 勾目标 → 填参数 → 点运行。

**Files:**
- Create: `desktop/src/components/CaseList.tsx`、`TargetPicker.tsx`、`InputForm.tsx`
- Create: `desktop/src/components/InputForm.test.tsx`
- Modify: `desktop/src/App.tsx`、`desktop/api.go`

**Interfaces:**
- Consumes: Task 5 的 `WorkspaceView`
- Produces: `func (a *API) Run(caseIDs, targetIDs []string, inputs map[string]string, unlock bool) error`(立即返回,结果经事件推送——见 Task 7)

**界面要求(逐条对应设计文档 §5.0):**

- 目标勾选区**按区域分组**显示,每格显示 `labels` 的值,不显示 `ID`
- **受保护的目标默认不可勾选**,旁边一把锁;勾选需先点「解锁」并出现一次确认。Review Focus 5 要求:解锁状态必须在点运行**之前**可见
- 参数表单由 `Case.Inputs` 生成:`Label` 作为标题、`Description` 作为提示、`Default` 预填、`Required` 为空时运行按钮禁用并提示
- **界面上不得出现任何 MQTT 术语**(Global Constraints)
- 空工作区:目标为零或用例为零时,显示一段说明下一步做什么的文字,而不是空白(Review Focus 4)

- [ ] **Step 1: 写失败测试**

`InputForm.test.tsx`(Vitest + React Testing Library):

```tsx
test('必填项为空时运行按钮禁用')
test('Default 值预填到输入框')
test('Label 作为可见标题渲染，name 不出现在界面上')
test('非必填项为空不阻止运行')
```

- [ ] **Step 2: 运行测试确认失败**

Run: `cd desktop && bun run test`
Expected: FAIL,组件不存在

- [ ] **Step 3: 实现三个组件并接入 `App.tsx`**

- [ ] **Step 4: 运行测试确认通过**

Run: `cd desktop && bun run test && bun run build:web`
Expected: PASS

- [ ] **Step 5: 提交**

```bash
git add desktop/ && git commit -m "feat(desktop): 运行模式——用例、目标勾选与参数表单"
```

---

### Task 7: 事件流 reducer 与摘要条

把 Task 1 的事件推到前端,折叠成视图状态。**这是 Review Focus 1、2、3 的汇合点**,也是整个桌面层唯一有真逻辑的地方。

**Files:**
- Create: `desktop/src/state.ts`、`desktop/src/state.test.ts`
- Create: `desktop/src/components/SummaryBar.tsx`
- Modify: `desktop/main.go`、`desktop/api.go`

**Interfaces:**
- Consumes: `engine.Event`(Task 1)
- Produces:
  ```go
  // Go 侧
  var RunEvent = mygo.NewEvent[engine.Event]("run")
  ```
  ```ts
  // 前端。Event / Status 由 `mygo generate` 从 Go 侧产出到 src/mygo.ts，
  // 这里 import 它们，不另起一套名字。
  export type TargetState = {
      targetID: string; labels: Record<string, string>
      conn?: ConnResult; steps: (StepRun | undefined)[]
      status?: Status; finished: boolean
  }
  export type RunState = { targets: Record<string, TargetState>; summary: Summary; running: boolean }
  export function reduce(s: RunState, e: Event): RunState   // 纯函数
  export const initialState: RunState
  ```

- [ ] **Step 1: 写失败测试**

```ts
test('TargetStarted 建出一条处于运行中的泳道')
test('StepFinished 按 StepIndex 落位，而不是按到达顺序追加')
// 事件虽由 Go 侧串行发射，但前端不得依赖到达顺序——按索引落位是唯一正确的做法
test('CaseFinished 的 Status 覆盖由步骤推出的状态')
test('TargetFinished 把该泳道标记为结束')
test('摘要计数等于各 CaseFinished 的状态分布')
test('Blocked 目标计入 blocked，且不显示连接耗时')
test('同一事件重放两次结果不变')   // 幂等：Emit 重试不得让计数翻倍
test('收到未知 Kind 时保持原状态不抛异常')  // 向前兼容：core 加了新事件不该让旧界面崩
```

- [ ] **Step 2: 运行测试确认失败**

Run: `cd desktop && bun run test state`
Expected: FAIL

- [ ] **Step 3: 实现**

Go 侧:`API.Run` 起一个 goroutine 调 `engine.Runner.Run`,`RunOptions.OnEvent` 里 `RunEvent.Emit(win, ev)`。**`Emit` 返回错误表示窗口已关闭,此时必须 `cancel()` 并退出 goroutine**(Review Focus 3)。`API` 持有当前运行的 `context.CancelFunc`,暴露 `func (a *API) Cancel()`。

前端:`reduce` 为纯函数,组件只在 `useReducer` 里调用它。

- [ ] **Step 4: 运行测试确认通过**

Run: `cd desktop && bun run test && go test -count=1 ./desktop/`
Expected: PASS

- [ ] **Step 5: 提交**

```bash
git add desktop/ && git commit -m "feat(desktop): 事件流 reducer 与摘要条"
```

---

### Task 8: 泳道视图

**Files:**
- Create: `desktop/src/components/Swimlane.tsx`、`desktop/src/lanes.ts`、`desktop/src/lanes.test.ts`

**Interfaces:**
- Consumes: Task 7 的 `RunState`
- Produces:
  ```ts
  export type Segment = { stepIndex: number; x: number; width: number; status: Status; label: string }
  // layout 把一条泳道折算成统一时间轴上的线段，纯函数，不碰 DOM
  export function layout(lane: TargetState, axisMs: number, pxPerMs: number): Segment[]
  ```

**要求:** 每个目标一条横条,段长 = 该步耗时,**所有泳道共用同一时间轴**(跨区域延迟差异要能直接看出来);超时段用斜纹;失败段标红;运行中的目标末端有一个持续生长的段。

- [ ] **Step 1: 写失败测试**

```ts
test('段的 x 为前序步骤耗时之和，width 正比于本步耗时')
test('同一时间轴下，耗时长的目标的总宽度更大')  // 泳道的全部意义
test('零耗时步骤仍有最小可见宽度')             // 否则点不中
test('运行中的目标末尾有一个未完成段')
test('连接层失败的目标不产生任何步骤段')        // 两层结论：没连上就没有业务层
test('axisMs 为 0 时不产生 NaN 或 Infinity')   // 运行刚开始的那一帧
```

- [ ] **Step 2: 运行测试确认失败**

Run: `cd desktop && bun run test lanes`
Expected: FAIL

- [ ] **Step 3: 实现 `lanes.ts` 与 `Swimlane.tsx`**

`Swimlane.tsx` 用 SVG 渲染 `layout` 的输出,不含布局计算。

- [ ] **Step 4: 运行测试确认通过**

Run: `cd desktop && bun run test && bun run build:web`
Expected: PASS

- [ ] **Step 5: 提交**

```bash
git add desktop/ && git commit -m "feat(desktop): 泳道视图"
```

---

### Task 9: 详情面板与一键复制报告

**Files:**
- Create: `desktop/src/components/DetailPanel.tsx`
- Modify: `desktop/api.go`、`desktop/src/App.tsx`
- Test: `desktop/api_test.go`(追加)

**Interfaces:**
- Consumes: `report.Markdown`、`report.Attribute`(Task 3)
- Produces: `func (a *API) FailureReport(targetID, caseID string, stepIndex int) (string, error)`

**要求:** 点泳道任一段,下方展开三栏并排——**发出报文 / 收到报文 / 断言明细**;失败字段在 JSON 里高亮;面板右上角一个「复制报告」按钮。

报文两栏各带一个 **JSON / 原始字节** 切换(设计文档 §5.5:「原始字节视图始终可看」)。原始视图同时给 hex 与文本两列。**解码失败时必须自动落到原始视图并说明解不开**——这正是「收到了东西但不是预期格式」这类故障唯一看得见的地方。

- [ ] **Step 1: 写失败测试**

```go
func TestFailureReportUsesLastRun(t *testing.T)
func TestFailureReportBeforeAnyRun(t *testing.T)   // 返回错误而不是空串或 panic
func TestFailureReportUnknownSelection(t *testing.T)
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./desktop/ -run TestFailureReport -v`
Expected: `undefined: FailureReport`

- [ ] **Step 3: 实现**

`API` 保留最近一次 `RunReport`;`FailureReport` 调 `report.Attribute` + `report.Markdown`。前端用 `navigator.clipboard.writeText` 写入剪贴板并给出一次视觉反馈。

- [ ] **Step 4: 运行测试确认通过**

Run: `go test -count=1 ./desktop/ && cd desktop && bun run test`
Expected: PASS

- [ ] **Step 5: 提交**

```bash
git add desktop/ && git commit -m "feat(desktop): 详情面板与一键复制失败报告"
```

---

### Task 10: 健康巡检

设计文档 §5.1 要求「一键对全矩阵做连通性探测」,并明确它是**「连接层」结论的独立入口**——不跑任何业务用例、不发任何伪造消息,因此**受保护的目标也允许巡检**。

这是 QA 最高频的一个动作:「是不是环境挂了」。`core` 已有 `Runner.Check`,本任务只做入口与呈现。

**Files:**
- Create: `desktop/src/components/HealthGrid.tsx`、`desktop/src/health.ts`、`desktop/src/health.test.ts`
- Modify: `desktop/api.go`、`desktop/src/App.tsx`

**Interfaces:**
- Consumes: `engine.Runner.Check(ctx, targetIDs) []ConnResult`(已存在,不改)
- Produces: `func (a *API) Check(targetIDs []string) ([]engine.ConnResult, error)`

**要求:** 结果按区域分组成网格,每格显示通过/失败与握手耗时。**受保护的目标在这里不带锁、无需解锁**——这是巡检与跑用例的根本区别,界面上要让人看得出来。

- [ ] **Step 1: 写失败测试**

```go
func TestCheckIncludesProtectedTargets(t *testing.T)
// 受保护目标出现在结果里且被真正探测过，不是 blocked
func TestCheckBeforeWorkspaceOpen(t *testing.T)   // 返回错误而非 panic
```

```ts
test('按区域分组，组内按环境排序')
test('缺少 labels 的目标归入一个未分组区，不被丢掉')  // 丢目标比显示难看严重得多
test('零目标时返回空数组而不抛异常')
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./desktop/ -run TestCheck -v && cd desktop && bun run test health`
Expected: FAIL

- [ ] **Step 3: 实现**

- [ ] **Step 4: 运行测试确认通过**

Run: `go test -count=1 ./desktop/ && cd desktop && bun run test`
Expected: PASS

- [ ] **Step 5: 提交**

```bash
git add desktop/ && git commit -m "feat(desktop): 健康巡检入口"
```

---

### Task 11: 打包与端到端冒烟

**Files:**
- Create: `desktop/e2e_test.go`
- Modify: `desktop/mygo.config.ts`(应用名、identifier、版本)

**Interfaces:**
- Consumes: 以上全部

- [ ] **Step 1: 写失败测试**

`e2e_test.go` 起一个 `testbroker`,写出一个临时工作区(`targets.yaml` 指向它 + 一条两步用例),然后**不经界面**直接走 `API`:

```go
func TestEndToEndRunProducesReportAndEvents(t *testing.T)
// Open → Run → 收集事件 → 断言：事件流折叠出的结果与 FailureReport 一致
func TestEndToEndProtectedTargetBlocked(t *testing.T)
// unlock=false 时该目标为 blocked 且无网络 I/O
func TestEndToEndCancelMidRun(t *testing.T)
// Run 后立刻 Cancel，断言及时返回且每个目标都有 TargetFinished
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./desktop/ -run TestEndToEnd -v`
Expected: FAIL

- [ ] **Step 3: 让测试通过,并配置打包**

`mygo.config.ts`:`name: "Buoy"`、`identifier: "com.buoy.app"`、`version: "0.3.0"`。

- [ ] **Step 4: 打包并人工冒烟**

```bash
cd desktop && bunx mygo-cli build
open build/darwin-arm64/Buoy.app
```

人工确认(**记录到任务报告里**):窗口能开 · 空工作区有说明文字 · 打开示例工作区后目标按区域分组 · 受保护目标带锁 · 一键巡检对受保护目标也能跑 · 点运行后泳道**边跑边长** · 点段能展开详情、能切原始字节视图 · 复制报告拿到的文本符合设计文档 §5.7 的形状。

- [ ] **Step 5: 全量门禁并提交**

```bash
go test -count=1 ./... && gofmt -l . && go vet ./...
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build ./core/... ./cli/...
cd desktop && bun run test
git add -A && git commit -m "feat(desktop): 端到端冒烟与打包配置"
```

---

## 本计划明确不做

留给 M4(编辑模式)与 M5:建用例与改断言的界面 · 调试台 · 可视化断言生成 · 变量可视化插入 · 「以 YAML 打开」· 矩阵视图(泳道的第二视图)· 运行历史与两次运行对比 · 用例标签筛选界面 · Developer ID 签名与公证 · 自动更新

**`spike-m0/` 在本计划结束后可以删除**——它的四项结论已记入 `docs/m0-report.md`,代码本身没有被任何东西引用。

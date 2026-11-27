# 主界面改版 · 第 1 期：矩阵骨架 Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 侧栏收成「矩阵 / 工作台 / 用例」三项；报告页变成矩阵首页——列头是带实时可达性的环境卡片，第一行是连接层，点列头在右侧抽屉里看和改环境。

**Architecture:** 矩阵从 `ui.Table`（列头只能是文字）换成自绘网格，照 `paramSetTable`（desktop/paramsets.go）的做法：固定列宽、外面一层 `ui.ScrollHorizontal`。巡检复用 `engine.Runner.Check`，在 goroutine 里跑，结果经通道回到 UI 线程（与运行结果的 `drainRun` 同一模式）。环境抽屉复用现有的 `envForm`。

**Tech Stack:** Go 1.27，mygo/ui（`ui.NewTester` 做界面测试），core/engine。

**Spec:** `docs/superpowers/specs/2026-11-25-main-ui-redesign-design.md`（§4、§5.1–§5.4、§5.7、§5.8、§9 第 1 期）

**本期不做（后续各期各自成计划）：** 参数视图与参数集页并入（第 2 期）；工作台「连到」选择器与两座桥（第 3 期，含抽屉与列头菜单里的「在工作台打开」）；计划进侧栏（第 4 期）；抽屉的「本参数集的值」一段（第 2 期，随透镜一起）；「看哪一份」挪到工具栏（第 4 期，本期仍是侧栏下半部分的列表）；列头右键菜单（第 3 期，随「在工作台打开」）；点连接层格子看巡检详情、滚动时冻结行头列头（第 2 期，网格稳定后再加）。

## Global Constraints

- 用户可见文字集中在各文件顶部的 `msgXxx()` 函数（项目约定），中文。
- 内部 section ID 不改：`"reports"` 仍是矩阵、`"connect"` 仍是工作台——只改显示名。〔计划的决定：ID 被 15 个测试文件引用，不是用户可见的东西。〕
- 侧栏上半三项依次：矩阵（`reports`）、工作台（`connect`）、用例（`cases`）；默认落点仍是 `reports`。
- 旧页面（环境、参数集、计划）本期保留，放在侧栏上半部分三项之下一个默认收起的「旧页面」组里；本期不删任何页。
- 巡检只连不发；受保护的环境也巡检（设计文档 §5.1「允许健康巡检」）。
- 巡检自动触发条件：进入矩阵时，有任一列从没巡检过或上次巡检早于 **5 分钟**。
- 解锁只出现在环境抽屉里（spec §5.4），不出现在格子、列头或工具栏上。
- 没有区域标签的环境归入最右的「未分组」；列头文字用阶段标签（`labels["env"]`），没有阶段就用环境名。
- 抽屉宽 320；同一时刻最多一个抽屉；Esc 或 × 关闭。

## Review Focus

1. **巡检打到一个端口开着但不回 CONNACK 的 broker**：矩阵照常打开、可操作，那一列显示「检查中…」直到连接超时（全局 `ConnectTimeout`），之后显示失败原因。界面线程绝不等巡检。→ Task 2 `TestHealthCheckDoesNotBlockTheView`
2. **巡检进行中删除或改了一个环境**：迟到的结果不画到别的列上，被删环境的结果被丢弃。→ Task 2 `TestHealthResultForDeletedEnvIsDropped`
3. **环境没有区域、没有阶段标签**：进「未分组」，列头显示环境名，不显示空白。→ Task 3 `TestUnlabeledEnvGoesToUngrouped`
4. **十几个环境**：一屏放不下时横向滚动，右边的列不被窗口切掉（沿用 overflow_test.go 的像素检查）。→ Task 3 `TestManyEnvsScrollNotClip`
5. **抽屉开着时那个环境被删**：抽屉自己关掉，不显示一个不存在的环境，不 panic。→ Task 4 `TestDrawerClosesWhenEnvDeleted`

---

### Task 1: 侧栏收成三项

**Files:**
- Modify: `desktop/sidebar.go:65-80`（`sidebarItems`）、`desktop/sidebar.go:85-95`（`sidebarNav`）
- Modify: `desktop/shell.go`（`sectionLabel` 与 `pageTitle` 里 `reports`、`connect` 的显示名）
- Test: `desktop/sidebar_test.go`、`desktop/envs_test.go:32-46`（`TestEnvsIsItsOwnSection` 改名并改断言）

**Interfaces:**
- Produces:
  - `var sidebarItems = []sidebarItem{{"reports", "矩阵"}, {"connect", "工作台"}, {"cases", "用例"}}`
  - `var legacyItems = []sidebarItem{{"envs", "环境"}, {"paramsets", "参数集"}, {"plans", "计划"}}`
  - `app.legacyOpen bool`——「旧页面」组是否展开，默认 false；当前 section 是旧页面之一时视为展开。
  - `func msgLegacyGroup() string`——「旧页面」

- [ ] **Step 1: 写失败的测试**（`desktop/sidebar_test.go`）

```go
func TestSidebarHasThreeMainItems(t *testing.T) {
	var got []string
	for _, it := range sidebarItems {
		got = append(got, it.id+":"+it.label)
	}
	if strings.Join(got, ",") != "reports:矩阵,connect:工作台,cases:用例" {
		t.Fatalf("sidebarItems = %v", got)
	}
}

func TestLegacyPagesFoldedByDefault(t *testing.T) {
	a := &app{lib: testLibrary(t), section: "reports"}
	a.mock = newMockState()
	tt := ui.NewTester(a.view, 1100, 700)
	if !tt.HasText(msgLegacyGroup()) || tt.HasText("参数集") {
		t.Fatalf("旧页面应收起: %q", tt.Texts())
	}
	a.section = "envs" // 正在看旧页面时组是展开的
	tt.Frame()
	if !tt.HasText("参数集") {
		t.Errorf("在旧页面上时组应展开: %q", tt.Texts())
	}
}
```

把 `TestEnvsIsItsOwnSection` 改名 `TestEnvsIsALegacyPage`，断言 `legacyItems` 的 ID 依次是 `envs, paramsets, plans`。

- [ ] **Step 2: 跑测试确认失败**：`go test ./desktop/ -run 'TestSidebarHasThreeMainItems|TestLegacyPagesFoldedByDefault|TestEnvsIsALegacyPage' -v` → FAIL

- [ ] **Step 3: 实现**——`sidebarNav` 在三项之下画一个 `ui.Collapsible`（标题 `msgLegacyGroup()`，绑定 `&a.legacyOpen`），里面是 `legacyItems` 的 `ui.SidebarItem`，与上面共用 `&a.section`。其余测试里依赖旧顺序或旧显示名（「报告」「连接」）的断言改到新名字。

- [ ] **Step 4: 跑测试确认通过**：`go test ./desktop/` → PASS（含 overflow、sections_smoke）

- [ ] **Step 5: Commit**

```bash
git add desktop/sidebar.go desktop/shell.go desktop/*_test.go
git commit -m "feat(desktop): 侧栏收成矩阵、工作台、用例三项，旧页面收进折叠组"
```

---

### Task 2: 巡检：后台跑、结果回 UI 线程

**Files:**
- Create: `desktop/health.go`、`desktop/health_test.go`
- Modify: `desktop/shell.go`（`view` 里 `drainRun()` 之后调 `drainHealth()`）、`desktop/app.go`（`app` 加字段）

**Interfaces:**
- Consumes: `engine.Runner{Cfg, Creds, Passwords}.Check(ctx, envIDs) []engine.ConnResult`；`a.api.passwordsIn(dir)`、`a.api.creds`（desktop/api.go）
- Produces:
  - `type envHealth struct { Result engine.ConnResult; At time.Time; Checking bool }`
  - `app.health map[string]envHealth`（按环境 ID）；`app.healthCh chan []engine.ConnResult`
  - `func (a *app) startHealthCheck(envIDs []string, now time.Time)`——把这些 ID 标成 `Checking`，开 goroutine 跑 `Check`，结果送进 `healthCh` 并经 `a.services` 请求重绘；同一个 ID 已在检查中就不重复发起。
  - `func (a *app) drainHealth()`——UI 线程上把通道里的结果写进 `health`（`At` = 收到时间、`Checking=false`）；结果的环境已不在 `a.lib.Cfg` 里就丢弃。
  - `func (a *app) healthStale(now time.Time) []string`——返回从没巡检过或 `At` 早于 `now - 5*time.Minute` 的环境 ID，跳过 `Checking` 的。
  - `const healthMaxAge = 5 * time.Minute`
  - `func msgChecking() string`——「检查中…」

- [ ] **Step 1: 写失败的测试**（用 `testbroker` 起 broker，`testLibrary` 的环境改指向它）

```go
func TestHealthCheckFillsResults(t *testing.T)
// 起两个环境：一个指向 testbroker.Start 的地址，一个指向 127.0.0.1:1。
// startHealthCheck 两个 ID → 轮询 drainHealth（最多 5 秒）直到两个都不是 Checking。
// 断言：第一个 Result.Connected 为真；第二个 Result.Status == engine.Error 且 Error 非空。

func TestHealthCheckDoesNotBlockTheView(t *testing.T)
// 一个环境指向「端口开着但不回 CONNACK」的监听（net.Listen 后只 Accept 不读写），
// Cfg.ConnectTimeoutMS = 2000。startHealthCheck 后立即 tt.Frame()：
// 断言这一帧在 200ms 内返回，且 tt.HasText(msgChecking())。

func TestHealthResultForDeletedEnvIsDropped(t *testing.T)
// startHealthCheck 后、drainHealth 前从 a.lib.Cfg 删掉该环境 → drainHealth 后 a.health 里没有它。

func TestHealthStale(t *testing.T)
// health: "a" At=now-1min，"b" At=now-6min，"c" 无记录，"d" Checking。
// healthStale(now) 的结果排序后 == []string{"b", "c"}。
```

- [ ] **Step 2: 跑测试确认失败**：`go test ./desktop/ -run 'TestHealth' -v` → 编译失败

- [ ] **Step 3: 实现**——goroutine 用 `context.Background()`（巡检自身受 `Cfg.ConnectTimeout()` 约束，不另加超时）；`healthCh` 带缓冲（容量 8），`app` 零值时惰性创建。

- [ ] **Step 4: 跑测试确认通过**：`go test ./desktop/ -run 'TestHealth' -v` → PASS；`go test ./desktop/` → PASS

- [ ] **Step 5: Commit**

```bash
git add desktop/health.go desktop/health_test.go desktop/shell.go desktop/app.go
git commit -m "feat(desktop): 后台巡检环境，结果回到界面线程"
```

---

### Task 3: 矩阵网格：环境卡片列头 + 连接层行

**Files:**
- Modify: `desktop/matrix.go`——`matrixModel` 加分组；`matrixView` 从 `ui.Table` 换成自绘网格；`groupEnvsByRegion` 改为返回分组
- Create: `desktop/matrixgrid.go`（网格的绘制：列头、连接层行、用例行、+ 列）
- Test: `desktop/matrix_test.go`、`desktop/overflow_test.go`

**Interfaces:**
- Consumes: Task 2 的 `a.health`、`msgChecking()`；现有 `cellState`、`matrixRow`、`statusColor`、`a.matrixCell` 的着色规则、`a.selectedCell`
- Produces:
  - `type envGroup struct { Region string; Envs []config.Environment }`——`Region == ""` 是「未分组」
  - `matrixModel` 新增字段 `Groups []envGroup`（`Envs` 保留，为分组按序展开后的结果）
  - `func groupEnvs(envs []config.Environment) []envGroup`——区域按首次出现的顺序；组内按阶段标签再按名字排序；「未分组」恒在最后
  - `func envHeaderLabel(e config.Environment) string`——`labels["env"]`，没有就 `e.DisplayName()`
  - `func msgUngrouped() string`——「未分组」；`func msgConnLayer() string`——「连接层」
  - 列宽常量 `matrixRowHeaderWidth float32 = 168`、`matrixColumnWidth float32 = 112`、`matrixAddColumnWidth float32 = 32`
  - `app.drawerEnv string`（被点的列头的环境 ID；Task 4 消费）
  - 网格行为：
    - 第一行区域名（跨该组的列），第二行列头卡片：`envHeaderLabel`、受保护时 🔒、一行状态——`Checking` 写 `msgChecking()`；`Connected` 写「● {毫秒}ms」（成功色）；否则写 `Result.Error` 的首行（失败色）；没有记录写「—」
    - 第三行「连接层」：每列一个色块，按 `envHealth` 着色（连上 = 通过色，失败 = 错误色，没有记录 = 待定色）
    - 其后每个 `matrixRow` 一行，格子绘制与点击行为沿用现在的 `matrixCell`
    - 列头可点：设 `a.drawerEnv = e.ID`；行头可点：`a.section = "cases"` 且 `a.mock.caseSel = row.CaseID`
    - 最右 + 列：点了等于 Task 4 的「新建环境」

- [ ] **Step 1: 写失败的测试**

```go
func TestGroupEnvs(t *testing.T)
// 输入：us/staging, cn/prod, us/prod, (无标签 "lab"), cn/staging
// 断言 Region 依次为 "us", "cn", ""；us 组内依次 prod, staging；"" 组只有 lab。

func TestUnlabeledEnvGoesToUngrouped(t *testing.T)
// 矩阵页渲染：有 msgUngrouped() 文字，且有环境名 "lab"。

func TestHeaderShowsHealth(t *testing.T)
// a.health["alpha"] = {Result: {Connected: true, Elapsed: 42*time.Millisecond}}，
// a.health["beta"]  = {Result: {Status: engine.Error, Error: "拒绝连接"}}，
// 渲染后 HasText("● 42ms") 与 HasText("拒绝连接")，且 HasText(msgConnLayer())。

func TestClickHeaderOpensDrawerTarget(t *testing.T)
// tt.Click(envHeaderLabel(alpha)) → a.drawerEnv == "alpha"。

func TestClickRowHeaderGoesToCase(t *testing.T)
// 点第一行的行头文字 → a.section == "cases" 且 a.mock.caseSel == 那一行的 CaseID。

func TestManyEnvsScrollNotClip(t *testing.T)
// 给库加到 12 个环境，窗口 1100×700：沿用 overflow_test.go 的像素检查辅助函数，
// 断言内容区右缘没有被切掉的非背景像素；横向滚动到底后最后一个环境的列头可见（tt.Find 成功）。
```

现有 `matrix_test.go` 里依赖 `ui.Table` 列标题文字的断言改为找 `envHeaderLabel`。

- [ ] **Step 2: 跑测试确认失败**：`go test ./desktop/ -run 'TestGroupEnvs|TestUnlabeledEnv|TestHeaderShowsHealth|TestClickHeader|TestClickRowHeader|TestManyEnvs' -v` → FAIL

- [ ] **Step 3: 实现**——网格整体放在 `ui.ScrollHorizontal` 里，纵向由页面的 `ui.Scroll` 负责（与参数集表同法）；分隔线与单元格内边距复用 `paramsets.go` 的 `colLine` / `cellBox`。删除不再使用的 `rowHeaderWidth`、`targetColumnWidth` 与 `matrixState` 里只为 `ui.Table` 存在的字段（编译器会指出）。

- [ ] **Step 4: 跑测试确认通过**：`go test ./desktop/` → PASS

- [ ] **Step 5: Commit**

```bash
git add desktop/matrix.go desktop/matrixgrid.go desktop/matrix_test.go desktop/overflow_test.go
git commit -m "feat(desktop): 矩阵列头改成环境卡片，加连接层一行"
```

---

### Task 4: 环境抽屉

**Files:**
- Create: `desktop/drawer.go`、`desktop/drawer_test.go`
- Modify: `desktop/shell.go`（`reports` 页的主区右侧挂抽屉）、`desktop/envs.go:776`（`envForm` 的 `Width(560)` 改为 `FillWidth().MaxWidth(560)`，让它在 320 宽里排得下）

**Interfaces:**
- Consumes: Task 3 的 `a.drawerEnv`；Task 2 的 `a.health`、`startHealthCheck`；现有 `envForm(c, e)`、`startNewEnv(from *config.Environment)`、`a.envEdit`
- Produces:
  - `const drawerWidth float32 = 320`
  - `func (a *app) envDrawer(c *ui.Context)`——`a.drawerEnv` 为空且不在新建中时什么都不画
  - 抽屉内容自上而下：标题（环境名，🔒）、×；**状态**段（与列头同样的状态行 + 「上次巡检 N 分钟前」+ 「巡检」按钮，调 `startHealthCheck([]string{id}, now)`）；**连接**段 = `envForm`（它已含保存 / 放弃与受保护环境的「本轮解锁」）
  - `func (a *app) openNewEnvDrawer(region string)`——`startNewEnv(nil)`，把草稿的 `region` 预填为参数，`a.drawerEnv = newEnvDrawer`（常量 `newEnvDrawer = "\x00new"`）；保存成功后 `a.drawerEnv` 换成新环境的 ID
  - Esc 关闭：`a.drawerEnv = ""`，并 `a.cancelNewEnv()`（若在新建中）
  - `a.drawerEnv` 指向的环境已不在 `a.lib.Cfg` 里（且不是新建）→ 视为关闭

- [ ] **Step 1: 写失败的测试**

```go
func TestDrawerShowsEnvAndSaves(t *testing.T)
// a.drawerEnv = "alpha" → 渲染后有 alpha 的名字与 msgEnvHost()；改 a.envEdit.draft.host 并点 msgSaveEnv()
// → loadEnvs 里 alpha 的 Host 已变；抽屉仍开着。

func TestDrawerUnlockOnlyThere(t *testing.T)
// 受保护环境 gamma：抽屉关着时界面上没有 msgUnlockThisRun()；a.drawerEnv="gamma" 后有。

func TestDrawerClosesWhenEnvDeleted(t *testing.T)
// a.drawerEnv = "alpha"，再从库里删掉 alpha（a.deleteEnv("alpha")）→ 下一帧 a.drawerEnv == "" 且没有 panic。

func TestEscClosesDrawer(t *testing.T)
// a.drawerEnv = "alpha"；tt.Key(0, ui.KeyEscape) → a.drawerEnv == ""。

func TestAddColumnPrefillsRegion(t *testing.T)
// 点 "us" 组末尾的 + → 抽屉打开新建，a.envEdit.draft.region == "us"；填 host 保存
// → loadEnvs 多一个 region=us 的环境，a.drawerEnv 等于它的 ID。
```

- [ ] **Step 2: 跑测试确认失败**：`go test ./desktop/ -run 'TestDrawer|TestEscClosesDrawer|TestAddColumnPrefillsRegion' -v` → FAIL

- [ ] **Step 3: 实现**——主区与抽屉用一个 `ui.Row`：左边矩阵 `Grow(1).MinWidth(0)`，右边抽屉 `Width(drawerWidth).Shrink(0)`，左边框一条 `t.Border`。Esc 用 `ui.Shortcut` 挂在抽屉根元素上，只在抽屉打开时生效。

- [ ] **Step 4: 跑测试确认通过**：`go test ./desktop/` → PASS（overflow 测试在抽屉打开时也要过——在 `TestManyEnvsScrollNotClip` 里加一遍 `a.drawerEnv = "alpha"` 的检查）

- [ ] **Step 5: Commit**

```bash
git add desktop/drawer.go desktop/drawer_test.go desktop/shell.go desktop/envs.go
git commit -m "feat(desktop): 点列头在右侧抽屉看和改环境"
```

---

### Task 5: 工具栏、自动巡检与空状态

**Files:**
- Modify: `desktop/shell.go:223-241`（`toolbar`）、`desktop/matrix.go`（`matrixView` 的空状态）、`desktop/health.go`（自动触发）
- Test: `desktop/toolbar_test.go`、`desktop/health_test.go`、`desktop/matrix_test.go`

**Interfaces:**
- Consumes: Task 2 的 `healthStale`、`startHealthCheck`；Task 4 的 `openNewEnvDrawer`
- Produces:
  - 工具栏（仅 `reports` 且已载入）：现有 `planPicker`、`paramSetPicker`，之后一个「巡检」按钮（`msgHealthCheck()`「巡检」，对全部环境 `startHealthCheck`，有任一在检查中时显示 `msgChecking()` 且不可点），最后 `runBar`
  - `func (a *app) autoHealthCheck(now time.Time)`——在 `matrixView` 开头调用：`healthStale(now)` 非空就对这些 ID 发起巡检
  - 空状态文案：`msgNoEnvsHero()`「先告诉 Buoy 有哪些 broker」，按钮 `msgNewEnv()`（调 `openNewEnvDrawer("")`），次行 `msgOrConnectFirst()`「或者在工作台连一个，再存成环境」；有环境无用例时用例区写 `msgCasesComeFromWorkbench()`「用例来自工作台的『存成用例』，也可以在用例页新建」，列头与连接层照常画

- [ ] **Step 1: 写失败的测试**

```go
func TestToolbarHasHealthCheckOnMatrixOnly(t *testing.T)
// section=reports：HasText(msgHealthCheck())；section=cases：没有。

func TestAutoHealthCheckOnOpen(t *testing.T)
// 新 app 进矩阵渲染一帧 → 每个环境 a.health[id].Checking 为真或已有结果；
// 把所有 At 设为 now、Checking=false 再渲染一帧 → 没有新发起（Checking 仍全为假）。

func TestEmptyMatrixInvitesNewEnv(t *testing.T)
// 库里没有环境：HasText(msgNoEnvsHero())；点 msgNewEnv() → a.drawerEnv == newEnvDrawer。

func TestNoCasesStillShowsHeaders(t *testing.T)
// 有环境无用例：HasText(msgCasesComeFromWorkbench()) 且 HasText(msgConnLayer())。
```

- [ ] **Step 2: 跑测试确认失败**：`go test ./desktop/ -run 'TestToolbarHasHealthCheck|TestAutoHealthCheckOnOpen|TestEmptyMatrix|TestNoCasesStillShowsHeaders' -v` → FAIL

- [ ] **Step 3: 实现**

- [ ] **Step 4: 跑测试确认通过**：`go test ./... && go vet ./...` → PASS

- [ ] **Step 5: Commit**

```bash
git add desktop/shell.go desktop/matrix.go desktop/health.go desktop/*_test.go
git commit -m "feat(desktop): 矩阵工具栏加巡检，打开时自动巡检，空状态引导新建环境"
```

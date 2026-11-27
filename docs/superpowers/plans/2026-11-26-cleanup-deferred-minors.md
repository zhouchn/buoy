# 清理批：四期留下的小问题 Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 把 `docs/superpowers/2026-11-26-remaining-work.md` 第 2 项附表里还没划掉的 31 条 deferred minor 逐条修掉或明确划掉。

**Architecture:** 不加新功能，全是就地改。core 层两处收口（原子写合成一个函数；`ConnectParams.Validate` 的错误带字段名），其余是 desktop 里各自独立的小修。

**Tech Stack:** Go；mygo `ui`（测试用 `ui.NewTester`）；`core/mqttx/testbroker`。

**Spec:** `docs/superpowers/specs/2026-11-25-main-ui-redesign-design.md`（§5.2 列头、§5.4 抽屉）、`docs/superpowers/specs/2026-11-25-unified-connect-params-design.md`、清单本身 `docs/superpowers/2026-11-26-remaining-work.md` §2。

## Global Constraints

- 用户可见文字放在各文件顶部的 `msgXxx()`，中文。
- 每个测试先看它失败（编译失败不算：要么跑出断言失败，要么临时改坏实现确认会红）。
- 完成前跑 `go test ./... && go vet ./... && go test -race ./desktop/`。
- 本期不提交（沿用第 4 期：在 `feat/desktop-run-mode` 上就地改，结束时问使用者）。ledger 记在 `.superpowers/sdd/2026-11-26-cleanup-deferred-minors/progress.md`。
- 逐条核实：动手前确认那条还成立；已不成立的在 ledger 里写 `struck: <原因>`。

## 31 条 → 任务对照

| 来源 | 条目 | 任务 |
|---|---|---|
| 连接参数 | 保存的连接仍接受 `credentialRef` | T3 |
| 连接参数 | `Validate` 错误到表单是 `fieldError{""}`，`tlsOptions.*` 不描红 | T3 |
| 连接参数 | 从 mqtts/ws 切走时丢 TLS / WS 路径，没有提示 | T5 |
| 连接参数 | 连接表单只在 `SaveConnections` 时查模板 | T3 |
| 连接参数 | `attachConnStore` 读失败不重试；切目录悄悄丢草稿 | T5 |
| 连接参数 | `writeAtomic` 改名前没 `Sync` | T2 |
| 连接参数 | testbroker 的 `-race` 失败 | T4 |
| 连接参数 | WS 拨号走 `HTTP(S)_PROXY`，TCP/TLS 不走 | T4 |
| 连接参数 | `ConnectionFromEnv` 有用户名没密码不提示 | T5 |
| 第 1 期 | 重新载入时 >8 个在途巡检堵在旧通道 | T6 |
| 第 1 期 | `TestManyEnvsScrollNotClip` 不会失败；没有挂住巡检的测试 | T6、T7 |
| 第 1 期 | 抽屉没贴窗口右缘 | T7 |
| 第 1 期 | 过期注释（matrix.go ui.Table、sidebar 五项、「在参数集页解锁」） | T1 |
| 第 1 期 | 列头悬停显示名字不是地址 | T7 |
| 第 1 期 | 受保护列解锁后列头没标记 | T7 |
| 第 1 期 | 连接层格子读屏标签没原因 / 时延 | T6 |
| 第 2 期 | 删页面留下的死代码 | T1 |
| 第 2 期 | 指向已删页面的注释与测试名 | T1 |
| 第 2 期 | ⌘R 丢 `matrixMode` 与抽屉里没存的改动 | T8 |
| 第 2 期 | 抽屉透镜段回落值没淡显、缺密码行 | T7 |
| 第 2 期 | 重新巡检时下钻仍显示上次 Detail；Detail 没折叠 | T6 |
| 第 2 期 | 换到不含那一列的计划后 `selectedConn` 还在 | T7 |
| 第 2 期 | 抽屉本轮计数没说是哪一份报告 | T7 |
| 第 2 期 | 删受保护环境同一种确认，运行中也能点 | T8 |
| 第 3 期 | 存成环境：写密码失败面板说失败（重试撞名） | T9 |
| 第 3 期 | 复现不带 QoS / retain；correlation 等待没提示 | T9 |
| 第 3 期 | `reproNote` 全局、换格子不清 | T9 |
| 第 3 期 | 复制环境时 `requestNewEnv` 的 region 参数没用 | T9 |
| 第 3 期 | `drawer.go`（`drawerTarget`）注释被截断 | T1 |

（「没有库时标题是最近运行」「旧页面组收不起来」两条第 4 期已消，不在 31 条内。）

## Review Focus

1. 重新载入发生在巡检还在拨号时：旧的 goroutine 必须退出，新载入后的列头不能显示旧配置的结论 —— T6 的 `TestReloadReleasesInFlightChecks`。
2. 抽屉开着且有没存的改动时按 ⌘R：先问，答「取消」什么都不丢 —— T8 的 `TestReloadAsksBeforeDroppingDrawerEdits`。
3. 存成环境时环境写成了、密码没写成：不能再让人点一次「保存环境」撞名 —— T9 的 `TestSaveAsEnvPasswordFailureStillOpensDrawer`。
4. 受保护环境没有用户名（匿名）时，透镜段的密码行不能显示「未设置」误导人去设 —— T7 的 `TestLensPasswordRowFollowsUsername`。
5. 切换数据目录时，有草稿的工作台会话不能悄悄消失 —— T5 的 `TestSwitchDirKeepsDrafts`。

---

### Task 1: 死代码、过期注释与文案

**Files:**
- Modify: `desktop/envs.go`（删 `msgEnvsTitle` `msgNoEnvsYet` `msgPickEnv`、只有测试用的 `openEnv`、`envEditing.menu`）
- Modify: `desktop/paramsets.go`（删 `msgParamSetsTitle` `msgNoLibraryForParamSets`、`paramSetEditing.menu`）
- Modify: `desktop/shell.go`（删 `msgWarningLabel`）
- Modify: `desktop/identity.go:42`（`msgPasswordOnEnvPage` → `msgPasswordInDrawer`，文案「用户名是环境给的，密码在环境抽屉里设置」）
- Modify: `desktop/drawer.go:107-109`（补全 `drawerTarget` 的注释）
- Modify: `desktop/matrix.go:265-272`（横向策略注释改成自绘网格 + ScrollHorizontal）
- Modify: `desktop/app.go`（`unlocked`、`paramSetSel`、`paramSets/envEdit`、`selectedReport` 等指向「参数集页 / 环境页 / 报告页」的注释）
- Modify: `desktop/sidebar_test.go:13,42`、`desktop/sidebar_test.go:340`（「五项」→ 三项；`openEnv` 的用法换成 `requestDrawer`）
- Test: `desktop/identity_test.go`

- [ ] **Step 1:** 写 `TestPasswordHintPointsAtDrawer`：用户名由环境给的参数集，渲染参数视图，断言 `tt.HasText(msgPasswordInDrawer())` 且没有任何文字含「「环境」页」。
- [ ] **Step 2:** 跑 `go test ./desktop/ -run TestPasswordHintPointsAtDrawer`，应 FAIL。
- [ ] **Step 3:** 改文案；删上列死代码与字段；改注释。`grep -rn '参数集页\|环境页\|报告页\|旧页面\|五项' desktop/*.go` 剩下的每一处都要么改掉、要么是有意的历史说明（在 ledger 记一句）。
- [ ] **Step 4:** `go build ./... && go vet ./desktop/ && go test ./desktop/` 全过；`grep -rn 'msgEnvsTitle\|msgNoEnvsYet\|msgPickEnv\|msgParamSetsTitle\|msgNoLibraryForParamSets\|msgWarningLabel' desktop` 无输出。

### Task 2: 原子写合成一个，改名前 Sync

**Files:**
- Create: `core/fsutil/atomic.go`、`core/fsutil/atomic_test.go`
- Modify: `core/config/save.go:68-87`、`core/plan/plan.go:165-184`、`core/paramset/edit.go:~290-312`、`core/creds/passwords.go:~180-202`（四份各自的临时文件 + 改名换成调用）

**Interfaces:**
- Produces: `func WriteAtomic(path string, data []byte, perm os.FileMode) error` —— 同目录 CreateTemp、Write、`Sync`、Close、`Chmod(perm)`、Rename；目录不存在时 `MkdirAll(dir, 0o755)`。

- [ ] **Step 1:** 写 `TestWriteAtomicReplacesWhole`（写两次，读回第二次内容；目录里没有遗留 `.*` 临时文件）与 `TestWriteAtomicPerm`（perm 0o600 写出的文件 `Mode().Perm() == 0o600`；0o644 同理）。
- [ ] **Step 2:** 跑 `go test ./core/fsutil/`，FAIL（未定义）。实现后再临时去掉 `Chmod` 看 `TestWriteAtomicPerm` 红一次。
- [ ] **Step 3:** 实现；四处调用：配置、计划、参数集用 0o644，凭据文件用 0o600（保持它原来「从没有一刻对别人可读」的注释成立——CreateTemp 本来就是 0600，Chmod 在改名前做）。
- [ ] **Step 4:** `go test ./core/...` 全过；`grep -rn 'CreateTemp' core | grep -v _test` 只剩 `core/fsutil`。

### Task 3: `Validate` 的错误带字段；保存的连接拒绝 credentialRef；表单当场查模板

**Files:**
- Modify: `core/config/connect_validate.go`（错误类型）
- Modify: `desktop/connectform.go`（把 `*config.FieldError` 映射到表单字段键；`connection()` 里调 `Validate(true)`）
- Test: `core/config/connect_test.go`、`desktop/connectform_test.go`

**Interfaces:**
- Produces: `type FieldError struct{ Field, Msg string }`，`func (e *FieldError) Error() string { return e.Msg }`。`ConnectParams.Validate` 所有返回的错误都是 `*FieldError`，Field 用 YAML 路径（`port`、`clientId`、`tlsOptions.caFile`、`will.topic`、`credentialRef` …）。现有错误文案不变。

- [ ] **Step 1:** core 测试：`TestValidateErrorsNameTheField`（表驱动：端口 0 → `port`；`tlsOptions.caFile` 含 `{{` → `tlsOptions.caFile`；clientId 模板不闭合 → `clientId`；`errors.As` 取 `*FieldError`）；`TestConcreteRejectsCredentialRef`（`Validate(true)` 且 `CredentialRef: "x"` → Field `credentialRef`；`Validate(false)` 照旧放过）。
- [ ] **Step 2:** 跑 `go test ./core/config/ -run 'TestValidateErrorsNameTheField|TestConcreteRejectsCredentialRef'`，FAIL。
- [ ] **Step 3:** 实现。`Validate(true)` 遇到 `CredentialRef != ""` 报「保存的连接不用 credentialRef：在连接里直接填用户名和密码」（`msgNoCredRefInConnection()`）。
- [ ] **Step 4:** desktop 测试：`TestConnectFormMarksTLSField`（mqtts、CA 文件填 `{{params.ca}}`，点保存 → `formErrField` 是 CA 文件那一格的键，该输入框描红）；`TestConnectFormChecksTemplateBeforeSave`（clientId 填 `{{params.x}}`，在不调用 `SaveConnections` 的路径上——`connection()`——就报错并描红 clientId）。
- [ ] **Step 5:** 跑，FAIL；实现映射（YAML 路径 → 表单字段键的一张表，放在 connectform.go 里 `formFieldOf(field string) string`）；全过。

### Task 4: mqttx：WS 不走代理；testbroker 竞态

**Files:**
- Modify: `core/mqttx/ws.go:19-28`（`d.Proxy = nil`）；`core/mqttx/v311.go`（paho.mqtt.golang 的 ws 选项同样不走代理，查它的 `WebsocketOptions` / `SetWebsocketOptions`）
- Modify: `core/mqttx/testbroker/broker.go`（若竞态可在我们这侧消掉）
- Test: `core/mqttx/client_test.go`

- [ ] **Step 1:** 写 `TestWSIgnoresProxyEnv`：`t.Setenv("HTTP_PROXY", "http://127.0.0.1:1")`、`t.Setenv("NO_PROXY", "")`，对 testbroker 的 ws 监听分别用 v5 和 3.1.1 连接，断言连上。
- [ ] **Step 2:** 跑，FAIL（v5 经代理连不上）。
- [ ] **Step 3:** 实现两条路径不走代理（与 TCP/TLS 一致：MQTT 客户端不读 HTTP 代理变量）。
- [ ] **Step 4:** `go test -race ./core/mqttx/testbroker/ -count=3`：看竞态栈。两边都在 mochi 内部、我们这侧无法排序的 → ledger 写 `struck: mochi 内部，测试专用` 并在 `broker.go` 的 `Close` 上加一行注释说明；若是我们的 `Close` 早于 WS handler 返回，等 handler 退出后再关。

### Task 5: 工作台连接：切传输的提示、读失败重试、换目录留草稿、缺密码提示

**Files:**
- Modify: `desktop/connectform.go`（传输选择旁的提示）
- Modify: `desktop/mock_connect.go:1935-1954`（`attachConnStore`）、`desktop/shell.go`（`reload`）
- Modify: `desktop/bridge.go:84-108`（`sessionFromEnv` 的缺密码提示）
- Test: `desktop/connectform_test.go`、`desktop/mock_connect_test.go`、`desktop/bridge_test.go`

**Interfaces:**
- Produces: `func (a *app) sessionFromEnv(envID, setID string) (cn mockConn, pw, note, blocked string)` —— note 非空时由 `openInWorkbench` / `fillFromEnv` 放进会话的 `s.note`。

- [ ] **Step 1:** `TestSwitchingAwayFromTLSWarns`：表单 mqtts 且填了 CA 文件，切到 mqtt → 出现 `msgTLSDroppedOnSave()`（「换成不加密的传输，保存时会丢掉 TLS 设置」）；ws + 路径切 mqtt → `msgPathDroppedOnSave()`。切回去提示消失、值还在。
- [ ] **Step 2:** `TestConnStoreRetriesAfterReload`：connections.yaml 写坏 → 有 `loadErr`；修好文件后 `a.reload()` → 读到连接、`loadErr` 为空。（`reload` 在 `a.mock.conn.loadErr != ""` 时清 `loadedDir`。）
- [ ] **Step 3:** `TestSwitchDirKeepsDrafts`：目录 A 里新建一个没保存的草稿会话，换到目录 B（`a.lib.Dir` 变化后 `attachConnStore`）→ 草稿会话还在、标题不变；A 的保存的连接不在。草稿里 `FromEnv` 指向的环境在 B 不存在时照留（`fromEnvLabel` 已经对不存在的环境返回 ""）。
- [ ] **Step 4:** `TestOpenFromEnvWithoutPasswordNotes`：环境有用户名、密码库没有对应密码 → 打开的会话 `s.note == msgNoPasswordForEnv(envName)`（「这个环境没存密码，连接会不带密码」）；有密码时 note 为空。
- [ ] **Step 5:** 逐个跑看 FAIL → 实现 → `go test ./desktop/` 全过。

### Task 6: 巡检：重新载入放掉在途、挂住的最终显示失败、下钻不显示旧 Detail、读屏标签

**Files:**
- Modify: `desktop/health.go`、`desktop/app.go`（新字段）、`desktop/shell.go`（`reload`）
- Modify: `desktop/conndetail.go:44-73`、`desktop/matrixgrid.go:255-285`（`connLayerCell`）
- Test: `desktop/health_test.go`、`desktop/conndetail_test.go`、`desktop/matrixgrid_test.go`

**Interfaces:**
- Produces: `app.healthCtx context.Context`、`app.healthCancel context.CancelFunc`。`startHealthCheck` 首次创建它们；goroutine 用 `r.Check(ctx, ask)`，交回时 `select { case ch <- b: case <-ctx.Done(): }`。`reload` 在重建 `*a` 之前调 `healthCancel()`。

- [ ] **Step 1:** `TestReloadReleasesInFlightChecks`：一个 accept 后不回包的 TCP 监听做 10 个环境的地址，`startHealthCheck` 10 次单个 ID（>8 个 batch），`a.reload()`，然后 `runtime.NumGoroutine()` 在 2 秒内回到起点附近（用 `eventually` 轮询）。
- [ ] **Step 2:** `TestHungCheckEndsInFailure`：同样的不回包监听、环境连接超时设小（看 `ConnectParams` 的超时字段），`startHealthCheck`，轮询 `drainHealth` 直到 `!a.health[id].Checking`；断言 `Connected == false` 且 `Error != ""`，列头 `healthLine` 是失败色。
- [ ] **Step 3:** `TestConnDetailHidesOldDetailWhileChecking`：health 里有一次带 `Detail` 的失败，再置 `Checking: true` → 下钻里看不到那段 Detail。`TestConnDetailCollapsed`：有 Detail 时默认只显示一个「详情」展开按钮（`msgShowDetail()`），点开才出现 Detail 文本。
- [ ] **Step 4:** `TestConnCellLabelCarriesReason`：失败格子的 Label 含原因首行；可连格子的 Label 含 `msgLatency(...)`（`Label(tip)`，tip 已经拼好）。
- [ ] **Step 5:** 逐个 FAIL → 实现 → `go test ./desktop/ -race -run 'Health|ConnDetail|ConnCell|Reload'` 全过。

### Task 7: 矩阵列头与抽屉

**Files:**
- Modify: `desktop/matrixgrid.go`（`envHeaderCard`）
- Modify: `desktop/shell.go`（`view` 的内容区：矩阵页时抽屉放在 16px 内边距外面）、`desktop/shell.go:reportSection`（不再画抽屉）
- Modify: `desktop/drawer.go`（`lensValues`、`lensSection`、本轮计数）
- Modify: `desktop/matrix.go`（`matrixView` 里 `selectedConn` 不在 `m.Envs` 时清掉）
- Test: `desktop/matrixgrid_test.go`、`desktop/drawer_test.go`、`desktop/conndetail_test.go`

**Interfaces:**
- Produces: `lensValue` 加字段 `Muted bool`（值来自「所有环境」或环境自己 —— 即不是「这个环境」那一层 —— 或自动 / 匿名时为 true）。`lensValues` 在身份两行后多一行密码：`msgPasswordLabel()`，值为 `msgPasswordSetCell()` / `msgPasswordUnsetCell()`，From 与用户名同层；用户名为空（匿名）时值为 `msgNoPasswordNeeded()`（「匿名，不用密码」）且 Muted。密码是否存在用 `a.hasPassword(who.PasswordKey)`，所以密码行由 `lensSection` 拼进来，`lensValues` 保持纯函数只给前两行与参数。

- [ ] **Step 1:** `TestEnvHeadTooltipIsAddress`：列头 Tooltip 是 `transport://host:port[path]`（`msgEnvAddress(e)`，复用工作台显示地址的写法，若已有就用）；没填 host 的环境 Tooltip 是 `msgEnvNoHost()`。
- [ ] **Step 2:** `TestUnlockedProtectedHeadIsMarked`：受保护环境 `a.unlocked[id] = true` → 列头标题前缀 `🔓`，读屏 Label 含 `msgUnlockedThisRun()`（「本轮已解锁」）；未解锁仍是 `🔒`。
- [ ] **Step 3:** `TestDrawerFlushRight`：窗口 1100×720、抽屉打开，`env-drawer` 元素的右边界 == 窗口宽；替换 `TestManyEnvsScrollNotClip` 里不会失败的像素检查：矩阵横向滚动区的右边界 ≤ 抽屉左边界（无抽屉时 ≤ 窗口宽 − 16）。先把抽屉宽改大临时验证新断言会红。
- [ ] **Step 4:** `TestLensFallbackMuted` 与 `TestLensPasswordRowFollowsUsername`：「这个环境」层给的值不淡显，「所有环境」/「环境」层给的淡显；用户名由参数集给且有密码 → 「•••• 已设置」；匿名 → 「匿名，不用密码」淡显。
- [ ] **Step 5:** `TestDrawerCountsNameTheReport`：本次运行时计数行以 `msgCountsOf(rep.Label)` 开头（「本次运行：…」）；选中存档时是那份存档的 Label。
- [ ] **Step 6:** `TestSelectedConnClearedWhenColumnLeaves`：选中 alpha 的连接层下钻，换到不含 alpha 的计划 → 下一帧 `a.selectedConn == ""`，下钻不画。
- [ ] **Step 7:** 逐个 FAIL → 实现 → `go test ./desktop/` 全过。

### Task 8: 删除环境与重新载入

**Files:**
- Modify: `desktop/envs.go:95-101,498-516`（`msgDeleteEnvAsk`、`askDeleteEnv`）、`desktop/matrixgrid.go`（`headMenu` 的删除项运行中禁用）
- Modify: `desktop/shell.go`（`reload` 带上 `matrixMode`；菜单的 ⌘R 走 `requestReload`）
- Test: `desktop/envs_test.go`、`desktop/reload_ui_test.go`

**Interfaces:**
- Produces: `func (a *app) requestReload()` —— 抽屉 `drawerDirty()` 或参数视图有未提交的格子编辑（`a.paramSets.cell != nil` 等现有的编辑中状态）时 `askConfirm(msgReloadDiscards(), "", msgDiscard(), a.reload)`，否则直接 `a.reload()`。菜单项 Click 调它。

- [ ] **Step 1:** `TestDeleteProtectedEnvSaysSo`：受保护环境的删除确认标题是 `msgDeleteProtectedEnvAsk(name)`（「删除受保护的环境「X」？」），detail 第一句说明它是受保护的、它的钥匙串密码一起删；普通环境的标题不变。
- [ ] **Step 2:** `TestDeleteEnvDisabledWhileRunning`：`a.running = true` 时列头菜单的删除项是禁用的（`menuEntry` 的禁用位 —— 看 `rowmenu.go` 有没有；没有就在 `menuEntry` 上加 `disabled bool`，计划行菜单同用）；直接调 `askDeleteEnv` 也不弹确认、给 `msgNoDeleteWhileRunning()`。
- [ ] **Step 3:** `TestReloadKeepsMatrixMode`：`matrixMode = modeParams`，`reload()` 后仍是 `modeParams`。
- [ ] **Step 4:** `TestReloadAsksBeforeDroppingDrawerEdits`：抽屉里改了名字没存，`requestReload()` → 弹确认；点取消 → 草稿还在；再来一次点放弃 → 已重新载入。抽屉没改动时 `requestReload()` 直接载入。
- [ ] **Step 5:** 逐个 FAIL → 实现 → `go test ./desktop/` 全过。

### Task 9: 桥：存成环境、复现、复制环境

**Files:**
- Modify: `desktop/saveenv.go:106-123`
- Modify: `desktop/bridge.go:262-344`（`reproduce`、`reproduceButton`）、`desktop/app.go`（`reproNote` 换类型）
- Modify: `desktop/drawer.go:73-83` 与调用处 `desktop/matrix.go:300`、`desktop/matrixgrid.go:183,332`
- Test: `desktop/saveenv_test.go`、`desktop/bridge_test.go`、`desktop/drawer_test.go`

**Interfaces:**
- Produces: `requestNewEnv(region string)` 与 `requestCopyEnv(from config.Environment)`（替换原来的 `requestNewEnv(region, from *config.Environment)`）。`app.reproNote` 改为 `reproNote struct{ cell cellKey; text string }`，只在 `*a.selectedCell == reproNote.cell` 时显示。

- [ ] **Step 1:** `TestSaveAsEnvPasswordFailureStillOpensDrawer`：`setPassword` 注入失败（看 `passwords.go` 现有的测试替身），`commitSaveAsEnv` → 环境已在 `a.lib.Cfg`、面板已关、抽屉打开在新环境上、抽屉里显示 `msgEnvSavedPasswordFailed(err)`（「环境已保存，密码没存上：…。在这里重新输入密码」，放进 `a.envEdit.err`，`errField` 指密码框）。
- [ ] **Step 2:** `TestReproduceCarriesQoSRetain`：失败那一步 `publish.qos: 2, retain: true` → 会话 `pubQoS == 2 && pubRetain`。`TestReproduceCorrelationNotes`：失败那一步 `wait.mode: correlation` → `s.note == msgCorrelationByHand()`（「这一步按关联数据认领回包，工作台里要自己看回包」），且不加订阅。
- [ ] **Step 3:** `TestReproNoteFollowsCell`：格子 A 复现失败留下原因，选格子 B → 不显示那句原因；回到 A 也不显示（换格子即清）。
- [ ] **Step 4:** `TestCopyEnvKeepsRegion`：从「美国」的环境复制 → 草稿 region 是「美国」（来自 from 本身）；`requestNewEnv("欧洲")` → region「欧洲」。
- [ ] **Step 5:** 逐个 FAIL → 实现 → `go test ./... && go vet ./... && go test -race ./desktop/` 全过。

---

## 结束

- 派一个 Opus 审查整批（看 31 条对照表是否每条都有落点或 struck 理由）→ 一轮修复。
- 更新 `docs/superpowers/2026-11-26-remaining-work.md` §2：修掉的划线，struck 的写原因。
- 问使用者提交方式。

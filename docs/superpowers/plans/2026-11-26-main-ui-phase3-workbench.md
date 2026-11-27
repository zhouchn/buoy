# 主界面改版 · 第 3 期：工作台的来源与两座桥 Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 矩阵与工作台打通：列头菜单与抽屉里「在工作台打开」、失败格子「在工作台复现」、工作台从环境填入连接参数、临时连接「存成环境」。

**Architecture:** 连接参数的互转用已实现的 `engine.ConnectionFromEnv` / `engine.EnvFromConnection`（core/engine/convert.go）。工作台会话仍是 mock（不真连，spec 统一连接参数 §2 非目标），这里只决定会话**从哪来、带着什么**。从环境来的密码只放进会话的内存（`connSession.pass`），不写任何存储——会话没保存就不该留下密码。列头菜单沿用侧栏行菜单的 `rowmenu.go` 模式（悬停出 ⋯、右键同一菜单）。

**Tech Stack:** Go 1.27，mygo/ui，core/engine、core/paramset、core/vars。

**Spec:** `docs/superpowers/specs/2026-11-25-main-ui-redesign-design.md`（§5.2 列头菜单、§5.4 抽屉底部、§6.1、§6.2、§7 两座桥、§10 复现预填）。

**本期不做：**
- §7 第三座桥「存成用例 → 在矩阵里跑」：代码里没有写回用例文件的接口，工作台的「存成用例」还是只跳页的 mock。真正存用例（写 suites/*.yaml、可视化断言生成）是设计文档 M4 的一块，单独立项；这座桥跟它一起做。〔计划的决定〕
- 工作台多环境泳道（spec §2 非目标）。
- 计划进侧栏、「看哪一份」进工具栏（第 4 期）。

## Global Constraints

- 用户可见文字集中在各文件顶部的 `msgXxx()` 函数，中文。
- 从环境打开工作台用的参数集：有透镜用透镜；没有透镜时在抽屉里选（只列 `Applies(env)` 的参数集），不替人猜。
- 透镜不适用于这个环境、或 `ConnectionFromEnv` 返回阻塞原因：不开会话，在抽屉里显示原因。
- 从受保护环境打开的会话 `Protected = true`：发布要「本轮解锁」（已实现的执行锁），密码只在会话内存里。
- 会话从环境来时，`FromEnv` 记来源，标题下显示「来自 {环境}」（已实现）。
- 「存成环境」只给不是从环境来的会话（`FromEnv == ""`）；可改写成模板的只有 clientId、用户名、遗嘱主题、遗嘱内容（spec 统一连接参数 §5.4），逐项由人改，不自动猜。
- 删除环境从抽屉底部挪回列头菜单（第 2 期 ledger 的临时安排到此为止）。

## Review Focus

1. **透镜参数集不在这个环境上跑**：「在工作台打开」不开会话，抽屉里写出原因；不拿别的参数集顶替。→ Task 2 `TestOpenInWorkbenchLensNotApplicable`
2. **从受保护环境打开**：会话受保护、发布被锁；密码没有出现在 `credentials.yaml` 也没写进钥匙串。→ Task 2 `TestOpenProtectedEnvKeepsPasswordInMemory`
3. **复现一个连接就失败、没有任何步骤发出的格子**：照样开会话（订阅与发布框留空），并说明「这一格没有发出过消息」，不 panic。→ Task 4 `TestReproduceWithoutSentStep`
4. **复现时等待主题引用了上一步的响应（`{{steps.1.response…}}`）**：留模板原文并提示「这一项要手动填」，不把半渲染的主题拿去订阅。→ Task 4 `TestReproduceKeepsUnrenderableTopic`
5. **存成环境时把用户名改写成带非法写法的模板，或缺区域**：报出原因，什么都不存，连接也不变。→ Task 5 `TestSaveAsEnvRejectsBadRewrite`

---

### Task 1: 列头菜单；抽屉的新建与复制入口拆开

**Files:**
- Modify: `desktop/matrixgrid.go`（`envHeaderCard` 加 ⋯ 与右键菜单）、`desktop/drawer.go`（`requestDrawer` 只管已有环境与关闭；新增 `requestNewEnv`；删掉底部「删除环境」按钮）、`desktop/matrix.go` 与 `desktop/matrixgrid.go` 里调 `requestDrawer(newEnvDrawer, …)` 的地方
- Test: `desktop/drawer_test.go`、`desktop/matrixgrid_test.go`、`desktop/envs_test.go`（`clickEnvMenuDelete` 改走列头菜单）

**Interfaces:**
- Consumes: `rowmenu.go` 的 `rowMenu`、`moreButton`、`rowMenuPopover`、`menuEntry`；现有 `startNewEnv(from *config.Environment)`、`askDeleteEnv(id)`、`startHealthCheck`
- Produces:
  - `func (a *app) requestDrawer(id string)`——打开已有环境 `id`，`""` 关闭；有未保存改动先问（行为同第 1、2 期）
  - `func (a *app) requestNewEnv(region string, from *config.Environment)`——抽屉里新建（`from` 非空即复制，名字「{原名} 副本」由 `startNewEnv` 给），同样先问
  - `app.headMenu rowMenu`——列头菜单状态
  - 列头菜单项（`menuEntry`）：`msgOpenInWorkbench()`「在工作台打开」（Task 2 接上；本任务先调 `a.openInWorkbenchFromHead(e.ID)` 的空实现）、`msgCheckColumn()`「巡检这一列」、`msgCopyEnv()`「复制环境」、`msgDeleteEnvButton()`「删除环境」（危险项）
  - 只读库（`!a.envsWritable()`）时只有前两项

- [ ] **Step 1: 写失败的测试**

```go
func TestHeadMenuItems(t *testing.T)
// 右键 alpha 的列头（tt.RightClick(msgEnvHeaderLabel("alpha"))）→ 菜单里有四项文字。

func TestHeadMenuCheckColumn(t *testing.T)
// 选「巡检这一列」→ a.health["alpha"].Checking 为真，其余列不变。

func TestHeadMenuCopyEnv(t *testing.T)
// 选「复制环境」→ a.drawerEnv == newEnvDrawer，a.envEdit.draft.name == msgCopyName("alpha")，host 与 alpha 相同。

func TestDrawerHasNoDeleteButton(t *testing.T)
// 抽屉开在 alpha（窗口拉高到 1800）→ 没有 msgDeleteEnvButton() 文字。
```

现有三条删除环境的测试（`TestDeleteEnvBlockedBySetOnlyOnIt`、`TestDeleteEnvCleansSetsAfterConfirm`、调用 `clickEnvMenuDelete` 的其它测试）只改辅助函数：`clickEnvMenuDelete` 改为右键列头、点「删除环境」。所有 `requestDrawer(newEnvDrawer, r)` 的调用改为 `requestNewEnv(r, nil)`，`requestDrawer(id, "")` 改为 `requestDrawer(id)`。

- [ ] **Step 2: 跑测试确认失败**：`go test ./desktop/ -run 'TestHeadMenu|TestDrawerHasNoDeleteButton' -v` → FAIL
- [ ] **Step 3: 实现**
- [ ] **Step 4: 跑测试确认通过**：`go test ./desktop/` → PASS
- [ ] **Step 5: Commit**：`git commit -m "feat(desktop): 矩阵列头菜单：在工作台打开、巡检这一列、复制、删除"`

---

### Task 2: 在工作台打开

**Files:**
- Create: `desktop/bridge.go`、`desktop/bridge_test.go`
- Modify: `desktop/drawer.go`（抽屉底部「在工作台打开」按钮与没有透镜时的参数集选择、原因提示）、`desktop/mock_connect.go`（新增 `openSession`）

**Interfaces:**
- Consumes: `engine.ConnectionFromEnv(e, s, sysenv, newID, pw, prefix) (config.Connection, string, error)`；`lensSet()`；`mockConnOf(config.Connection)`；`mockConnState.newDraft(cn mockConn) string`；`a.passwords()`（只读一次密码）
- Produces:
  - `type memPasswords struct{ src interface{ Get(key string) (string, error) }; got map[string]string }`——实现 `engine.PasswordStore`：`Get` 读真实存储（`a.passwords()`），`Set` 只记进 `got`，不落盘
  - `func (a *app) openInWorkbench(envID, setID string) (blocked string)`——用 `ConnectionFromEnv` 建一条**未保存**的会话（`newDraft`），把 `memPasswords.got` 里的密码放进 `connSession.pass`，`a.section = "connect"`，选中它；阻塞时不建会话、返回原因
  - `func (a *app) openInWorkbenchFromHead(envID string)`——有透镜直接 `openInWorkbench(envID, lens.ID)`；没有透镜就 `requestDrawer(envID)` 并 `a.drawerPickSet = true`（抽屉里出现参数集选择）
  - 抽屉底部：按钮 `msgOpenInWorkbench()`；`a.drawerPickSet` 为真或没有透镜时，按钮左边一个只列适用参数集的下拉（`ui.PopoverMenuButton`，选了即打开）；`a.drawerNote string` 显示上次打开失败的原因（换环境、关抽屉时清空）
  - `func msgSetNotApplicable(set, env string) string`「参数集「{set}」不在 {env} 上跑」

- [ ] **Step 1: 写失败的测试**

```go
func TestOpenInWorkbenchFromEnv(t *testing.T)
// 透镜 s1（给 alpha 一个 sn），alpha 的 clientId 模板 "{{params.sn}}-buoy"：
// openInWorkbench("alpha","s1") 返回 "" → a.section=="connect"，当前会话的 form.clientID == "SN…-buoy"，
// form.FromEnv=="alpha"，会话未保存（!isSaved）。

func TestOpenInWorkbenchLensNotApplicable(t *testing.T)
// s1 只列 beta；从 alpha 的列头菜单点「在工作台打开」→ section 仍是 reports，抽屉开在 alpha，
// HasText(msgSetNotApplicable("…","alpha"))，会话数没变。

func TestOpenInWorkbenchNoLensPicksInDrawer(t *testing.T)
// 两个参数集全选（无透镜）→ 菜单点「在工作台打开」→ 抽屉开、a.drawerPickSet 为真；
// 在下拉里选 s2 → section=="connect"。

func TestOpenProtectedEnvKeepsPasswordInMemory(t *testing.T)
// gamma 受保护，env/gamma 密码 "prod-pw"（写进假钥匙串）→ 打开后会话 form.Protected、s.pass=="prod-pw"；
// credentials.yaml 不含 "prod-pw"；假钥匙串里没有任何 conn/ 开头的键。
```

- [ ] **Step 2: 跑测试确认失败**：`go test ./desktop/ -run 'TestOpenInWorkbench|TestOpenProtectedEnv' -v` → FAIL
- [ ] **Step 3: 实现**——`newID` 用 `config.NewConnectionID(m.isSaved)`；会话不保存，所以 `memPasswords` 拦下的密码只进 `s.pass`，`s.passKept = false`。
- [ ] **Step 4: 跑测试确认通过**：`go test ./desktop/` → PASS
- [ ] **Step 5: Commit**：`git commit -m "feat(desktop): 从矩阵在工作台打开一个环境"`

---

### Task 3: 工作台从环境填入

**Files:**
- Modify: `desktop/mock_connect.go`（`mockConnForm` 顶部，未保存且未连过的会话多一行「从环境填入」）
- Test: `desktop/bridge_test.go`

**Interfaces:**
- Consumes: Task 2 的 `memPasswords`；`engine.ConnectionFromEnv`
- Produces:
  - 表单顶部一行：环境 ▾（全部环境）+ 参数集 ▾（只列适用的）+ 按钮 `msgFillFromEnv()`「填入」；只在 `!m.isSaved(s.id) && !s.hasSession()` 时出现
  - `func (a *app) fillFromEnv(s *connSession, envID, setID string) (blocked string)`——用 `ConnectionFromEnv` 的结果整份替换 `s.form`（保留会话 ID 与名字，名字为空时取连接名），密码进 `s.pass`；阻塞时表单不变，原因写进 `s.formErr`
  - 会话状态 `connSession.fillEnv, fillSet string`（两个下拉的选择）

- [ ] **Step 1: 写失败的测试**

```go
func TestFillFromEnvReplacesForm(t *testing.T)
// 新建会话 → fillFromEnv(s,"alpha","s1") → s.form.host == alpha 的 host，s.form.FromEnv=="alpha"，s.id 不变。

func TestFillFromEnvBlockedKeepsForm(t *testing.T)
// 缺参数 → 返回非空，s.form 与之前相同，s.formErr 含缺的参数名。

func TestFillRowOnlyOnFreshDrafts(t *testing.T)
// 保存过的连接、或连过的会话：HasText(msgFillFromEnv()) 为假；新建的未连会话：为真。
```

- [ ] **Step 2–4:** `go test ./desktop/ -run 'TestFillFromEnv|TestFillRow' -v` → FAIL，实现，PASS；`go test ./desktop/` → PASS
- [ ] **Step 5: Commit**：`git commit -m "feat(desktop): 工作台新连接可从环境与参数集填入"`

---

### Task 4: 在工作台复现

**Files:**
- Modify: `desktop/bridge.go`、`desktop/lane.go`（`laneView` 末尾加按钮）、`desktop/mock_connect.go`（会话的 `note` 显示）
- Test: `desktop/bridge_test.go`

**Interfaces:**
- Consumes: Task 2 的 `openInWorkbench`；`reportView.Runs []engine.CaseRun`（`Steps[i].Sent *message.Message`、`Status`）；`a.lib.PlanCases` / suite 里的 `Case.Steps[i].Wait.Topic`；`vars.Render(tmpl, vars.Scope{Params, SysEnv})`、`vars.ParamRefs`
- Produces:
  - 下钻区（泳道下方、失败格子）按钮 `msgReproduce()`「在工作台复现」；只在格子状态是失败、超时、错误时出现
  - `func (a *app) reproduce(rep reportView, k cellKey) (blocked string)`——`openInWorkbench(k.EnvID, k.ParamSetID)` 后：取第一个状态不是通过的步骤 i；`Sent != nil` 时 `s.pubTopic, s.pubBody = Sent.Topic, string(Sent.Raw)`；等待主题 = 用例第 i 步 `Wait.Topic` 用 `overlay(env.Params, set.For(env))` 渲染——成功则 `s.subs = []mockSub{{Topic: t, QoS: 1}}`，含 `{{steps.` 或渲染失败则不订阅、`s.note = msgFillByHand(原文)`「等待的主题引用了前面步骤的结果，要手动填：{原文}」；没有任何 `Sent` 时 `s.note = msgNothingSent()`「这一格没有发出过消息，发布框留空」
  - `connSession.note string`——会话页顶部的一行提示（表单页与消息流页都显示），新会话清空
  - 复现的会话**不自动连接**：人看一眼预填的东西再点连接。〔计划的决定：自动连上受保护环境就是替人越过了一步〕

- [ ] **Step 1: 写失败的测试**

```go
func TestReproducePrefillsPublishAndSubscribe(t *testing.T)
// 本次运行的 Runs 里一格 c1/s1/alpha：Steps[0] Pass，Steps[1] Fail，Sent{Topic:"d/SN1/cfg/get", Raw:`{"v":2}`}；
// 用例 c1 第 2 步 Wait.Topic "d/{{params.sn}}/cfg"，s1 给 alpha sn=SN1 →
// reproduce 后 s.pubTopic=="d/SN1/cfg/get"，s.pubBody==`{"v":2}`，s.subs[0].Topic=="d/SN1/cfg"，s.phase==connIdle。

func TestReproduceWithoutSentStep(t *testing.T)
// Runs 里这一格 Status Error、Steps 为空 → 会话建好，pubTopic 为空，s.note==msgNothingSent()，不 panic。

func TestReproduceKeepsUnrenderableTopic(t *testing.T)
// Wait.Topic "d/{{steps.1.response.id}}" → s.subs 为空，s.note 含原文。

func TestReproduceButtonOnlyOnFailures(t *testing.T)
// 选中一个 Pass 格子：没有 msgReproduce()；选中 Fail 格子：有。
```

- [ ] **Step 2–4:** `go test ./desktop/ -run 'TestReproduce' -v` → FAIL，实现，PASS；`go test ./desktop/` → PASS
- [ ] **Step 5: Commit**：`git commit -m "feat(desktop): 失败格子一步进工作台复现"`

---

### Task 5: 存成环境

**Files:**
- Create: `desktop/saveenv.go`、`desktop/saveenv_test.go`
- Modify: `desktop/mock_connect.go`（表单页按钮行、会话页顶栏各加「存成环境」）

**Interfaces:**
- Consumes: `engine.EnvFromConnection(c, name, region, stage, rewrites, taken, protected, pw) (config.Environment, error)`、`engine.Rewrite{Field, Template}`；`mockConn.connection()`；`a.saveEnvs`；`a.passwords()`；`requestDrawer(id)`
- Produces:
  - `type saveEnvDraft struct { open bool; name, region, stage string; protected bool; clientID, username, willTopic, willPayload string; err string }`，挂在 `connSession.saveEnv`
  - 打开时四个可改写字段预填当前值；人改成什么就是什么，与原值不同的才成为 `Rewrite`
  - `func (a *app) commitSaveAsEnv(s *connSession) error`——区域必填（`msgRegionRequired()`「要填区域：新环境放在矩阵的哪一组」）。密码：保存过的连接从 `conn/<id>` 读；没保存的会话用 `s.pass`——交给 `EnvFromConnection` 的 `PasswordStore` 适配器在 `Get(ConnPasswordKey(id))` 时返回它，`Set` 写进真实存储（`env/<新ID>`，受保护只进钥匙串）。成功后 `saveEnvs` 追加新环境、`a.section = "reports"`、`requestDrawer(新ID)`
  - 按钮只在 `s.form.FromEnv == ""` 时出现

- [ ] **Step 1: 写失败的测试**

```go
func TestSaveAsEnvAppliesRewritesAndOpensDrawer(t *testing.T)
// 临时会话 host "lab.local"、clientID "SN1-buoy"、用户名 "u"、pass "pw"；
// 存成环境：区域 "lab"、clientID 改成 "{{params.sn}}-buoy" → 环境文件多一个 region=lab 的环境，Connect.ClientID 是模板；
// env/<新ID> 的密码是 "pw"；a.section=="reports"，a.drawerEnv==新ID。

func TestSaveAsEnvRejectsBadRewrite(t *testing.T)
// 区域留空 → err==msgRegionRequired()，环境数不变；
// 用户名改成 "{{params" → err 非空，环境数不变，s.form 不变。

func TestSaveAsEnvOnlyForNonEnvSessions(t *testing.T)
// FromEnv=="alpha" 的会话：没有「存成环境」；临时会话：有。

func TestSaveAsProtectedEnvKeychainOnly(t *testing.T)
// 勾受保护 → 密码进假钥匙串，credentials.yaml 不含它。
```

- [ ] **Step 2–4:** `go test ./desktop/ -run 'TestSaveAsEnv|TestSaveAsProtected' -v` → FAIL，实现，PASS；`go test ./... && go vet ./... && go test -race ./desktop/` → PASS
- [ ] **Step 5: Commit**：`git commit -m "feat(desktop): 工作台的临时连接存成环境"`

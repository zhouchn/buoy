# 环境 / 参数集概念模型 Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 把 spec §7.11 的概念模型落进代码：「目标」改为「环境」，参数集按环境分层并决定适用范围，`{{inputs.x}}` / `{{env.x}}` 合并为 `{{params.x}}`，环境连接参数可引用参数，解锁按环境，桌面端「目标」项取消、参数集页画成以环境为列的表。

**Architecture:** 先做一次纯机械改名（Target → Environment），让后续每个任务的 diff 只含语义变化。然后自底向上：`core/config` → `core/vars` → `core/suite` → `core/paramset` → `core/engine` → `cli` → `desktop`。每层改完自己的测试全绿再进下一层；`go build ./...` 在每个任务结束时都必须通过。

**Tech Stack:** Go 1.x、`gopkg.in/yaml.v3`、`gopls rename`（机械改名）、MyGo `ui` 包（桌面端）。

**Spec:** `docs/superpowers/specs/2026-11-05-buoy-desktop-ui-design.md` §7.9、§7.11（以及 §7.2、§7.6、§7.7 的 2026-11-24 修订）

## Global Constraints

- 用户可见文案一律中文，集中在各包的 `msgXxx()` 函数里（项目现有约定）。
- 文中「目标」一律读作「环境」：用户可见文案、YAML 键、CLI 旗标、Go 标识符都改，不留翻译层。
- 模板命名空间只有三个根：`params`、`sysenv`、`steps`。`inputs`、`env` 废弃，遇到时报错并提示新写法，不静默兼容。
- 解析顺序（低→高）：用例 `inputs` 默认值 → 环境 `params` → 参数集 `params` → 参数集 `environments[envID]`。
- 参数集没有 `environments` 段 = 适用全部环境；有 = 只适用列出的。不适用的格子不跑、不产生 `CaseRun`、不计入摘要与归因。
- 环境连接参数里引用的参数缺值、或渲染结果为空串 → 该格 `Blocked`，原因写明「环境 X 的连接参数需要参数 k」，绝不拨号。
- 永远不向未解锁的受保护环境发消息（红线）。
- 载入时的配置问题给**警告**、不拒绝打开工作区（与 `checkPlans` 一致）；用例模板写错是**载入错误**（与现有 `templateFault` 一致）。
- 只在使用者同意后提交。每个任务末尾的「提交点」是建议的提交边界。

## Review Focus

1. **老工作区只有 `targets.yaml`**：应得到一句「targets.yaml 已改为 environments.yaml，格式见 …」的错误，而不是被当成空工作区打开。→ Task 2 测试 `TestLoadLegacyTargetsFile`，Task 8 测试 `TestLoadLibraryLegacyTargets`。
2. **凭据别名渲染成空串**（参数集给了 `account: ""`）：不能匿名连上去报绿，必须 Blocked。→ Task 6 测试 `TestRunCaseEmptyRenderedCredentialRefBlocks`。
3. **部分解锁**：解锁了 eu-prod、没解锁 us-prod，eu-prod 应当跑，us-prod 应当阻塞（旧实现两个都挡）。→ Task 6 测试 `TestRunUnlockIsPerEnvironment`，Task 8 测试 `TestStartRunPassesUnlockedEnvs`。
4. **用例仍写 `{{inputs.sn}}`**：载入时报错并给出 `{{params.sn}}`，而不是跑到一半报「无法识别的变量来源」。→ Task 4 测试 `TestValidateRejectsLegacyRoots`。
5. **参数集键拼错**（`SN` vs `sn`）且用例有默认值：应在载入时得到警告。→ Task 5 测试 `TestCheckUnknownKey`，Task 8 测试 `TestLoadLibraryParamSetWarnings`。

---

## 文件结构

| 文件 | 责任 | 动作 |
|---|---|---|
| `core/config/config.go` | 环境矩阵文件 `environments.yaml` 的模型、载入、校验 | 改 |
| `core/config/testdata/environments.yaml` 等 | 测试夹具 | 改名 + 改格式 |
| `core/vars/scope.go`、`render.go` | 模板根 `params`/`sysenv`/`steps`；`ParamRefs` | 改 |
| `core/suite/suite.go` | `Case.Templates()`；载入时拒绝旧根 | 改 |
| `core/paramset/paramset.go` | 新模型、`Applies`、`For`、`Check` | 改 |
| `core/engine/run.go`、`runner.go`、`result.go`、`event.go` | 按适用性展开、参数合并、连接参数渲染、按环境解锁 | 改 |
| `core/report/*.go` | 字段改名（含 JSON 键） | 改 |
| `cli/run.go`、`cli/main.go`、`cli/check.go` | 旗标、载入、警告 | 改 |
| `desktop/library.go` | 载入 `environments.yaml`、参数集校验警告 | 改 |
| `desktop/runner.go`、`app.go` | 按环境解锁 | 改 |
| `desktop/matrix.go` | 「不适用」格子 | 改 |
| `desktop/paramsets.go` | 参数集页：以环境为列的表、列头环境面板、本轮解锁 | 新建 |
| `desktop/mock.go`、`sidebar.go`、`shell.go` | 删「目标」项与参数集 mock | 改 |

**本计划不做**（理由写进 Task 9 的 spec 更新）：
- 「连接」页 `mockConn` 与 `config.ConnectParams` 合成一份：连接页本身是 mock 且整体延后（spec §7.4.1），接真实连接时一并做。
- 会话字段（keepalive、clean、遗嘱）进连接参数：spec 标为「待定」。
- 参数集表格的编辑（加键、改值、「+ 环境」、列头编辑）：所有配置页目前都只读，编辑是单独一轮。列头面板本轮只读，只有「本轮解锁」可操作。

---

### Task 1: 机械改名 Target → Environment

纯改名，不改任何行为。目的是让后面每个任务的 diff 只有语义变化。

**Files:**
- Modify: `core/config`, `core/engine`, `core/report`, `core/plan`, `cli`, `desktop` 下所有引用处（由 gopls 改）

**Interfaces:**
- Produces（后续任务都用这些名字）：
  - `config.Environment`（原 `Target`），`config.Config.Environments`（原 `Targets`），`(*Config).Environment(id) (Environment, bool)`（原 `Target`）
  - `engine.CaseRun.EnvID` / `.EnvLabels`，`engine.ConnResult.EnvID`，`engine.Event.EnvID`，`engine.RunOptions.EnvIDs`
  - `plan.Plan.Envs`（YAML 键 `environments`），`(Plan).IncludesEnv(id)`
  - `desktop.Library.PlanEnvs(p) []config.Environment`，`cellKey.EnvID`，`matrixModel.Envs`
  - report JSON：`env_id`（原 `target_id`）

- [ ] **Step 1: 用 gopls 逐个改名上面列出的标识符**

Run（每个标识符一次，位置用 `grep -n` 找到定义处）：`gopls rename -w core/config/config.go:<line>:<col> Environment` 等。
YAML / JSON tag 和 `msgXxx` 文案 gopls 不改，手工改：`plan.Plan` 的 `yaml:"targets"` → `yaml:"environments"`；report JSON `target_id` → `env_id`；所有用户可见文案里的「目标」→「环境」（`grep -rn '目标' --include='*.go'`，注释同步改）。

- [ ] **Step 2: 同步测试里断言的文案与 JSON 键**

Run: `grep -rn '目标\|target_id' --include='*_test.go' .`，逐处改成「环境」/`env_id`。

- [ ] **Step 3: 全量测试**

Run: `go build ./... && go test ./...`
Expected: 全部 PASS，与改名前的通过集合相同。

- [ ] **Step 4: 提交点** — `refactor: 目标改名为环境（纯改名）`

---

### Task 2: `environments.yaml` 与连接参数

**Files:**
- Modify: `core/config/config.go`
- Rename+rewrite: `core/config/testdata/targets.yaml` → `environments.yaml`；`duplicate_id.yaml`、`empty_id.yaml`、`invalid_protocol.yaml` 改为新格式
- Create: `core/config/testdata/legacy/targets.yaml`
- Test: `core/config/config_test.go`

**Interfaces:**
- Produces:
  ```go
  type ConnectParams struct {
      Host          string `yaml:"host"`
      Port          int    `yaml:"port"`
      TLS           bool   `yaml:"tls"`
      Protocol      string `yaml:"protocol"`
      ClientID      string `yaml:"clientId"`      // 可含 {{params.x}}；空 = 引擎按 clientIdPrefix 生成
      CredentialRef string `yaml:"credentialRef"` // 可含 {{params.x}}；空 = 匿名
  }
  type Environment struct {
      ID        string            `yaml:"id"`
      Labels    map[string]string `yaml:"labels"`
      Params    map[string]string `yaml:"params"`   // 环境共用参数（解析第 2 层）
      Connect   ConnectParams     `yaml:"connect"`
      Protected bool              `yaml:"protected"`
      TimeoutMS *int              `yaml:"timeoutMs"`
  }
  // Config.Environments []Environment `yaml:"environments"`；其余顶层字段不变
  func Load(path string) (*Config, error)            // 签名不变
  var ErrLegacyTargetsFile error                      // errors.Is 可判
  func LoadDir(dir string) (*Config, error)           // 读 dir/environments.yaml；不存在且 dir/targets.yaml 存在 → 包装 ErrLegacyTargetsFile；两者都不存在 → 空 Config, nil
  ```
  `BrokerConfig`、`Environment.Vars` 删除。

- [ ] **Step 1: 写失败测试**

```go
func TestLoadEnvironments(t *testing.T) // testdata/environments.yaml：2 个环境；
// envs[0].Connect.Host == "broker-a.example.com", .Port == 1883, .Protocol == "5",
// .ClientID == "{{params.sn}}-buoy", .CredentialRef == "{{params.account}}";
// envs[0].Params["topicPrefix"] == "cn"
func TestLoadLegacyTargetsFile(t *testing.T) // LoadDir("testdata/legacy")：errors.Is(err, ErrLegacyTargetsFile)，
// err.Error() 同时包含 "targets.yaml" 与 "environments.yaml"
func TestLoadDirMissingIsEmpty(t *testing.T) // LoadDir(t.TempDir())：err == nil，len(cfg.Environments) == 0
```
保留并改夹具：`TestRejectsEmptyEnvID`、`TestRejectsDuplicateEnvID`、无效协议用例。

- [ ] **Step 2: 运行，确认失败**

Run: `go test ./core/config/`
Expected: FAIL（`ConnectParams`、`LoadDir`、`ErrLegacyTargetsFile` 未定义）

- [ ] **Step 3: 实现**

`ErrLegacyTargetsFile` 的文案（`msgLegacyTargetsFile(dir)`）：`"%s 里只有 targets.yaml：它已改名为 environments.yaml，broker 改写在 connect 下，vars 改为 params，用例里的 {{env.x}} 改为 {{params.x}}"`。协议校验从 `Broker.Protocol` 改到 `Connect.Protocol`。

- [ ] **Step 4: 运行，确认通过**

Run: `go test ./core/config/`
Expected: PASS。（此时 `go build ./...` 会在 engine/cli/desktop 失败，Task 6–8 修；本任务只要求 `core/config` 绿。为免中间态无法构建，engine 里对 `t.Broker` 的引用在本任务里先机械替换为 `t.Connect`、`t.Vars` 的引用先删掉 `targetEnv` 里那一段——行为变化留给 Task 6。）

- [ ] **Step 5: `go build ./...` 通过** — 提交点 `feat(config): environments.yaml 与连接参数`

---

### Task 3: 模板根改为 `params` / `sysenv` / `steps`

**Files:**
- Modify: `core/vars/scope.go`, `core/vars/render.go`
- Test: `core/vars/render_test.go`

**Interfaces:**
- Produces:
  ```go
  type Scope struct {
      Params map[string]string
      SysEnv map[string]string
      Steps  []StepData
  }
  func ParamRefs(tmpl string) []string // 模板里所有 {{params.KEY...}} 的 KEY，去重、按首次出现排序；不含 sysenv/steps/内置函数
  func LegacyRoot(expr string) (old, replacement string, ok bool) // expr 以 "inputs." 或 "env." 开头时返回 ("inputs","params",true) / ("env","params",true)
  ```

- [ ] **Step 1: 写失败测试**

```go
func TestRenderParams(t *testing.T)   // Render("d/{{params.sn}}", Scope{Params: {"sn":"SN1"}}) == "d/SN1"
func TestRenderSysEnv(t *testing.T)   // Render("{{sysenv.HOME}}", Scope{SysEnv: {"HOME":"/h"}}) == "/h"
func TestRenderLegacyRootHint(t *testing.T) // Render("{{inputs.sn}}", ...) 出错，err.Error() 含 "{{params.sn}}"
func TestParamRefs(t *testing.T)      // ParamRefs(`{{params.sn}}/{{params.fw}}/{{params.sn}}/{{steps.1.response.body.x}}/{{uuid()}}`) == []string{"sn","fw"}
```
现有用到 `inputs.` / `env.` 的测试改写为 `params.` / `sysenv.`。

- [ ] **Step 2: 运行，确认失败** — `go test ./core/vars/`，FAIL

- [ ] **Step 3: 实现**

`msgUnknownRoot` 的可用列表改为 `params、sysenv、steps`；`Lookup` 遇到 `LegacyRoot` 命中时报 `msgLegacyRoot(path)`：`"{{%s}} 是旧写法，请改为 {{%s}}"`（把首段替换为 `params`）。

- [ ] **Step 4: 运行，确认通过** — `go test ./core/vars/`，PASS；`go build ./...` 通过（engine 里 `vars.Scope{Inputs:…, Env:…}` 机械改为 `Params`/`SysEnv`，行为在 Task 6 定稿）

- [ ] **Step 5: 提交点** — `feat(vars): 模板根统一为 params/sysenv/steps`

---

### Task 4: 用例载入拒绝旧写法

**Files:**
- Modify: `core/suite/suite.go`, `core/suite/testdata/sample.yaml`
- Test: `core/suite/suite_test.go`

**Interfaces:**
- Consumes: `vars.LegacyRoot`
- Produces: `func (c Case) Templates() []string` —— `Validate` 里那张字段表（publish.topic、publish.payload、wait.topic、wait.match.expected、assertions.expected）的全部文本，按步骤顺序。`Validate` 与 Task 5 的键校验共用它。

- [ ] **Step 1: 写失败测试**

```go
func TestValidateRejectsLegacyRoots(t *testing.T) // 某步 publish.topic = "d/{{inputs.sn}}"：Validate 报错，含 "{{params.sn}}" 与步骤名
func TestCaseTemplates(t *testing.T)              // 两步用例：返回的切片按顺序含全部 5 类字段的非空文本
```

- [ ] **Step 2: 运行，确认失败** — `go test ./core/suite/`

- [ ] **Step 3: 实现** — `templateFault` 之外，对每个 `{{expr}}` 调 `vars.LegacyRoot`；`sample.yaml` 与所有测试夹具里的 `{{inputs.` 改为 `{{params.`、`{{env.` 改为 `{{params.`（`grep -rln '{{inputs\.\|{{env\.' --include='*.go' --include='*.yaml' .` 全部处理）。

- [ ] **Step 4: 运行，确认通过** — `go test ./... ` 中 suite 包 PASS，`go build ./...` 通过

- [ ] **Step 5: 提交点** — `feat(suite): 载入时拒绝 inputs/env 旧写法`

---

### Task 5: 参数集按环境分层

**Files:**
- Modify: `core/paramset/paramset.go`
- Test: `core/paramset/paramset_test.go`

**Interfaces:**
- Consumes: `suite.Case.Templates`、`vars.ParamRefs`、`config.Environment`
- Produces:
  ```go
  type Set struct {
      ID           string                       `yaml:"id"`
      Name         string                       `yaml:"name"`
      Params       map[string]string            `yaml:"params"`
      Environments map[string]map[string]string `yaml:"environments"`
  }
  func (s Set) Applies(envID string) bool           // len(Environments)==0 || 有该键
  func (s Set) For(envID string) map[string]string  // Params 拷贝，再叠 Environments[envID]；返回新 map
  func Load(dir string) ([]Set, []string, error)    // 签名不变；新增：空 ID、重复 ID → 警告并丢弃
  func Check(sets []Set, envs []config.Environment, cases []suite.Case) []string
  ```
  `Cases` 字段与旧 `For(caseID)` 删除。

`Check` 的已知键集合 = 所有用例 `Inputs[].Name` ∪ 所有用例 `Templates()` 的 `ParamRefs` ∪ 所有环境 `Connect.ClientID`/`Connect.CredentialRef` 的 `ParamRefs` ∪ 所有环境 `Params` 的键。警告三类（文案集中为 `msgXxx`）：
- 参数集 `S` 的键 `k` 没有被任何用例或环境用到（多半拼错）
- 参数集 `S` 的 `environments` 引用了不存在的环境 `e`
- 参数集 `S` 适用的环境里一个也不存在（于是它什么都不会跑）

- [ ] **Step 1: 写失败测试**

```go
func TestForMergesEnvOverShared(t *testing.T) // Params{fw:2.1,sn:X}, Environments{us:{sn:SN123}}：For("us") == {fw:2.1,sn:SN123}；For("eu") == {fw:2.1,sn:X}；原 map 未被改
func TestAppliesEmptyMeansAll(t *testing.T)   // 无 environments：Applies("anything") == true
func TestAppliesListed(t *testing.T)          // environments 只有 us：Applies("us") true，Applies("eu") false
func TestLoadDuplicateIDWarns(t *testing.T)   // 两个 id: a：返回 1 个，警告 1 条
func TestCheckUnknownKey(t *testing.T)        // 用例声明 sn，参数集写 SN：警告含 "SN"
func TestCheckKeyUsedOnlyByConnect(t *testing.T) // 键 account 只出现在环境 credentialRef 模板里：无警告
func TestCheckUnknownEnv(t *testing.T)        // environments 引用 nope：警告含 "nope"
```

- [ ] **Step 2: 运行，确认失败** — `go test ./core/paramset/`

- [ ] **Step 3: 实现**（`paramset` 依赖 `config` 与 `suite`，确认无循环引用：二者都不依赖 `paramset`）

- [ ] **Step 4: 运行，确认通过** — `go test ./core/paramset/` PASS；`go build ./...` 通过（engine 里 `set.For(c.ID)` 暂改为 `set.For(env.ID)`）

- [ ] **Step 5: 提交点** — `feat(paramset): 参数集按环境分层，去掉按用例覆盖`

---

### Task 6: 引擎——适用性、参数合并、连接参数渲染、按环境解锁

**Files:**
- Modify: `core/engine/run.go`, `core/engine/runner.go`
- Test: `core/engine/paramset_test.go`, `core/engine/runner_test.go`, `core/engine/run_test.go`

**Interfaces:**
- Consumes: Task 2/3/5 的全部产出
- Produces:
  - `RunOptions.Unlock []string` —— 允许跑的受保护环境 ID（原 `bool`）
  - `func (r *Runner) RunCase(ctx, env config.Environment, c suite.Case, params map[string]string) CaseRun` —— `params` 作为参数集共用层（第 3 层）
  - 行为：`Run` 对 `!set.Applies(env.ID)` 的 (环境, 参数集) 组合不产生任何 `CaseRun`、不发事件

`runCase` 的参数合并（第 1 层由 `ResolveInputs` 补默认值）：
```go
merged := copy(env.Params); overlay(merged, set.For(env.ID))
resolved, err := c.ResolveInputs(merged)       // 缺必填 → Blocked（现有行为）
scope := vars.Scope{Params: overlay(copy(merged), resolved), SysEnv: envMap()}
```
连接参数渲染在拨号前、凭据解析前：`ClientID` 渲染后为空 → `mqttx.NewClientID(r.Cfg.ClientIDPrefix)`；`CredentialRef` 模板非空而渲染结果为空、或任一渲染出错 → `blockedRun(env, c.ID, msgConnectParam(env.ID, key))`，文案 `"环境 %s 的连接参数需要参数 %s"`。`targetEnv` 删除。

- [ ] **Step 1: 写失败测试**

```go
func TestRunSkipsNotApplicable(t *testing.T)        // 2 环境 × 1 参数集(只列 env-a) × 1 用例：len(report.Cases) == 1，EnvID == "env-a"；Summary.Total == 1
func TestRunCaseEnvParamsLayering(t *testing.T)     // 用例 default sn=D；env.Params sn=E；set.Params sn=S；set.Environments[env] sn=X：发布 topic 渲染为 X；去掉 X 得 S；再去掉 S 得 E；再去掉 E 得 D（表驱动，用测试 broker 断言收到的 topic）
func TestRunCaseConnectTemplate(t *testing.T)       // Connect.ClientID="{{params.sn}}-buoy", sn=SN1：测试 broker 看到的 client id == "SN1-buoy"
func TestRunCaseConnectParamMissingBlocks(t *testing.T) // ClientID 引用 params.sn，无 sn：Status == Blocked，Connection.Dialed == false，Note 含 "sn"
func TestRunCaseEmptyRenderedCredentialRefBlocks(t *testing.T) // CredentialRef="{{params.account}}", account="": Blocked，Dialed == false
func TestRunUnlockIsPerEnvironment(t *testing.T)    // 两个受保护环境 a、b，Unlock=[a]：a 的格子非 Blocked，b 的是 Blocked
```
删除 `{{env.x}}` 优先级相关的旧测试（vars 覆盖进程环境变量），改为 `TestSysEnvIsExplicit`：用例写 `{{params.HOME}}` 而只有进程环境变量 HOME → Blocked/渲染失败，不会取到进程环境变量。

- [ ] **Step 2: 运行，确认失败** — `go test ./core/engine/`

- [ ] **Step 3: 实现**（`run.go:148` 的 `t.Protected && !o.Unlock` 改为查 `o.Unlock` 集合）

- [ ] **Step 4: 运行，确认通过** — `go test ./core/...` 全 PASS（report 包随字段改名可能要同步改测试）

- [ ] **Step 5: 提交点** — `feat(engine): 参数按环境合并、连接参数可引用参数、解锁按环境`

---

### Task 7: CLI

**Files:**
- Modify: `cli/run.go`, `cli/main.go`, `cli/check.go`
- Test: `cli/run_test.go`, `cli/main_test.go`

**Interfaces:**
- Consumes: `config.Load`、`config.ErrLegacyTargetsFile`、`paramset.Check`、`RunOptions.Unlock []string`
- Produces（旗标）：
  - `--config`（默认 `environments.yaml`）
  - `--env`（原 `--target`，逗号分隔）；`--all` 不变
  - `--param k=v`（原 `--input`，可重复；叠加在每个参数集的共用层之上——即覆盖 `Set.Params`，不覆盖按环境的值）
  - `--unlock`（原 bool，改为环境 ID 逗号分隔；`--unlock all` 表示本次选中的全部受保护环境）
  - `--param-set` 不变

- [ ] **Step 1: 写失败测试**

```go
func TestRunEnvFlag(t *testing.T)           // --env env-a：只有 env-a 的结果
func TestRunParamFlagOverridesShared(t *testing.T) // 参数集 Params sn=S、Environments[env-a] sn=X，--param sn=P：env-a 用 X，其余环境用 P
func TestRunUnlockList(t *testing.T)        // --unlock a：a 跑，受保护的 b 阻塞
func TestRunPrintsParamSetWarnings(t *testing.T) // 参数集键拼错：stderr 含该键，退出码不因此改变
func TestRunLegacyTargetsFile(t *testing.T) // --config 指向只有 targets.yaml 的目录里的 environments.yaml：stderr 含 "environments.yaml"，退出码 exitUsageError
func TestRunHeaderCountsApplicableCells(t *testing.T) // 2 环境、参数集只列 1 个：表头计数按实际要跑的格子
```
旧旗标 `--target`、`--input` 直接删除（`flag` 包会报未知旗标，退出码为用法错误）。

- [ ] **Step 2: 运行，确认失败** — `go test ./cli/`

- [ ] **Step 3: 实现** — `applyInputOverrides` 改名 `applyParamOverrides`，只写 `Set.Params`；`--config` 所在目录若无 `environments.yaml` 而有 `targets.yaml`，走 `config.LoadDir` 的同一条错误。

- [ ] **Step 4: 运行，确认通过** — `go test ./cli/` PASS

- [ ] **Step 5: 提交点** — `feat(cli): 旗标改为 --env/--param，--unlock 按环境`

---

### Task 8: 桌面端载入、运行与矩阵

**Files:**
- Modify: `desktop/library.go`, `desktop/runner.go`, `desktop/app.go`, `desktop/matrix.go`, `desktop/api.go`
- Test: `desktop/library_test.go`, `desktop/runner_test.go`, `desktop/matrix_test.go`, `desktop/api_run_test.go`

**Interfaces:**
- Consumes: `config.LoadDir`、`paramset.Check`、`Set.Applies`、`RunOptions.Unlock []string`
- Produces:
  - `loadTargets` 改为调用 `config.LoadDir`（删除本地实现）；`LoadLibrary` 把 `paramset.Check(lib.ParamSets, lib.Cfg.Environments, allCases)` 的结果并入 warnings
  - `cellState.NotApplicable bool`；`buildRow` 对 `!set.Applies(env.ID)` 的列写 `cellState{NotApplicable: true}`；匿名参数集（无参数集）全部适用
  - 矩阵把不适用格画成与阻塞灰可区分的样式（淡显、无色块、tooltip「这个参数集不在该环境上跑」）
  - `(*app).unlockedEnvs(envs []config.Environment) []string`（取代 `unlockAll`）：返回 `envs` 中受保护且 `a.unlocked[id]` 的 ID
  - `API.Run(caseIDs, envIDs []string, params map[string]string, unlock []string) error` —— IPC 入口同步改形

- [ ] **Step 1: 写失败测试**

```go
func TestLoadLibraryLegacyTargets(t *testing.T)     // 目录里只有 targets.yaml：LoadLibrary 返回 err，errors.Is(err, config.ErrLegacyTargetsFile)
func TestLoadLibraryParamSetWarnings(t *testing.T)  // 参数集键拼错：warnings 含该键
func TestMatrixNotApplicable(t *testing.T)          // 参数集只列 env-a：该行 env-b 列 NotApplicable == true，env-a 列 false
func TestStartRunPassesUnlockedEnvs(t *testing.T)   // 受保护 a、b，a.unlocked={a:true}：testLaunchHook 收到 opts.Unlock == []string{"a"}
```
删除 `unlockAll` 的测试；`runner.go:262` 那段「接口缺陷」注释随之删除。

- [ ] **Step 2: 运行，确认失败** — `go test ./desktop/ -run 'Legacy|ParamSetWarnings|NotApplicable|UnlockedEnvs'`

- [ ] **Step 3: 实现**

- [ ] **Step 4: 运行，确认通过** — `go test ./desktop/` 全 PASS（含 `overflow_test`、`sections_smoke_test`）

- [ ] **Step 5: 提交点** — `feat(desktop): 环境载入、按环境解锁、不适用格子`

---

### Task 9: 桌面端参数集页与侧栏；spec 落实

**Files:**
- Create: `desktop/paramsets.go`, `desktop/paramsets_test.go`
- Modify: `desktop/sidebar.go`, `desktop/shell.go`, `desktop/mock.go`, `docs/superpowers/specs/2026-11-05-buoy-desktop-ui-design.md`
- Test: `desktop/sidebar_test.go`, `desktop/sections_smoke_test.go`

**Interfaces:**
- Consumes: `Library.ParamSets`、`Library.Cfg.Environments`、`a.unlocked`
- Produces:
  - `sidebarItems` 去掉 `{"targets","目标"}`，剩五项：连接、用例、参数集、计划、报告；`sidebar.go` 顶部那段顺序说明同步改（「环境是参数集表格的列」）
  - `(*app).paramSetList(c)`：侧栏列出 `lib.ParamSets`（取代 `mockSetList`）
  - `(*app).paramSetsView(c)`：选中参数集的表——列 = 全部环境（按区域分组，复用 `groupEnvsByRegion`，即 Task 1 改名后的 `groupTargetsByRegion`）；首行「共用」横跨所有列显示 `Set.Params`；其余行 = `Set.Environments` 里出现过的键，每格显示该环境的值，缺值显示「—」；`!Applies` 的列整列淡显
  - `(*app).envPanel(c, env)`：点列头 ⚙ 打开的只读面板。顶部一行「共享的环境配置，改动影响所有参数集」；列出连接参数（host:port、TLS、协议、clientId 模板、凭据别名）、标签、环境共用参数；`Protected` 时有一个「本轮解锁」开关，读写 `a.unlocked[env.ID]`，不持久化
  - 删除 `mockTargetsView`、`mockTargetList`、`mockTargetCard`、`mockParamSetsView`、`mockSetList`、`mockFindSet`、`mockTarget`/`mockParamSet` 类型与假数据中只服务它们的部分（`mockReport` 等报告 mock 若引用 `mockTargets` 改用 `lib`）

- [ ] **Step 1: 写失败测试**（用 `ui` 包的 headless，照 `plans_test.go` 的写法）

```go
func TestSidebarHasNoTargetsItem(t *testing.T)   // sidebarItems 的 id 集合 == {connect,cases,paramsets,plans,reports}
func TestParamSetTableColumns(t *testing.T)      // 3 个环境、参数集只列 2 个：表有 3 个环境列，第 3 列标记为不适用
func TestParamSetTableSharedRow(t *testing.T)    // Params{fw:2.1}：首行标签「共用」，每列都显示 2.1
func TestEnvPanelUnlockToggle(t *testing.T)      // 受保护环境：切换「本轮解锁」后 a.unlocked[id] == true；非受保护环境面板里没有这个开关
func TestEnvPanelSharedNotice(t *testing.T)      // 面板文本含「共享的环境配置」
```

- [ ] **Step 2: 运行，确认失败** — `go test ./desktop/ -run 'Sidebar|ParamSetTable|EnvPanel'`

- [ ] **Step 3: 实现**

- [ ] **Step 4: 运行，确认通过** — `go test ./desktop/` 全 PASS；`go vet ./... && staticcheck ./...` 无新增告警

- [ ] **Step 5: 更新 spec**

在 §7.11 末尾加「#### 实现记录（2026-11-24）」：
- 实际文件名与字段名：`environments.yaml`、`connect.{host,port,tls,protocol,clientId,credentialRef}`、`params`；参数集 `params` + `environments`
- CLI 旗标：`--env`、`--param`、`--unlock <id,…|all>`；JSON 报告键 `env_id`
- 不适用的格子不产生 `CaseRun`，由界面按 `Set.Applies` 画出
- 本轮未做及理由：连接页与 `ConnectParams` 合一（连接页延后，§7.4.1）；会话字段（待定）；参数集表格的编辑与「+ 环境」（配置页整体只读，编辑另起一轮）

- [ ] **Step 6: 全量验证** — `go build ./... && go test ./...`，全 PASS；启动桌面端（`run` skill）打开一个新格式的工作区，截图确认侧栏五项、参数集表、列头面板、矩阵不适用格。

- [ ] **Step 7: 提交点** — `feat(desktop): 参数集页以环境为列，取消目标项`

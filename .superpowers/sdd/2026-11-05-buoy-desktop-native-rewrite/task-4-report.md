### Task 4 Report: CLI 暴露参数集

---

## 实现了什么

1. **`--param-set <id>` 旗标**（可重复）：从工作区 `paramsets.yaml` 中按 ID 筛选参数集。不给则用全部参数集。
2. **`--input k=v` 覆盖语义**：`--input` 的值在每个参数集之上叠加，优先级最高。实现方式是在传入引擎之前，把 `--input` 的值同时合并到每个参数集的 `Values` 和每个 `Cases[caseID]` 条目中，确保 `Set.For(caseID)` 返回的结果里 `--input` 永远胜出。
3. **输出行标明参数集**：当存在具名参数集时，用例结果行从 `target / case` 扩展为 `target / case / paramSetID`；报头加上 `× N 组参数` 维度；归因行前缀 `[paramSetID]`。**匿名参数集（或无参数集文件）时输出格式不变。**
4. **参数集加载与警告**：从 `filepath.Dir(--config)` 加载 `paramsets.yaml`；`paramset.Load` 返回的 warnings 打印到 stderr。
5. **错误处理**：`--param-set` 指定了不存在的 ID → 用法错误退出 3；指定了 `--param-set` 但没有 `paramsets.yaml` → 用法错误退出 3。

## `ResolveInputs` 预校验处理

**做法**：有具名参数集时跳过预校验，交给引擎逐格处理（Blocked + Note）；仅在匿名参数集（纯 `--input`、无参数集文件）时保留预校验。

**理由**：
- 多参数集场景下，一个参数集缺值不该阻止其他参数集运行。引擎已经把这种情况标为 `Blocked`、整轮其余格照常跑完——正是规格要求的行为。
- 匿名参数集是单参数集的退化情况：缺值意味着根本跑不了，提前以用法错误（exit 3）拒绝比跑一轮再报 Blocked（exit 2）更清晰，且保持了现有 `TestMissingRequiredInputNamesLabel` 的行为不变。
- `ProtocolPrecheck` 不依赖参数集，始终保留。

## 测了什么与结果

全部 15 个 CLI 测试通过（10 个既有 + 5 个新增），全项目测试通过。

### TDD 证据

**RED**（步骤 2）：

```
$ go test ./cli -run 'TestRunWith|TestInputFlagOverrides|TestParamSetOutput|TestAnonymous' -v -count=1
```

失败输出（摘要）：
- `TestRunWithParamSetFlagSelectsOnlyThatSet` — exit 3: `flag provided but not defined: -param-set`（预期：`--param-set` 尚未注册）
- `TestRunWithoutParamSetFlagUsesAll` — exit 3: `用例 input-case: 请填写: 设备序列号`（预期：未加载 paramsets.yaml，回落匿名空集，缺必填参数）
- `TestInputFlagOverridesParamSetValue` — exit 3: `flag provided but not defined: -param-set`（同上）
- `TestParamSetOutputShowsIDWhenNamed` — exit 3: `用例 input-case: 请填写: 设备序列号`（同上）
- `TestAnonymousParamSetOutputUnchanged` — **PASS**（向后兼容，实现前已通过）

**GREEN**（步骤 4）：

```
$ go test ./cli/... -v -count=1
--- PASS: TestRunExitsZeroOnSuccess (0.01s)
--- PASS: TestRunExitsOneOnAssertionFailure (0.00s)
--- PASS: TestRunExitsTwoOnConnectionError (0.00s)
--- PASS: TestRunExitsThreeOnMissingSuiteFile (0.00s)
--- PASS: TestInputFlagParsesKeyValue (0.00s)
--- PASS: TestMissingRequiredInputNamesLabel (0.00s)
--- PASS: TestJSONFlagWritesReport (0.00s)
--- PASS: TestExitCodeTwoPrioritizedOverOne (0.00s)
--- PASS: TestCheckDoesNotPublish (0.00s)
--- PASS: TestCorrelationOn311TargetExitsThree (0.00s)
--- PASS: TestRunWithParamSetFlagSelectsOnlyThatSet (0.00s)
--- PASS: TestRunWithoutParamSetFlagUsesAll (0.00s)
--- PASS: TestInputFlagOverridesParamSetValue (0.00s)
--- PASS: TestParamSetOutputShowsIDWhenNamed (0.00s)
--- PASS: TestAnonymousParamSetOutputUnchanged (0.00s)
PASS
```

交叉编译：`GOOS=linux go build ./...` 通过。

### 新增测试清单

| 测试名 | 覆盖点 |
|--------|--------|
| `TestRunWithParamSetFlagSelectsOnlyThatSet` | `--param-set` 筛选，只跑指定集 |
| `TestRunWithoutParamSetFlagUsesAll` | 不给 `--param-set`，跑全部参数集 |
| `TestInputFlagOverridesParamSetValue` | `--input` 覆盖参数集的值（通过断言验证） |
| `TestParamSetOutputShowsIDWhenNamed` | 具名参数集时输出行带参数集 ID |
| `TestAnonymousParamSetOutputUnchanged` | 匿名参数集时输出格式不变 |

## 改了哪些文件

- `cli/run.go` — 主体实现：旗标、加载、筛选、覆盖、输出格式、新 msg 函数
- `cli/main.go` — `paramSetList` 类型、usage 字符串
- `cli/run_test.go` — 5 个新测试（新文件）

**未改的**：`core/engine`、`core/paramset`、`core/report`、`core/suite`、`desktop/`。

## 自审发现

1. `extractPositional` 的已知局限仍在：如果 `--param-set set-a` 写在 suite 路径之前（`buoy run --param-set set-a suite.yaml`），`set-a` 会被误认为 positional。这是既有设计决策，文档约定 suite 路径放首位，本任务不改。
2. `applyInputOverrides` 为每个参数集做了深拷贝，避免修改 `paramset.Load` 返回的原始数据。对十几个参数集来说开销可忽略。
3. 归因行的 `[paramSetID]` 前缀仅在 `hasNamed && d.ParamSetID != ""` 时添加，确保匿名归因不带空方括号。

## 遗留疑虑

无。

---

## 审查修复

### Important: `TestInputFlagOverridesParamSetValue` 未覆盖 `Cases[caseID]` 层

**问题**：测试中的 paramsets.yaml 只有 `values: {sn: "ORIGINAL"}`，没有 `cases:` 节。`--input` 只证明了胜过 `Values`，没证明胜过 `Cases[caseID]`。

**修复**：在该测试的 paramsets.yaml 中增加 `cases: {override-case: {sn: "PER-CASE"}}`。这样 `Set.For("override-case")` 返回 `PER-CASE`（覆盖了 `Values` 里的 `ORIGINAL`），而断言期望 `OVERRIDE`（来自 `--input`）。测试通过即证明 `--input` 同时胜过两层。

**改了什么**：`cli/run_test.go` 第 135-139 行，paramsets.yaml 字面量增加 `cases` 节。

**覆盖测试**：

```
$ go test ./cli -run 'TestRunWith|TestInputFlag|TestParamSetOutput|TestAnonymous' -v -count=1

=== RUN   TestInputFlagParsesKeyValue
--- PASS: TestInputFlagParsesKeyValue (0.00s)
=== RUN   TestRunWithParamSetFlagSelectsOnlyThatSet
--- PASS: TestRunWithParamSetFlagSelectsOnlyThatSet (0.00s)
=== RUN   TestRunWithoutParamSetFlagUsesAll
--- PASS: TestRunWithoutParamSetFlagUsesAll (0.00s)
=== RUN   TestInputFlagOverridesParamSetValue
--- PASS: TestInputFlagOverridesParamSetValue (0.00s)
=== RUN   TestParamSetOutputShowsIDWhenNamed
--- PASS: TestParamSetOutputShowsIDWhenNamed (0.00s)
=== RUN   TestAnonymousParamSetOutputUnchanged
--- PASS: TestAnonymousParamSetOutputUnchanged (0.00s)
PASS
ok  	github.com/morn/buoy/cli	0.282s
```

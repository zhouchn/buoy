# Buoy 剩余工作清单（交接用）

日期：2026-11-26 · 写给：在新对话里接手实现的人（人或 Claude）

> 每一项都能单独开一个对话做。开对话时把「怎么开始」一节的那段话贴进去，再说要做哪一项。
> 先做第 0 项。

---

## 现在到哪了

已完成并经过审查（四份计划各自走完了「逐任务 TDD → Opus 全局审查 → 一轮修复」）：

| 计划 | 内容 | 记录 |
|---|---|---|
| `plans/2026-11-25-unified-connect-params.md` | 环境、保存的连接、引擎、工作台共用 `config.ConnectParams`；mqttx 全字段；`connections.yaml` | `.superpowers/sdd/2026-11-25-unified-connect-params/progress.md` |
| `plans/2026-11-25-main-ui-phase1-matrix.md` | 侧栏三项；矩阵列头 = 环境卡片 + 连接层；后台巡检；环境抽屉 | `.superpowers/sdd/2026-11-25-main-ui-phase1-matrix/progress.md` |
| `plans/2026-11-25-main-ui-phase2-params.md` | 参数视图（透镜）；抽屉的参数集值与本轮计数；连接层下钻；冻结行头；删环境、参数集旧页面 | `.superpowers/sdd/2026-11-25-main-ui-phase2-params/progress.md` |
| `plans/2026-11-26-main-ui-phase3-workbench.md` | 列头菜单；在工作台打开；从环境填入；在工作台复现；存成环境 | `.superpowers/sdd/2026-11-26-main-ui-phase3-workbench/progress.md` |
| `plans/2026-11-26-main-ui-phase4-plans.md` | 计划进侧栏；⌘ 多选存成计划；「看哪一份」进工具栏；删计划页与「旧页面」组 | `.superpowers/sdd/2026-11-26-main-ui-phase4-plans/progress.md` |
| `plans/2026-11-26-cleanup-deferred-minors.md` | 前四期留下的 31 条小问题 | `.superpowers/sdd/2026-11-26-cleanup-deferred-minors/progress.md` |

以上全部未提交（见第 0 项）。

规格：`specs/2026-11-25-main-ui-redesign-design.md`（主界面）、`specs/2026-11-25-unified-connect-params-design.md`（连接参数）、`specs/2026-11-05-buoy-desktop-ui-design.md`（桌面 UI 总规格，§7.x）、`specs/2026-10-29-buoy-design.md`（产品设计）、`../project-charter.md`（里程碑 M1–M5）。

**仍是 mock 的两块**（界面在，数据是假的）：
- 「用例」页：`desktop/mock.go` 的 `mockCasesView` / `mockCases`
- 报告存档：`desktop/mock.go` 的 `archivedReports` / `mockReports`（只有「本次运行」是真的）

---

## 0. 先提交 —— 已完成（2026-11-27）

> 七块分不开（core/config 删掉 Target 后各层都跟着改，desktop 是同一个包），按使用者的决定改为三次提交：`4620c4e` 删旧 Web 前端、`16a0342` 全部代码（说明里按七块列出）、`543185a` 文档。

**现状：** 分支 `feat/desktop-run-mode` 上从 §7.12（数据目录、连接身份、凭据）起的所有改动都没提交，七块工作混在一个工作区里。

**要做：** 分成七次提交，按时间顺序：
1. §7.12 数据目录、连接身份与凭据（`core/creds/passwords.go`、`core/paramset/identity.go`、`core/config/datadir.go`、`desktop/identity.go`、`desktop/passwords.go` 等；参照 `plans/2026-11-24-env-paramset-model.md` 与 UI 规格 §7.12 的「实现记录」）
2. 统一连接参数
3. 主界面第 1 期
4. 主界面第 2 期
5. 主界面第 3 期
6. 主界面第 4 期（`plans/2026-11-26-main-ui-phase4-plans.md`）
7. 清理批（第 2 项，`plans/2026-11-26-cleanup-deferred-minors.md`；`core/fsutil`、`core/mqttx/dial.go` 等新文件归这一块）

**注意：** `desktop/envs.go`、`desktop/app.go`、`desktop/shell.go`、`desktop/mock_connect.go` 被多块改过，按文件分不干净。可以接受「按文件尽量分、混在一起的文件归到最后改它的那一块」，在提交说明里写明。提交前跑 `go test ./... && go vet ./... && go test -race ./desktop/`（当前全过；testbroker 的 `-race` 竞态已在清理批修掉；`go test -race -count=5 -run TestV5Transports ./core/mqttx/` 偶发挂住，另开会话在查）。

**完成标准：** `git status` 干净；七个提交各自 `go build ./...` 能过（不要求各自测试全绿）。

---

## 1. 主界面第 4 期：计划进侧栏、「看哪一份」进工具栏 —— 已完成（2026-11-26，未提交）

> 计划 `plans/2026-11-26-main-ui-phase4-plans.md`，ledger `.superpowers/sdd/2026-11-26-main-ui-phase4-plans/progress.md`。5 个任务全部完成，Opus 审查后修过一轮；审查留下的 6 条 minor 记在 ledger 的 `Final:` 行（改名进行中开跑仍能写 plans.yaml、`writeAtomic` 有三份拷贝等）。

**依据：** 主界面规格 §5.6、§9 第 4 期、§4.1 侧栏表。

**现状：** 计划仍是「旧页面」组里的独立页（`desktop/plans.go`，section `plans`）；报告存档是侧栏下半部分的「最近运行」列表（`reportList`），工具栏没有报告选择器。

**要做：**
- 矩阵页侧栏下半部分：计划列表（「全部」在最前）+ 最近运行；点计划 = 工具栏「计划 ▾」的选择
- 矩阵里 ⌘ 点列头 / 行头多选，「把当前选择存成计划…」（工具栏计划下拉末尾），写 `plans.yaml`
- 计划的改名、删除（行菜单，沿用 `rowmenu.go`）
- 工具栏右侧「看哪一份 ▾」（本次运行在前、存档倒序；§7.8 的规则不变：按「跑一轮」总跳回本次运行）
- 删掉计划页与「旧页面」组（`legacyItems`、`isLegacy`、`legacyOpen`）

**完成标准：** 侧栏只剩三项、没有「旧页面」；`grep -rn '"plans"' desktop/*.go | grep -v _test` 只剩数据层；原计划页测试守的行为都迁到矩阵里还在。

**规模：** 小，4–5 个任务。可直接写计划。

---

## 2. 清理批：四期留下的小问题 —— 已完成（2026-11-26，未提交）

> 计划 `plans/2026-11-26-cleanup-deferred-minors.md`，ledger `.superpowers/sdd/2026-11-26-cleanup-deferred-minors/progress.md`。
> 31 条全部落地（审查后又修了 5 条：I1–I3、M1、M3）。审查留下的新 minor 与一条新发现（v5 Subscribe 在 -race 下偶发挂住）记在 ledger 的 `Final:` 行。
> 两条前提有误、已按实情修：「TCP/TLS 不走代理」——paho 3.1.1 的 tcp/ssl 也读 all_proxy，现在两个协议版本共用 `mqttx.dialBroker`，都不读代理变量；`TestManyEnvsScrollNotClip` 的溢出在结构上已不可能发生，改测抽屉与工具栏的位置。


**依据：** 四份 ledger 里的 `minor (deferred)`（下附全表）。建议在第 1 项之后做，因为删旧页面会顺带消掉其中几条。

**要做：** 逐条确认还成立（有的可能已被后面的期顺手修了），成立的按 TDD 修；不成立的划掉。重点几条：
- 死代码与过期注释（第 2 期删页面后留下的 `msgEnvsTitle` 等、指向已删页面的注释、`drawer.go` 被截断的注释）
- ⌘R 重新载入丢掉参数视图与抽屉里没存的改动（应先问）
- 抽屉「本参数集的值」回落值没淡显、缺密码行（规格 §5.4）
- 列头悬停应显示地址（规格 §5.2）；受保护列解锁后列头看不出
- 删除受保护环境与删普通环境同一种确认；运行中也能删
- 存成环境：环境存好、写密码失败时面板说失败（重试撞名）

**规模：** 中，可能一个计划 6–10 个小任务。

<details><summary>全部 deferred minors（按来源）</summary>

统一连接参数：
- 保存的连接仍接受 `credentialRef`
- `Validate` 的错误到表单是 `fieldError{""}`，`tlsOptions.*` 不描红
- 从 mqtts/ws 切走保存时丢 TLS / WS 路径值，没有提示
- 连接表单只在 `SaveConnections` 时查模板（不描红）
- `attachConnStore` 读失败后同一目录不重试；切目录时悄悄丢草稿
- `writeAtomic` 改名前没 `Sync`
- `go test -race` 在 testbroker 失败（mochi Close 与 WS 处理竞态，测试专用）
- WS 拨号会走 `HTTP(S)_PROXY`，TCP/TLS 不走
- `ConnectionFromEnv` 有用户名没密码时不提示

主界面第 1 期：
- 重新载入时 >8 个在途巡检可能永远堵在旧通道上
- `TestManyEnvsScrollNotClip` 实际不会失败；没有「挂住的巡检最终显示失败」的测试
- 抽屉在内容区内边距里，没贴窗口右缘
- 过期注释（matrix.go 的 ui.Table、sidebar.go 的五项、app.go 的「在参数集页解锁」）
- 列头悬停显示名字而不是地址（§5.2）
- 受保护列解锁后列头没有标记
- ~~没有库时矩阵页标题是「最近运行」~~（第 4 期已消）
- ~~在旧页面上时「旧页面」组收不起来（第 1 项会删掉这个组）~~（第 4 期已消）
- 连接层格子的读屏标签没有原因 / 时延

主界面第 2 期：
- 删页面留下的死代码（`msgEnvsTitle`、`msgNoEnvsYet`、`msgPickEnv`、`msgParamSetsTitle`、`msgNoLibraryForParamSets`、`msgWarningLabel`、只写不读的 `envEditing.menu` / `paramSetEditing.menu`、只有测试用的 `openEnv`）
- 指向已删页面的注释与测试名
- ⌘R 丢 `matrixMode` 与抽屉里没存的改动
- 抽屉透镜段回落值没淡显、缺密码行
- 重新巡检时下钻仍显示上次的 Detail；Detail 没折叠
- 换到不含那一列的计划后 `selectedConn` 还在
- 抽屉本轮计数没说是哪一份报告
- 删除受保护环境同一种确认，运行中也能点

主界面第 3 期：
- 存成环境：环境存好后写密码失败，面板说失败（重试撞名）
- 复现不带步骤的 QoS / retain；correlation 模式的等待没有提示
- `reproNote` 全局、换格子不清
- 复制环境时 `requestNewEnv` 的 region 参数没用
- `drawer.go`（`drawerTarget`）注释被截断

</details>

---

## 3. 工作台接真实 MQTT —— 已完成（2026-11-27）

> 规格 `specs/2026-11-27-workbench-real-mqtt-design.md`，计划 `plans/2026-11-27-workbench-real-mqtt.md`。`mqttx.Client` 补了退订、断开信号、授予的 QoS、丢弃计数；新包 `core/session`（`Session`、`Pool`、`Stream`）；desktop 的 `mock_connect.go` 换成 `conn.go` + `connview.go`。保留 5000 条、配对规则、codec 扩展点见规格 §5.6。
>
> 整期审查后修了 6 条（命令按序发出、重连后丢弃计数、断线时排队的发布、洪峰卡顿两条、半死连接上 Close）。留下的 minor：
> - 断线时在途订阅被记成「被拒」描红（不开自动重连时一直留着）
> - `oneLine` 没处理 U+2028/2029 与 Bidi 控制符；几乎全是控制字节的 UTF-8 显示成空行；主题没过 `oneLine`
> - `ReplyTo` 可能配上点击前已到、点击后才折进来的消息（应要求 `r.At >= sent.At`）——做第 5 项前先修
> - `SubCount` 每帧对每条订阅扫全部记录
> - 退订失败界面不知道（订阅行已先删）
> - QoS 0 发布先显示「发送中」，规格 §5.4 说直接已发出
> - `Session.emit` 不看会话 ctx：界面不读事件时断开的会话退不出（Shutdown 兜底）
> - 快速取消再连时旧 CONNECT 晚到可能挤掉新会话（同 ClientID）
> - 没在真实应用里手动验证过（只有进程内 broker 的自动化测试）

**依据：** UI 规格 §7.4（完整客户端、多条连接同时在线、每条连接各持一个 `mqttx.Client`）；统一连接参数规格 §2「本轮不做」把它留到这里。

**现状：** `desktop/mock_connect.go` 的连接、订阅、发布、消息流全是假的（`mockConnectStart` / `mockConnectTick` / `mockPublish`、同地址共用的假 broker）。连接参数、保存、密码、执行锁、复现预填已是真的。

**要做：**
- 每个会话一个 `mqttx.Client`，拨号、订阅、发布、收消息都在 goroutine 里，结果经通道回界面线程（与 `drainRun` / `drainHealth` 同一模式）
- 断开、连接失败、连接中可取消；自动重连（`Connection.AutoReconnect`）
- 消息流里的「发 / 收」配对（「存成用例」靠它）
- 关窗口、删连接、换数据目录时关掉客户端，不漏 goroutine
- 去掉 `mock` 前缀，文件拆成数据（会话状态）与视图两份

**待决问题（新对话开头要和使用者确认）：**
- 消息流保留多少条（无限会吃内存）
- 收到的消息怎么解码显示（只 JSON / 按 codec）
- 「多条连接同时在线」上限

**规模：** 中到大。建议先走 brainstorming 补一份小规格，再写计划。测试用 `core/mqttx/testbroker`（已支持 tcp / tls / ws / wss 与 CONNECT 记录）。

---

## 4. 用例页做成真的（表单与 YAML 双向同步）

**依据：** UI 规格 §7.5；产品设计 §5.3（用例与步骤）、§5.4（断言）。

**现状：** `mockCasesView` 整页是假的；用例只能手写 `suites/*.yaml`。`core/suite` 只有读，没有写回。

**要做：**
- `core/suite` 加写回（保持字段顺序与注释的取舍要先定）
- 用例列表（侧栏下半部分）、新建 / 复制 / 删除
- 编辑器：表单与 YAML 并排、双向同步（§7.5 定了 YAML 侧优先于表单侧）
- 用例声明的参数（`inputs`）编辑，与参数视图的「用例默认」对上

**待决问题：** 写回时 YAML 注释要不要保留（保留就不能直接 Marshal）；一个文件多条用例时的组织方式。

**规模：** 大。先 brainstorming 出规格。

---

## 5. 存成用例 + 可视化断言生成 + 第三座桥

**依据：** 产品设计 §5.2「一键存为用例的一步」（「调试台存在的主要理由，不能省」）、§5.4「可视化断言生成（必须有）」；立项文档 M4；主界面规格 §7 第三座桥「存成用例 → 在矩阵里跑」。

**现状：** 工作台的「存成用例」面板只跳到用例页（mock）；没有断言生成。

**依赖：** 第 3 项（已完成：默认配对是 `session.Stream.ReplyTo`）与第 4 项（能写回用例文件）。

**要做：**
- 选中一条发出的消息 + 它的回包 → 生成一个步骤（publish、wait、断言草稿），追加到某条用例或新建一条
- 在回包 JSON 里点字段生成断言；具体值改写成 `{{params.x}}`（逐项确认，不自动猜——同 §7.11）
- 存好后顶部提示条「已存成『X』· 在矩阵里跑」：回矩阵，计划临时收窄为「这条用例 × 这个环境」并高亮那一行

**规模：** 大。立项文档说 M4 做完要找一个 QA 同事独立用一次，这是证伪的手段。

---

## 6. 报告存档接真实存储

**依据：** UI 规格 §7.8；产品设计 §5.8（历史：本地保存最近 N 次，默认 50，可对比两次）；立项文档 M5。

**现状：** 存档是 `mockReports` 假数据；「同一时刻其他环境」与「复制为报告」只在本次运行上出现（§7.8 写明是暂时的限制）。

**要做：** 每轮跑完把 `engine.RunReport` 写进数据目录（格式、保留数、清理）；存档读回后格子、泳道、详情、归因、复制报告都能用；去掉 §7.8 的「只在本次运行上」限制。

**待决问题：** 存档格式（JSON 一份一文件？）；N 的默认与配置位置；CLI 跑的要不要也进存档。

**规模：** 中。

---

## 7. 需要使用者先拍板的

- **工作台多环境泳道**（一条消息同时发到几个环境、回复并排）：主界面规格 §2 列为非目标「先把单环境做对」，第 3 期的工作台顶栏没给它留位置。要不要进 v1？
- **列头冻结**（纵向滚动时列头不动）：mygo 没有吸顶 / 共享滚动偏移的接口。要么等工具包，要么改用 `ui.Table` 并放弃卡片式列头。
- **抽屉自动保存 + ⌘Z**：要先在 mygo 里有撤销栈。
- **连接层下钻的分段耗时**（拨号 / TLS / 握手，规格 §5.3）：要在 `engine.ConnResult` 里加分段时间，属于 core 的改动。
- 立项文档 M5 的其余几项（用例标签与按标签执行、打包签名与自动更新）不在主界面这条线上，要不要排进来。

---

## 怎么开始（贴进新对话）

```
在 /Users/morn/SideProjects/buoy 上继续。先读 docs/superpowers/2026-11-26-remaining-work.md，
我要做第 N 项。约定沿用之前四期：
- 走 superpowers 流程：没有规格的先 brainstorming 出规格，再 writing-plans，再 Native 执行
  （逐任务 TDD、每个测试先看它失败；结束后派一个 Opus 审查整体，再做一轮修复）
- 每期在 .superpowers/sdd/<计划名>/progress.md 记 ledger，偏离计划的决定写成 Ruling
- 用户可见文字集中在各文件顶部的 msgXxx()，中文；测试用 ui.NewTester
- 完成前跑 go test ./... && go vet ./... && go test -race ./desktop/
- 提交方式：<每个任务一次提交 / 整期结束后再问我>
```

建议顺序：0 → 1 → 2 → 3 → 4 → 5 → 6；第 7 项的问题在做到相关项之前问。

# 连接信息拆分：接入点与客户端

日期：2026-12-22 · 状态：草案，待使用者确认

> 〔使用者决定〕是使用者在对话里定的；〔我的判断〕可在有更好理由时推翻，但要记下理由。
> 本文修订 2026-11-25-unified-connect-params-design.md（连接参数的**存储**形态）
> 与 2026-11-25-main-ui-redesign-design.md §5.4、§6.1、§7（环境抽屉、工作台来源、两座桥）。

---

## 1. 为什么

现在一份 `config.ConnectParams` 装了三类东西，又被复制在两处：

| 内容 | 本属于 | 现在在哪 |
|---|---|---|
| 传输、域名、端口、WS 路径、TLS | broker 端点 | `Environment.Connect`、`Connection.Connect` 各一份 |
| Client ID、用户名、密码、会话、遗嘱、v5 属性 | 客户端身份 | 同上，外加参数集的身份三行（`Set.Connect` / `ConnectByEnv`），密码按层存键 |
| 区域、阶段 | 端点的标签 | 只在 `Environment.Labels`，保存的连接没有 |

后果：
- 同一个 broker 被几个环境、几条连接用到，地址就存几遍，改一处漏一处。
- 区域只挂在环境上，「项目里一共有哪些区域、每区几个访问目标」统计不出来。
- 身份分散在三处，靠 `paramset.Identify` 三层回落才能算出「谁在连」，密码键随层变（`env/…`、`set/…`、`set/…/env`、`conn/…`）。
- 保存的连接用 `FromEnv` 反向记录出身，是同一事实的第二份。

使用者原话：「太耦合，使用起来不合逻辑」。〔使用者决定〕

## 2. 目标 / 非目标 / 反目标

**目标**

1. 两种独立保存的实体：**接入点**（连到哪）与**客户端**（以谁的身份连）。互不内嵌对方的字段。
2. 区域是接入点上的**用户自填 tag**，不是主键、不写死；同一区域可以有多个接入点；tag 可以任意加（业务扩展）。〔使用者决定〕
3. 客户端指定**允许连接的接入点**；新建客户端时可选已有接入点，也可当场新建。〔使用者决定〕
4. 实体只存自己的事实；「被谁用」「哪个环境、哪个业务」通过引用反查，不落盘。〔使用者决定〕
5. 客户端**取代**参数集的身份三行。〔使用者决定〕
6. 工作台直接选「客户端 + 接入点」，可以就地补充或新建；巡检、矩阵、统计都用同一份数据。
7. 密码加密后存在配置文件里，不再一条密码一个钥匙串条目。〔使用者决定，密钥位置见 §5.6〕
8. **一次性切换**，不留新旧两种读法并存的过渡期。〔使用者决定〕

**非目标（本轮不做）**

- 导出 / 导入（含加密密码的跨机迁移）。
- macOS 以外平台的系统钥匙串（Linux Secret Service、Windows 凭据管理器）。本轮只保证 macOS。〔使用者决定，2026-12-22〕
- 工作台多环境泳道。
- 接入点之间的继承或模板（一个接入点「基于」另一个）。
- tag 的固定词表或校验规则（除键名格式外）。

**反目标（做成这样就算失败）**

- 同一个事实存两份：接入点上存「被哪些客户端用」、客户端上抄一份地址、环境上再留一份区域标签。
- 区域重新变成写死的枚举或接入点的唯一键。
- 引擎、mqttx 为此长出第二份连接参数结构。
- 切换后旧数据丢失或被悄悄改成别的意思。

## 3. 约束

- `core/engine`、`core/mqttx` 的拨号路径只认 `config.ConnectParams`，保持不变：运行时由「接入点 + 客户端（+ 参数渲染）」拼出一份 `ConnectParams`，它从**存储格式**降为**运行时拼装结果**。
- 「字段要么被执行，要么校验时报错」（统一连接参数 spec 反目标）照旧。
- 受保护的阻力（发布 / 跑之前显式解锁，§7.9）不能丢。
- CLI（`cli/`）与桌面端读同一个数据目录。
- CI 仍可用环境变量给密码（`BUOY_PASSWORD_…`）。

## 4. 方案

| 做法 | 取舍 | 结论 |
|---|---|---|
| A. 分期：先数据层 + 读时迁移，再逐页换界面 | 每期可验证；新旧读法并存一阵 | 否 |
| **B. 一次性切换**：数据层、参数集、环境、工作台、巡检、矩阵一起改，旧文件一次性转换 | 没有过渡期、没有两套读法；改动面大，中途没有可用的停靠点 | **选定**〔使用者决定〕 |
| C. 新模型只给工作台，环境和参数集不动 | 改动最小，身份仍两处来源，耦合原样留着 | 否 |

为什么不在现有结构上补字段：给 `ConnectParams` 加 `Tags`、给 `Connection` 加 `AllowedRegions`，地址照样存多份、区域照样统计不出——问题在「一份结构被复制」，不在「少了字段」。

## 5. 设计

### 5.1 实体与引用方向

```
Endpoint 接入点          Client 客户端                 Environment 环境
（endpoints.yaml）        （clients.yaml）              （environments.yaml）
───────────────          ───────────────              ──────────────────
id, name                  id, name                      id, name
transport/host/port       protocol                      endpoint: <ep id>
path, tls                 clientId, username            client:   <cl id>   （默认客户端，可空）
protected                 password（密文）               params, timeoutMs
tags {k: v}               session / will / v5
                          endpoints: [<ep id>…]         ParamSet 参数集（paramsets.yaml）
                          tags {k: v}                   client:          <cl id>
                                                        clientsByEnv:    {<env id>: <cl id>}

WorkbenchConn 工作台连接（workbench.yaml）
client: <cl id>, endpoint: <ep id>, name?, autoReconnect, subscriptions
```

引用只从右指向左：环境 → 接入点 / 客户端；参数集 → 客户端；客户端 → 接入点；工作台连接 → 客户端 + 接入点。左边的实体不知道谁引用它。

### 5.2 接入点 `config.Endpoint`

```yaml
# endpoints.yaml
endpoints:
  - id: ep-3fa1c2
    name: 美国主站
    transport: mqtts          # mqtt | mqtts | ws | wss，空为 mqtt
    host: us1.broker.example.com
    port: 8883
    path: ""                  # 仅 ws/wss
    tlsOptions: { caFile: ~/certs/us-ca.pem, insecure: false }  # 只有服务端校验部分
    protected: true
    tags:
      region: us
      stage: prod
      biz: charging
```

- `tags` 是有序的键值对（YAML 里写成 map，读入后按键排序显示）。键：小写字母、数字、`-`、`_`；值：任意非空字符串。同一个键只出现一次。〔我的判断：键值对而非纯字符串，才能回答「按区域分组」这类问题〕
- `region`、`stage` 只是约定俗成的键，代码里**不写死它们的取值**。矩阵按哪个键分组由工作区设置 `matrixGroupBy` 决定，默认 `region`；列内按 `stage` 排序，没有就按名字。〔我的判断〕
- `protected` 移到接入点上：它描述「这是生产 broker」，是端点的属性。任何连到受保护接入点的地方（跑用例、工作台发布）都要显式解锁。〔我的判断〕
- 校验：`id` 唯一非空；`name` 唯一（界面只显示名字）；`host` 非空、`port` 1–65535；TLS 只在 mqtts/wss 上有意义（同现有 `ConnectParams.Validate` 的地址部分）。
- TLS 拆开放：`caFile`、`insecure` 是「怎么认 broker」，归接入点；`certFile`、`keyFile` 是双向 TLS 里「我是谁」，归客户端（§5.3）。否则同一 broker 不同设备证书就得复制接入点，地址又存多份。〔我的判断〕
- 接入点的 `host`、`port` **不允许** `{{params.x}}`：它是具体的地址。〔我的判断，与统一连接参数 spec「broker 本身的属性不随参数变」一致〕

### 5.3 客户端 `config.Client`

> 2026-12-23 修订：客户端多一个 `role`（测试角色），各环境里角色相同的客户端放在一起对比，见 [2026-12-23-client-role-compare-design.md](2026-12-23-client-role-compare-design.md)。

```yaml
# clients.yaml
clients:
  - id: cl-9b20e4
    name: 固件 2.1 测试设备
    protocol: "5"             # 3.1.1 | 5
    clientId: "{{params.sn}}-buoy"
    username: "{{params.account}}"
    password: "enc:v1:Q2hh…"  # 见 §5.6；空为无密码
    tlsCert: { certFile: ~/certs/dev.pem, keyFile: ~/certs/dev.key }  # 双向 TLS，可空
    session: { keepAliveSec: 30, clean: true }
    will: { topic: "dev/{{params.sn}}/lwt", qos: 1 }
    v5: { userProperties: [ { key: app, value: buoy } ] }
    endpoints: [ep-3fa1c2, ep-77ad01]
    tags: { biz: charging }
```

- `protocol` 放在客户端：协议版本是客户端在 CONNECT 里声明的，同一 broker 常两版都接。〔我的判断〕
- `clientId`、`username`、`will.topic`、`will.payload` 可写 `{{params.x}}`（与现有可模板化字段一致）；其余字段是具体值。
- 用户名可空：**匿名客户端是合法的**，它是协议版本、会话、遗嘱、v5 属性的载体。〔我的判断：否则只配了 protocol 5 / will 的匿名连接无处安放〕
- `endpoints` 非空，每个 id 必须存在。客户端只能用于名单里的接入点。
- 密码跟着客户端走：一个客户端一个密码。旧的「密码键按层变」整个消失。
- 校验：`id` 唯一非空、`name` 唯一；`endpoints` 里不存在的 id 报错并说出名字；3.1.1 客户端带了 v5 字段照现有 `ClearV5` 的规则报错。

### 5.4 环境、参数集、身份解析

**环境** `config.Environment` 变为：

```yaml
environments:
  - id: a1b2c3
    name: 美国生产
    endpoint: ep-3fa1c2
    client: cl-11aa00        # 默认客户端，可空
    params: { topicPrefix: prod }
    timeoutMs: 8000
```

删除 `Connect`、`Labels`、`Protected`。列头显示的区域 / 阶段来自它的接入点 tag；受保护来自接入点。

**参数集** `paramset.Set`：删除 `Connect`、`ConnectByEnv`，换成

```yaml
client: cl-9b20e4            # 所有环境上用这个客户端
clientsByEnv:
  a1b2c3: cl-prod-01         # 这个环境上换一个
```

**身份解析** `paramset.Identify(e, s)` 返回一个客户端 id 与来源层，层次不变：环境默认客户端 < 参数集所有环境（受保护接入点上**不吃**这一层，规则照旧）< 参数集按环境。

- 选中的客户端必须允许该环境的接入点，否则这一格在跑之前就报「客户端 X 不允许连接入点 Y」，不拨号。
- 没有任何层给出客户端：用内置默认（3.1.1、匿名、默认会话），Client ID 按 `clientIdPrefix` 生成（同现在）。
- 层次的语义从「按字段逐层合并」变成「整个客户端取最高的一层」。旧数据里字段来自不同层的格子由转换器按格合并（§5.9 第 2 条），转换后不再有字段级合并。

**运行时拼装** `engine.Compose(ep, cl, scope) (config.ConnectParams, error)`：取接入点的地址部分、客户端的身份与会话部分，用参数集作用域渲染模板字段。这是唯一拼装点；巡检、跑用例、工作台都调它。

### 5.5 工作台

> 来源选择器、「新增」与「存成环境」已由 2026-12-23-workbench-adhoc-connect-design.md 修订：可选可填，保存时才入库。

- 「保存的连接」改为**工作台连接**（`workbench.yaml`，替代 `connections.yaml`）：只存 `client`、`endpoint` 两个引用，加上工作台自己的状态 `name`（可空，显示为「客户端名 @ 接入点名」）、`autoReconnect`、`subscriptions`、渲染用的 `scope`（见下）、`clientId`（见下）。不再有自己的地址或身份。
- 来源选择器：**客户端 ▾ → 接入点 ▾**（只列该客户端允许的接入点）。客户端有模板字段时，再出 **环境 ▾ + 参数集 ▾** 定渲染作用域（环境只列用这个接入点的；作用域 = 环境 params 叠参数集在该环境上的值，与现有 `overlay(e.Params, s.For(e.ID))` 相同），选择存进 `scope: {env, set}`。缺参数时原因写在选择器下方，「连接」不可点。〔我的判断〕
- 客户端的 `clientId` 为空时，工作台连接首次连接生成一个固定 ID 存进自己的 `clientId`，以后沿用（现有「连接不能是『自动』」的规则）；两条工作台连接因此不会互踢。
- 「补充」：在选择器旁点「编辑」打开接入点或客户端的表单，保存即写回各自的文件，影响所有引用它的地方（表单顶部写「被 N 个环境、M 个工作台连接使用」）。
- 「新增」：两个下拉的末项是「+ 新建接入点 / + 新建客户端」，打开对应表单；新建的接入点自动加进当前客户端的允许名单。
- 「从环境打开」（矩阵 → 在工作台打开 / 复现）：来源 = 环境的接入点 + 该格参数集解析出的客户端，不再生成一份连接副本。
- 「存成环境」：新环境只写 `endpoint`、`client` 引用和参数；不再复制连接参数，也不再逐项改写成 `{{params.x}}`（模板属于客户端，要模板化去改客户端）。〔我的判断〕

### 5.6 密码加密

- 首次启动生成 32 字节随机**主密钥**，存在系统钥匙串里一个条目（service `com.buoy.desktop`，account `master-key`）。所有客户端的密码用 AES-256-GCM 加密后写进 `clients.yaml`，格式 `enc:v1:<base64(nonce‖ciphertext)>`。〔使用者提议加密存文件；密钥放钥匙串是我的判断〕
- 为什么不把密钥文件放在数据目录：密钥与密文同处一个目录，拿到目录（备份、云同步、误提交）就能解开，只起混淆作用。钥匙串里只有一个条目，仍保留「加客户端不碰钥匙串」的便利。
- 非 macOS（现有 `keychain_other.go` 一律不支持钥匙串）：主密钥写到数据目录 `master.key`（0600），启动时在状态栏提示一次「密码只做了混淆，未受系统保护」。〔我的判断〕
- CI：`BUOY_PASSWORD_<客户端 id>` 环境变量优先于文件，不需要主密钥（CI 机器上没有这台 Mac 的主密钥，只能这样给密码）。
- 客户端 id 由名字生成、可读且稳定（如 `fw21-test-device`，冲突时加 `-2`），改名不改 id。这样环境变量名好认；旧的按层变量名在转换报告里列出新旧对照。〔我的判断〕
- 主密钥丢失（换机器、钥匙串被清）：密文解不开，界面把这些客户端的密码标成「需重新输入」，不报致命错误。
- `credentials.yaml` 与按层存的钥匙串条目在转换后删除（见 §5.8）。
- 受保护不再决定密码存哪，只决定「发布 / 跑之前要解锁」。

### 5.7 界面入口与统计

> 2026-12-23 修订：去掉两个分页，侧栏只列客户端（分组与筛选作用在客户端上），接入点在客户端页面里管理，见 [2026-12-23-catalog-client-first-design.md](2026-12-23-catalog-client-first-design.md)。下面前三条以那份为准。

- 侧栏在「矩阵 / 工作台 / 用例」下加第四项 **连接信息**，内含两个分页：**接入点**、**客户端**。〔使用者要「某个页面上的入口」；独立成项是我的判断——它是工作台、矩阵、参数集共用的底层数据，挂在其中任何一个下面都会显得属于那一个〕
- **接入点**分页：左边是 tag 分组树（按所选 tag 键分组，显示每组数量，例如 `region: us (2)`、`region: eu (1)`、未分组 (1)），右边是选中接入点的表单与「被谁使用」（客户端、环境、工作台连接，点击可跳转）。「接入点 / 客户端」右边的图标打开「分组方式」菜单：选一个标签，或「不分组」，有接入点打了标签时才有，选择记在 ui.json；接入点超过 6 个时才出现筛选框，可输名字、地址或标签值（2026-12-23 修订：原来两样常驻，占三行，接入点少时用不上）。
- **客户端**分页：列表 + 表单；表单里「允许的接入点」是带搜索的多选，末项「+ 新建接入点」。
- 新建客户端时如果还没有任何接入点，表单先引导新建一个。
- 环境抽屉的「连接」段换成两个选择：接入点 ▾、默认客户端 ▾，客户端带「编辑」。（2026-12-24 修订：接入点旁的「编辑」去掉——接入点是共用的，抽屉里只选用哪个，要改去客户端页。）
- 参数集视图的身份三行换成一行「客户端」，每个环境格子是一个下拉（只列允许该环境接入点的客户端）。
- 矩阵：列按接入点的 `matrixGroupBy` tag 分组；巡检与连接层不变。

### 5.8 巡检

- 巡检单位仍是**环境**（矩阵的列），用「环境的接入点 + 环境的默认客户端」拼装后只连不发。
- 默认客户端为空，或它的用户名是模板：匿名探连通性（与现在相同的退化规则）。
- 凭据别名已在转换时消解，巡检不再解析 `credentialRef`。
- 「连接信息 → 接入点」分页上可以单独巡检一个接入点：用它允许名单里第一个无模板的客户端，没有就匿名。〔我的判断〕

### 5.9 旧数据的一次性转换

> 〔使用者决定，2026-12-23〕不在程序里做转换：已实现的转换器（core/migrate、`buoy migrate`、桌面端启动时转换）整体删除，现有数据目录手工改成新格式。旧形态的目录载入时报错（环境没有接入点）。以下保留为当时的设计记录。

启动时若数据目录里有旧形态的 `environments.yaml`（含 `connect`）或 `connections.yaml`：

1. **接入点**：按 (transport, host, port, path, caFile, insecure, protected) 去重，每种组合一个接入点——受保护与不受保护的使用者共用同一地址时**拆成两个接入点**，不改变任何一方的受保护状态和身份解析。〔我的判断〕名字取第一个使用它的环境名或连接名。环境的 `labels` 原样成为 tag（键不改名，报告 JSON 的 `labels` 字段因此不变）；共用一个接入点但标签不同时取第一个，冲突写进转换报告。
2. **客户端**：**按格算**——对每个「参数集 × 它适用的环境」用旧 `Identify` 逐字段合并出完整身份（Client ID、用户名、对应密码，加上环境 `connect` 里的 protocol、session、will、v5、证书），环境自身（无参数集）也算一格；每条保存的连接一格。然后按完整内容去重，每种一个客户端。允许名单 = 所有用过它的接入点。名字按来源生成（「固件 2.1 · 美国生产」），可之后改名。
3. **引用**：环境写 `endpoint` 与 `client`（它自身那一格的客户端；无身份也无连接配置则空）；参数集逐格写 `clientsByEnv`，若某参数集在所有适用的**非受保护**环境上落到同一客户端，压缩成 `client`；保存的连接变成 `workbench.yaml` 里的工作台连接（沿用其固定 Client ID）。转换后每一格拨号用的 `ConnectParams` 必须与转换前逐字段相同——转换器自检这一点，不同就中止。
4. **密码**：从环境变量、`credentials.yaml`、钥匙串按旧键读出，用主密钥加密写进客户端。读不到的留空，并在报告里列出。
5. **凭据别名**（`credentialRef`，已废弃）：转换时按旧逻辑解析成用户名 + 密码；解析失败则中止转换，报告列出未能解析的环境，旧文件不动。
6. 全部写成功后：旧文件改名为 `*.pre-2026-12.bak`，删除 `credentials.yaml` 与旧钥匙串条目；最后显示一份转换报告（生成了几个接入点 / 客户端、合并了哪些、有哪些冲突和缺失的密码）。
7. 任一步失败：不写任何新文件，旧文件原样，报错说明原因。转换后的代码**只读新格式**，没有旧格式的读路径。

`config.dataEntries`（数据目录搬迁清单）补上 `endpoints.yaml`、`clients.yaml`、`workbench.yaml`、`master.key`（现有清单漏了 `connections.yaml`，一并修）。

CLI 遇到旧形态的数据目录时不自行转换，提示「用桌面端打开一次以完成转换」或运行 `buoy migrate`。〔我的判断：转换要显示报告，CLI 里写一份文本报告即可〕

## 6. 留给实现者

- tag 分组树、多选控件在 mygo 里的具体画法。
- `Compose` 放在 `core/engine` 还是新的小包。
- 转换报告的版式。
- `buoy migrate` 的输出格式。
- 现有测试中构造 `Environment{Connect: …}` 的大量用例如何批量改写。

## 7. 对现有实现的影响（一次性切换的范围）

| 区域 | 改动 |
|---|---|
| `core/config` | 新增 `Endpoint`、`Client`、`WorkbenchConn` 及其读写校验；`Environment` 去掉 `Connect/Labels/Protected`；`Connection` 删除；`ConnectParams` 只作运行时结构 |
| `core/paramset` | `Set` 的身份字段换成客户端引用；`Identify` 返回客户端 id；密码键函数删除 |
| `core/creds` | 主密钥、加解密；`Passwords` 按客户端 id 取 |
| `core/engine` | `Compose`；runner、`probeTarget` 走它；`ConnectionFromEnv` / `EnvFromConnection` 删除或改为引用版本 |
| `desktop` | 新「连接信息」页；环境抽屉、参数视图、工作台选择器、存成环境、矩阵分组改为读引用和 tag |
| `cli` | 读新格式；`buoy migrate` |
| 转换 | 新的一次性转换器与报告 |

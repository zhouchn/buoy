# 统一连接参数结构

日期：2026-11-25 · 状态：待审
> 存储形态已被 [2026-12-22-endpoints-clients-design.md](2026-12-22-endpoints-clients-design.md) 修订：连接信息拆成接入点与客户端，环境、参数集、工作台连接只存引用。


> 本文落实 UI 设计文档 §7.11「共用一份连接参数结构」（2026-11-24 使用者决定），
> 并补上它没写的部分：连接存在哪、字段范围、引擎怎么接、旧文件怎么迁移。
> 身份三层与密码分层沿用 §7.12，本文不改。

---

## 1. 为什么

§7.11 已经定了：环境和「连接」页的连接是两个概念，但连接参数是同一份结构；
环境的字段可以是模板，连接的是具体值；两者可以互转。代码没跟上：

| | 「连接」页 `mockConn`（desktop/mock_connect.go） | 环境 `config.ConnectParams` |
|---|---|---|
| 字段 | 约 35 个：传输方式 mqtt/mqtts/ws/wss、WS 路径、TLS 证书、keepalive、clean、遗嘱、v5 会话与属性、增强认证 | 7 个：host、port、tls、protocol、clientId、username、credentialRef |
| 存在哪 | 只在内存里（mock） | 数据目录 `environments.yaml` |
| 谁能连 | 没人（mock） | 引擎（`core/engine` 两处各拼一份 `mqttx.Options`） |

后果正是 §7.11 预言的那一条：**客户端页连得上、巡检连不上**。在「连接」页用
wss + user properties 调通一条链路，「存成用例」之后，环境表达不了 wss 和 user
properties，用例在同一个 broker 上反而跑不通。

现在修最便宜：「连接」页还是 mock，文件头写明接回真实连接后它就消失。

## 2. 目标 / 非目标 / 反目标

**目标**

1. 一份连接参数结构 `config.ConnectParams`，环境、保存的连接、引擎、「连接」页
   四处共用。
2. 结构里的每个字段，`core/mqttx` 都按它执行：巡检、跑用例、「连接」页走同一条
   拨号路径。
3. 保存的连接落盘，密码按 §7.12 的规则存。
4. 环境 ↔ 连接互转的数据层接口（§7.11 的两条）。
5. 旧的 `environments.yaml` 照样能读。

**非目标（本轮不做）**

- 「连接」页接回真实 MQTT（本轮只换它的数据结构与保存，消息收发仍是 mock）。
  〔我的判断〕先把结构定死，再接真连接，两步各自可验证。
- 矩阵首页、工作台多环境泳道、「在工作台复现」、「存成用例」的界面——都依赖
  本文，但各自另写 spec。
- v5 增强认证（AuthMethod / AuthData）。〔使用者决定，2026-11-25〕§5.1 说 v1 只做
  用户名密码、认证接口留位置；它要实现 AUTH 报文往返的回调，几乎没人用。
- 导出导入（§7.12 已单独排期）。

**反目标（做成这样就算失败）**

- 结构里有、引擎却静默忽略的字段。一个字段要么被执行，要么在校验时报错，
  不能「填了没用」。
- 连接参数在任何地方被第二次定义（工作台另有一个 struct、引擎另拼一份字段）。
- 旧文件载入失败，或载入后被悄悄改写成别的意思。

## 3. 约束

- `core` 保持 Linux 可编译、不引入 macOS-only 依赖（设计文档 §5.1）。
- 密码不进任何 YAML（§7.12）。
- 连接超时是全局的 `connectTimeoutMs`，不进结构：两种协议、各环境必须同一个
  期限，否则并排比较时延本身就是错的（`mqttx.Options.ConnectTimeout` 的注释）。
  〔我的判断〕「连接」页同样用全局值，不再有每条连接一个。
- 参数集的 `connect` / `connect_by_env` 块（`paramset.Identity`）只有 clientId、
  username 两个字段，与环境 `connect` 顶层的同名字段对应（§7.12「文件形态」）。
  身份字段在 `ConnectParams` 里的位置不能动。〔我的判断〕参数集**不扩成整份连接
  参数**：遗嘱里要带 SN 之类按参数集变的值，写 `{{params.sn}}` 模板即可，按格解析；
  传输、TLS、会话属于环境，不随测试场景变。`Identity` 明确是身份专用的子集，
  不算「第二次定义」。
- 现有默认值不变：`mqttx` 今天写死 keepalive 30 秒、clean=true，空字段就取这两个
  值，现有环境载入后行为与今天完全相同。

## 4. 方案

讨论过的做法：

| 做法 | 取舍 |
|---|---|
| **A. 扩充 `ConnectParams`，删掉 `mockConn`**（选定） | 一处定义；改动集中在 core。引擎、表单、工作台都要跟着改，但这些改动接真连接时本来就要做 |
| B. 保留两份结构，加互转函数 | 改动最小，但两份结构永远分叉，每加一个字段改两处——正是要消除的东西 |
| C. 环境里放一个「关联连接 ID」 | 环境依赖一条个人记录，导出、删除、改名全要处理引用；而且仍是两份结构 |

字段范围〔使用者决定，2026-11-25〕：**按需**——`mockConn` 的字段除增强认证外
全部进结构，`mqttx` 全部实现。

## 5. 设计

### 5.1 结构

〔我的判断〕地址与身份平铺在顶层（最常变、参数集要覆盖的就是这几个），其余按
界面分组嵌套，只有用到才出现在 YAML 里：

```go
type ConnectParams struct {
	Transport string `yaml:"transport,omitempty"` // mqtt | mqtts | ws | wss；空 = mqtt
	Host      string `yaml:"host"`
	Port      int    `yaml:"port"`
	Path      string `yaml:"path,omitempty"`      // 只在 ws/wss 下有意义，空 = "/mqtt"
	Protocol  string `yaml:"protocol"`            // "3.1.1" | "5"

	ClientID      string `yaml:"clientId,omitempty"` // 可写 {{params.x}}；空 = 自动生成
	Username      string `yaml:"username,omitempty"` // 可写 {{params.x}}；空 = 匿名
	CredentialRef string `yaml:"credentialRef,omitempty"` // 已废弃，§7.12

	TLS     *TLSParams     `yaml:"tlsOptions,omitempty"`
	Session *SessionParams `yaml:"session,omitempty"`
	Will    *WillParams    `yaml:"will,omitempty"`
	V5      *V5Params      `yaml:"v5,omitempty"`
}

type TLSParams struct {
	CAFile   string `yaml:"caFile,omitempty"`
	CertFile string `yaml:"certFile,omitempty"`
	KeyFile  string `yaml:"keyFile,omitempty"`
	Insecure bool   `yaml:"insecure,omitempty"` // 跳过证书校验
}

type SessionParams struct {
	KeepAliveSec int   `yaml:"keepAliveSec,omitempty"` // 空 = 30（今天写死的值）
	Clean        *bool `yaml:"clean,omitempty"`        // 空 = true；v5 下即 Clean Start
	// 仅 v5
	ExpirySec     int  `yaml:"expirySec,omitempty"`     // 0 = 断开即结束
	ReceiveMax    int  `yaml:"receiveMax,omitempty"`
	MaxPacketSize int  `yaml:"maxPacketSize,omitempty"` // 0 = 不限
	TopicAliasMax int  `yaml:"topicAliasMax,omitempty"`
	ReqResponseInfo bool `yaml:"requestResponseInfo,omitempty"`
	ReqProblemInfo  *bool `yaml:"requestProblemInfo,omitempty"` // 空 = true（协议默认）
}

type WillParams struct {
	Topic   string `yaml:"topic"`
	Payload string `yaml:"payload,omitempty"` // 可写 {{params.x}}
	QoS     byte   `yaml:"qos,omitempty"`
	Retain  bool   `yaml:"retain,omitempty"`
	// 仅 v5
	DelaySec        int    `yaml:"delaySec,omitempty"`
	ExpirySec       int    `yaml:"expirySec,omitempty"`
	ContentType     string `yaml:"contentType,omitempty"`
	ResponseTopic   string `yaml:"responseTopic,omitempty"`
	CorrelationData string `yaml:"correlationData,omitempty"`
	PayloadUTF8     bool   `yaml:"payloadUtf8,omitempty"`
}

type V5Params struct {
	UserProperties []KV `yaml:"userProperties,omitempty"` // 有序、可重复键（协议允许）
}
```

字段名以实现为准，上面是形态。要点：

- **传输方式取代 `tls: bool`**。读旧文件时 `tls: true` → `transport: mqtts`，
  见 5.6。
- **TLS 证书组的 YAML 键是 `tlsOptions`**，避开旧的 `tls` 键，旧文件里的
  `tls: true` 就不会和新结构撞名。
- **证书文件存路径**，不存内容。〔我的判断〕只收绝对路径或 `~/` 开头的路径，
  相对路径校验报错——引擎拨号时不知道数据目录在哪，相对路径会因启动位置不同而
  指向不同文件。私钥文件本身的保护是用户的事，Buoy 不复制它。
- **会话、遗嘱、v5 组为 nil 就是全部取默认**，只配 host/port 的环境写出来和今天
  一样短。
- **哪些字段能写模板**〔我的判断〕：沿用 §7.11/§7.12 已有的 clientId、username，
  加上遗嘱的 topic 和 payload（遗嘱常带设备 SN）。其余字段只收具体值；在环境
  里写了模板的，校验报错并指出字段。模板里读到的参数照 §7.11 计入
  `paramset.Needs`，没值就阻塞。
- **用例覆盖会话字段**：§7.11「会话字段」那条〔待定〕本轮**延后**——先让环境和
  连接能配，用例层覆盖等有人要测会话行为时另议。
- **clean=false 与固定 clientId 的环境**〔我的判断〕：引擎照配置执行，不替用户改；
  同一环境的多个格子会共享那个会话（含残留订阅），这是用户显式选的。校验不报错，
  环境表单在关掉 clean 时提示一行「同一环境的用例会共享会话」。
- **自动重连不进结构**：它是「连接」页会话的行为，跑用例时自动重连会掩盖掉线。
  放在连接记录上（5.3）。
- 一份结构，**一个函数**把它（加上解析好的身份与密码）转成 `mqttx.Options`。
  `engine/run.go` 的巡检和 `engine/runner.go` 的跑用例现在各拼一份，改为都调它。

**巡检（`buoy check`）的例外**〔我的判断〕：巡检只回答「连得上吗」，按设计文档
§5.1 只连不发。它照用传输方式、地址、TLS、协议、v5 连接属性（这些决定能否连上），
但：

- clientId 仍随机生成（今天的行为）：用环境的固定 clientId 会把正在用它的连接踢下线。
- 强制 clean=true、会话过期 0：巡检不在 broker 上留持久会话。
- 不带遗嘱：巡检正常断开，遗嘱本来就不会发出；带模板的遗嘱也就不必渲染。

反目标「填了没用」说的是跑用例和「连接」页；巡检这三条例外写进 `buoy check`
的帮助文字和巡检结果的说明里，不是静默忽略。

### 5.2 校验（`config.validate` 一处）

在今天的协议校验之外，加：

- 传输方式只能是四个值之一；ws/wss 之外写了 `path` → 报错（防「填了没用」）。
- `tlsOptions` 只在 mqtts/wss 下允许。
- 3.1.1 下出现任何仅 v5 字段（会话的 v5 部分、遗嘱的 v5 部分、`v5` 组）→ 报错，
  消息写明「这些字段需要 MQTT 5」并列出字段。〔我的判断〕不静默丢弃：反目标第一条。
  界面上切到 3.1.1 时这些字段只是隐藏、值留着（沿用 `mockConn` 的做法），
  **保存时**才按上面规则——〔我的判断〕保存 3.1.1 时把仅 v5 的值清掉并在保存
  按钮旁提示一行「切到 3.1.1，已清掉 N 项 MQTT 5 字段」，而不是拒绝保存。
  YAML 手写出这种组合才报错。
- 遗嘱写了 payload 等字段却没有 topic → 报错。
- 数值越界（端口、QoS、keepalive 等）→ 报错，字段名写进消息。

环境和保存的连接走同一套校验；连接额外要求所有字段都是具体值（不含 `{{`）。

### 5.3 保存的连接：`connections.yaml`

〔我的判断〕存数据目录（§7.12：凡不属于安装文件的都在那里），与
`environments.yaml` 并列：

```yaml
# ~/.config/buoy/connections.yaml
connections:
  - id: c-7f3a
    name: 本机 broker
    autoReconnect: true
    connect:
      transport: ws
      host: localhost
      port: 8083
      protocol: "5"
      username: dev
```

- 数据层在 `core/config`（`Connection`、`LoadConnections` / `SaveConnections`），
  和环境同一个包、同一个 `ConnectParams`；桌面版直接用，CLI 本轮不读它。
- **密码**：键 `conn/<连接ID>`，按 §7.12 的读写链（环境变量 → `credentials.yaml`
  → 钥匙串）。删除连接时一起删。
- **受保护**〔我的判断〕：连接也有 `protected` 标记。从受保护环境新建的连接继承它，
  且不能在连接上取消（要取消，回环境上改）。受保护连接的密码只进钥匙串，与
  §7.12 对受保护环境的规定一致——否则从生产环境建一条连接，生产密码就被抄进了
  `credentials.yaml`。「连接」页对受保护连接沿用执行锁：能连、能订阅，发布前要
  显式解锁（设计文档 §5.1）。
- **ID** 新建时生成、之后不变，改名不断密码（与环境、参数集同一约定）。
- **导出不带连接**：导出按参数集挑，连接本来就不在其中。这与 §7.11「随手连一下，
  不为此建环境」一致——连接是个人的工作记录，不是可分享的测试资产。
- 没保存的连接仍然只在内存里，关掉应用就没了（`mockConn` 今天的语义）。

### 5.4 互转（数据层）

§7.11 定了两条，这里定接口，界面另写：

- **从环境新建连接**：`(环境, 参数集) → Connection`。用 `paramset.Identify` 解析
  身份，用同一套渲染把 clientId、username、遗嘱 topic/payload 填成具体值；密码
  从给出用户名的那一层取出、存到新连接的 `conn/<id>` 下（受保护的只进钥匙串，见 5.3）。clientId 三层都没给时
  生成一个具体值（连接不能是「自动」两个字）。解析不出（缺参数）→ 返回阻塞原因，
  不建半成品。新连接记下来源 `fromEnv: <环境ID>`，〔我的判断〕只用于界面显示
  「来自 us-staging」和将来「在工作台复现」的回跳，不参与任何解析。
- **连接存成环境**：`(Connection, 区域, 阶段, 改写) → Environment`。「改写」是
  用户逐项确认的「这个具体值改成 `{{params.x}}`」（§7.11，不自动猜）；数据层只负责
  套用改写、分配环境 ID、把密码从 `conn/<id>` 复制到 `env/<新ID>`。目标环境受保护
  时密码只进钥匙串（§7.12）。

### 5.5 `core/mqttx`

`mqttx.Options` 扩成与 5.1 对应的具体值形态（不含模板、不含 CredentialRef）。
两个实现都要覆盖全部字段：

- **3.1.1（paho.mqtt.golang）**：原生支持 ws/wss、证书、keepalive、clean、遗嘱。
- **5（paho.golang）**：它只接收一个 `net.Conn`。tcp/tls 今天已有；ws/wss 要自己
  建 WebSocket 连接再包成 `net.Conn`（二进制帧、子协议 `mqtt`）。〔我的判断〕
  用已在依赖树里的 `gorilla/websocket`（两个 paho 与 mochi 都依赖它），升为直接
  依赖。paho.golang v0.23 的 `autopaho/net.go` 里有一个未导出的
  `websocketConnector`，可照着写。
  会话属性、遗嘱属性、user properties 都映射到 CONNECT 报文的对应字段。
- **证书**：CA 文件追加到系统根证书之上（不是替换），客户端证书与私钥成对出现，
  缺一个报错。`insecure` 跳过校验。今天的 `MinVersion: TLS12` 保留。
- `testbroker`（mochi）要能起 ws 监听与 TLS 监听，测试才能覆盖四种传输。

### 5.6 旧文件

- `tls: true` → `transport: mqtts`；`tls: false` 或没写 → 没写 transport（即 mqtt）。
  〔我的判断〕载入时在内存里转换，**下次保存时**才以新形态写回，不在载入时改文件。
  旧键和新 `transport` 同时出现且矛盾 → 报错。
- `credentialRef` 照 §7.12 保留。
- 一条新的 testdata（`core/config/testdata/legacy/` 下已有 targets.yaml 的先例）
  覆盖旧 `tls` 形态。

### 5.7 界面上的改动（本轮）

- **环境表单**：用和「连接」页同一组表单控件——〔我的判断〕抽成一个
  `connectForm(c, *ConnectParams, mode)`，`mode` 只区分「可写模板」与「只收具体值」，
  以及环境独有的区域、阶段、受保护、环境参数（它们不在 `ConnectParams` 里，留在
  环境表单外层）。默认只露传输方式、地址、端口、协议、clientId、用户名、密码；
  其余在「高级」里折叠，与「连接」页现有的分组一致。
- **「连接」页**：`mockConn` 删除，改持 `config.Connection`；保存写
  `connections.yaml`；表单用同一个 `connectForm`。消息收发仍是 mock（非目标）。
  增强认证的两个字段从表单去掉。
- 参数集表格不受影响（身份三行读的仍是顶层 clientId / username）。

## 6. 留给实现者

- 字段的 Go 命名、YAML 键的最终拼写、默认值常量放哪。
- WebSocket 包装成 `net.Conn` 的具体写法（读写帧的缓冲方式）。
- `connectForm` 的内部拆分。
- 测试的组织：至少覆盖四种传输 × 两种协议能连上 testbroker；校验的每条报错；
  旧 `tls` 的读入与写回；互转两条路径（含缺参数阻塞、密码复制、受保护只进钥匙串）。

## 7. 对现有实现的影响

- `core/config`：`ConnectParams` 扩充与分组；校验；`Connection` 与
  `connections.yaml`；旧 `tls` 转换。
- `core/mqttx`：`Options` 扩充；两个实现全字段；v5 的 ws；testbroker 加 ws/TLS。
- `core/engine`：两处拼 `Options` 合成一个转换函数；渲染遗嘱模板。
- `core/paramset`：`Needs` 收遗嘱 topic/payload 里的参数。
- `core/creds`：`conn/<id>` 键（规则不变，只是多一类键）。
- `desktop`：`connectForm`；环境表单换用它；`mock_connect.go` 的 `mockConn` 删除，
  连接改持 `config.Connection` 并落盘。
- `cli`：无行为变化（不读 `connections.yaml`）；`buoy check` 自动获得新字段的支持。

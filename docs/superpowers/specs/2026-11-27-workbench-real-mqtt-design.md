# 工作台接真实 MQTT 设计

日期：2026-11-27 · 状态：待使用者审阅全文（做法 A、优雅关闭、配对规则已由使用者确认）

依据：UI 总规格 §7.4（完整客户端、多条连接同时在线、每条连接各持一个
`mqttx.Client`）；统一连接参数规格 §2「本轮不做」；交接清单第 3 项。

## 1. 意图

工作台（侧栏「连接」）的界面、连接参数、保存、密码、执行锁、复现预填已经是
真的，但连接、订阅、发布、消息流还是 `desktop/mock_connect.go` 里的假数据。
它存在的理由（§7.4）是调设备时同时看两头：一条连接扮设备、一条扮后端，看一条
消息从发出到回包的全程；手工调通的「发一条、等一条」随后要变成用例（交接清单
第 5 项「存成用例」依赖这里的收发配对）。这一项让它对真实 broker 工作。

## 2. 目标 / 非目标 / 反目标

**目标**
- 每条连接各持一个真实 `mqttx.Client`：连接、取消连接、断开、自动重连、订阅、
  退订、发布、收消息。
- 多条连接同时在线，互不影响；切换连接只是换着看。
- 优雅关闭〔使用者决定〕：用户断开、删除连接、换数据目录、退出应用时，已连上
  的连接发 DISCONNECT 正常下线（不触发遗嘱），后台 goroutine 全部收尾，不泄漏；
  整体有时限，不让退出卡住。
- 消息流的「发 / 收」配对可用（供第 5 项）。
- 文件去掉 `mock` 前缀，拆成数据与视图两份。

**非目标**
- 「存成用例」本身与断言生成（第 5 项）。
- 工作台按 codec 解码的**配置与界面**（在哪选、按连接还是按订阅）——设计未定。
  但本轮的显示管线要为它留好扩展点，见 §5.6「解码」。
- 多环境泳道（主界面规格 §2 非目标）。
- 跨应用重启保留会话、消息流落盘。
- 消息流搜索、导出。

**反目标**（技术上能跑也算失败）
- 界面线程等网络——任何一帧因为拨号、SUBACK、PUBACK 卡住。
- 悄悄丢消息：丢了（超出保留上限或 mqttx 通道溢出）却看不出来。断线排查时
  刚收到的消息正是证据。
- 正常关闭被 broker 当成异常掉线，触发遗嘱。
- 关掉、删掉、换目录后 goroutine 或 socket 残留。
- 工作台和引擎各有一套 MQTT 行为（如一边用 paho 自动重连、一边不用）。

## 3. 约束

- 界面是 mygo 即时模式，单线程；后台结果经通道回界面线程、`Invalidate` 唤醒，
  与 `drainRun` / `drainHealth` 同一模式。
- `mqttx` 是引擎与工作台共用的唯一 MQTT 层。按使用者的规矩，缺的能力改
  `Client` 接口与 `message.Message` 本身，不加 Wrapper、不加 V2。
- 两个协议版本（paho.golang v5、paho.mqtt.golang 3.1.1）行为要一致；引擎已关掉
  paho 的自动重连与连接重试，工作台也不用它们。
- **分层**〔使用者决定〕：`core / cli / desktop` 三层（立项文档：换界面框架的
  代价要可控）。判断标准：不依赖 `ui`、不依赖窗口生命周期、且 CLI 若做同一件事
  行为应当一样的——放 core。desktop 只放界面状态、视图、以及把 core 的结果 /
  事件折进界面的那一层。不为「CLI 也许会用」现在就加 CLI 命令。
- 用户可见文字集中在各文件顶部的 `msgXxx()`，中文。
- 测试：core 部分直接用 `core/mqttx/testbroker`（tcp / tls / ws / wss），不经界面；
  desktop 部分用 `ui.NewTester`。
- 完成前 `go test ./... && go vet ./... && go test -race ./desktop/ ./core/session/`
  全过。

## 4. 做法

考虑过的三种：

| | 做法 | 取舍 |
|---|---|---|
| **A（选定）** | 每条连接一个专属 goroutine（下称 worker），独占它的 `Client`；界面发命令，worker 回事件 | 同一条连接上的操作天然串行，重连中点发布之类的竞态不存在；关闭就是取消一个 ctx 再等它退出；能用 testbroker 逐条喂命令测 |
| B | 每个操作临时起 goroutine 直接调 `Client` | 代码最少；但重连会换掉 `Client`，临时 goroutine 可能拿着旧的，要加锁与代次，等于做半个 A |
| C | 用 paho 自带自动重连（autopaho / v3 AutoReconnect） | 两个协议版本重连行为、时机、错误各不同；和引擎特意关掉它的做法分成两套 |

使用者选 A，并要求支持优雅关闭。

## 5. 设计

### 5.1 `mqttx` 的改动（改接口本身）

```go
type Client interface {
    Subscribe(ctx, topic string, qos byte) (granted byte, err error) // 返回 broker 给的 QoS
    Unsubscribe(ctx, topic string) error                              // 新增
    Publish(ctx, m PublishMsg) error
    Incoming() <-chan *message.Message
    // Done 在连接断开后关闭（对端断开、网络错误、keepalive 超时、Close）。
    Done() <-chan struct{}                                            // 新增
    // Err 是断开的原因；Close 主动关闭的为 nil。Done 关闭前调用返回 nil。
    Err() error                                                       // 新增
    // Dropped 是 Incoming 通道满而丢掉的消息数，单调递增。
    Dropped() uint64                                                  // 新增，替代 log.Print
    Close() error // 已连上的发 DISCONNECT（reason 0）后关闭；幂等
}
```

- `Subscribe` 返回 granted QoS：工作台要在订阅行上显示「要 QoS 2，给了 1」。
  引擎调用处丢弃它即可。是否改签名还是另取，见 §7 留给实现者的第 1 条。
- 断开检测：v5 用 `paho.ClientConfig.OnClientError` 与 `OnServerDisconnect`
  （后者带 reason code，译成中文）；3.1.1 用 `SetConnectionLostHandler`。
  都只触发一次 `Done`。
- `message.Message` 加 `QoS byte`、`Retain bool`；v5 的 `Properties` 照旧
  （用户属性 + ResponseTopic），另补 ContentType、PayloadFormat、MessageExpiry
  若 paho 给得出。3.1.1 收进来的消息也填 QoS / Retain。
- `Close` 的时限：v5 `Disconnect` 只写一个包；3.1.1 `Disconnect(250)` 已有
  上限。`Close` 自身不超过约 300ms。
- 引擎跟着改：`Subscribe` 新签名、`Dropped` 取代日志（引擎可以继续只记日志）。
- `TopicMatch(filter, topic string) bool`：从 `core/verify/topic.go` 的
  `topicMatch` 挪到 `mqttx` 并导出（主题过滤是 MQTT 本身的规则），`verify`
  改调它。`mock_connect.go` 里那份拷贝（`mockTopicMatch`）随之删除。

### 5.2 `core/session`：一条长期在线的会话（原 worker）

新包。为什么不把重连做进 `mqttx.Client`：`Client` 是**一次连接**，断了就是断了
——引擎靠这一点让两个协议版本并排比时延，特意关了 paho 重连；`Session` 是**跨越
多次连接的整段生命周期**，外加订阅表与消息记录，职责不同。把重连塞进 `Client`
就得加一个 `AutoReconnect` 选项让引擎关掉，正是禁止的可选补丁参数。

```go
// Pool 持有全部会话：一个父 ctx、一个 WaitGroup、一个共用的事件通道。
func NewPool(notify func()) *Pool          // notify 在有新事件时调用（desktop 传 Invalidate）
func (p *Pool) Start(id string, o Options) *Session
func (p *Pool) Events() <-chan Event        // 每个 Event 带 *Session，调用方按指针认
func (p *Pool) Shutdown(timeout time.Duration)

func (s *Session) Subscribe(topic string, qos byte)
func (s *Session) Unsubscribe(topic string)
func (s *Session) Publish(seq uint64, m mqttx.PublishMsg)
func (s *Session) Disconnect()              // 取消连接与断开都是它

type Options struct {
    mqttx.Options              // 连接参数：用户名、密码、ClientID 都已是具体值
    AutoReconnect bool
    Subs    []Sub              // 连上时一并订上的（没连着时加的订阅）
    Backoff func(attempt int) time.Duration // 测试注入；nil = §5.3 的默认
}
```

所有方法都不阻塞（见下），可以在界面线程调。签名是方向，细节由实现者定。

- **事件按会话指针认，不另设代次**：每次「连接」都 `Start` 一个新 `Session`，
  desktop 只认当前持有的那个指针，旧会话的迟到事件自然丢弃。

以下各条原是 desktop 里 worker 的设计，现在都是 `Session` 内部：

- **输入**：连接参数、命令队列、`Pool` 的父 ctx（见 §5.5）。身份只有用户名、
  密码、ClientID 三样具体值：密码按 `paramset.ConnPasswordKey` 存的（或表单里
  填的）由 desktop 取出放进 `Options`。**`session` 不认旧凭据别名**〔使用者决定〕：
  保存的连接本来就不允许 `credentialRef`（`ConnectParams.Validate(concrete)`
  报「连接不用 credentialRef」），`engine.ConnectionFromEnv` 也不把它带进连接，
  所以工作台拿到的连接不会有它，`session` 不依赖 `core/creds`。desktop 在
  `Start` 前若发现 `CredentialRef` 非空（只可能是手改了文件），按连接失败报同一句，
  不拨号。
- **命令**：`subscribe{topic,qos}`、`unsubscribe{topic}`、
  `publish{seq, PublishMsg}`、`disconnect`。连接本身是创建 worker 时开始的；
  「取消连接」与「断开」都是 `disconnect`。
- **事件**（发到 `Pool` 共用的事件通道，带 `*Session`）：
  `connecting{attempt}`、`connected`、`connectFailed{reason, willRetryAt}`、
  `dropped{reason}`、`subAck{topic, granted | deniedReason}`、
  `unsubAck{topic, err}`、`pubAck{seq, err}`、`received{*message.Message}`、
  `overflow{n}`、`exited`。
- **循环**：拨号（ctx 可取消）→ 成功则补订当前订阅表（重连时）→ `select` 命令、
  `Incoming()`、`Done()`、在途操作的结果、ctx。〔builder check 第 3 条，Claude 的
  判断〕命令按到达顺序**发出**，但发布 / 订阅 / 退订**异步在途**：每个在 worker
  派生的小 goroutine 里调 `Client`，带自己的期限（10s，和连接超时同量级）与
  从 worker ctx 派生的 ctx，结果回 worker 再转成事件。worker 循环本身从不等
  ACK，所以等 PUBACK 时照样收消息、看得到断线；`disconnect` 取消 worker ctx
  就取消了全部在途操作，worker 等它们都回来（各自很快因 ctx 返回）再退出。
- **命令队列不会让界面阻塞**：界面往里放命令是加锁追加到切片 + 非阻塞地通知
  worker，不是往有界通道里送——通道满就会把界面线程卡住，正是反目标。队列
  只在 worker 退出后被丢弃。
- **订阅表归 `Session` 管一份**：重连成功后按它补订，界面不用重发。界面那份是
  显示用的（在 `Stream` 里，见 §5.6），由 `subAck` / `unsubAck` 更新。
- **收消息不阻塞**：从 `Incoming()` 读出来就发事件。事件通道有缓冲；满了时不等，
  把消息记进 `overflow` 计数，下一次能发时补一条 `overflow{n}`。界面线程每帧都
  会取空它，正常不会满。

### 5.3 自动重连

- 只在**非用户造成的**断开后重连（`Done` 关闭且不是我们 `Close` 的），并且连接
  的 `AutoReconnect` 开着。用户点「断开」永不重连。
- 第一次就没连上（从未 `connected`）不重连，停在「连接失败」——参数多半是错的，
  反复撞没有意义。
- 退避：1s、2s、4s、8s、16s，之后每 30s 一次，不设次数上限；每次拨号前发
  `connecting{attempt}`，失败发 `connectFailed{reason, willRetryAt}`。界面顶栏
  显示「重新连接中（第 n 次）」或「连接失败，xx 秒后重试」，「断开」可以随时停。
- 重连后用同一个 ClientID；Clean Start 照连接参数。补订失败的订阅照样报 `subAck`
  拒绝，不让整条重连失败。

### 5.4 界面侧状态（desktop）

- desktop 的 `connSession` 去掉假数据相关字段，持有当前的 `*session.Session`
  与一份 `*session.Stream`。`connPhase` 不变：idle / connecting / failed /
  connected / dropped；「重新连接中」就是有消息流时的 connecting（现有视图已经
  这样表达）。phase 由事件推出，留在 desktop（它是界面的表达）。
- `drainConn()` 在每帧开头取空 `Pool.Events()`，按 `*Session` 找到会话，交给它的
  `Stream.Apply` 并更新 phase；和 `drainRun`、`drainHealth` 放在一起（`shell.go`）。
  取代 `mockConnectTick`。
- **订阅行**：发出后显示「订阅中」，`subAck` 后显示授予的 QoS；被拒显示原因、
  描红，留着直到用户删掉。没连着时也能加订阅，下次连上时一并订上。
- **发布**：点「发布」立刻把一条「发」追加进消息流，状态「发送中」（QoS 0 直接
  记成已发出）；`pubAck` 后变成「已确认」或「失败：原因」。没连上时发布按钮不可用。
  受保护连接的执行锁照旧。
- 选中、详情、按订阅过滤（用 `mqttx.TopicMatch`）是界面状态，留在 desktop，
  都按 `seq` 认。

### 5.5 优雅关闭

应用级的一个 `session.Pool`（挂在连接页状态上，跨 ⌘R 存活）持有全部会话、
一个父 ctx 与一个 `sync.WaitGroup`。下表里「worker」即 `Session` 的后台 goroutine。

| 时机 | 做法 |
|---|---|
| 用户点「断开」 / 「取消连接」 | 发 `disconnect`：连上的 `Close()`（发 DISCONNECT），拨号中的取消拨号 ctx；worker 发 `exited` 后退出。界面立刻显示「已断开」，不等 |
| 删除连接 | 同上，然后丢掉会话；迟到事件按 ID 找不到会话，丢弃 |
| 换数据目录（`attachConnStore`） | 上一个目录保存的连接会话不跟过来：先逐个按「断开」关掉，再丢弃。没保存的草稿跟过来，连接也保持 |
| 重新载入（⌘R） | 不动连接：`reload` 已经保留 `a.mock`，连接与库数据无关 |
| 退出应用（`mygo.App.OnQuit`） | `Pool.Shutdown(2s)`：对全部 worker 发 `disconnect`、取消父 ctx，等 WaitGroup，超过 2s 不再等、直接返回（进程随后退出，socket 由系统回收） |

- worker 收到 `disconnect` 时，若有正在执行的命令（如等 PUBACK），先取消它的
  ctx，再 `Close`——不为了等一个 ACK 拖住关闭。被取消的发布记成「失败：已断开」。
- `Shutdown` 之后再来的命令一律忽略。
- 测试守：断开后 `Done` 关闭、broker 侧看到正常 DISCONNECT 而非掉线（遗嘱没发）；
  删除、换目录、`Shutdown` 后 worker 全部退出（WaitGroup 归零，不靠
  `runtime.NumGoroutine`）。

### 5.6 消息流：`session.Stream`（core）

`Stream` 是一条连接的消息记录与订阅显示表，普通数据结构、不加锁，由持有者在
一个线程上用（desktop 在界面线程）：`Apply(Event)` 折入事件，`AddSent(...)`
记一条刚点的发布并返回它的 `seq`，`Records()`、`Dropped()`、`ReplyTo(seq)`、
`Subs()`。

- **记录**：每条带单调递增的 `seq`，选中、配对、详情都按 `seq` 认，不按下标
  （丢最旧的会让下标挪位）。字段：时间、方向、主题、原始字节、QoS、retain、
  v5 属性、关联数据、发布状态、列表用的单行文字。
- **保留**〔默认，使用者未反对〕：每条连接最近 5000 条，超出丢最旧；顶栏显示
  「已丢弃 N 条较早的消息」，计数包括 mqttx 通道溢出与事件通道溢出。
- **显示**〔默认；列表一行一条由使用者确认〕：消息流列表**一条消息始终一行**
  （时间、收/发、主题、内容，内容放不下截断），多行只出现在选中后的详情区。
  - 列表里的内容：能解析成 JSON 的压成紧凑单行（`json.Compact`，设备发来的
    JSON 常自带换行缩进）；否则是合法 UTF-8 的按文本，换行、制表符换成空格，
    其余控制字符去掉；否则显示 `hex` 标记加前一段十六进制。
  - 详情区：JSON 缩进展开；文本原样；二进制按十六进制分行显示。另列 QoS、
    retain、v5 属性。
  - 这一行的文字每条消息只算一次（`Apply` 收进来时算好存着），不在每帧重算。
  - 三种格式化是 core 的纯函数（名字由实现者定）：将来 CLI 打印消息用同一套。
- **解码：为非 JSON 数据留扩展点**〔使用者要求：codec 设计未定，但要保留扩展性〕
  - 记录**永远保留原始字节**；单行文字、展开文字都是从原始字节派生的，可以重算。
  - 派生走「选解码器 → 解码 → 渲染」一条路，不在格式化函数里写死 JSON：
    - 解码器就是现有的 `codec.Codec`（`core/codec` 注册表）。将来加 protobuf、
      MessagePack 等，注册一个 codec 即可，工作台不改。
    - `Stream` 持有一个**按主题选解码器**的函数（如
      `Decoder func(topic string) codec.Codec`）。本轮只有默认实现「自动」：
      能按 JSON 解就用 json codec，否则按文本，再不行按十六进制。将来按连接或按
      订阅配置 codec，只是换掉这个函数。
    - 渲染：JSON 直接从原始字节压缩 / 缩进（保住字段顺序——解码成 map 再序列化
      会打乱）；其他 codec 解出的结构按同样的单行 / 展开规则渲染。解码失败退回
      文本 / 十六进制，详情区写明「按 xx 解码失败：原因」。
  - 记录存下「用的是哪个解码器」；解码器换了，`Stream` 提供重算全部派生文字的
    入口（如 `Redecode()`），不用重新收消息。
  - 发布一侧本轮仍是「输入框里的文字原样作为字节发出」；将来按 codec 编码
    （`Codec.Encode`）在发布框上加，不影响 `Session`。
- **同时在线**〔默认〕：不设上限。
- **配对**〔使用者决定〕：这是默认配对，第 5 项里用户可以改选。
  1. 「发」带了 v5 关联数据（CorrelationData）：配之后第一条关联数据相同的「收」。
  2. 否则：配之后收到的第一条「收」，只跳过主题**和**内容都与那条「发」逐字节
     相同的（那才是自己的回显）。同主题、内容不同的照样配上——请求与回包
     走同一个主题的设备不能被当成回显跳过。
  3. 不用 v5 订阅的 No Local：自己的消息被 broker 投递回来，留在消息流里本身
     是证据。
  即 `Stream.ReplyTo(seq)`，取代 desktop 的 `replyTo`。
- 「保持消息流」规则不变：重连到同一地址接着记，换了地址从头开始（`keepsStream`）。

### 5.7 文件

| 放哪 | 内容 |
|---|---|
| `core/mqttx` | `Client` 接口改动（§5.1）、`TopicMatch`（从 `core/verify` 挪来） |
| `core/message` | `Message` 加 QoS / retain；显示格式化（单行、展开、十六进制），输入是原始字节加所选 codec |
| `core/session`（新） | `Pool`、`Session`（重连、补订、异步操作、优雅关闭、事件）、`Stream`（记录、上限、丢弃计数、配对、订阅显示表） |
| `desktop/conn.go` | 连接列表与每条连接的界面状态（表单、phase、选中、过滤……）、`drainConn` |
| `desktop/connview.go` | 视图（现 `mockConnect`、`mockSession`、`mockStream` 等） |
- 名字去掉 `mock` 前缀（`mockConn` → `connParams` 或类似、`mockConnState` →
  `connState`……）；种子演示连接（`mockConns`、`mockSecrets`、`mockMessages`）
  删除：没有数据目录时连接列表为空，点 + 新建。
- `mock_connect.go`、`mock_connect_test.go` 删除；测试迁到 `conn_test.go`、
  `connview_test.go`。

## 6. 测试要点

- mqttx：`Unsubscribe` 后不再收到；`Done` / `Err` 在对端断开、网络断开、`Close`
  三种情况下的值；granted QoS；3.1.1 消息带 QoS / retain；`Dropped` 计数；
  `Close` 发的是正常 DISCONNECT（broker 侧遗嘱未发）。两个协议版本都跑。
- `core/message`：单行 / 展开 / 十六进制格式化（JSON 带换行、非 UTF-8、控制字符）。
- `core/session` 的 `Stream`：上限与丢弃计数、配对三条规则（关联数据、逐字节
  回显跳过、同主题不同内容照配）。
- `core/session` 的 `Session` / `Pool`（不经界面，直连 testbroker）：连接、取消拨号、订阅被拒、发布确认 / 失败、断线后按退避重连并补订、
  用户断开不重连、首次失败不重连、`disconnect` 打断等待中的发布。
- 界面：`ui.NewTester` 下连上 testbroker，一条连接发、另一条订阅收到；切换连接
  不影响另一条；换数据目录关掉旧目录的连接；`Shutdown` 后 worker 全退出。
- `-race` 下全过。

## 7. 留给实现者

1. `Subscribe` 返回 granted QoS：改签名（引擎调用处一并改）还是加一个
   `SubscribeResult`——按「改现有接口」的规矩倾向改签名，由实现时看引擎调用处
   多少定。
2. testbroker 需要能「踢掉一个客户端」或「停了再在同端口起来」以测重连；怎么
   加由实现者定。
3. 退避的时间做成可注入（测试不等真实秒数）。
4. 事件通道的缓冲大小；事件通道满时，控制类事件（connected、dropped、pubAck、
   subAck、exited）不能像 received 那样只计数丢弃——实现者保证它们送达
   （例如 worker 侧为控制事件留一个小的待发队列）。
5. mygo 的最后一个窗口关闭是否触发退出；若不触发，关窗口时是否也关连接，实现时
   确认后按「与退出一致」处理。
6. v5 收到 `DISCONNECT`（服务端踢下线）时的 reason code 中文译文，沿用
   `msgConnackReason` 的风格。

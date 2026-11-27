# 工作台接真实 MQTT 实现计划

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 工作台每条连接各持一个真实 MQTT 会话（连接 / 取消 / 断开 / 自动重连 / 订阅 / 退订 / 发布 / 收消息），支持优雅关闭；通用部分进 core。

**Architecture:** `mqttx.Client` 补齐一次连接所需的能力（退订、断开信号、granted QoS、丢弃计数）；新包 `core/session` 用「每会话一个 goroutine」承载跨多次连接的生命周期（`Session`、`Pool`），并提供界面线程用的消息记录 `Stream`；`core/message` 提供按 codec 的显示渲染。desktop 只保留界面状态、视图和 `drainConn`。

**Tech Stack:** Go；paho.golang（v5）、paho.mqtt.golang（3.1.1）；mochi-mqtt（testbroker）；mygo `ui`（`ui.NewTester`）。

**Spec:** `docs/superpowers/specs/2026-11-27-workbench-real-mqtt-design.md`

## Global Constraints

- 分层：不依赖 `ui`、不依赖窗口生命周期的放 core；desktop 只放界面状态、视图、`drainConn`。不加 CLI 命令。
- 改现有接口本身，不加 Wrapper / V2 / 可选补丁参数（使用者全局规矩）。
- 用户可见文字集中在各文件顶部的 `msgXxx()`，中文。
- 界面线程永不等网络：desktop 调 `session` 的任何方法都不阻塞。
- 两个协议版本行为一致；不用 paho 自带的自动重连 / 连接重试。
- `session` 不认 `CredentialRef`，不依赖 `core/creds`。
- 消息保留：每条连接 `5000` 条；退避 `1s, 2s, 4s, 8s, 16s`，之后每 `30s`；单个订阅 / 发布 / 退订期限 `10s`；退出时 `Shutdown` 最多等 `2s`。
- 每个任务结束跑：`go build ./... && go vet ./...` 加本任务涉及包的 `go test`；整期结束跑 `go test ./... && go vet ./... && go test -race ./desktop/ ./core/session/ ./core/mqttx/`。
- 每个任务一次提交，提交说明中文、conventional 前缀（沿用仓库风格）。

## Review Focus

1. **同主题请求 / 回包**：设备在同一主题上回包（内容不同）——配对必须配上，不能当回显跳过。→ Task 5 `TestReplyToSameTopicDifferentPayload`。
2. **发布时连接正好断了**：在途的 QoS 1 发布不能永远停在「发送中」。→ Task 6 `TestDisconnectFailsInFlightPublish`、Task 7 `TestDropFailsInFlightPublish`。
3. **broker 消息洪峰**：短时间收到上万条，界面不卡、记录封顶 5000、丢弃数看得见。→ Task 5 `TestStreamLimitCountsDropped`、Task 6 `TestFloodDoesNotBlock`。
4. **二进制 / 非 UTF-8 / 带换行的负载**：列表仍一行，不出现控制字符。→ Task 4 `TestRenderLineIsOneLine`。
5. **快速「取消 → 再连」**：旧会话的迟到事件不能把新会话的状态改回去。→ Task 9 `TestStaleSessionEventsIgnored`。

---

## 文件结构

| 文件 | 职责 | 任务 |
|---|---|---|
| `core/mqttx/topic.go`（新）、`topic_test.go` | `TopicMatch`（自 `core/verify/topic.go` 挪来） | 1 |
| `core/message/message.go` | `Message` 加 `QoS`、`Retain` | 1 |
| `core/mqttx/client.go`、`v5.go`、`v311.go` | `Client` 接口新方法与实现 | 1–3 |
| `core/mqttx/testbroker/broker.go` | `Kicker` 选项（踢掉客户端，测断线） | 3 |
| `core/message/render.go`（新）、`render_test.go` | `Render`：单行 / 展开 / 十六进制，按 codec | 4 |
| `core/session/event.go`（新） | `Event`、`EventKind`、`Sub` | 5 |
| `core/session/stream.go`（新）、`stream_test.go` | `Stream` | 5 |
| `core/session/session.go`、`pool.go`（新）、`session_test.go` | `Session`、`Pool`、重连 | 6–7 |
| `desktop/conn.go`、`connview.go`（新，取代 `mock_connect.go`） | 界面状态 + `drainConn`；视图 | 8–10 |
| `desktop/conn_test.go`、`connview_test.go`（取代 `mock_connect_test.go`） | 测试 | 8–10 |
| `desktop/mock.go`、`shell.go`、`bridge.go`、`sidebar.go`、`main.go` | 跟着改名 / 接线 | 8–10 |

---

### Task 1: `TopicMatch` 进 mqttx；收到的消息带 QoS 与 retain

**Files:**
- Create: `core/mqttx/topic.go`、`core/mqttx/topic_test.go`
- Delete: `core/verify/topic.go`、`core/verify/topic_test.go`（用例搬进 `core/mqttx/topic_test.go`）
- Modify: `core/verify/mqtt.go:142`（改调 `mqttx.TopicMatch`）、`core/message/message.go`、`core/mqttx/v5.go`（`OnPublishReceived`）、`core/mqttx/v311.go`（`SetDefaultPublishHandler`）
- Test: `core/mqttx/v5_test.go`、`core/mqttx/v311_test.go`

**Interfaces:**
- Produces: `func TopicMatch(filter, topic string) bool`（语义同原 `verify.topicMatch`，含「空过滤器匹配一切」）；`message.Message` 新字段 `QoS byte`、`Retain bool`。

- [ ] **Step 1: 搬测试**：把 `core/verify/topic_test.go` 的表格用例原样搬到 `core/mqttx/topic_test.go`，函数名 `TestTopicMatch`，调用 `TopicMatch`。
- [ ] **Step 2: 写收消息字段的失败测试**（两个版本各一，用 testbroker）：

```go
// v5_test.go / v311_test.go 各一份，协议不同
func TestIncomingCarriesQoSAndRetain(t *testing.T) {
	// 发布方先发一条 retain、QoS 1 的消息到 "t/r"，再连接订阅方以 QoS 1 订阅 "t/r"
	// 断言：收到的 msg.Topic == "t/r", msg.Retain == true, msg.QoS == 1
}
```

- [ ] **Step 3: 跑，确认失败**：`go test ./core/mqttx/ -run 'TestTopicMatch|TestIncomingCarriesQoSAndRetain'` → 编译失败（`TopicMatch`、`QoS` 未定义）。
- [ ] **Step 4: 实现**：`topic.go` 搬入函数体；`Message` 加两字段；v5 从 `pr.Packet.QoS`、`pr.Packet.Retain` 填，3.1.1 从 `m.Qos()`、`m.Retained()` 填。v5 的 `Properties` 另补 `ContentType`（键 `"ContentType"`，非空才放），供详情区显示（spec §5.1）。`verify` 改调 `mqttx.TopicMatch`，删原文件。
- [ ] **Step 5: 跑**：`go test ./core/mqttx/ ./core/verify/ ./core/engine/` → PASS。
- [ ] **Step 6: 提交** `feat(mqttx): TopicMatch 挪进 mqttx，收到的消息带 QoS 与 retain`

---

### Task 2: `Client` 的订阅结果、退订、丢弃计数

**Files:**
- Modify: `core/mqttx/client.go`（接口、`incomingChan`）、`v5.go`、`v311.go`、`core/engine/runner.go:334` 及 engine 测试里的 `c.Subscribe(...)` 调用处
- Test: `core/mqttx/client_test.go`（两个版本表驱动，沿用该文件现有的 `for _, proto := range` 写法）

**Interfaces:**
- Produces:
  - `Subscribe(ctx context.Context, topic string, qos byte) (granted byte, err error)`——被拒时仍返回 `*SubscribeError`。
  - `Unsubscribe(ctx context.Context, topic string) error`
  - `Dropped() uint64`——`incomingChan.push` 丢最旧时 +1，不再 `log.Print`（删 `msgIncomingFull`）。

- [ ] **Step 1: 失败测试**（`client_test.go`，两个版本）：
  - `TestSubscribeReturnsGrantedQoS`：订阅 QoS 2，`granted == 2`（mochi 默认给满）。
  - `TestUnsubscribeStopsDelivery`：订阅 `a/b` → 发一条收到 → `Unsubscribe` → 再发一条，500ms 内 `Incoming()` 无消息。
  - `TestDroppedCountsOverflow`：订阅后不读 `Incoming()`，发 `incomingCap+10` 条 QoS 0，等到 `Dropped() >= 10`（轮询 ≤2s）。
- [ ] **Step 2: 跑确认失败**：`go test ./core/mqttx/ -run 'TestSubscribeReturnsGrantedQoS|TestUnsubscribeStopsDelivery|TestDroppedCountsOverflow'`。
- [ ] **Step 3: 实现**：v5 granted 取 `sa.Reasons[0]`（<0x80 即 granted QoS）；3.1.1 取 `SubscribeToken.Result()[topic]`。v5 `client.Unsubscribe(ctx, &paho.Unsubscribe{Topics: []string{topic}})`；3.1.1 `client.Unsubscribe(topic)` + `waitToken`。`incomingChan` 加 `dropped atomic.Uint64`。引擎调用处改为 `if _, err := client.Subscribe(...)`。
- [ ] **Step 4: 跑**：`go test ./core/... && go vet ./...` → PASS。
- [ ] **Step 5: 提交** `feat(mqttx): Subscribe 返回授予的 QoS，加 Unsubscribe 与丢弃计数`

---

### Task 3: `Client` 的断开信号与正常关闭

**Files:**
- Modify: `core/mqttx/client.go`、`v5.go`、`v311.go`、`core/mqttx/testbroker/broker.go`
- Test: `core/mqttx/client_test.go`、`core/mqttx/testbroker/broker_test.go`

**Interfaces:**
- Produces:
  - `Done() <-chan struct{}`：连接断开（对端 DISCONNECT、网络错误、keepalive 超时、`Close`）后关闭，只关一次。
  - `Err() error`：`Done` 关闭前为 nil；`Close` 造成的为 nil；否则为中文原因（`msgConnectionLost(host, port, cause)`；v5 服务端 DISCONNECT 用 `msgServerDisconnect(host, port, reason)`，reason 沿用 `msgConnackReason` 风格新写 `msgDisconnectReason(code byte)`）。
  - `Close()`：已连上的发 DISCONNECT（reason 0）；幂等；自身 ≤ ~300ms。
  - testbroker：`type Kicker struct{...}`；`func Kickable(k *Kicker) Opt`；`func (k *Kicker) Kick(clientID string) bool`（不发 DISCONNECT，直接断 socket，模拟掉线）。`Start*` 系列也要能带它：给 `StartOn` 用即可。
- 实现提示：v5 用 `ClientConfig.OnClientError` 与 `OnServerDisconnect`；3.1.1 用 `SetConnectionLostHandler`。两者都经同一个 `closeOnce` 关 `done`。`Close` 先把「是我关的」记下再断，避免 `OnClientError` 抢先写入错误。

- [ ] **Step 1: 失败测试**（两个版本）：
  - `TestDoneOnClose`：`Close()` 后 1s 内 `Done()` 关闭，`Err() == nil`。
  - `TestDoneOnKick`：`Kicker.Kick(clientID)` 后 `Done()` 关闭（≤ keepalive+2s；测试把 KeepAlive 设 2），`Err() != nil`。
  - `TestCloseIsGracefulNoWill`：客户端 A 带遗嘱（topic `will/a`）；客户端 B 订阅 `will/a`；A `Close()`；B 1s 内收不到任何消息。对照组 `TestKickFiresWill`：Kick A，B 收到遗嘱。
- [ ] **Step 2: 跑确认失败**：`go test ./core/mqttx/ -run 'TestDoneOn|TestCloseIsGraceful|TestKickFiresWill'`。
- [ ] **Step 3: 实现**（见上）。testbroker 的 `Kicker` 保存 `*mqtt.Server`，`Kick` 用 `server.Clients.Get(id)` 后 `cl.Stop(errors.New("kicked"))`。
- [ ] **Step 4: 跑**：`go test ./core/mqttx/... && go test -race -count=3 ./core/mqttx/ -run 'TestDoneOn|TestClose'` → PASS。
- [ ] **Step 5: 提交** `feat(mqttx): Client 加 Done/Err 断开信号，Close 正常下线不触发遗嘱`

---

### Task 4: 消息显示渲染（按 codec，可扩展）

**Files:**
- Create: `core/message/render.go`、`core/message/render_test.go`

**Interfaces:**
- Produces:

```go
// Rendered 是一条负载的两种显示：列表里的一行与详情里的全文。
type Rendered struct {
	Line string // 一行：无换行、无控制字符
	Full string // 详情：JSON 缩进、文本原样、二进制按行十六进制
	As   string // 实际用的解码："json" / "text" / "hex" / codec 名
	Err  string // 指定的 codec 解码失败时的原因（已退回 text/hex）；否则 ""
}

// Render 渲染 raw。c 为 nil 表示「自动」：能解析成 JSON 走 json，
// 否则合法 UTF-8 走 text，否则 hex。c 非 nil 时先用它解码，失败退回自动并写 Err。
func Render(raw []byte, c codec.Codec) Rendered
```

- 固定值：`Line` 最多 `512` 个 rune，超出截断加 `…`；hex 的 `Line` 为 `"hex "` + 前 `32` 字节（两位小写十六进制、空格分隔）+ 超出时 `" …"`；`Full` 的 hex 每行 `16` 字节，行首 `%08x` 偏移。
- JSON 走 `json.Compact` / `json.Indent`（直接作用于原始字节，保字段顺序）。名为 `"json"` 的 codec 走同一路径；其他 codec 解出 `any` 后用 `json.Marshal` / `MarshalIndent` 渲染。
- `Err` 文案：`msgDecodeFailed(name string, err error)` → `按 %s 解码失败：%v`。

- [ ] **Step 1: 失败测试**：

```go
func TestRenderJSONCompactsAndIndents(t *testing.T) {
	r := Render([]byte("{\n  \"b\": 1,\n  \"a\": [1, 2]\n}"), nil)
	// r.As == "json"; r.Line == `{"b":1,"a":[1,2]}`; r.Full == "{\n  \"b\": 1,\n  \"a\": [\n    1,\n    2\n  ]\n}"
}
func TestRenderLineIsOneLine(t *testing.T) {
	// "a\tb\nc\x01d" → As "text", Line "a b cd"（\t \n → 空格，其余控制字符去掉），Full 原样
	// []byte{0xff, 0x00, 0x10} → As "hex", Line "hex ff 00 10", Full "00000000  ff 00 10"
	// 40 字节非 UTF-8 → Line 以 " …" 结尾，含 32 组
	// 600 个 'x' 的文本 → Line 为 512 个 rune + "…"
}
func TestRenderWithCodecFallsBack(t *testing.T) {
	// 一个 Decode 总返回错误的假 codec（Name "proto"）：As "text"，Err == "按 proto 解码失败：boom"
	// 一个 Decode 返回 map{"k":"v"} 的假 codec（Name "fake"）：As "fake"，Line `{"k":"v"}`
}
```

- [ ] **Step 2: 跑确认失败**：`go test ./core/message/` → `Render` 未定义。
- [ ] **Step 3: 实现** `render.go`。
- [ ] **Step 4: 跑**：`go test ./core/message/ && go vet ./core/...` → PASS。
- [ ] **Step 5: 提交** `feat(message): 按 codec 渲染负载的单行与全文`

---

### Task 5: `session.Stream`：消息记录、上限、配对、订阅显示

**Files:**
- Create: `core/session/event.go`、`core/session/stream.go`、`core/session/stream_test.go`

**Interfaces:**
- Produces（`event.go`，Task 6 产生这些事件）：

```go
type EventKind int
const (
	EvConnecting    EventKind = iota // Attempt
	EvConnected
	EvConnectFailed // Err；RetryAt 非零表示会在那时重试
	EvDropped       // Err（异常断开）；用户断开不发它
	EvSubAck        // Topic、Granted；被拒或失败时 Err
	EvUnsubAck      // Topic、Err
	EvPubAck        // Seq、Err
	EvReceived      // Msg
	EvOverflow      // N：本次新增丢弃数
	EvExited        // 会话 goroutine 已退出
)
type Event struct {
	S       *Session
	Kind    EventKind
	Attempt int
	Err     error
	RetryAt time.Time
	Topic   string
	Granted byte
	Seq     uint64
	Msg     *message.Message
	N       uint64
}
type Sub struct { Topic string; QoS byte }
```

- Produces（`stream.go`）：

```go
const DefaultLimit = 5000
type Dir int      // Sent, Received
type PubState int // PubPending, PubDone, PubFailed
type SubState int // SubPending, SubGranted, SubDenied
type Record struct {
	Seq uint64; At time.Time; Dir Dir; Topic string; Raw []byte
	QoS byte; Retain bool; Props map[string]string; CorrelationData []byte
	Pub PubState; PubErr string
	View message.Rendered
}
type SubRow struct { Topic string; QoS byte; State SubState; Granted byte; Reason string }

func NewStream(limit int) *Stream
func (st *Stream) SetDecoder(d func(topic string) codec.Codec) // nil = 自动；会 Redecode
func (st *Stream) Redecode()
func (st *Stream) AddSent(m mqttx.PublishMsg, at time.Time) uint64 // 记为 PubPending，返回 seq
func (st *Stream) Apply(ev Event) // Received/PubAck/SubAck/UnsubAck/Overflow；其余忽略
func (st *Stream) AddSub(topic string, qos byte) bool // 重复返回 false；状态 SubPending
func (st *Stream) RemoveSub(topic string)
func (st *Stream) Records() []Record // 旧 → 新
func (st *Stream) Get(seq uint64) (Record, bool)
func (st *Stream) Dropped() uint64 // 超上限丢的 + Overflow 累计
func (st *Stream) ReplyTo(seq uint64) (uint64, bool)
func (st *Stream) Subs() []SubRow
func (st *Stream) SubCount(filter string) int // 收到的、主题匹配 filter 的条数
func (st *Stream) PendingPubs() []uint64 // 仍在 PubPending 的 seq（Task 9 断开时用）
```

- `ReplyTo` 规则（spec §5.6）：发出的那条带 `CorrelationData` → 之后第一条 `CorrelationData` 逐字节相等的「收」；否则之后第一条「收」，跳过 `Topic` 与 `Raw` 都与那条「发」逐字节相同的。
- `seq` 从 1 开始（0 留给调用方表示「未选」）。
- 不加锁；文档注释写明「只在一个线程上用」。

- [ ] **Step 1: 失败测试**（构造 `Event` 直接喂 `Apply`，不连 broker）：
  - `TestStreamLimitCountsDropped`：limit 3，收 5 条 → `Records()` 是最后 3 条、seq 仍单调；`Dropped()==2`；再 `Apply(EvOverflow N=4)` → `Dropped()==6`。
  - `TestReplyToSkipsExactEcho`：发 `a/b {"x":1}`，收 `a/b {"x":1}`（回显），收 `a/c ok` → `ReplyTo` 指向 `a/c` 那条。
  - `TestReplyToSameTopicDifferentPayload`：发 `rpc {"q":1}`，收 `rpc {"r":2}` → 配上。
  - `TestReplyToByCorrelationData`：发带 `CorrelationData "c1"`；收一条无关联数据、一条 `"c2"`、一条 `"c1"` → 配 `"c1"`。
  - `TestReplyToNone`：发后无「收」→ `ok == false`。
  - `TestPubAckSetsState`：`AddSent` → `PubPending`；`Apply(EvPubAck{Seq, Err:nil})` → `PubDone`；另一条带 Err → `PubFailed`、`PubErr` 为 `Err.Error()`。
  - `TestSubRows`：`AddSub("a/#",1)` → Pending；`EvSubAck{Granted:0}` → Granted、`Granted==0`；`EvSubAck` 带 `*mqttx.SubscribeError` → Denied、`Reason` 为其 `Reason`；`AddSub` 同名返回 false。
  - `TestRedecodeUsesDecoder`：收一条 `{"a":1}` → `View.As=="json"`；`SetDecoder` 返回总失败的 codec → 该条 `View.Err` 非空。
- [ ] **Step 2: 跑确认失败**：`go test ./core/session/`。
- [ ] **Step 3: 实现** `event.go`、`stream.go`（`View` 在 `Apply`/`AddSent` 时算一次）。
- [ ] **Step 4: 跑**：`go test ./core/session/ && go vet ./core/...` → PASS。
- [ ] **Step 5: 提交** `feat(session): Stream 记录消息、封顶计数、收发配对`

---

### Task 6: `session.Session` 与 `Pool`：连接、操作、优雅关闭

**Files:**
- Create: `core/session/session.go`、`core/session/pool.go`、`core/session/session_test.go`
- Modify: `core/mqttx/testbroker/broker.go`：加 `func HoldPublishes(release <-chan struct{}) Opt`——`OnPublish` 钩子阻塞到 `release` 关闭，期间 broker 不回 PUBACK（Task 6、7 的「在途发布」测试用）

**Interfaces:**
- Consumes: Task 2–3 的 `Client`；Task 5 的 `Event`、`Sub`。
- Produces:

```go
const OpTimeout = 10 * time.Second
type Options struct {
	mqttx.Options                           // 具体值；Password 已填
	AutoReconnect bool                      // Task 7 使用
	Subs          []Sub                     // 连上时一并订上
	Backoff       func(attempt int) time.Duration // nil = DefaultBackoff（Task 7）
}
func NewPool(notify func()) *Pool           // notify 可为 nil
func (p *Pool) Start(o Options) *Session    // 立即返回；拨号在后台
func (p *Pool) Events() <-chan Event        // 缓冲 1024
func (p *Pool) Shutdown(timeout time.Duration) bool // 全部退出返回 true
func (s *Session) Subscribe(topic string, qos byte)
func (s *Session) Unsubscribe(topic string)
func (s *Session) Publish(seq uint64, m mqttx.PublishMsg)
func (s *Session) Disconnect()
```

- 结构（spec §5.2）：每个 `Session` 一个 goroutine，`Pool.wg` 计数；命令队列是 `mu` 保护的切片 + 容量 1 的 `wake chan struct{}`（非阻塞送）；每个 Subscribe/Unsubscribe/Publish 在子 goroutine 里调 `Client`，ctx 派生自会话 ctx、期限 `OpTimeout`，结果回会话 goroutine 再转事件；会话 goroutine 本身不等 ACK。
- 事件发送：`received` 在事件通道满时不阻塞、计入待报 overflow，下次能发时先发 `EvOverflow`；控制类事件（除 `EvReceived` 外全部）不能丢——会话内保留一个待发队列，按序送达（阻塞送但同时监听会话 ctx 与 `Pool` 关闭）。每发一个事件调一次 `notify`。
- `Disconnect`：取消会话 ctx（在途操作随之返回，`EvPubAck` 带 `msgCanceledByDisconnect()` = `已断开`），`Client.Close()`，发 `EvExited` 退出。拨号中时取消拨号。之后的命令忽略。
- `Shutdown(timeout)`：对全部会话 `Disconnect`，取消 Pool ctx，等 `wg` 至多 `timeout`。之后 `Start` 返回的会话立即 `EvExited`。
- 首次拨号失败：发 `EvConnectFailed`（`RetryAt` 零值）、`EvExited`，退出（不重连，Task 7 只在连上过之后重连）。

- [ ] **Step 1: 失败测试**（testbroker，v5 与 3.1.1 表驱动；测试 helper `next(t, p, kind)` 从 `Events()` 读到指定 kind，≤5s）：
  - `TestStartConnectsAndSubscribes`：`Options.Subs=[{"t/#",1}]` → `EvConnecting`、`EvConnected`、`EvSubAck{Topic:"t/#",Granted:1}`；另一客户端发 `t/x` → `EvReceived`。
  - `TestPublishAcks`：`Publish(7, {Topic:"p", QoS:1})` → `EvPubAck{Seq:7, Err:nil}`。
  - `TestSubscribeDeniedReported`：`StartWithAuth(..., denySubscribe ["deny"])` → `Subscribe("deny",0)` → `EvSubAck` 的 `Err` 为 `*mqttx.SubscribeError`。
  - `TestUnsubscribe`：订阅后退订 → `EvUnsubAck{Err:nil}`，之后发的不再 `EvReceived`。
  - `TestFirstConnectFailureDoesNotRetry`：端口取自一个已关闭的 listener → `EvConnectFailed{RetryAt.IsZero()}` 然后 `EvExited`。
  - `TestCancelWhileDialing`：连一个只 accept 不回 CONNACK 的 listener；`Disconnect()` → 1s 内 `EvExited`。
  - `TestDisconnectFailsInFlightPublish`：broker 用一个钩子让 PUBACK 不回（或 listener 吞包）；`Publish(1,QoS1)` 后 `Disconnect()` → `EvPubAck{Seq:1, Err}`（文案「已断开」）与 `EvExited` 都在 1s 内。
  - `TestDisconnectIsGraceful`：会话带遗嘱，另一客户端订阅遗嘱主题；`Disconnect()` → 1s 内收不到遗嘱。
  - `TestFloodDoesNotBlock`：不读 `Events()`，broker 侧向会话订阅的主题发 5000 条；之后 `Disconnect()` 必须在 2s 内能让 `EvExited` 被读到（会话 goroutine 没卡死），并且读到的 `EvOverflow` 的 N 之和 > 0。
  - `TestShutdownWaitsForAll`：开 3 个会话都连上；`Shutdown(2*time.Second)` 返回 true；之后 `Start` 的会话立即 `EvExited`。
- [ ] **Step 2: 跑确认失败**：`go test ./core/session/ -run 'TestStart|TestPublish|TestSubscribe|TestUnsub|TestFirst|TestCancel|TestDisconnect|TestFlood|TestShutdown'`。
- [ ] **Step 3: 实现** `session.go`、`pool.go`。
- [ ] **Step 4: 跑**：`go test ./core/session/ && go test -race -count=3 ./core/session/` → PASS。
- [ ] **Step 5: 提交** `feat(session): 每会话一个 goroutine 的 MQTT 会话与优雅关闭`

---

### Task 7: 自动重连与补订

**Files:**
- Modify: `core/session/session.go`
- Test: `core/session/session_test.go`

**Interfaces:**
- Produces: `func DefaultBackoff(attempt int) time.Duration`——attempt 从 1 起：1s、2s、4s、8s、16s，≥6 恒为 30s。
- 行为（spec §5.3）：只在 `AutoReconnect` 且曾经 `EvConnected` 且 `Client.Done()` 关闭（非我们 `Close`）时重连。先发 `EvDropped{Err: client.Err()}`，在途操作以该原因 `EvPubAck`/`EvSubAck` 失败；然后循环：等 `Backoff(n)`（可被 `Disconnect` 打断）→ `EvConnecting{Attempt:n}` → 拨号；失败发 `EvConnectFailed{RetryAt: now+Backoff(n+1)}`；成功发 `EvConnected` 并按会话自己的订阅表（`Options.Subs` 加上后来的 `Subscribe`、减去 `Unsubscribe`）逐个补订、各发 `EvSubAck`。同一 ClientID。`AutoReconnect` 关着时断线：`EvDropped` 后 `EvExited`。

- [ ] **Step 1: 失败测试**（`Backoff: func(int) time.Duration { return 10 * time.Millisecond }`；`testbroker.StartOn(t, TCP, Kickable(k))`）：
  - `TestDefaultBackoff`：attempt 1..7 → 1s,2s,4s,8s,16s,30s,30s。
  - `TestReconnectsAndResubscribes`：连上并订阅 `r/#` → `k.Kick(clientID)` → `EvDropped`、`EvConnecting{Attempt:1}`、`EvConnected`、`EvSubAck{Topic:"r/#"}`；之后发 `r/1` → `EvReceived`。
  - `TestNoReconnectWhenOff`：`AutoReconnect:false` → Kick → `EvDropped`、`EvExited`。
  - `TestDisconnectStopsRetrying`：Kick 后 broker 端口关掉（`Backoff` 设 200ms）→ 收到 `EvConnectFailed{RetryAt 非零}` 后 `Disconnect()` → 1s 内 `EvExited`，之后不再有 `EvConnecting`。
  - `TestDropFailsInFlightPublish`：PUBACK 被吞时 Kick → 该 seq 的 `EvPubAck` 带 Err。
- [ ] **Step 2: 跑确认失败**：`go test ./core/session/ -run 'Backoff|Reconnect|NoReconnect|StopsRetrying|DropFails'`。
- [ ] **Step 3: 实现**。
- [ ] **Step 4: 跑**：`go test ./core/session/ && go test -race -count=3 ./core/session/` → PASS。
- [ ] **Step 5: 提交** `feat(session): 异常断开后按退避自动重连并补订`

---

### Task 8: desktop 改名与拆分（行为不变，仍是假数据）

先做纯机械的一步，让后两个任务的 diff 只含行为变化。

**Files:**
- Create: `desktop/conn.go`（状态与迁移：原 `mock_connect.go` 的 `connPhase` 到 `replyTo`、存储那一节）、`desktop/connview.go`（原「视图」一节）、`desktop/conn_test.go`、`desktop/connview_test.go`
- Delete: `desktop/mock_connect.go`、`desktop/mock_connect_test.go`
- Modify: `desktop/mock.go`（`mockState.conn` 移出）、`desktop/app.go`（`app` 加 `conn connState`）、`desktop/shell.go`（`reload` 保留 `conn: a.conn`；`a.mock.conn` → `a.conn`）、`bridge.go`、`sidebar.go` 及引用它们的测试

**Interfaces:**
- Produces（改名对照，后续任务用新名）：`mockConn`→`connParams`，`newMockConn`→`newConnParams`，`mockConnOf`→`connParamsOf`，`mockConnState`→`connState`，`newMockConnState`→`newConnState`，`mockSub`→（Task 9 删），`mockMessage`→（Task 9 删），`mockConnect`→`connectPage`，`mockSession`→`sessionView`，`mockStream`→`streamView`，`mockMessageDetail`→`messageDetail`，`mockPublishBox`→`publishBox`，`mockConnList`→`connList`，其余 `a.mockXxx()` 动作去掉 `mock` 前缀（如 `a.mockSaveConn`→`a.saveConn`，`a.mockChooseConn`→`a.chooseConn`），`mockChosen`→`chosenBg`，`mockChip`→`chip`。`a.conn` 是 `connState`，`ensure` 逻辑搬到 `a.conn.ensure()`。
- 不在这一步删种子数据、不改行为。

- [ ] **Step 1: 改名、拆文件**（gopls rename 或 `gofmt -r`；测试同步改名，`TestMockTopicMatch` 暂留）。
- [ ] **Step 2: 跑**：`go build ./... && go vet ./... && go test ./desktop/` → 与改动前同样全过（测试数不变：改动前先记 `go test ./desktop/ -v | grep -c '^--- PASS'`）。
- [ ] **Step 3: 确认**：`grep -rn 'mock\.conn\|mockConn\|mock_connect' desktop/` 无结果。
- [ ] **Step 4: 提交** `refactor(desktop): 连接页去掉 mock 前缀，拆成 conn.go 与 connview.go`

---

### Task 9: desktop 接上真实会话

**Files:**
- Modify: `desktop/conn.go`、`desktop/connview.go`、`desktop/shell.go`（`view` 里在 `drainHealth` 后调 `a.drainConn()`）
- Test: `desktop/conn_test.go`、`desktop/connview_test.go`、新 helper 放 `desktop/testhelp_test.go`

**Interfaces:**
- Consumes: Task 5–7 的 `session` 全部；Task 4 的 `Rendered`（经 `Record.View`）；`mqttx.TopicMatch`。
- Produces：
  - `connState` 加 `pool *session.Pool` 与 `invalidate atomic.Pointer[func()]`。`view` 每帧 `a.conn.invalidate.Store(&inv)`（`inv := a.services.Invalidate`）；`ensure` 时 `session.NewPool(func(){ if f := m.invalidate.Load(); f != nil { (*f)() } })`。不能在 notify 里直接读 `a.services`：它在界面线程每帧被改写，后台读就是数据竞争。
  - `connSession` 去掉 `subs`、`msgs`、`startedAt`，加 `live *session.Session`、`stream *session.Stream`、`attempt int`、`retryAt time.Time`；`msgSel` 改为 `uint64`（0 = 未选）。
  - `func (a *app) drainConn()`：取空 `pool.Events()`；按 `ev.S` 找 `live == ev.S` 的会话，找不到丢弃；`stream.Apply(ev)`；phase：`EvConnecting`→connecting（记 attempt）、`EvConnected`→connected、`EvConnectFailed`→failed（记原因与 retryAt；`RetryAt` 非零时 phase 保持 connecting，顶栏显示「连接失败，N 秒后重试」）、`EvDropped`→connecting（若会重连）或 dropped、`EvExited`→`live=nil`，phase 若仍 connecting/connected 则 dropped。
  - `connectStart(s *connSession)`：`keepsStream` 为假时 `stream = session.NewStream(session.DefaultLimit)`；`CredentialRef` 非空 → phase failed，原因 `msgNoCredRefInConnection`（新 desktop msg，文案同 core：「连接不用 credentialRef：在连接里直接填用户名和密码」），不拨号；否则 `live = pool.Start(Options{...})`，`Subs` 取 `stream.Subs()`（重连同一地址时把已有订阅带上）。
  - `disconnect`/`cancelConnect`：`live.Disconnect()`，`live=nil`，phase 按原逻辑；对 `stream.PendingPubs()` 不做处理（会话会回 `EvPubAck` 失败，但 `live` 已置空、事件被丢——所以这里直接把它们标成失败「已断开」：`stream.Apply(EvPubAck{Seq, Err})`）。
  - `subscribe`：`stream.AddSub`，连着就 `live.Subscribe`；`unsubscribe`：`stream.RemoveSub`，连着就 `live.Unsubscribe`；`publish`：`seq := stream.AddSent(...)`，`live.Publish(seq, ...)`；没连上时发布按钮 Disabled。
  - 视图：订阅行显示「订阅中」/ `QoS n` / 拒绝原因（描红）；消息行用 `Record.View.Line`；「发」的状态标签：Pending「发送中」，Done 且 QoS 0「已发出」、QoS≥1「已确认」，Failed「失败：原因」；`stream.Dropped()>0` 时顶栏「已丢弃 N 条较早的消息」；详情用 `View.Full`，`View.Err` 非空时显示在其上方，另列 QoS、retain、`Props`；「存成用例」用 `stream.ReplyTo`。
  - 删除：`mockConnectDelay`、`tick`、`mockConnectTick`、假 broker 投递、`mockTopicMatch`（视图过滤改用 `mqttx.TopicMatch`）、`mockSubs`、`mockMessages`、种子 `mockConns`、`mockSecrets`（没有数据目录时列表为空）。
  - 新文案 msg（`conn.go` 顶部）：`msgSubscribing`「订阅中」、`msgSending`「发送中」、`msgSent`「已发出」、`msgAcked`「已确认」、`msgPubFailed(err)`「失败：%s」、`msgDroppedOlder(n)`「已丢弃 %d 条较早的消息」、`msgRetryIn(sec)`「连接失败，%d 秒后重试」、`msgReconnecting(n)`「重新连接中（第 %d 次）」。

- 测试 helper（加进已有的 `testhelp_test.go`）：
  - `liveConnApp(t, conns ...connParams) (*app, *ui.Tester)`：`a := &app{section:"connect"}`，conns 作为保存的连接放进 `a.conn`（store 为 nil），选中第一条，`t.Cleanup(func(){ a.conn.pool.Shutdown(2*time.Second) })`。
  - `brokerConn(t, name string) connParams`：起 testbroker，返回指向它的 `connParams`（3.1.1 与 5 各测一处即可，默认 5）。
  - `deadConn(t, name string) connParams`：指向一个已关闭端口。
  - `waitUntil(t, tt, cond func() bool)`：循环 `tt.Frame()` + `time.Sleep(5ms)`，≤5s，超时 `t.Fatal`。
- 原 `mock_connect_test.go` 迁来的测试：凡用种子 `"预发 欧洲"` 的改用 `brokerConn`；`"已下线的 broker"` 改用 `deadConn`；`connectNow` 改为点「连接」后 `waitUntil(phase==connConnected)`。`TestConnectionsOnOneBrokerHearEachOther` 保留为真实投递测试。`TestConnectOpensOnTheFirstSavedConnection` 改为在有数据目录的前提下测（无目录时列表为空）。

- [ ] **Step 1: 失败测试**（新增，其余为迁移）：
  - `TestRealPublishReachesAnotherConnection`：两条连接连同一 testbroker，B 订阅 `d/#`，A 发 `d/1 {"a":1}` → B 的消息流出现 `d/1` 与 `{"a":1}`；A 的那条状态变「已确认」。
  - `TestStaleSessionEventsIgnored`：点「连接」→ 立刻「取消连接」→ 立刻再「连接」→ `waitUntil(connected)`；再跑 20 帧，phase 仍是 connected（旧会话的 `EvExited` 没把它改成 dropped）。
  - `TestDeniedSubscriptionShowsReason`：`StartWithAuth` 拒绝 `deny` → 订阅 `deny` → 订阅行出现 `SubscribeError.Reason` 的文字。
  - `TestCredentialRefRefusedBeforeDial`：`connParams` 的 `cred` 非空 → 点「连接」→ phase failed，文案含「连接不用 credentialRef」，`pool` 没有 Start 过（用一个计数的 broker `ClientIDs` 断言零连接）。
  - `TestDroppedOlderShown`：把 stream limit 设 3（helper 允许注入），收 5 条 → 顶栏「已丢弃 2 条较早的消息」。
  - `TestEmptyListWithoutDataDir`：`&app{section:"connect"}` 不给连接 → 侧栏无连接项，只有 + 新建。
- [ ] **Step 2: 跑确认失败**：`go test ./desktop/ -run 'TestRealPublish|TestStaleSession|TestDeniedSub|TestCredentialRef|TestDroppedOlder|TestEmptyList'`。
- [ ] **Step 3: 实现**（见上）。
- [ ] **Step 4: 跑**：`go test ./desktop/ && go test -race ./desktop/` → PASS；`grep -n 'mockConnectDelay\|mockTopicMatch\|mockMessages' desktop/*.go` 无结果。
- [ ] **Step 5: 提交** `feat(desktop): 工作台接真实 MQTT 会话`

---

### Task 10: 关连接的各个时机

**Files:**
- Modify: `desktop/conn.go`（`deleteConn`、`attachConnStore`）、`desktop/main.go`（`OnQuit`）
- Test: `desktop/conn_test.go`

**Interfaces:**
- Consumes: Task 9 的 `connState.pool`、`connSession.live`。
- Produces: `func (m *connState) closeSession(s *connSession)`——`live.Disconnect()`、`live=nil`；`func (m *connState) shutdown(timeout time.Duration) bool`——`pool.Shutdown`。
- 时机（spec §5.5）：删除连接 → `closeSession` 后丢会话；`attachConnStore` 换目录 → 上一个目录**保存的**连接逐个 `closeSession` 后丢，没保存的草稿连同 `live` 原样带过去（`pool` 也带过去，不新建）；`reload` 不动；`main.go` 在已有的 `mygo.App.OnQuit` 回调里先 `a.conn.shutdown(2*time.Second)` 再存偏好。
- 留给实现者核实（spec §7 第 5 条）：mygo 关掉最后一个窗口是否触发退出；若不触发，在窗口 `OnClosed` 里做同样的 `shutdown`。结论写进提交说明。

- [ ] **Step 1: 失败测试**：
  - `TestDeleteClosesTheSession`：连上后删除 → broker 侧该 ClientID 断开（`ClientIDs`/`Connects` 钩子或订阅遗嘱确认是正常下线：收不到遗嘱）；`pool` 里没有存活会话（`a.conn.shutdown(0)` 立刻返回 true）。
  - `TestSwitchingDataDirClosesSavedKeepsDrafts`：一条保存的、一条未保存的都连上 → 换到另一个数据目录（`t.TempDir()`）→ 保存的那条在 broker 侧断开；草稿仍 connected 且消息流照收。
  - `TestReloadKeepsConnections`：连上后 `a.reload()` → 仍 connected，消息照收。
  - `TestShutdownClosesAll`：两条连上 → `a.conn.shutdown(2*time.Second)` 返回 true；broker 侧两条都正常下线。
- [ ] **Step 2: 跑确认失败**：`go test ./desktop/ -run 'TestDeleteCloses|TestSwitchingDataDir|TestReloadKeeps|TestShutdownCloses'`。
- [ ] **Step 3: 实现**。
- [ ] **Step 4: 跑整期验证**：`go test ./... && go vet ./... && go test -race ./desktop/ ./core/session/ ./core/mqttx/` → 全过。
- [ ] **Step 5: 手动验证**：`go run ./desktop`（或项目惯用的启动方式），新建一条连本机 broker 的连接（没有就跑 `mosquitto -p 1883`），订阅 `#`、发一条、断开、退出；确认界面不卡、退出不等超过 2s。
- [ ] **Step 6: 提交** `feat(desktop): 删除、换目录、退出时正常关闭连接`

---

## 收尾

- 更新 `docs/superpowers/2026-11-26-remaining-work.md`：第 0 项、第 3 项标「已完成」；「仍是 mock 的三块」去掉工作台那条；交接清单第 5 项的依赖说明改成「依赖 `session.Stream.ReplyTo`」。
- 派一个审查子代理通读整期 diff（沿用前几期：Opus 审查 → 一轮修复），ledger 记在 `.superpowers/sdd/2026-11-27-workbench-real-mqtt/progress.md`。

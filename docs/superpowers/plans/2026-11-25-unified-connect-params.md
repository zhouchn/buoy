# 统一连接参数结构 Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 环境、保存的连接、引擎、「连接」页共用一份 `config.ConnectParams`，结构里每个字段都被 `mqttx` 执行。

**Architecture:** `core/config` 定义结构、校验、`connections.yaml`；`core/mqttx.Options` 直接内嵌 `config.ConnectParams`（不再另列字段），两个协议实现覆盖全部字段；`core/engine` 用一个函数把渲染好的身份与模板字段转成 `mqttx.Options`，并提供环境 ↔ 连接互转；桌面版抽出一个 `connectForm` 给环境表单与「连接」页共用，删掉 `mockConn`。

**Tech Stack:** Go 1.27；paho.golang v0.23（v5）、paho.mqtt.golang v1.5（3.1.1）、gorilla/websocket（升为直接依赖）、mochi-mqtt v2（testbroker）、goccy/go-yaml、mygo/ui。

**Spec:** `docs/superpowers/specs/2026-11-25-unified-connect-params-design.md`（落实 UI spec §7.11；身份与密码规则见 UI spec §7.12）

## Global Constraints

- `core` 保持 Linux 可编译，不引入 macOS-only 依赖。
- 密码不进任何 YAML；按键存：`env/<id>`、`set/…`、新增 `conn/<连接ID>`。受保护环境与受保护连接的密码只进钥匙串（`Passwords.Set(key, pw, true)`）。
- 连接超时只用全局 `Config.ConnectTimeout()`，不进 `ConnectParams`。
- 默认值不变：keepalive 空 = **30** 秒，clean 空 = **true**，ws/wss 的 path 空 = **"/mqtt"**。
- 可写 `{{params.x}}` 的字段只有：`ClientID`、`Username`、`Will.Topic`、`Will.Payload`。连接（`Connection`）的所有字段都必须是具体值。
- 结构里有的字段要么被执行、要么校验报错，不得静默忽略（巡检的三条例外见 Task 7）。
- 不做 v5 增强认证（AuthMethod/AuthData）。
- 用户可见文字集中在各文件顶部的 `msgXxx()` 函数里（项目现有约定），中文。
- 旧文件的 `tls: true` 只在内存里转成 `transport: mqtts`，下次保存才写成新形态；载入时不改文件。

## Review Focus

1. **旧 `environments.yaml`（`tls: true`）载入后照旧走 TLS 连上**——用户什么都没改，行为不能变。Task 1 测读入，Task 7 测经引擎拨号到 TLS broker。
2. **表单从 MQTT 5 切到 3.1.1 后保存**：仅 v5 的值被清掉，保存按钮旁显示「已清掉 N 项」；没有清掉之外的字段丢失。Task 2 测 `ClearV5` 计数，Task 10 测表单。
3. **遗嘱 payload 引用了参数集里没有的参数**：那一格阻塞并写明缺哪个参数，绝不能不带遗嘱就连上去报绿。Task 7。
4. **CA / 证书文件路径写错或文件不存在**：拨号失败，错误里写出是哪个字段、哪个路径，不 panic、不退回到不校验证书。Task 5。
5. **连接的 `fromEnv` 指向的环境已被删除**：连接照常可用，界面不显示「来自 …」，不报错。Task 11。

---

### Task 1: `ConnectParams` 分组结构与旧 `tls` 读入

**Files:**
- Create: `core/config/connect.go`（`ConnectParams` 从 `config.go:54-68` 搬来并扩充，加分组类型与 YAML 读入）
- Modify: `core/config/config.go:54-68`（删掉旧定义）
- Create: `core/config/testdata/legacy/tls_bool.yaml`、`core/config/testdata/connect_full.yaml`
- Test: `core/config/connect_test.go`
- Modify: 所有读 `Connect.TLS` 的地方改读 `Connect.Transport`（`go build ./...` 会全部指出来：engine 两处、desktop `envs.go`）——本任务只做最小改动让它编译通过：`TLS` 换成 `Transport == TransportMQTTS || Transport == TransportWSS` 的 `Secure()`。

**Interfaces:**
- Produces（字段与 YAML 键照 spec §5.1，以下为定名）：
  - `type ConnectParams struct { Transport, Host string; Port int; Path, Protocol, ClientID, Username, CredentialRef string; TLS *TLSParams; Session *SessionParams; Will *WillParams; V5 *V5Params }`，`TLS` 的 YAML 键为 `tlsOptions`
  - `TLSParams{CAFile, CertFile, KeyFile string; Insecure bool}`
  - `SessionParams{KeepAliveSec int; Clean *bool; ExpirySec, ReceiveMax, MaxPacketSize, TopicAliasMax int; RequestResponseInfo bool; RequestProblemInfo *bool}`
  - `WillParams{Topic, Payload string; QoS byte; Retain bool; DelaySec, ExpirySec int; ContentType, ResponseTopic, CorrelationData string; PayloadUTF8 bool}`
  - `V5Params{UserProperties []KV}`，`type KV struct{ Key, Value string }`
  - 常量 `TransportMQTT = "mqtt"`、`TransportMQTTS = "mqtts"`、`TransportWS = "ws"`、`TransportWSS = "wss"`；`DefaultKeepAliveSec = 30`；`DefaultWSPath = "/mqtt"`
  - 方法：`(p ConnectParams) EffectiveTransport() string`（空 → `"mqtt"`）、`Secure() bool`、`IsWS() bool`、`KeepAlive() int`、`CleanStart() bool`、`WSPath() string`

- [ ] **Step 1: 写失败的测试**

```go
func TestLegacyTLSBoolBecomesMQTTS(t *testing.T) {
	c, err := Load("testdata/legacy/tls_bool.yaml") // 两个环境：tls: true / 不写 tls
	// 断言：无错；envs[0].Connect.EffectiveTransport()=="mqtts"；envs[1]=="mqtt"
}
func TestLegacyTLSConflictsWithTransport(t *testing.T) {
	// 内联 YAML：tls: true + transport: ws → Load 报错，消息含环境名与「tls」「transport」
	// tls: false + transport: mqtts → 报错
	// tls: true + transport: mqtts → 不报错
}
func TestConnectFullRoundTrip(t *testing.T) {
	// Load testdata/connect_full.yaml（每个分组每个字段都有值）→ Save 到 t.TempDir() → 再 Load
	// 断言两次 Load 的 Connect 用 reflect.DeepEqual 相等；写出的文件里不含 "tls:" 行、含 "tlsOptions:"
}
func TestConnectDefaults(t *testing.T) {
	var p ConnectParams
	// p.KeepAlive()==30；p.CleanStart()==true；p.WSPath()=="/mqtt"；p.EffectiveTransport()=="mqtt"
}
func TestMinimalEnvSavesShort(t *testing.T) {
	// 只有 host/port/protocol 的环境 Save 后，connect 块里只有这三个键
}
```

- [ ] **Step 2: 跑测试确认失败**

Run: `go test ./core/config/ -run 'TestLegacyTLS|TestConnectFull|TestConnectDefaults|TestMinimalEnv' -v`
Expected: 编译失败（类型未定义）

- [ ] **Step 3: 在 `core/config/connect.go` 实现结构、默认值方法与旧 `tls` 读入**

旧 `tls` 用 goccy/go-yaml 的 `UnmarshalYAML(func(any) error) error`：先读进一个带 `TLS *bool \`yaml:"tls"\`` 的影子结构，再按上面三条规则折进 `Transport`。不实现 `MarshalYAML`——新结构里没有 `tls` 键，写出来自然是新形态。冲突的报错写成 `msgLegacyTLSConflict(env, transport string)`；它需要环境名，所以检查放在 `validate()` 里（影子结构把 `tls` 原值记在一个不导出、`yaml:"-"` 的字段上供校验读）。

- [ ] **Step 4: 修编译**：`go build ./... && go vet ./...`，把 `Connect.TLS` 的读者改成 `Connect.Secure()`；`desktop/envs.go` 的 TLS 复选框暂时映射到 `mqtt`/`mqtts`（Task 10 换掉整张表单）。

- [ ] **Step 5: 跑测试确认通过**

Run: `go test ./core/... ./desktop/... ./cli/...`
Expected: PASS

- [ ] **Step 6: Commit**

```bash
git add core/config cli desktop core/engine
git commit -m "feat(config): ConnectParams 按组扩充，旧 tls 读成 transport"
```

---

### Task 2: 连接参数校验

**Files:**
- Modify: `core/config/connect.go`（加 `Validate`、`ClearV5`）
- Modify: `core/config/config.go:242-270`（`validate()` 对每个环境调 `Validate(false)`）
- Test: `core/config/connect_test.go`

**Interfaces:**
- Consumes: Task 1 的类型与方法。
- Produces:
  - `func (p ConnectParams) Validate(concrete bool) error`——返回的 error 只说字段与原因，不含环境名；`validate()` 包一层 `msgEnvConnect(envName, err)`。`concrete=true` 时任何字段含 `{{` 都报错（连接用）。
  - `func (p ConnectParams) ClearV5() (ConnectParams, int)`——清掉全部仅 v5 字段，返回清掉的非零值个数。

- [ ] **Step 1: 写失败的测试**——一张表驱动测试 `TestValidateConnect`，每行一个 `ConnectParams` 和期望报错里必须出现的子串：

| 情形 | 期望 |
|---|---|
| transport `"tcp"` | 报错含 `transport` |
| transport `mqtt` + `Path:"/x"` | 报错含 `path` |
| transport `mqtt` + `TLS:&TLSParams{CAFile:"a"}` | 报错含 `tlsOptions` |
| `CertFile` 有、`KeyFile` 无 | 报错含 `keyFile` |
| protocol `3.1.1` + `Session.ExpirySec:10` | 报错含 `MQTT 5` 与 `expirySec` |
| protocol `3.1.1` + `V5.UserProperties` 非空 | 报错含 `userProperties` |
| protocol `3.1.1` + `Will.DelaySec:1` | 报错含 `delaySec` |
| `Will{Payload:"x"}`（无 topic） | 报错含 `will.topic` |
| `Will.QoS:3` / `Port:70000` / `KeepAliveSec:-1` | 报错含对应字段名 |
| transport ws + `Path:"{{params.p}}"` | 报错含 `path` 与「不能写参数」 |
| `TLS.CAFile:"certs/ca.pem"`（相对路径） | 报错含 `caFile` 与「绝对路径」 |
| `TLS.CAFile:"~/certs/ca.pem"` | 无错（`~/` 在拨号时展开） |
| `ClientID:"{{params.sn}}-buoy"`，`concrete=false` | 无错 |
| 同上，`concrete=true` | 报错含 `clientId` |
| 只有 host/port/protocol 5 | 无错 |

另加 `TestClearV5Counts`：protocol 5、设了 `ExpirySec`、`UserProperties` 两条、`Will.DelaySec` → `ClearV5` 返回 3（user properties 整组算 1），清完后 `Validate` 对 3.1.1 无错，`Host`/`Will.Topic` 保留。
另加 `TestLoadRejectsBadConnect`：一个环境写 `transport: tcp` 的 YAML，`Load` 报错含环境名。

- [ ] **Step 2: 跑测试确认失败**

Run: `go test ./core/config/ -run 'TestValidateConnect|TestClearV5|TestLoadRejectsBadConnect' -v`
Expected: FAIL

- [ ] **Step 3: 实现 `Validate`、`ClearV5`，接进 `validate()`**；报错文案用 `msgXxx()`。

- [ ] **Step 4: 跑测试确认通过**：`go test ./core/config/`，Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add core/config
git commit -m "feat(config): 连接参数校验，3.1.1 下拒绝仅 v5 字段"
```

---

### Task 3: 保存的连接：`connections.yaml`

**Files:**
- Create: `core/config/connection.go`、`core/config/connection_test.go`
- Modify: `core/paramset/identity.go`（加 `ConnPasswordKey`）

**Interfaces:**
- Produces:
  - `const ConnectionsFile = "connections.yaml"`
  - `type Connection struct { ID, Name string; Protected, AutoReconnect bool; FromEnv string \`yaml:"fromEnv,omitempty"\`; Connect ConnectParams }`
  - `func LoadConnections(dir string) ([]Connection, error)`——文件不存在返回 `nil, nil`；每条 `Connect.Validate(true)`；ID 空或重复报错。
  - `func SaveConnections(dir string, conns []Connection) error`——临时文件 + rename（同 `config.Save`）。
  - `func NewConnectionID(taken func(string) bool) string`——前缀 `c-`，形态同 `NewEnvID`。
  - `func paramset.ConnPasswordKey(connID string) string`——返回 `"conn/" + connID`。

- [ ] **Step 1: 写失败的测试**
  - `TestConnectionsMissingFileIsEmpty`：空目录 → `nil, nil`
  - `TestConnectionsRoundTrip`：两条（一条 ws + autoReconnect，一条 protected + fromEnv）Save→Load DeepEqual
  - `TestConnectionsRejectTemplates`：`Username:"{{params.u}}"` → Load 报错含连接名与 `username`
  - `TestConnectionsRejectDuplicateID`
  - `TestConnPasswordKey`：`ConnPasswordKey("c-1") == "conn/c-1"`

- [ ] **Step 2: 跑测试确认失败**：`go test ./core/config/ ./core/paramset/ -run 'Connection|ConnPassword' -v` → FAIL

- [ ] **Step 3: 实现**

- [ ] **Step 4: 跑测试确认通过**：同上命令 → PASS

- [ ] **Step 5: Commit**

```bash
git add core/config core/paramset
git commit -m "feat(config): connections.yaml 存保存的连接"
```

---

### Task 4: testbroker 支持 WebSocket、TLS 与 CONNECT 记录

**Files:**
- Modify: `core/mqttx/testbroker/broker.go`
- Create: `core/mqttx/testbroker/certs.go`（测试用自签 CA 与服务端证书、客户端证书）
- Test: `core/mqttx/testbroker/broker_test.go`

**Interfaces:**
- Produces:
  - `type Listener int`：`TCP`、`TLS`、`WS`、`WSS`
  - `type Certs struct { CAFile, ClientCertFile, ClientKeyFile string }`（文件都在 `t.TempDir()`）
  - `func StartOn(t *testing.T, l Listener, opts ...Opt) (host string, port int, certs *Certs)`——`certs` 只在 TLS/WSS 下非 nil；WS/WSS 的路径为 `/mqtt`
  - `func RequireClientCert() Opt`——TLS/WSS 下要求客户端证书（测 mTLS）
  - `type Connects struct`，`func (c *Connects) Last() packets.Packet`；`func RecordConnects(c *Connects) Opt`——记下每个 CONNECT 报文（keepalive、clean、will、properties 都在里面）
  - 现有 `Start` / `StartWithAuth` / `StartWithCounter` / `StartWithClientIDs` 不变（内部改走同一个 `startBroker`）

- [ ] **Step 1: 写失败的测试** `TestStartOnEachListener`：对四种 `Listener` 各起一个，用最简单的客户端拨通（TCP/TLS 用 `net.Dial`/`tls.Dial` + CA 池；WS/WSS 用 `websocket.Dialer`，子协议 `mqtt`）——只断言握手层能连上。

- [ ] **Step 2: 跑测试确认失败**：`go test ./core/mqttx/testbroker/ -run TestStartOnEachListener -v` → FAIL

- [ ] **Step 3: 实现**——mochi 的 `listeners.NewTCP` / `listeners.NewWebsocket` 都收 `listeners.Config{TLSConfig}`；它们自己监听地址，所以先 `net.Listen("tcp","127.0.0.1:0")` 取端口、关闭、再交给 mochi（端口被抢的窗口在测试里可接受，注释写明）。证书用 `crypto/x509` 现场生成，CA 有效期 1 小时，服务端证书 SAN 含 `127.0.0.1`。

- [ ] **Step 4: 跑测试确认通过** → PASS

- [ ] **Step 5: Commit**

```bash
git add core/mqttx/testbroker go.mod go.sum
git commit -m "test(testbroker): ws/wss/tls 监听与 CONNECT 记录"
```

---

### Task 5: `mqttx.Options` 内嵌 `ConnectParams`；3.1.1 全字段

**Files:**
- Modify: `core/mqttx/client.go:104-125`（`Options`）
- Create: `core/mqttx/tls.go`（两个协议共用的 `tls.Config` 构建）
- Modify: `core/mqttx/v311.go:23-60`
- Modify: `core/mqttx/v5.go:25-40`（只改到能编译：读 `o.Secure()`；全字段在 Task 6）
- Modify: `core/mqttx/client_test.go` 及所有构造 `mqttx.Options{Host:…}` 的测试（改成 `Options{ConnectParams: config.ConnectParams{…}}`）
- Test: `core/mqttx/v311_test.go`（新建）

**Interfaces:**
- Consumes: Task 1 `config.ConnectParams` 及其默认值方法；Task 4 `testbroker.StartOn`、`RecordConnects`。
- Produces:
  - `type Options struct { config.ConnectParams; Password string; ConnectTimeout time.Duration }`——内嵌的字段必须已是具体值；`CredentialRef` 被忽略（引擎负责）。删掉旧的 `Host/Port/TLS/Protocol/ClientID/Username` 字段。
  - `func tlsConfig(p config.ConnectParams) (*tls.Config, error)`——`MinVersion: TLS12`；CA 文件**追加**到 `x509.SystemCertPool()`；证书与私钥成对加载；`Insecure` → `InsecureSkipVerify`；路径以 `~/` 开头时展开为家目录；文件读不出时错误为 `msgTLSFile(field, path, err)`，例如「读取 caFile /x/ca.pem 失败: …」。

- [ ] **Step 1: 写失败的测试**（全部 3.1.1，每个起一个 `testbroker.StartOn(..., RecordConnects(&rec))`）
  - `TestV311Transports`：表驱动四种 transport 都能连上并收发一条消息（WSS 用 `certs.CAFile`）
  - `TestV311MutualTLS`：`RequireClientCert()`，不给证书 → 拨号报错；给 `ClientCertFile/KeyFile` → 成功
  - `TestV311MissingCAFileNamesField`：`CAFile:"/no/such.pem"` → 错误含 `caFile` 与 `/no/such.pem`
  - `TestV311SessionAndWill`：`KeepAliveSec:45, Clean:&false, Will{Topic:"w", Payload:"bye", QoS:1, Retain:true}` → `rec.Last()` 的 Keepalive==45、Clean==false、WillFlag 真、WillTopic=="w"、WillPayload=="bye"、WillQos==1、WillRetain 真
  - `TestV311Defaults`：空 Session → Keepalive==30、Clean 真

- [ ] **Step 2: 跑测试确认失败**：`go test ./core/mqttx/ -run TestV311 -v` → FAIL

- [ ] **Step 3: 实现**——paho.mqtt.golang 的 broker URL scheme：mqtt→`tcp`，mqtts→`ssl`，ws→`ws`，wss→`wss`，ws/wss 的 URL 带 `WSPath()`；`SetWill`、`SetKeepAlive`、`SetCleanSession` 按方法取值。

- [ ] **Step 4: 跑测试确认通过**：`go test ./core/mqttx/... ./core/engine/...` → PASS（engine 里构造 `Options` 的两处同时改成内嵌形态，Task 7 再合并）

- [ ] **Step 5: Commit**

```bash
git add core/mqttx core/engine
git commit -m "feat(mqttx): Options 内嵌 ConnectParams，3.1.1 支持全部传输、证书、会话与遗嘱"
```

---

### Task 6: MQTT 5 全字段与 WebSocket

**Files:**
- Create: `core/mqttx/ws.go`（把 WebSocket 包成 `net.Conn`）
- Modify: `core/mqttx/v5.go:25-110`
- Test: `core/mqttx/v5_test.go`（新建）

**Interfaces:**
- Consumes: Task 5 `Options`、`tlsConfig`；Task 4 testbroker。
- Produces: `func dialWS(ctx context.Context, url string, tlsCfg *tls.Config) (net.Conn, error)`——子协议 `mqtt`，二进制帧；参照 paho.golang v0.23 `autopaho/net.go` 里未导出的 `websocketConnector`。

- [ ] **Step 1: 写失败的测试**（全部 protocol `"5"`）
  - `TestV5Transports`：四种 transport 收发一条消息
  - `TestV5MutualTLS`、`TestV5MissingCAFileNamesField`：同 Task 5
  - `TestV5ConnectProperties`：`Session{KeepAliveSec:45, Clean:&false, ExpirySec:120, ReceiveMax:10, MaxPacketSize:4096, TopicAliasMax:5, RequestResponseInfo:true, RequestProblemInfo:&false}`、`V5.UserProperties:[{a,1},{a,2}]` → `rec.Last()` 的 Properties 各值相等，user properties 保序且两条同键都在
  - `TestV5WillProperties`：`Will{Topic, Payload, DelaySec:5, ExpirySec:60, ContentType:"application/json", ResponseTopic:"r", CorrelationData:"c", PayloadUTF8:true}` → 对应 WillProperties 相等
  - `TestV5Defaults`：Keepalive 30、CleanStart 真、无 SessionExpiryInterval

- [ ] **Step 2: 跑测试确认失败**：`go test ./core/mqttx/ -run TestV5 -v` → FAIL

- [ ] **Step 3: 实现**——tcp/tls 沿用现有拨号；ws/wss 走 `dialWS`，URL 为 `ws(s)://host:port` + `WSPath()`。`paho.Connect` 的 `Properties`、`WillMessage`、`WillProperties` 按字段填；0 值字段不发。

- [ ] **Step 4: 跑测试确认通过**：`go test ./core/mqttx/...` → PASS

- [ ] **Step 5: Commit**

```bash
git add core/mqttx go.mod go.sum
git commit -m "feat(mqttx): MQTT 5 支持 ws/wss、证书、会话属性、遗嘱属性与 user properties"
```

---

### Task 7: 引擎：一个转换函数、遗嘱模板、巡检例外

**Files:**
- Create: `core/engine/dialopts.go`
- Modify: `core/engine/runner.go:300-325`（跑用例拼 Options 处）、`core/engine/runner.go:733-775`（`rendered`、`renderConnect`）
- Modify: `core/engine/run.go:303-345`（巡检拼 Options 处）
- Modify: `core/paramset/paramset.go:236-255`（`Needs` 收遗嘱模板）
- Test: `core/engine/dialopts_test.go`、`core/paramset/paramset_test.go`

**Interfaces:**
- Consumes: Task 5 `mqttx.Options`；现有 `paramset.Identify`、`renderConnect`。
- Produces:
  - `rendered` 加字段 `willTopic, willPayload string`；`renderConnect` 渲染 `t.Connect.Will` 的 topic 与 payload，缺参数时阻塞文案沿用 `msgConnectParam`
  - `func dialOptions(p config.ConnectParams, id rendered, password string, timeout time.Duration) mqttx.Options`——复制 `p`，用 `id` 覆盖 ClientID/Username/Will.Topic/Will.Payload，清掉 `CredentialRef`
  - `func checkOptions(o mqttx.Options, prefix string) mqttx.Options`——巡检例外：ClientID 换成 `mqttx.NewClientID(prefix)`；`Session.Clean=&true`、`Session.ExpirySec=0`；`Will=nil`
  - `run.go` 与 `runner.go` 只经这两个函数得到 `mqttx.Options`，不再有别处给 `Options` 赋连接字段

- [ ] **Step 1: 写失败的测试**
  - `TestDialOptionsCarriesEveryField`：一个每组都有值的 `ConnectParams` + `rendered{clientID:"SN1-buoy", username:"u", willTopic:"d/SN1/lwt", willPayload:"off"}` → 结果的内嵌 `ConnectParams` 除这四个字段与 CredentialRef 外和输入 DeepEqual
  - `TestCheckOptionsExceptions`：clean=false、expiry=120、有 will、clientId="fixed" → 结果 clean 真、expiry 0、will nil、clientId 以 prefix 开头且 != "fixed"；transport/TLS/V5 不变
  - `TestWillTemplateMissingParamBlocks`：环境 `Will.Payload:"{{params.sn}}"`，参数集不给 sn → 该格 Blocked，原因含 `sn`；broker 的 PublishCounter 与连接数均为 0（未拨号）
  - `TestLegacyTLSEnvDialsSecure`：`config.Load("../config/testdata/legacy/tls_bool.yaml")` 的第一个环境 → `dialOptions(...)` 的 `EffectiveTransport()=="mqtts"`。（mqtts 真能连上由 Task 5/6 的传输测试保证；这里不起 TLS broker，因为旧文件没有 CA，而 macOS 上 Go 不认 `SSL_CERT_FILE`。）
  - `TestNeedsCoversWillTemplates`（paramset）：环境 will payload 引用 `sn` → `Needs` 里 `sn.Connects[env]` 为真

- [ ] **Step 2: 跑测试确认失败**：`go test ./core/engine/ ./core/paramset/ -run 'DialOptions|CheckOptions|WillTemplate|LegacyTLSEnvDials|NeedsCoversWill' -v` → FAIL

- [ ] **Step 3: 实现**；`buoy check` 的帮助文字（`cli/check.go`）加一句：巡检用随机 clientId、clean 会话、不带遗嘱。

- [ ] **Step 4: 跑测试确认通过**：`go test ./core/... ./cli/...` → PASS；`grep -n 'mqttx.Options{' core/engine/*.go` 只剩 `dialopts.go` 一处

- [ ] **Step 5: Commit**

```bash
git add core/engine core/paramset cli
git commit -m "feat(engine): 连接参数经一个函数进 mqttx，渲染遗嘱模板，巡检三条例外"
```

---

### Task 8: 环境 ↔ 连接互转

**Files:**
- Create: `core/engine/convert.go`、`core/engine/convert_test.go`

**Interfaces:**
- Consumes: Task 3 `config.Connection`、`paramset.ConnPasswordKey`；Task 7 `renderConnect`；`paramset.Identify`、`Set.For`；`creds.Passwords`。
- Produces:
  - `type PasswordStore interface { Get(key string) (string, error); Set(key, pw string, keychainOnly bool) error }`（`creds.Passwords` 满足它）
  - `func ConnectionFromEnv(e config.Environment, s paramset.Set, sysenv map[string]string, newID string, pw PasswordStore, clientIDPrefix string) (config.Connection, string, error)`——第二个返回值是阻塞原因（非空时不写任何密码、Connection 为零值）。参数作用域 = `overlay(e.Params, s.For(e.ID))`（与 `runner.go:253` 同）。clientId 三层都没给 → `mqttx.NewClientID(clientIDPrefix)`。`Protected = e.Protected`，`FromEnv = e.ID`，`Name = e.DisplayName() + " · " + s.Name`。密码从 `who.PasswordKey` 读出，写到 `ConnPasswordKey(newID)`，`keychainOnly = e.Protected`；没有用户名就不写。
  - `type Rewrite struct { Field, Template string }`——Field 只能是 `clientId`、`username`、`will.topic`、`will.payload`；Template 是该字段的新原文（如 `{{params.sn}}-buoy`），由界面在用户逐项确认后给出。数据层只套用与校验，不猜。
  - `func EnvFromConnection(c config.Connection, name, region, stage string, rewrites []Rewrite, taken func(string) bool, protected bool, pw PasswordStore) (config.Environment, error)`——标签写 `region`/`stage`（键名照现有环境表单所用的 label 键）；套用 rewrites 后 `Connect.Validate(false)`；新 ID 由 `config.NewEnvID(taken)`；密码从 `ConnPasswordKey(c.ID)` 复制到 `paramset.EnvPasswordKey(新ID)`，`keychainOnly = protected`

- [ ] **Step 1: 写失败的测试**（`PasswordStore` 用测试内的 map 假实现，记录每次 Set 的 keychainOnly）
  - `TestConnectionFromEnvRendersIdentityAndWill`：环境 clientId `{{params.sn}}-buoy`、will payload `{{params.sn}}`，参数集给 sn=SN1 → 连接 clientId `SN1-buoy`、payload `SN1`、FromEnv、Name 正确
  - `TestConnectionFromEnvMissingParamBlocks`：不给 sn → 阻塞原因含 `sn`，store 没有任何写入
  - `TestConnectionFromProtectedEnvKeychainOnly`：受保护环境、有用户名与密码 → 连接 Protected 真，`conn/<id>` 被以 keychainOnly=true 写入
  - `TestConnectionFromEnvAutoClientID`：三层都没 clientId → 连接 clientId 以 prefix 开头，非空
  - `TestEnvFromConnectionAppliesRewrites`：连接 clientId `SN1-buoy`，rewrite `{clientId, "{{params.sn}}-buoy"}` → 环境 clientId 为模板；密码被复制到 `env/<新ID>`
  - `TestEnvFromConnectionRejectsBadRewrite`：Field `"host"` → 报错

- [ ] **Step 2: 跑测试确认失败**：`go test ./core/engine/ -run 'ConnectionFrom|EnvFromConnection' -v` → FAIL

- [ ] **Step 3: 实现**

- [ ] **Step 4: 跑测试确认通过** → PASS

- [ ] **Step 5: Commit**

```bash
git add core/engine
git commit -m "feat(engine): 环境与连接互转，受保护的密码只进钥匙串"
```

---

### Task 9: 桌面：`connDraft` 与共用的 `connectForm`

**Files:**
- Create: `desktop/connectform.go`、`desktop/connectform_test.go`
- 来源：`desktop/mock_connect.go:1084-1300` 的 `mockConnBasics` / `mockConnAdvanced` 的布局与分组搬过来，改为读写 `connDraft`；增强认证两项不搬

**Interfaces:**
- Consumes: Task 1/2 的类型、`Validate`、`ClearV5`。
- Produces:
  - `type connDraft struct`——表单的字符串/浮点草稿形态（端口、数值字段是字符串，同 `envDraft.port` 的做法），字段与 `ConnectParams` 一一对应
  - `func draftOfConnect(p config.ConnectParams) connDraft`
  - `func (d connDraft) apply() (config.ConnectParams, int, error)`——第二个返回值是因协议为 3.1.1 被 `ClearV5` 清掉的项数；error 为 `fieldError{field, msg}`（`envs.go:206` 已有类型），数值非法、端口越界等在这里报
  - `func (d connDraft) changed(o connDraft) bool`
  - `type connFormMode int`：`formTemplates`（环境：clientId/用户名/遗嘱 topic/payload 的占位提示写「可写 {{params.x}}」）、`formConcrete`（连接）
  - `func (a *app) connectForm(c *ui.Context, key string, d *connDraft, mode connFormMode, disabled bool, errField string)`——默认展开：传输、地址+端口、（ws 时）路径、协议、clientId、用户名；「高级」折叠：TLS 证书（仅 mqtts/wss）、会话、遗嘱、v5 属性（仅协议 5）。密码框不在这里（环境与连接的密码键不同，由调用方放在表单下方）。
  - `func msgClearedV5(n int) string`——「切到 3.1.1，已清掉 %d 项 MQTT 5 字段」

- [ ] **Step 1: 写失败的测试**（纯数据，不起窗口）
  - `TestConnDraftRoundTrip`：`connect_full.yaml` 里的那份 `ConnectParams` → `draftOfConnect` → `apply` → DeepEqual，清掉数为 0
  - `TestConnDraftApplyClearsV5On311`：协议 5 的草稿设了会话过期与 user properties，切协议为 3.1.1 → `apply` 返回清掉数 2、无错
  - `TestConnDraftBadNumbers`：端口 `"0"`、keepalive `"abc"` → `fieldError.field` 分别为 `port`、`keepAliveSec`
  - `TestConnectFormShowsTLSOnlyWhenSecure`：用现有 UI 测试辅助（见 `desktop/testhelp_test.go`）渲染一帧，transport `mqtt` 时找不到「CA 文件」，`mqtts` 时找得到

- [ ] **Step 2: 跑测试确认失败**：`go test ./desktop/ -run 'ConnDraft|ConnectForm' -v` → FAIL

- [ ] **Step 3: 实现**

- [ ] **Step 4: 跑测试确认通过** → PASS

- [ ] **Step 5: Commit**

```bash
git add desktop/connectform.go desktop/connectform_test.go
git commit -m "feat(desktop): 环境与连接共用的连接参数表单"
```

---

### Task 10: 环境表单换用 `connectForm`

**Files:**
- Modify: `desktop/envs.go:118-275`（`envDraft` 的连接字段换成内嵌 `connDraft`；`draftOf` / `apply` / `changed` 跟着改）、`desktop/envs.go:776-900`（`envForm` 里连接相关的 `connRow` 换成一次 `connectForm` 调用）
- Test: `desktop/envs_test.go`、`desktop/envmodel_test.go`

**Interfaces:**
- Consumes: Task 9 全部。
- Produces: 无新接口。保留：区域、阶段、超时、受保护、环境参数、密码框、旧凭据别名迁移行，都在 `connectForm` 之外。

- [ ] **Step 1: 写失败的测试**
  - `TestEnvFormSaveClearsV5AndSaysSo`：环境协议 5 带会话过期 → 草稿切 3.1.1 → 保存 → 存下的环境无 `ExpirySec`，表单下方文字含「已清掉 1 项」
  - `TestEnvFormCleanOffShowsSharedSessionNote`：关掉 clean → 出现「同一环境的用例会共享会话」
  - `TestEnvFormKeepsLegacyTLS`：载入 `tls: true` 的环境 → 传输方式选中 `mqtts`；不改任何东西 → 「保存修改」不可点（未变）
  - 现有 `envs_test.go` / `envmodel_test.go` 中读 `draft.tls` 等旧字段的断言改到新字段

- [ ] **Step 2: 跑测试确认失败**：`go test ./desktop/ -run 'EnvForm|Env' -v` → FAIL

- [ ] **Step 3: 实现**——`msgSharedSessionNote()` 放在 `envs.go` 顶部。

- [ ] **Step 4: 跑测试确认通过**：`go test ./desktop/` → PASS（含 `overflow_test.go`：表单变长不能溢出）

- [ ] **Step 5: Commit**

```bash
git add desktop/envs.go desktop/envs_test.go desktop/envmodel_test.go
git commit -m "feat(desktop): 环境表单用共用连接表单，可配全部连接参数"
```

---

### Task 11: 「连接」页改持 `config.Connection` 并落盘

**Files:**
- Modify: `desktop/mock_connect.go`——删除 `mockConn` 及其方法（`:66-170`）与 `mockConnState.secrets`；`connSession` 的表单换成 `connDraft`；保存的连接换成 `[]config.Connection`，经 `config.LoadConnections` / `SaveConnections` 读写数据目录；密码经 `a.setPassword(paramset.ConnPasswordKey(id), pw, conn.Protected)` / `a.hasPassword` / `a.deletePassword`（`desktop/passwords.go`）；`mockConnBasics` / `mockConnAdvanced` 删除，表单调 `connectForm(..., formConcrete, ...)`
- Modify: `desktop/mock_connect_test.go`
- 消息收发、订阅、消息流保持 mock（spec 非目标）

**Interfaces:**
- Consumes: Task 3、Task 9。
- Produces:
  - 受保护连接：顶栏标 🔒；发布按钮在未解锁时禁用，旁边一个「本轮解锁」复选框（文案复用 `msgUnlockThisRun()`），解锁状态存在会话上、不落盘
  - 连接的 `FromEnv` 指向现存环境时，标题下显示 `msgFromEnvLabel(name)`「来自 %s」；指向不存在的环境时什么都不显示
  - 自动重连复选框读写 `Connection.AutoReconnect`

- [ ] **Step 1: 写失败的测试**
  - `TestSavedConnectionPersists`：新建连接、填 ws 地址、保存 → 数据目录（测试的 `BUOY_DATA_DIR`）里 `connections.yaml` 有这一条；重建 app 后侧栏仍有它
  - `TestConnectionPasswordUsesConnKey`：保存带密码的连接 → `conn/<id>` 有值；删除连接 → 该键被删
  - `TestProtectedConnectionPasswordKeychainOnly`：Protected 连接保存密码 → `setPassword` 收到 keychainOnly=true（用现有测试里假钥匙串的做法）
  - `TestProtectedConnectionPublishNeedsUnlock`：已连接的受保护连接，发布按钮禁用；勾「本轮解锁」后可用
  - `TestConnectionFromDeletedEnvShowsNoSource`：`FromEnv:"gone"` → 渲染无「来自」字样、无错误
  - `TestConnectionFormHasNoEnhancedAuth`：表单里找不到「认证方式」
  - 现有 `mock_connect_test.go` 里依赖 `mockConn` 字段的断言改到 `connDraft` / `config.Connection`

- [ ] **Step 2: 跑测试确认失败**：`go test ./desktop/ -run 'Connection|Conn' -v` → FAIL

- [ ] **Step 3: 实现**

- [ ] **Step 4: 跑测试确认通过**：`go test ./... && go vet ./...` → PASS；`grep -rn 'mockConn\b\|type mockConn ' desktop/` 无结果

- [ ] **Step 5: Commit**

```bash
git add desktop
git commit -m "feat(desktop): 连接页改用 config.Connection，保存到 connections.yaml"
```

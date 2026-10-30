# Buoy core + CLI 实现计划

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 做出 `buoy run` 和 `buoy check` 两条命令,能把一个 YAML 用例文件在多个 MQTT 目标上并发跑完,给出分连接层/业务层的结论和机器可读报告。

**Architecture:** 纯 Go、零 GUI 依赖的 `core` 包群 + 一个薄 `cli` 入口。核心抽象四个接口——`creds.Store`(凭证后端)、`codec.Codec`(编解码)、`verify.Verifier`(等响应)、`mqttx.Client`(MQTT 连接)——都按设计文档要求留给后续扩展。执行引擎跨目标并发、单条用例内串行。测试用进程内 MQTT broker,不依赖外部服务。

**Tech Stack:** Go 1.27.3 · `eclipse/paho.golang`(MQTT 5)· `eclipse/paho.mqtt.golang`(3.1.1)· `mochi-mqtt/server/v2`(测试用进程内 broker)· `goccy/go-yaml` · 标准库 `flag`(只有两个子命令,不引入 cobra)

**Spec:** `docs/superpowers/specs/2026-10-29-buoy-design.md`

## Global Constraints

- Go 1.27.3(M0 已验证本机版本,MyGo 要求 ≥ 1.27.3)
- **`core` 必须保持 Linux 可编译**,不得引入 macOS-only 依赖(Keychain 后端属于 desktop 层,不在本计划内)
- **产品不得内置任何区域或环境的候选值**。`region`/`env` 只是 `Target.Labels` 里的两个 key,代码中不出现「中国」「线上」这类字面量(测试夹具除外)
- YAML 中**只写凭证别名,不写明文**
- 每次执行派生唯一 clientId 后缀,避免并发连接互踢
- 模块路径 `github.com/morn/buoy`,目录 `core/`、`cli/`
- 错误信息面向非研发:指名是哪个别名、哪个字段、哪个目标,不要只抛底层错误

## Review Focus

1. **凭证别名解析不到** —— YAML 引用了未配置的别名,或环境变量没设。应报「目标 X 的凭证别名 Y 未找到」,而不是连接超时或 panic。(Task 2)
2. **变量路径指向不存在的数据** —— `{{steps.2.response.body.x}}` 而第 2 步没收到响应。应明确报错并指出路径,不能静默渲染成空串。(Task 4)
3. **通配符订阅下的消息串扰** —— 并发用例共用一棵 topic 树时,别人的消息不得被当成本用例的响应。(Task 8)
4. **受保护目标未解锁** —— 必须产出 `blocked` 状态并计入报告,既不能静默跳过,也不能照跑。(Task 10)
5. **连上但订阅被拒** —— ACL 拒绝订阅时必须判为**连接层失败**,不能表现成「业务超时」,否则两层结论失效。(Task 7)

---

### Task 1: 项目骨架与目标配置

**Files:**
- Create: `go.mod`, `core/config/config.go`, `core/config/config_test.go`, `core/config/testdata/targets.yaml`

**Interfaces:**
- Produces:
  ```go
  package config
  type BrokerConfig struct { Host string; Port int; TLS bool; Protocol string; CredentialRef string }
  type Target struct { ID string; Labels map[string]string; Broker BrokerConfig; Protected bool; TimeoutMS *int }
  type Config struct { Targets []Target; DefaultTimeoutMS int; ClientIDPrefix string }
  func Load(path string) (*Config, error)
  func (c *Config) Target(id string) (Target, bool)
  func (t Target) Timeout(def time.Duration) time.Duration
  ```
  `Protocol` 取值只允许 `"3.1.1"` 或 `"5"`。

- [ ] **Step 1: 写失败测试** `core/config/config_test.go`

```go
func TestLoadTargets(t *testing.T) {
    c, err := Load("testdata/targets.yaml")
    // 夹具含两个目标:tgt-a(protected=false, 无 timeout 覆盖)、tgt-b(protected=true, timeoutMs=9000)
    assert: err == nil; len(c.Targets) == 2; c.DefaultTimeoutMS == 5000
    assert: c.Targets[0].Labels["region"] != "" && c.Targets[0].Labels["env"] != ""
}
func TestTimeoutOverride(t *testing.T) {
    // tgt-a.Timeout(5s) == 5s ;  tgt-b.Timeout(5s) == 9s
}
func TestUnknownTargetID(t *testing.T) {
    // c.Target("nope") 返回 ok == false
}
func TestRejectsInvalidProtocol(t *testing.T) {
    // protocol: "4" 的夹具 → Load 返回错误,错误文本含 "protocol" 和目标 ID
}
```

夹具里的 region/env 取值用 `r1`/`r2`、`e1`/`e2` 这类无意义值,**不要用真实地名**,以免把举例固化进代码库。

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./core/config/ -run TestLoad -v` · Expected: 编译失败,`undefined: Load`

- [ ] **Step 3: 实现 `config` 包**

`go mod init github.com/morn/buoy`,用 `goccy/go-yaml` 解析。`Timeout` 在 `TimeoutMS == nil` 时返回入参默认值。

- [ ] **Step 4: 运行测试确认通过**

Run: `go test ./core/config/ -v` · Expected: PASS

- [ ] **Step 5: 提交**

```bash
git add go.mod go.sum core/config
git commit -m "feat(config): target matrix config with per-target timeout override"
```

---

### Task 2: 凭证后端(CredentialStore)

**Files:**
- Create: `core/creds/store.go`, `core/creds/env.go`, `core/creds/file.go`, `core/creds/store_test.go`

**Interfaces:**
- Produces:
  ```go
  package creds
  type Credential struct { Username, Password string }
  type Store interface { Resolve(alias string) (Credential, error) }
  type NotFoundError struct { Alias string; Backends []string }
  func (e *NotFoundError) Error() string
  func NewEnvStore(prefix string) Store      // 读 <PREFIX>_<ALIAS>_USERNAME / _PASSWORD,ALIAS 转大写、- 换 _
  func NewFileStore(path string) (Store, error) // YAML: alias -> {username, password}
  type Chain []Store
  func (c Chain) Resolve(alias string) (Credential, error) // 依次尝试,全部未命中返回 *NotFoundError
  ```

- [ ] **Step 1: 写失败测试** `core/creds/store_test.go`

```go
func TestEnvStoreResolves(t *testing.T)       // 设 BUOY_CRED_TGT_A_USERNAME/PASSWORD,Resolve("tgt-a") 命中
func TestFileStoreResolves(t *testing.T)      // 临时 YAML 文件
func TestChainFallsThrough(t *testing.T)      // 第一个 Store 未命中,第二个命中
func TestNotFoundNamesAlias(t *testing.T) {
    // Chain{} 解析 "missing-alias" → 错误是 *NotFoundError,
    // 且 Error() 文本同时包含别名 "missing-alias" 与已尝试的后端名
}
```

最后一条对应 Review Focus #1:报错必须指名别名,否则非研发无从下手。

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./core/creds/ -v` · Expected: 编译失败

- [ ] **Step 3: 实现三个后端**

`NotFoundError.Error()` 形如 `凭证别名 "x" 未找到(已尝试:env, file)`。

- [ ] **Step 4: 运行测试确认通过** · Run: `go test ./core/creds/ -v` · Expected: PASS

- [ ] **Step 5: 提交**

```bash
git add core/creds && git commit -m "feat(creds): pluggable credential store with env and file backends"
```

---

### Task 3: 消息类型与编解码

**Files:**
- Create: `core/message/message.go`, `core/codec/codec.go`, `core/codec/json.go`, `core/codec/codec_test.go`

**Interfaces:**
- Produces:
  ```go
  package message
  type Message struct {
      Topic string; Raw []byte; Body any
      Properties map[string]string
      CorrelationData []byte
      At time.Time
  }

  package codec
  type Codec interface { Name() string; Decode(raw []byte) (any, error); Encode(v any) ([]byte, error) }
  func Register(c Codec)
  func Get(name string) (Codec, error)   // name == "" 视为 "json"
  ```

- [ ] **Step 1: 写失败测试** `core/codec/codec_test.go`

```go
func TestJSONRoundTrip(t *testing.T)
func TestGetDefaultsToJSON(t *testing.T)      // Get("") 返回 json codec
func TestGetUnknownCodecNamesIt(t *testing.T) // Get("protobuf") 错误文本含 "protobuf"
func TestDecodeInvalidJSONKeepsRaw(t *testing.T) // 非法 JSON → 返回错误,调用方仍可用 Raw
```

- [ ] **Step 2: 运行测试确认失败** · Run: `go test ./core/codec/ -v`

- [ ] **Step 3: 实现 registry 与 JSON codec**

JSON 解码成 `any`(`map[string]any` / `[]any`),保留 `Raw` 供 hex/text 视图。

- [ ] **Step 4: 运行测试确认通过** · Expected: PASS

- [ ] **Step 5: 提交**

```bash
git add core/message core/codec && git commit -m "feat(codec): pluggable payload codec with JSON implementation"
```

---

### Task 4: 变量解析

**Files:**
- Create: `core/vars/scope.go`, `core/vars/render.go`, `core/vars/render_test.go`

**Interfaces:**
- Consumes: `message.Message`(Task 3)
- Produces:
  ```go
  package vars
  type StepData struct { Request *message.Message; Response *message.Message }
  type Scope struct {
      Inputs map[string]string
      Env    map[string]string
      Steps  []StepData          // Steps[0] 在模板里是 steps.1
  }
  type PathError struct { Path, Reason string }
  func (e *PathError) Error() string
  func Lookup(path string, s Scope) (any, error)   // "steps.1.response.body.orderId" / "inputs.sn" / "env.expected_ttl"
  func Render(tmpl string, s Scope) (string, error) // 替换所有 {{...}}
  ```
  内置函数:`{{uuid()}}`、`{{now()}}`(RFC3339)、`{{nowms()}}`(毫秒时间戳)、`{{randint(a,b)}}`。

- [ ] **Step 1: 写失败测试** `core/vars/render_test.go`

```go
func TestRenderInput(t *testing.T)              // "{{inputs.sn}}" → "SN123"
func TestRenderNestedStepResponse(t *testing.T) // "{{steps.1.response.body.orderId}}"
func TestRenderEnvVar(t *testing.T)             // "{{env.expected_ttl}}"
func TestRenderBuiltins(t *testing.T)           // uuid() 两次结果不同;nowms() 是数字
func TestMissingStepIsAnError(t *testing.T) {
    // Scope 只有 1 步,渲染 "{{steps.2.response.body.x}}"
    // → 返回 *PathError,文本含完整路径;**绝不能渲染成空串**
}
func TestMissingFieldIsAnError(t *testing.T) {
    // 第 1 步有响应但 body 里没有 orderId → *PathError
}
```

后两条是 Review Focus #2。静默空串会让断言在错误的数据上通过,比报错危险得多。

- [ ] **Step 2: 运行测试确认失败** · Run: `go test ./core/vars/ -v`

- [ ] **Step 3: 实现 `Lookup` 与 `Render`**

路径按 `.` 分段遍历 `map[string]any` / `[]any`;数组下标用数字段。`Render` 用正则抓 `{{...}}`,先判是否为内置函数调用,否则走 `Lookup`。

- [ ] **Step 4: 运行测试确认通过** · Expected: PASS

- [ ] **Step 5: 提交**

```bash
git add core/vars && git commit -m "feat(vars): template rendering with step/input/env references and builtins"
```

---

### Task 5: 断言

**Files:**
- Create: `core/assert/assert.go`, `core/assert/assert_test.go`

**Interfaces:**
- Consumes: `message.Message`(Task 3)、`vars.Scope` 与 `vars.Render`(Task 4)
- Produces:
  ```go
  package assert
  type Kind string
  const (
      Equals Kind = "equals"; Exists Kind = "exists"; IsType Kind = "type"
      InRange Kind = "range";  Matches Kind = "matches"; Length Kind = "length"
      NoMessage Kind = "no_message"
  )
  type Assertion struct {
      Path string          // "body.ttl";NoMessage 时留空
      Kind Kind
      Expected string      // 模板,求值前先 vars.Render
      Min, Max *float64
  }
  type Result struct {
      Assertion Assertion
      Passed bool
      Expected, Actual string
      Message string       // 面向非研发的一句话
  }
  func Evaluate(a Assertion, m *message.Message, s vars.Scope) (Result, error)
  ```

- [ ] **Step 1: 写失败测试** `core/assert/assert_test.go`

```go
func TestEqualsPassAndFail(t *testing.T)
func TestEqualsRendersExpectedTemplate(t *testing.T) // Expected "{{env.expected_ttl}}" 先渲染再比较
func TestExists / TestIsType / TestInRange / TestMatches / TestLength(t *testing.T)
func TestNoMessagePassesWhenNil(t *testing.T)   // m == nil 且 Kind == NoMessage → Passed
func TestNoMessageFailsWhenReceived(t *testing.T)
func TestNumericEqualsIgnoresJSONFloatForm(t *testing.T) // 600 与 600.0 视为相等
func TestFailureMessageIsHumanReadable(t *testing.T) {
    // ttl 实际 600、期望 300 → Message 含 "ttl"、"600"、"300",
    // 且不含 "assertion failed" 这类机器腔(对应设计文档 5.0 第 4 条)
}
```

- [ ] **Step 2: 运行测试确认失败** · Run: `go test ./core/assert/ -v`

- [ ] **Step 3: 实现 `Evaluate`**

JSON 数字统一按 `float64` 比较。`Message` 用中文模板拼,例如 `ttl 期望 300,实际 600`。

- [ ] **Step 4: 运行测试确认通过** · Expected: PASS

- [ ] **Step 5: 提交**

```bash
git add core/assert && git commit -m "feat(assert): assertion kinds with human-readable failure messages"
```

---

### Task 6: 用例文件模型

**Files:**
- Create: `core/suite/suite.go`, `core/suite/load.go`, `core/suite/suite_test.go`, `core/suite/testdata/sample.yaml`

**Interfaces:**
- Consumes: `assert.Assertion`(Task 5)
- Produces:
  ```go
  package suite
  type Input struct { Name, Label, Description, Default string; Required bool }
  type Publish struct { Topic, Payload string; QoS byte; Retain bool; Codec string }
  type Wait struct {
      Verifier string   // "" 视为 "mqtt"
      Mode string       // "subscribe" | "correlation"
      Topic string      // subscribe 模式的订阅 topic,可含 + / #
      Match []assert.Assertion  // subscribe 模式下用于认领消息的内容特征
      TimeoutMS *int
      ExpectNone bool
  }
  type Step struct { Name string; Publish Publish; Wait Wait; Assertions []assert.Assertion }
  type Case struct { ID, Name, Description string; Tags []string; Inputs []Input; Steps []Step }
  type Suite struct { Name string; Cases []Case }
  func Load(path string) (*Suite, error)
  func (s *Suite) FilterByTags(tags []string) []Case  // 空 tags 返回全部;多 tag 取并集
  func (s *Suite) Case(id string) (Case, bool)
  func (c Case) Validate() error
  func (c Case) ResolveInputs(given map[string]string) (map[string]string, error)
  ```

- [ ] **Step 1: 写失败测试** `core/suite/suite_test.go`

```go
func TestLoadSample(t *testing.T)            // 夹具:1 个 case、3 个 step、2 个 input、2 个 tag
func TestFilterByTags(t *testing.T)          // 空=全部;["smoke"]=1 条;["nope"]=0 条
func TestValidateRejectsEmptySteps(t *testing.T)
func TestValidateRejectsUnknownWaitMode(t *testing.T) // 错误文本含 mode 值与 case ID
func TestResolveInputsAppliesDefaults(t *testing.T)
func TestResolveInputsRequiresRequired(t *testing.T)  // 缺必填 → 错误文本含参数的 Label
```

最后一条的理由:这条错误 QA 会看见,必须说「请填写:设备编号」而不是「missing input: sn」。

- [ ] **Step 2: 运行测试确认失败** · Run: `go test ./core/suite/ -v`

- [ ] **Step 3: 实现模型与加载**

`Load` 读完即 `Validate` 每条 Case。

- [ ] **Step 4: 运行测试确认通过** · Expected: PASS

- [ ] **Step 5: 提交**

```bash
git add core/suite && git commit -m "feat(suite): YAML case model with inputs, tags and validation"
```

---

### Task 7: MQTT 客户端封装

**Files:**
- Create: `core/mqttx/client.go`, `core/mqttx/v5.go`, `core/mqttx/v311.go`, `core/mqttx/client_test.go`, `core/mqttx/testbroker/broker.go`

**Interfaces:**
- Consumes: `message.Message`(Task 3)
- Produces:
  ```go
  package mqttx
  type Options struct {
      Host string; Port int; TLS bool
      Protocol string          // "3.1.1" | "5"
      ClientID string
      Username, Password string
  }
  type PublishMsg struct {
      Topic string; Payload []byte; QoS byte; Retain bool
      ResponseTopic string; CorrelationData []byte
  }
  type Client interface {
      Subscribe(ctx context.Context, topic string, qos byte) error
      Publish(ctx context.Context, m PublishMsg) error
      Incoming() <-chan *message.Message
      Close() error
  }
  type SubscribeError struct { Topic string; Reason string }  // 订阅被拒,区别于连接失败与业务超时
  func (e *SubscribeError) Error() string
  func Dial(ctx context.Context, o Options) (Client, error)
  func NewClientID(prefix string) string   // prefix + "-" + 8 位随机,保证并发不互踢

  package testbroker
  func Start(t *testing.T) (host string, port int)   // 进程内 mochi broker,t.Cleanup 自动关闭
  ```

- [ ] **Step 1: 写失败测试** `core/mqttx/client_test.go`

```go
func TestPublishSubscribeV5(t *testing.T)    // 进程内 broker:订阅、发布、从 Incoming() 收到
func TestPublishSubscribeV311(t *testing.T)
func TestCorrelationDataRoundTripsV5(t *testing.T) // CorrelationData 原样回到 message.Message
func TestWildcardSubscribe(t *testing.T)     // "a/+/c" 能收到 "a/b/c"
func TestDialWrongCredentialsFails(t *testing.T)
func TestNewClientIDsAreUnique(t *testing.T)
func TestSubscribeDeniedIsSubscribeError(t *testing.T) {
    // 用带 ACL 钩子的 testbroker 拒绝某 topic 的订阅
    // → Subscribe 返回 *mqttx.SubscribeError,而不是 nil 或普通 error
}
```

最后一条是 Review Focus #5:订阅被拒必须可被上层识别成**连接层**失败,否则会被当成业务超时。

- [ ] **Step 2: 运行测试确认失败** · Run: `go test ./core/mqttx/ -v`

- [ ] **Step 3: 实现两个协议版本的 Client 与 testbroker**

v5 用 `paho.golang/paho`,3.1.1 用 `paho.mqtt.golang`,二者都把收到的报文规格化成 `*message.Message`(此时 `Body` 留空,由上层按 codec 解码)。`Incoming()` 用带缓冲 channel(容量 256),满时丢弃最旧并记一条告警,避免阻塞网络协程。

- [ ] **Step 4: 运行测试确认通过** · Expected: PASS

- [ ] **Step 5: 提交**

```bash
git add core/mqttx && git commit -m "feat(mqttx): MQTT 3.1.1 and 5 clients with in-process test broker"
```

---

### Task 8: Verifier 与消息认领

**Files:**
- Create: `core/verify/verifier.go`, `core/verify/mqtt.go`, `core/verify/mqtt_test.go`

**Interfaces:**
- Consumes: `mqttx.Client`(Task 7)、`suite.Wait`(Task 6)、`assert.Evaluate`(Task 5)、`codec.Get`(Task 3)
- Produces:
  ```go
  package verify
  type Request struct {
      Client mqttx.Client
      Wait suite.Wait
      Correlation []byte     // correlation 模式下本步使用的 correlation-data
      Scope vars.Scope
      Timeout time.Duration
  }
  type Outcome struct { Message *message.Message; TimedOut bool; Elapsed time.Duration }
  type Verifier interface { Name() string; Verify(ctx context.Context, r Request) (Outcome, error) }
  func Register(v Verifier)
  func Get(name string) (Verifier, error)   // name == "" 视为 "mqtt"
  type MQTT struct{}
  ```

- [ ] **Step 1: 写失败测试** `core/verify/mqtt_test.go`

```go
func TestCorrelationModeClaimsMatchingMessage(t *testing.T)
func TestCorrelationModeIgnoresOtherCorrelation(t *testing.T) {
    // 两条消息先后到达,correlation 不同的那条必须被忽略,不能当成本步响应
}
func TestSubscribeModeClaimsByMatchAssertions(t *testing.T)
func TestSubscribeModeIgnoresCrosstalk(t *testing.T) {
    // 通配符订阅下混入一条 Match 不成立的消息 → 不被认领,继续等待正确的那条
}
func TestTimeoutProducesTimedOut(t *testing.T)   // Outcome.TimedOut == true 且 Message == nil
func TestExpectNoneReturnsNilOnSilence(t *testing.T)
func TestExpectNoneReturnsMessageWhenOneArrives(t *testing.T)
```

两条 crosstalk 测试是 Review Focus #3。**认领失败的消息必须被丢弃并继续等待,而不是终止本步。**

- [ ] **Step 2: 运行测试确认失败** · Run: `go test ./core/verify/ -v`

- [ ] **Step 3: 实现 MQTT Verifier**

从 `Client.Incoming()` 读到超时为止:`correlation` 模式比对 `CorrelationData`;`subscribe` 模式先用 `codec` 解码再逐条跑 `Wait.Match` 断言,全部通过才认领。认领前先解码并填好 `Message.Body`。

- [ ] **Step 4: 运行测试确认通过** · Expected: PASS

- [ ] **Step 5: 提交**

```bash
git add core/verify && git commit -m "feat(verify): pluggable verifier with MQTT correlation and subscribe matching"
```

---

### Task 9: 单目标执行

**Files:**
- Create: `core/engine/result.go`, `core/engine/runner.go`, `core/engine/runner_test.go`

**Interfaces:**
- Consumes: Task 1–8 全部
- Produces:
  ```go
  package engine
  type Status string
  const (
      Pass Status = "pass"; Fail Status = "fail"; Timeout Status = "timeout"
      Error Status = "error"; Blocked Status = "blocked"; Skipped Status = "skipped"
  )
  type ConnResult struct {     // 连接层
      TargetID string; Connected bool; Subscribed bool
      Elapsed time.Duration; Status Status; Error string
  }
  type StepRun struct {        // 业务层
      Name string; Sent *message.Message; Received *message.Message
      Assertions []assert.Result; Elapsed time.Duration; Status Status; Error string
  }
  type CaseRun struct {
      TargetID, CaseID string
      Connection ConnResult
      Steps []StepRun
      Status Status; Elapsed time.Duration
  }
  type Runner struct { Cfg *config.Config; Creds creds.Store }
  func (r *Runner) RunCase(ctx context.Context, t config.Target, c suite.Case, inputs map[string]string) CaseRun
  ```
  `CaseRun.Status` 规则:连接层失败 → `Error`,且 `Steps` 为空;任一步 `Timeout` → `Timeout`;任一步 `Fail` → `Fail`;否则 `Pass`。

- [ ] **Step 1: 写失败测试** `core/engine/runner_test.go`

```go
func TestRunCaseAllPass(t *testing.T)   // 进程内 broker + 一个回声响应者,2 步用例全绿
func TestVariableFlowsBetweenSteps(t *testing.T) {
    // 第 2 步的 payload 引用 {{steps.1.response.body.token}},断言响应里带回同一个 token
}
func TestInputsRenderIntoPayload(t *testing.T)    // {{inputs.sn}} 出现在发出的 topic 与 payload 里
func TestAssertionFailureMarksCaseFail(t *testing.T)
func TestStepTimeoutMarksCaseTimeout(t *testing.T) // 无人响应 → Timeout,且后续步骤为 Skipped
func TestTimeoutPrecedence(t *testing.T) {
    // 三处超时来源的优先级:Step.Wait.TimeoutMS > Target.TimeoutMS > Config.DefaultTimeoutMS
    // 三个子用例分别只设一处、设两处、三处全设,断言实际生效的是最靠前的那个
}
func TestConnectionFailureIsErrorNotTimeout(t *testing.T) {
    // 指向一个没有 broker 的端口 → Connection.Status == Error、Steps 为空,
    // Case.Status == Error(**不是** Timeout):两层结论必须分得开
}
func TestSubscribeDeniedIsConnectionLayer(t *testing.T) {
    // ACL 拒绝订阅 → Connection.Subscribed == false、Status == Error,业务层不产生超时结论
}
```

后两条把设计文档第 4 节「两层结论」钉死。

- [ ] **Step 2: 运行测试确认失败** · Run: `go test ./core/engine/ -v`

- [ ] **Step 3: 实现 `RunCase`**

顺序:解析凭证 → `mqttx.Dial`(clientID 用 `NewClientID(cfg.ClientIDPrefix)`)→ 预订阅所有 `subscribe` 模式步骤的 topic → 逐步执行(渲染 → 发布 → `verify` → 断言)。任一步非 `Pass` 则其后步骤记为 `Skipped`。每步把 `Sent`/`Received` 存进 `vars.Scope.Steps` 供后续引用。

**超时优先级(三处来源,就近覆盖)**:`Step.Wait.TimeoutMS` → `Target.TimeoutMS` → `Config.DefaultTimeoutMS`,取第一个非空值。抽成 `func resolveTimeout(w suite.Wait, t config.Target, def time.Duration) time.Duration` 以便单独测。

- [ ] **Step 4: 运行测试确认通过** · Expected: PASS

- [ ] **Step 5: 提交**

```bash
git add core/engine && git commit -m "feat(engine): single-target case execution with two-layer results"
```

---

### Task 10: 多目标并发、标签筛选、执行锁与巡检

**Files:**
- Modify: `core/engine/runner.go`
- Create: `core/engine/run.go`, `core/engine/run_test.go`

**Interfaces:**
- Produces:
  ```go
  package engine
  type RunOptions struct {
      TargetIDs []string          // 空 = 全部目标
      Tags []string
      Inputs map[string]string
      Unlock bool                 // 显式解锁受保护目标
  }
  type Summary struct { Total, Passed, Failed, TimedOut, Errored, Blocked int }
  type RunReport struct {
      StartedAt time.Time; Elapsed time.Duration
      Cases []CaseRun; Summary Summary
  }
  func (r *Runner) Run(ctx context.Context, s *suite.Suite, o RunOptions) RunReport
  func (r *Runner) Check(ctx context.Context, targetIDs []string) []ConnResult
  ```

- [ ] **Step 1: 写失败测试** `core/engine/run_test.go`

```go
func TestRunAcrossTargetsConcurrently(t *testing.T) {
    // 3 个目标各自一个进程内 broker;总耗时明显小于串行之和
}
func TestTagFilterSelectsCases(t *testing.T)
func TestProtectedTargetIsBlocked(t *testing.T) {
    // Protected 目标 + Unlock=false → 该目标的 CaseRun.Status == Blocked,
    // 计入 Summary.Blocked,**且没有任何消息被发出**(broker 侧收到 0 条 publish)
}
func TestProtectedTargetRunsWhenUnlocked(t *testing.T)
func TestCheckProbesConnectionOnly(t *testing.T) {
    // Check 对受保护目标照常执行(只连不发),broker 侧收到 0 条 publish
}
func TestOneTargetFailureDoesNotAbortOthers(t *testing.T)
```

`TestProtectedTargetIsBlocked` 里「broker 侧收到 0 条 publish」是 Review Focus #4 的硬判据——光看状态不够,要证明确实没发出去。

- [ ] **Step 2: 运行测试确认失败** · Run: `go test ./core/engine/ -run TestRun -v`

- [ ] **Step 3: 实现 `Run` 与 `Check`**

每个目标一个 goroutine,`errgroup` 收口;单目标内按 Case 顺序串行。受保护且未解锁的目标**在拨号之前**就短路成 `Blocked`。

- [ ] **Step 4: 运行测试确认通过** · Expected: PASS

- [ ] **Step 5: 提交**

```bash
git add core/engine && git commit -m "feat(engine): concurrent multi-target runs, tag filter, protection lock, health check"
```

---

### Task 11: 报告与跨目标归因

**Files:**
- Create: `core/report/json.go`, `core/report/attribute.go`, `core/report/report_test.go`

**Interfaces:**
- Consumes: `engine.RunReport`(Task 10)
- Produces:
  ```go
  package report
  type Divergence struct {
      CaseID, StepName string
      FailedTargets, PassedTargets []string
      Summary string      // 面向人的一句话
  }
  func Attribute(rep engine.RunReport) []Divergence
  func WriteJSON(w io.Writer, rep engine.RunReport, div []Divergence) error
  ```

- [ ] **Step 1: 写失败测试** `core/report/report_test.go`

```go
func TestAttributeFindsLoneFailure(t *testing.T) {
    // 3 目标同一步:2 通过、1 失败 → 一条 Divergence,
    // FailedTargets 只含那一个,Summary 同时提到失败目标与"其他目标正常"
}
func TestAttributeSkipsUniformFailure(t *testing.T) {
    // 全部目标同一步都失败 → 不算差异,返回空(这是共性问题,不是环境不一致)
}
func TestWriteJSONIsStable(t *testing.T)   // 字段齐全、目标顺序稳定、可被 json.Unmarshal 读回
```

`TestAttributeSkipsUniformFailure` 很重要:全军覆没是代码问题,报成「环境不一致」会误导排障方向。

- [ ] **Step 2: 运行测试确认失败** · Run: `go test ./core/report/ -v`

- [ ] **Step 3: 实现 `Attribute` 与 `WriteJSON`**

按 (CaseID, StepName) 分组,仅当**同时存在通过与失败**的目标时产出 `Divergence`。

- [ ] **Step 4: 运行测试确认通过** · Expected: PASS

- [ ] **Step 5: 提交**

```bash
git add core/report && git commit -m "feat(report): JSON report with cross-target divergence attribution"
```

---

### Task 12: CLI

**Files:**
- Create: `cli/main.go`, `cli/run.go`, `cli/check.go`, `cli/main_test.go`

**Interfaces:**
- Consumes: Task 1–11 全部
- Produces:
  ```
  buoy run <suite.yaml> [--config buoy.yaml] [--target id,id|--all] [--tag smoke]
                        [--input k=v ...] [--unlock] [--json out.json]
  buoy check [--config buoy.yaml] [--target id,id|--all]
  ```
  退出码:`0` 全通过 · `1` 有失败/超时 · `2` 有连接层错误或被阻止 · `3` 用法/加载错误。

- [ ] **Step 1: 写失败测试** `cli/main_test.go`

```go
func TestRunExitsZeroOnSuccess(t *testing.T)   // 进程内 broker + 临时 config/suite,调用 run(args) 取返回码
func TestRunExitsOneOnAssertionFailure(t *testing.T)
func TestRunExitsTwoOnConnectionError(t *testing.T)
func TestRunExitsThreeOnMissingSuiteFile(t *testing.T)  // 错误文本含文件路径
func TestInputFlagParsesKeyValue(t *testing.T)          // --input sn=SN123
func TestMissingRequiredInputNamesLabel(t *testing.T)   // 错误文本含参数 Label,退出码 3
func TestJSONFlagWritesReport(t *testing.T)
func TestCheckDoesNotPublish(t *testing.T)              // broker 侧 publish 计数为 0
```

把主流程写成 `func run(args []string, stdout, stderr io.Writer) int`,`main` 只做 `os.Exit(run(...))`,这样上面每条都能直接测。

- [ ] **Step 2: 运行测试确认失败** · Run: `go test ./cli/ -v`

- [ ] **Step 3: 实现两个子命令**

凭证用 `creds.Chain{NewEnvStore("BUOY_CRED"), NewFileStore(path)}`(文件后端仅在 `--creds` 指定时加入)。终端输出用 `report.Attribute` 的 `Summary` 行,机器可读报告走 `--json`。

- [ ] **Step 4: 运行测试确认通过** · Expected: PASS

- [ ] **Step 5: 全量测试 + 跨平台编译验证 + 提交**

```bash
go test ./... && GOOS=linux GOARCH=amd64 go build ./core/... ./cli/...
git add cli && git commit -m "feat(cli): buoy run and buoy check with exit codes and JSON report"
```

最后那条 `GOOS=linux` 构建是 Global Constraints 里「`core` 必须 Linux 可编译」的守门测试。

---

## 本计划之外

设计文档的其余部分各自成计划,每份都能独立产出可用软件:

| 计划 | 内容 | 对应里程碑 |
|---|---|---|
| **core + CLI**(本计划) | 模型、执行引擎、报告、命令行 | M1 + M2 |
| 桌面运行模式 | MyGo 外壳、用例列表、参数表单、泳道/矩阵结果视图、报告导出 | M3 |
| 桌面编辑模式 | 调试台、存为用例、可视化断言生成与变量插入 | M4 |
| 收尾 | 历史记录、HTML 报告导出、签名公证、自动更新 | M5 |

**Keychain 凭证后端属于桌面计划**,不在本计划内——`core` 要保持 Linux 可编译。

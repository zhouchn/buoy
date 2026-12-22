# 接入点与客户端拆分 Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 把 `ConnectParams` 拆成独立保存的接入点（`endpoints.yaml`）与客户端（`clients.yaml`），环境、参数集、工作台只存引用，密码用钥匙串里的主密钥加密存进 `clients.yaml`，旧数据一次性转换。

**Architecture:** `config` 新增 `Endpoint`、`Client`、`WorkbenchConn` 三种实体并让 `Environment` 只存引用；`ConnectParams` 降为运行时结构，由 `engine.Compose` 唯一拼装；`core/migrate` 一次性把旧文件转成新文件并自检每一格拨号参数不变；之后所有代码只读新格式。

**Tech Stack:** Go；`github.com/goccy/go-yaml`；mygo UI（desktop）；macOS Security framework（现有 `keychain_darwin.go`）；`crypto/aes` + `crypto/cipher`（GCM）。

**Spec:** `docs/superpowers/specs/2026-12-22-endpoints-clients-design.md`

## Global Constraints

- 一次性切换：转换后**没有**旧格式的读路径（`core/migrate` 自带旧结构的副本，只在转换时用）。
- 本轮只保证 macOS 钥匙串；非 darwin 主密钥写 `<数据目录>/master.key`（0600），并提示「密码只做了混淆，未受系统保护」。
- 主密钥：32 字节随机；钥匙串 service `com.buoy.desktop`、account `master-key`。
- 密文格式：`enc:v1:<base64(nonce‖ciphertext)>`，AES-256-GCM。
- CI 覆盖：环境变量 `creds.PasswordEnvName(clientID)`（即 `BUOY_PASSWORD_` + 大写 id，非字母数字变 `_`）优先于文件。
- 接入点 id：`ep-` + 6 位 hex。客户端 id：由名字生成的 slug，冲突加 `-2`、`-3`…；改名不改 id。
- tag 键：`^[a-z0-9][a-z0-9_-]*$`；值非空。
- 可写 `{{params.x}}` 的只有客户端的 `clientId`、`username`、`will.topic`、`will.payload`；接入点字段一律具体值。
- 矩阵分组键：`Config.MatrixGroupBy`，默认 `region`；列内按 `stage` tag，再按名字。
- 受保护在接入点上；受保护接入点的环境不吃参数集「所有环境」那一层客户端。
- 用户可见文案集中在各文件顶部的 `msgXxx()` 函数里（项目现有约定）。
- 旧文件转换后改名为 `*.pre-2026-12.bak`。

## Review Focus

1. **字段来自不同层的旧格子**（Client ID 来自参数集、用户名和密码来自环境）：转换后这一格拨号用的 `ConnectParams` 和密码必须与转换前相同 → Task 8 `TestMigrateMixedLayerCell`。
2. **钥匙串里的主密钥丢了**（换机、被清）：启动不崩，受影响的客户端标「需重新输入」，其余功能照常 → Task 3 `TestClientPasswordsUndecryptable`，Task 10 界面标记。
3. **删除仍被引用的接入点或客户端**：拒绝删除，并列出被谁引用（客户端、环境、参数集、工作台连接），不留悬空引用 → Task 4 `TestUsersOfEndpoint`，Task 11、12 的删除按钮。
4. **从客户端的允许名单里去掉一个环境正在用的接入点**：保存时报错并指出是哪个环境、哪个参数集 → Task 4 `TestValidateClientNotAllowed`。
5. **中文名的客户端**：slug 为空也要得到稳定、可用的 id；改名后 id 和 CI 变量名都不变 → Task 2 `TestNewClientIDFromName`、`TestRenameKeepsClientID`。

---

## 文件结构

| 文件 | 职责 |
|---|---|
| `core/config/endpoint.go` (+test) | `Endpoint`、`Tags`、`endpoints.yaml` 读写与校验 |
| `core/config/client.go` (+test) | `Client`、`clients.yaml` 读写与校验、`NewClientID` |
| `core/config/workbench.go` (+test) | `WorkbenchConn`、`workbench.yaml`（替代 `connection.go`） |
| `core/config/config.go` | `Environment` 改为引用；`Config` 聚合三类实体；`LoadDir` 读三个文件并交叉校验 |
| `core/config/refs.go` (+test) | 反查：`UsersOfEndpoint`、`UsersOfClient`、`TagValues` |
| `core/config/connection.go` | 删除 |
| `core/creds/masterkey.go` (+darwin/other, test) | 主密钥取得与生成 |
| `core/creds/seal.go` (+test) | `Seal` / `Open` |
| `core/creds/clientpw.go` (+test) | `ClientPasswords`：按客户端 id 读写密码 |
| `core/creds/passwords.go`、`env.go`、`file.go` | 删除（转换器保留自己需要的读取副本） |
| `core/paramset/identity.go` | `Identify` 返回客户端引用；删除 `Identity`、密码键函数 |
| `core/engine/compose.go` (+test) | `Compose` |
| `core/engine/runner.go`、`run.go`、`convert.go` | 走 `Compose`；删除凭据别名路径、`ConnectionFromEnv`、`EnvFromConnection` |
| `core/migrate/` (+test) | 旧结构副本、按格转换、自检、报告 |
| `cli/main.go`、`cli/migrate.go` | 读新格式；`buoy migrate` |
| `desktop/library.go`、`desktop/migrate.go` | 加载新实体；启动时转换与报告 |
| `desktop/catalog.go`、`catalog_endpoints.go`、`catalog_clients.go` (+tests) | 「连接信息」页 |
| `desktop/envs.go`、`drawer.go`、`matrixgrid.go`、`health.go` | 环境抽屉选择引用、按 tag 分组、巡检 |
| `desktop/identity.go` | 换成客户端一行 |
| `desktop/conn.go`、`connview.go`、`bridge.go`、`saveenv.go`、`connectform.go` | 工作台选择器与工作台连接 |

**关于一次性切换期间的编译状态**：Task 1–3 只做新增，全部可编译。Task 4 改 `Environment` 后，`desktop` 包在 Task 13 之前编译不过，这是选 B 的代价（spec §4）。每个任务的验证步骤会写明哪些包必须是绿的。

---

### Task 1: 接入点 `config.Endpoint`

**Files:**
- Create: `core/config/endpoint.go`, `core/config/endpoint_test.go`

**Interfaces:**
- Produces:
  - `type Tags map[string]string`；`func (t Tags) Keys() []string`（排序后）
  - `type Endpoint struct { ID, Name string; Transport, Host string; Port int; Path string; TLS *ServerTLS \`yaml:"tlsOptions,omitempty"\`; Protected bool; Tags Tags }`
  - `type ServerTLS struct { CAFile string; Insecure bool }`
  - `func (e Endpoint) DisplayName() string`
  - `func (e Endpoint) Validate() error`：返回 `*FieldError`，字段名与 `ConnectParams.Validate` 相同
  - `func LoadEndpoints(dir string) ([]Endpoint, error)`；`func SaveEndpoints(dir string, eps []Endpoint) error`；`const EndpointsFile = "endpoints.yaml"`
  - `func NewEndpointID(taken func(string) bool) string`

- [ ] **Step 1: 写失败的测试**
  - `TestEndpointRoundTrip`：写入两个接入点（其中一个带 `Tags{"region":"us","biz":"charging"}`、`Protected: true`）后读回，`reflect.DeepEqual` 相等。
  - `TestEndpointValidate`：表驱动。`host:""` 报字段 `host`；`port:0` 和 `port:65536` 报 `port`；`transport:"mqtt"` 加 `TLS.CAFile` 报 `tlsOptions`；`transport:"mqtt"` 加 `path:"/x"` 报 `path`；`host:"{{params.h}}"` 报 `host`（不能写模板）。
  - `TestEndpointTags`：键 `Region`、`a b`、`""` 被拒；值 `""` 被拒；`region` 和 `my_tag-2` 通过。
  - `TestLoadEndpointsDuplicates`：id 重复、名字重复各报错，错误信息里有名字。
  - `TestLoadEndpointsMissingFile`：返回 `nil, nil`。
- [ ] **Step 2:** `go test ./core/config/ -run 'Endpoint' -v` → FAIL（未定义）
- [ ] **Step 3: 实现**。地址部分的校验做法：把 Endpoint 的字段装进一个 `ConnectParams`，`Protocol` 填 `"5"`，调用 `Validate(true)`，从而复用现有的地址、TLS、路径规则；模板检查也靠 `Validate(true)` 的 concrete 模式。写文件用 `fsutil.WriteAtomic`，保存时同样先校验，与 `SaveConnections` 一致。
- [ ] **Step 4:** `go test ./core/config/ -run 'Endpoint' -v` → PASS
- [ ] **Step 5: Commit** `feat(config): 接入点 Endpoint 与 endpoints.yaml`

### Task 2: 客户端 `config.Client`

**Files:**
- Create: `core/config/client.go`, `core/config/client_test.go`

**Interfaces:**
- Consumes: `Endpoint`（Task 1）
- Produces:
  - `type ClientTLS struct { CertFile, KeyFile string }`
  - `type Client struct { ID, Name, Protocol, ClientID, Username, Password string; TLS *ClientTLS \`yaml:"tlsCert,omitempty"\`; Session *SessionParams; Will *WillParams; V5 *V5Params; Endpoints []string; Tags Tags }`。`Password` 存的是密文原文，`config` 不解密。
  - `func (c Client) DisplayName() string`
  - `func (c Client) Allows(endpointID string) bool`
  - `func (c Client) Validate(endpoints []Endpoint) error`
  - `func LoadClients(dir string, endpoints []Endpoint) ([]Client, error)`；`func SaveClients(dir string, cs []Client, endpoints []Endpoint) error`；`const ClientsFile = "clients.yaml"`
  - `func NewClientID(name string, taken func(string) bool) string`

- [ ] **Step 1: 写失败的测试**
  - `TestNewClientIDFromName`：`"FW21 Test Device"` → `"fw21-test-device"`；已占用时返回 `"fw21-test-device-2"`；`"固件 2.1 测试设备"` → `"cl-"` 加 6 位 hex（slug 里没有字母时退回随机 id）；`"--A--"` → `"a"` 不够 3 个字符，同样退回随机 id。
  - `TestRenameKeepsClientID`：改 `Name` 后保存、读回，`ID` 不变。
  - `TestClientValidate`：`Endpoints` 为空报错；引用不存在的接入点报错，信息里有那个 id；`Protocol:"3.1.1"` 加 `Session.ExpirySec:10` 报 v5 字段错误；`ClientID:"{{params.sn}}-buoy"` 通过；`TLS.CertFile` 有值而 `KeyFile` 为空时报错；`Username:""` 通过（匿名客户端合法）。
  - `TestClientRoundTrip`：带 will、v5 user properties、tags，写入后读回相等。
- [ ] **Step 2:** `go test ./core/config/ -run 'Client' -v` → FAIL
- [ ] **Step 3: 实现**。slug 规则：转小写，保留 `[a-z0-9]`，其余字符连续合并成一个 `-`，去掉首尾的 `-`；结果长度小于 3 或不含字母时，返回 `"cl-"+hex6`。`Validate` 的做法：把身份部分装进 `ConnectParams`（Host 填占位值 `"x"`、Port 填 `1`、TLS 只取证书对），调用 `Validate(false)` 复用模板与 v5 规则。
- [ ] **Step 4:** PASS
- [ ] **Step 5: Commit** `feat(config): 客户端 Client 与 clients.yaml`

### Task 3: 主密钥、加密、客户端密码

**Files:**
- Create: `core/creds/masterkey.go`, `core/creds/masterkey_darwin.go`, `core/creds/masterkey_other.go`, `core/creds/seal.go`, `core/creds/clientpw.go`，以及各自的 `_test.go`

**Interfaces:**
- Produces:
  - `type MasterKey [32]byte`
  - `func LoadOrCreateMasterKey(dataDir string) (k MasterKey, protected bool, err error)`。darwin 上存钥匙串（service `KeychainService`、account `"master-key"`），`protected=true`；其他平台存 `dataDir/master.key`（0600），`protected=false`。
  - `func Seal(k MasterKey, plain string) (string, error)`，输出带 `enc:v1:` 前缀；`func Open(k MasterKey, sealed string) (string, error)`；`var ErrUndecryptable = errors.New(...)`
  - `type ClientPasswords struct { Key MasterKey }`
  - `func (p ClientPasswords) Get(c config.Client) (string, error)`：先查环境变量 `PasswordEnvName(c.ID)`；`c.Password == ""` 时返回包装了 `ErrMiss` 的错误；解不开时返回包装了 `ErrUndecryptable` 的错误
  - `func (p ClientPasswords) Seal(plain string) (string, error)`
  - `func PasswordEnvName(id string) string`：保留现有实现，从 `passwords.go` 挪到 `clientpw.go`

- [ ] **Step 1: 写失败的测试**
  - `TestSealOpenRoundTrip`：`Open(k, Seal(k,"p@ss"))=="p@ss"`；同一明文两次 Seal 结果不同（nonce 随机）；输出以 `enc:v1:` 开头。
  - `TestOpenWrongKey`：用另一把钥匙 Open，`errors.Is(err, ErrUndecryptable)`。
  - `TestOpenMalformed`：`"plain"`、`"enc:v1:!!"`、`"enc:v2:AAAA"` 都返回 `ErrUndecryptable`。
  - `TestClientPasswordsEnvOverride`：`t.Setenv("BUOY_PASSWORD_FW21_TEST_DEVICE","ci")` 后，即使 `Password` 解不开，`Get` 也返回 `"ci"`。
  - `TestClientPasswordsUndecryptable`：`Password` 是用别的钥匙加密的密文时，返回 `ErrUndecryptable`，不 panic。
  - `TestMasterKeyFileFallback`（`//go:build !darwin`）：第一次调用创建文件，权限 0600；第二次调用返回同一把钥匙。
  - `TestMasterKeyKeychain`（`//go:build darwin`，`testing.Short()` 时跳过）：用测试专用 service 名写入、读回、删除。
- [ ] **Step 2:** `go test ./core/creds/ -v` → FAIL
- [ ] **Step 3: 实现**。darwin 实现复用 `keychain_darwin.go` 里已有的 Security 调用，钥匙按 base64 存成密码字段。`LoadOrCreateMasterKey` 只在钥匙串里确实没有这一项时才生成新钥匙；读钥匙串本身出错时返回错误，不能生成新钥匙把旧的覆盖掉。
- [ ] **Step 4:** PASS
- [ ] **Step 5: Commit** `feat(creds): 主密钥与客户端密码加密`

### Task 4: `Environment` 改为引用；`Config` 聚合；反查

**Files:**
- Modify: `core/config/config.go`、`core/config/save.go`、`core/config/datadir.go`
- Create: `core/config/refs.go`、`core/config/refs_test.go`
- Modify tests: `core/config/config_test.go`、`save_test.go`

**Interfaces:**
- Consumes: Task 1、2
- Produces:
  - `type Environment struct { ID, Name string; Endpoint string; Client string \`yaml:"client,omitempty"\`; Params map[string]string; TimeoutMS *int }`，删除 `Connect`、`Labels`、`Protected`
  - `Config` 新增字段 `Endpoints []Endpoint \`yaml:"-"\``、`Clients []Client \`yaml:"-"\``、`MatrixGroupBy string \`yaml:"matrixGroupBy,omitempty"\``；新增方法 `GroupBy() string`（空值时返回 `"region"`）
  - `func (c *Config) Endpoint(id string) (Endpoint, bool)`、`func (c *Config) Client(id string) (Client, bool)`、`func (c *Config) EnvEndpoint(e Environment) Endpoint`（引用已校验过，直接返回）、`func (c *Config) Protected(e Environment) bool`
  - `LoadDir(dir)`：依次读 `endpoints.yaml`、`clients.yaml`、`environments.yaml`，再做交叉校验。遇到旧形态（某个环境带 `connect`，或者存在 `connections.yaml`、`credentials.yaml`）时返回 `ErrNeedsMigration`。删除 `ErrLegacyTargetsFile` 分支。
  - `func Save(dir string, cfg *Config) error`：三个文件都写
  - `type Users struct { Clients, Envs []string; SetEnvs [][2]string; Workbench []string }`
  - `func (c *Config) UsersOfEndpoint(id string, sets []SetRefs, wb []WorkbenchConn) Users`、`func (c *Config) UsersOfClient(...) Users`。`SetRefs` 是 `struct{ ID, Name, Client string; ByEnv map[string]string }`，由 paramset 传入，这样 config 不用依赖 paramset。
  - `func (c *Config) TagValues(key string) []TagCount`，`type TagCount struct { Value string; Endpoints int }`，其中 `Value==""` 表示「未打此 tag」
  - `func (c *Config) ValidateRefs(sets []SetRefs) error`
  - `dataEntries` 加入 `endpoints.yaml`、`clients.yaml`、`workbench.yaml`、`master.key`，并补上漏掉的 `connections.yaml`

- [ ] **Step 1: 写失败的测试**
  - `TestLoadDirRefs`：环境引用不存在的接入点时报错，信息里有环境名；默认客户端不允许该环境的接入点时报错，信息里同时有客户端名和接入点名。
  - `TestLoadDirNeedsMigration`：`environments.yaml` 里还有 `connect:` 时，`errors.Is(err, ErrNeedsMigration)`。
  - `TestValidateClientNotAllowed`：参数集 `fw21` 在环境 `us-prod` 上选了客户端 `dev-a`，而 `dev-a` 的允许名单里没有 `us-prod` 的接入点。报错信息要同时出现「fw21」「us-prod」「dev-a」。
  - `TestUsersOfEndpoint`：一个接入点被一个客户端、两个环境、一条工作台连接引用，返回的 `Users` 四项都对。
  - `TestTagValues`：三个接入点，region 分别为 us、us、无。`TagValues("region")` 返回 `[{us 2} {"" 1}]`，有值的按值排序，空值排最后。
  - `TestProtectedFromEndpoint`：受保护与否取自环境所引用的接入点。
- [ ] **Step 2:** `go test ./core/config/ -v` → FAIL
- [ ] **Step 3: 实现**。删除 `connection.go` 和 `connection_test.go`。`validate` 里的环境名、id 唯一性规则保持不变。
- [ ] **Step 4:** `go test ./core/config/ -v` → PASS。这一步之后 `go build ./...` 会在 paramset、engine、desktop、cli 处失败，属于预期。
- [ ] **Step 5: Commit** `refactor(config)!: 环境只存接入点与客户端引用`

### Task 5: `WorkbenchConn`

**Files:**
- Create: `core/config/workbench.go`, `core/config/workbench_test.go`

**Interfaces:**
- Produces: `type WorkbenchConn struct { ID, Name, Client, Endpoint string; Scope *WorkbenchScope; ClientID string \`yaml:"clientId,omitempty"\`; AutoReconnect bool; Subscriptions []Subscription }`、`type WorkbenchScope struct { Env, Set string }`、`func LoadWorkbench(dir string, cfg *Config) ([]WorkbenchConn, error)`、`func SaveWorkbench(dir string, cfg *Config, ws []WorkbenchConn) error`、`const WorkbenchFile = "workbench.yaml"`、`func (w WorkbenchConn) Title(cfg *Config) string`。`Subscription` 类型和 `checkSubscriptions` 从已删除的 `connection.go` 挪到这里，规则不变。

- [ ] **Step 1: 写失败的测试** `TestWorkbenchRefs`（客户端不允许该接入点时报错）、`TestWorkbenchTitle`（`Name` 为空时返回 `"<客户端名> @ <接入点名>"`）、`TestWorkbenchSubscriptions`（沿用旧 `connection_test` 的订阅用例）
- [ ] **Step 2:** FAIL → **Step 3:** 实现 → **Step 4:** `go test ./core/config/` PASS
- [ ] **Step 5: Commit** `feat(config): 工作台连接只存引用`

### Task 6: 参数集选客户端；`Identify` 返回客户端

**Files:**
- Modify: `core/paramset/paramset.go`、`core/paramset/identity.go`、`core/paramset/edit.go`，以及对应的 `_test.go`

**Interfaces:**
- Consumes: Task 4
- Produces:
  - `Set` 删除 `Connect`、`ConnectByEnv`，新增 `Client string \`yaml:"client,omitempty"\``、`ClientsByEnv map[string]string \`yaml:"clientsByEnv,omitempty"\``
  - `type Pick struct { ClientID string; From Layer }`
  - `func Identify(cfg *config.Config, e config.Environment, s Set) Pick`，层次为 `FromEnv` < `FromSet` < `FromSetEnv`。`cfg.Protected(e)` 为真时跳过 `FromSet`。
  - `func (s Set) Refs() config.SetRefs`
  - `func (s Set) WithClient(envID, clientID string) Set`：`envID==""` 时设在「所有环境」层；`clientID==""` 时清除该层
  - 删除：`Identity`、`Who`、`IdentityField`、`EnvPasswordKey`、`SetPasswordKey`、`SetEnvPasswordKey`、`ConnPasswordKey`

- [ ] **Step 1: 写失败的测试**
  - `TestIdentifyLayers`：只有环境默认客户端 → `{env-default, FromEnv}`；参数集设了 `Client` → `FromSet` 胜出；再加上 `ClientsByEnv[e]` → `FromSetEnv` 胜出；什么都没有 → `{"" , FromNone}`。
  - `TestIdentifyProtectedSkipsShared`：接入点受保护时，参数集的 `Client` 不生效，结果是 `FromEnv`。
  - `TestWithClient`：设置、清除两层。
- [ ] **Step 2:** FAIL → **Step 3:** 实现 → **Step 4:** `go test ./core/paramset/` PASS
- [ ] **Step 5: Commit** `refactor(paramset)!: 参数集按环境选客户端，取代身份三行`

### Task 7: `engine.Compose`；运行与巡检走它

**Files:**
- Create: `core/engine/compose.go`, `core/engine/compose_test.go`
- Modify: `core/engine/runner.go`、`core/engine/run.go`、`core/engine/dialopts.go`，以及 `runner_test.go` 等
- Delete: `core/engine/convert.go`、`convert_test.go`

**Interfaces:**
- Consumes: Task 3、4、6
- Produces:
  - `func Compose(ep config.Endpoint, cl *config.Client, scope vars.Scope, where string) (p config.ConnectParams, blocked string)`。`cl == nil` 时用内置默认：`Protocol "3.1.1"`、匿名、默认会话。`blocked` 的语义与旧 `renderConnect` 相同：缺参数，或模板渲染出空串。`where` 是错误信息里用的环境名或会话名。
  - `Runner` 删除 `Creds`；`Passwords` 改为 `interface{ Get(config.Client) (string, error) }`，`creds.ClientPasswords` 满足它。
  - `runCase`：`pick := paramset.Identify(cfg, t, set)` → 先检查客户端是否允许该接入点 → `Compose` → 有用户名时取密码，取不到就阻塞（`ErrMiss` 和 `ErrUndecryptable` 都算，后者的文案是「密码需重新输入」）。
  - `probeTarget`：用环境的默认客户端；默认客户端为空，或用户名里有 `{{` 时，按匿名探测。删除凭据别名分支。

- [ ] **Step 1: 写失败的测试**
  - `TestComposeMergesParts`：接入点（mqtts、CA）加客户端（证书对、v5、will 模板）。断言地址取自接入点、`TLSParams` 同时有 CA 和证书对、will topic 已渲染、`Protocol` 取自客户端。
  - `TestComposeBlocked`：`{{params.sn}}` 没有值时，`blocked` 里有 `sn` 和 `where`。
  - `TestComposeNilClient`：结果为 3.1.1、匿名，`ClientID` 为空（交给调用方生成）。
  - `TestRunCaseClientNotAllowed`：参数集选的客户端不允许该接入点时，结果阻塞且没有拨号（`Connection.Dialed == false`）。
  - `TestRunCaseUndecryptablePassword`：阻塞，文案里有「重新输入」。
  - 现有 `runner_test.go` 里构造 `Environment{Connect: …}` 的地方，统一改用测试辅助函数 `testCfg(ep config.Endpoint, cl *config.Client, envs ...config.Environment) *config.Config`（新建在 `compose_test.go`），然后照旧通过。
- [ ] **Step 2:** FAIL → **Step 3:** 实现 → **Step 4:** `go test ./core/...` PASS
- [ ] **Step 5: Commit** `refactor(engine)!: 运行时由接入点和客户端拼装连接参数`

### Task 8: 一次性转换 `core/migrate`

**Files:**
- Create: `core/migrate/legacy.go`（旧结构副本：旧 `Environment`、旧 `Set` 的身份部分、旧 `Connection`、旧 `Identify`、旧密码键与密码来源链）、`core/migrate/migrate.go`、`core/migrate/report.go`、`core/migrate/migrate_test.go`、`testdata/`
- Modify: 删除 `core/creds/passwords.go`、`env.go`、`file.go`、`store.go` 中只为旧格式服务的部分（转换器需要的读取逻辑挪进 `legacy.go`）

**Interfaces:**
- Consumes: Task 1–7
- Produces:
  - `func Needed(dir string) bool`
  - `type Sources struct { Keychain creds.Store; Getenv func(string) (string, bool) }`
  - `func Run(dir string, key creds.MasterKey, src Sources) (Report, error)`
  - `type Report struct { Endpoints, Clients int; Merged []string; TagConflicts []string; MissingPasswords []string; SplitProtected []string; EnvVars [][2]string /* 旧变量名, 新变量名 */ }`
  - `func (r Report) Text() string`

转换算法（spec §5.9，按顺序执行，任一步失败都不写任何文件）：
1. 读旧文件。遇到 `credentialRef` 时，用 `src` 解析出用户名和密码；解析失败就返回错误，错误信息列出相关环境。
2. 枚举所有格子：每个环境自身算一格；每个「参数集 × 它适用的环境」算一格；每条保存的连接算一格。每格用旧 `Identify` 逐字段合并，得到完整的旧 `ConnectParams` 和密码。
3. 接入点按 `(transport, host, port, path, caFile, insecure, protected)` 去重。
4. 客户端按 `(protocol, clientId, username, 密码, certFile, keyFile, session, will, v5)` 去重，允许名单取所有用过它的接入点。
5. 写引用；参数集按 spec 的规则把逐环境的选择压缩成「所有环境」一层。
6. **自检**：对每一格，用新结构经 `paramset.Identify` 和 `engine.Compose` 得到的 `ConnectParams` 与密码，必须与第 2 步完全一致（`reflect.DeepEqual`），否则返回错误。
7. 新文件全部先写到临时名，全部成功后再一次性改名到位；旧文件改名为 `*.pre-2026-12.bak`；删除 `credentials.yaml` 和旧的钥匙串条目（`env/…`、`set/…`、`conn/…`）。

- [ ] **Step 1: 写失败的测试**（`testdata/` 下每个场景一个目录）
  - `TestMigrateMixedLayerCell`：Client ID 来自参数集，用户名和密码来自环境。转换后自检通过，且这一格的 `ConnectParams` 与密码和转换前一致。
  - `TestMigrateDedupEndpoints`：两个环境、一条连接用同一个地址，只生成 1 个接入点，`Report.Merged` 里列出它们。
  - `TestMigrateSplitProtected`：受保护和不受保护的环境用同一个地址，生成 2 个接入点，并记入 `Report.SplitProtected`。
  - `TestMigrateTagConflict`：共用一个接入点的两个环境 region 不同，tag 取第一个，冲突记入 `TagConflicts`。
  - `TestMigrateAnonymousWithV5`：环境没有用户名，但有 protocol 5 和 will。生成一个匿名客户端，will 保留。
  - `TestMigrateCredRefUnresolved`：返回错误；目录里的文件与转换前逐字节相同（比较哈希）。
  - `TestMigrateEnvVars`：`Report.EnvVars` 里有 `{"BUOY_PASSWORD_ENV_A1B2C3", "BUOY_PASSWORD_US_PROD"}` 这类对照。
  - `TestMigrateIdempotent`：转换后 `Needed(dir) == false`，再调用一次 `Run` 返回错误「不需要转换」。
- [ ] **Step 2:** `go test ./core/migrate/ -v` → FAIL
- [ ] **Step 3: 实现**
- [ ] **Step 4:** `go test ./core/... -v` → PASS
- [ ] **Step 5: Commit** `feat(migrate): 旧连接配置一次性转换为接入点与客户端`

### Task 9: CLI

**Files:**
- Modify: `cli/main.go`、`cli/run.go`、`cli/check.go`、`cli/*_test.go`
- Create: `cli/migrate.go`

**Interfaces:**
- Consumes: Task 3、7、8
- Produces: `buoy migrate` 子命令，把 `Report.Text()` 打印到标准输出。其他子命令遇到 `ErrNeedsMigration` 时以退出码 2 退出，并输出 `数据目录还是旧格式：用桌面端打开一次，或运行 buoy migrate`。

- [ ] **Step 1: 写失败的测试** `TestCLINeedsMigration`（检查退出码和文案）、`TestCLIMigrate`（在 testdata 旧目录上运行，输出里有「接入点」「客户端」的计数）、`TestCLIRunUsesClientPassword`（通过 `BUOY_PASSWORD_<id>` 给出密码后能跑通）
- [ ] **Step 2:** FAIL → **Step 3:** 实现。`Runner.Passwords` 用 `creds.ClientPasswords{Key: LoadOrCreateMasterKey(dir)}`。→ **Step 4:** `go test ./core/... ./cli/...` PASS
- [ ] **Step 5: Commit** `feat(cli): 读新格式，新增 buoy migrate`

### Task 10: 桌面端加载与启动时转换

**Files:**
- Modify: `desktop/library.go`、`desktop/app.go`、`desktop/main.go`
- Create: `desktop/migrate.go`、`desktop/migrate_test.go`

**Interfaces:**
- Produces:
  - `Library` 新增 `Workbench []config.WorkbenchConn`、`Passwords creds.ClientPasswords`、`KeyProtected bool`
  - `func (a *app) migrateOnStart() (shown bool)`：`migrate.Needed` 为真时先运行 `Run`，再显示报告对话框（标题「连接配置已转换」，正文为 `Report.Text()`，只有一个按钮「知道了」）；失败时显示错误，不加载数据
  - 状态栏一次性提示：`KeyProtected == false` 时显示「密码只做了混淆，未受系统保护」
  - `func (a *app) passwordState(c config.Client) pwState`，取值为 `pwNone`、`pwSet`、`pwUnreadable`（后者显示「需重新输入」）

- [ ] **Step 1: 写失败的测试** `TestMigrateOnStartShowsReport`（旧 testdata 目录 → 转换后 `a.lib.Cfg.Endpoints` 不为空，且报告对话框已打开）、`TestMigrateOnStartFailureKeepsFiles`、`TestPasswordStateUnreadable`
- [ ] **Step 2:** FAIL → **Step 3:** 实现。desktop 包此时仍编译不过，测试先只写不跑，等 Task 13 统一验证。也可以用 `go vet ./desktop/ 2>&1 | grep migrate.go` 确认本任务的文件没有错误。
- [ ] **Step 4: Commit** `feat(desktop): 启动时转换旧配置并显示报告`

### Task 11: 「连接信息」页 · 接入点

**Files:**
- Create: `desktop/catalog.go`（页框、两个分页切换、侧栏第四项）、`desktop/catalog_endpoints.go`、`desktop/catalog_endpoints_test.go`
- Modify: `desktop/sidebar.go`（侧栏加「连接信息」一项）

**Interfaces:**
- Consumes: Task 4 的 `TagValues`、`UsersOfEndpoint`
- Produces:
  - `type section` 新增 `secCatalog`
  - `func (a *app) endpointForm(c *ui.Context, ep *config.Endpoint, onSave func(config.Endpoint))`：Task 12 和 Task 14 新建接入点时复用。字段用现有 `connectForm` 的地址部分（传输、域名、端口、路径、CA、跳过校验），外加受保护开关和 tags 编辑器（键值对行，「+ 添加」）。
  - 左栏：分组键下拉（选项为所有接入点用过的 tag 键，默认 `GroupBy()`），下面是分组列表，每组标题写 `值 (数量)`，「未打此 tag」放最后。顶部有一个按 tag 筛选的输入框，格式为 `key:value`。
  - 右栏：表单，表单下方是「被谁使用」列表（客户端、环境、参数集 × 环境、工作台连接），每项可点击跳转；还有「巡检这个接入点」按钮（用允许名单里第一个无模板的客户端，没有就匿名）。
  - 删除：`Users` 不为空时，删除按钮不可点，悬停提示列出引用者。

- [ ] **Step 1: 写失败的测试** `TestCatalogGroupsByTag`（两个 us、一个没有 tag → 分组标题为 `us (2)` 和 `未打此 tag (1)`）、`TestCatalogSwitchGroupKey`、`TestEndpointDeleteBlockedWhenUsed`、`TestEndpointSaveWritesFile`、`TestEndpointTagEditorRejectsBadKey`
- [ ] **Step 2:** 实现（desktop 的测试统一在 Task 13 之后跑）
- [ ] **Step 3: Commit** `feat(desktop): 连接信息页 · 接入点`

### Task 12: 「连接信息」页 · 客户端

**Files:**
- Create: `desktop/catalog_clients.go`、`desktop/catalog_clients_test.go`

**Interfaces:**
- Consumes: Task 11 的 `endpointForm`；Task 3 的 `ClientPasswords.Seal`
- Produces:
  - `func (a *app) clientForm(c *ui.Context, cl *config.Client, onSave func(config.Client))`：Task 14 复用。字段为名称、ID（新建时按 `NewClientID` 预填且可改，保存后只读）、协议、Client ID、用户名、密码（显示 `•••• 已设置`、`未设置` 或 `需重新输入`）、证书对，以及折叠起来的会话、遗嘱、v5 部分（复用 `connectForm` 的相应段），最后是「允许的接入点」多选（可搜索，末项「+ 新建接入点」会打开 `endpointForm`，存好后自动勾上）和 tags。
  - 还没有任何接入点时，新建客户端先打开 `endpointForm`。
  - 表单顶部写「被 N 个环境、M 个工作台连接使用」。
  - 从允许名单里去掉一个正在使用的接入点时，保存报 `ValidateRefs` 的错误，并原样显示。

- [ ] **Step 1: 写失败的测试** `TestClientFormNewEndpointAutoAllowed`、`TestClientFormIDReadonlyAfterSave`、`TestClientRemoveAllowedInUseRejected`、`TestClientPasswordSealedOnSave`（保存后文件里是 `enc:v1:` 开头，没有明文）、`TestClientDeleteBlockedWhenUsed`
- [ ] **Step 2:** 实现
- [ ] **Step 3: Commit** `feat(desktop): 连接信息页 · 客户端`

### Task 13: 环境抽屉、矩阵分组、巡检、参数视图

**Files:**
- Modify: `desktop/envs.go`、`desktop/drawer.go`、`desktop/matrixgrid.go`、`desktop/matrix.go`、`desktop/health.go`、`desktop/identity.go`、`desktop/paramview.go`，以及它们的 `_test.go`

**Interfaces:**
- Consumes: Task 4、6、7、11、12
- Produces:
  - 环境抽屉的「连接」段换成「接入点 ▾」和「默认客户端 ▾」（默认客户端只列允许该接入点的，另有「无（匿名）」选项），两个选择旁边各有「编辑」按钮，点开 Task 11、12 的表单。区域、阶段字段删除，列头直接显示接入点的 tag。「本轮解锁」改为看 `cfg.Protected(e)`。
  - `groupEnvs` 改为按 `cfg.EnvEndpoint(e).Tags[cfg.GroupBy()]` 分组，列内按 `Tags["stage"]` 排序再按名字；`matrixColumnLabel` 读 `stage` tag。旧 `env` 标签经转换后原样保留为 tag 键 `env`，`stage` 读不到时回退读 `env`。〔Task 8 不改键名，spec §5.9〕
  - 列头的「+ 新建环境」：新建的环境预选该分组的第一个接入点。
  - 参数视图：身份三行加密码行，换成一行「客户端」。每个环境格子是一个下拉，只列允许该环境接入点的客户端；回落值淡显，并标注来源（「环境默认」「所有环境」）。受保护说明沿用现有的 `protectedNote` 文案逻辑。
  - `health.go`：结果按环境，逻辑不变，只是调用新的 `Runner.Check`。

- [ ] **Step 1: 写失败的测试**：先把现有测试里的 `Environment{Connect:…, Labels:…}` 换成 `testLib` 辅助函数构造（接入点、客户端、环境）；新增 `TestGroupEnvsByEndpointTag`、`TestGroupByCustomKey`（`MatrixGroupBy: "biz"`）、`TestParamViewClientCellFiltersAllowed`、`TestDrawerUnlockFollowsEndpoint`
- [ ] **Step 2:** 实现
- [ ] **Step 3:** `go build ./desktop/` 可能仍因 Task 14 的文件失败；如果失败，只允许 `conn*.go`、`bridge.go`、`saveenv.go` 里有错误。
- [ ] **Step 4: Commit** `refactor(desktop)!: 环境、矩阵、参数视图改读接入点与客户端`

### Task 14: 工作台

**Files:**
- Modify: `desktop/conn.go`、`desktop/connview.go`、`desktop/connectform.go`、`desktop/bridge.go`、`desktop/saveenv.go`、`desktop/conndetail.go`，以及对应的 `_test.go`

**Interfaces:**
- Consumes: Task 5、7、11、12
- Produces:
  - `connState` 改为存 `[]config.WorkbenchConn`，读写走 `LoadWorkbench`、`SaveWorkbench`；删除 `connParams.connection()`、`connParamsOf`，这两个函数对应的旧连接结构已经不存在。
  - 来源选择器：「客户端 ▾」→「接入点 ▾」（只列允许的）；客户端有模板字段时再出「环境 ▾」（只列用这个接入点的环境）和「参数集 ▾」。缺参数的原因写在选择器下方，此时「连接」不可点。两个下拉末项分别是「+ 新建客户端」「+ 新建接入点」；旁边的「编辑」按钮打开 Task 11、12 的表单。
  - 首次连接时，如果客户端的 `ClientID` 为空，就生成 `mqttx.NewClientID(prefix)` 存进 `WorkbenchConn.ClientID`，以后一直用这个。
  - 拨号走 `engine.Compose`，加上 `ClientPasswords.Get` 取密码；连到受保护接入点时，发布框旁出现「本轮解锁」（逻辑与现有相同，判断依据改为 `cfg.Protected`）。
  - `bridge.go`：「在工作台打开」和「复现」用环境的接入点、加上该格 `Identify` 得到的客户端、再加 `Scope{Env, Set}`；不再生成连接副本，也不再存 `conn/<id>` 密码。
  - `saveenv.go`：「存成环境」只让用户填名字，然后写入 `Environment{Endpoint, Client, Params}`；删除字段改写成模板的那一步。

- [ ] **Step 1: 写失败的测试** `TestPickerListsOnlyAllowedEndpoints`、`TestPickerTemplateNeedsScope`、`TestWorkbenchStableClientID`（连接两次 ClientID 相同；两条工作台连接的 ClientID 不同）、`TestOpenFromEnvUsesRefs`（不新增工作台连接以外的文件内容）、`TestSaveAsEnvWritesRefsOnly`、`TestEditEndpointFromWorkbenchAffectsEnv`（在工作台改接入点端口后，环境拼装出的端口跟着变）
- [ ] **Step 2:** 实现
- [ ] **Step 3:** `go build ./... && go test ./...` 全部 PASS（包括 Task 10–13 之前没跑的 desktop 测试）
- [ ] **Step 4: Commit** `refactor(desktop)!: 工作台选客户端与接入点，工作台连接只存引用`

### Task 15: 收尾核查

- [ ] **Step 1:** `go vet ./... && go test ./...` → PASS
- [ ] **Step 2:** 确认没有残留：`grep -rn "ConnPasswordKey\|EnvPasswordKey\|CredentialRef\|LoadConnections\|FromEnv\|Labels\[" core desktop cli --include='*.go' | grep -v core/migrate` 输出为空
- [ ] **Step 3:** 端到端：在一个装了旧数据的临时 `BUOY_DATA_DIR`（用 `core/migrate/testdata/mixed` 的副本）上启动桌面端。确认显示了转换报告、矩阵分组正确、「连接信息」页能看到 tag 统计、工作台能选客户端和接入点并连上本地 broker。
- [ ] **Step 4:** 在 `docs/superpowers/specs/2026-11-25-unified-connect-params-design.md` 和 `2026-11-25-main-ui-redesign-design.md` 的文件头各加一行「存储形态已被 2026-12-22-endpoints-clients-design.md 修订」
- [ ] **Step 5: Commit** `docs: 标注被接入点与客户端设计修订的旧 spec`

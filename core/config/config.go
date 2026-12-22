package config

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	goyaml "github.com/goccy/go-yaml"
)

// ---------------------------------------------------------------------------
// User-facing message templates (centralized for future i18n)
// ---------------------------------------------------------------------------

func msgReadFailed(path string) string {
	return fmt.Sprintf("读取配置文件 %s 失败", path)
}

func msgParseFailed(path string) string {
	return fmt.Sprintf("解析配置文件 %s 失败", path)
}

func msgEnvNoEndpoint(env string) string {
	return fmt.Sprintf("环境 %s 没有选接入点", env)
}

func msgEnvUnknownEndpoint(env, id string) string {
	return fmt.Sprintf("环境 %s 的接入点 %s 不存在", env, id)
}

func msgEnvUnknownClient(env, id string) string {
	return fmt.Sprintf("环境 %s 的默认客户端 %s 不存在", env, id)
}

func msgClientNotAllowed(client, endpoint, where string) string {
	return fmt.Sprintf("%s：客户端 %s 不允许连接入点 %s", where, client, endpoint)
}

func msgWhereEnv(env string) string { return "环境 " + env }

func msgNeedsMigration(dir string) string {
	return fmt.Sprintf("%s 里的连接配置还是旧格式（连接参数写在环境里），要先转换成接入点与客户端", dir)
}

func msgLegacyTargetsFile(dir string) string {
	return fmt.Sprintf("%s 里只有 targets.yaml：它已改名为 environments.yaml，broker 改写在 connect 下，vars 改为 params，用例里的 {{inputs.x}} 与 {{env.x}} 都改为 {{params.x}}", dir)
}

func msgEmptyEnvID(index int) string {
	return fmt.Sprintf("第 %d 个环境缺少 id，请给每一格填一个唯一的 id", index)
}

func msgDuplicateEnvID(id string) string {
	return fmt.Sprintf("环境 id %q 重复了，每一格的 id 必须唯一", id)
}

func msgDuplicateEnvName(name string) string {
	return fmt.Sprintf("有两个环境都叫 %q，名字要能分开它们", name)
}

// Environment is one column of the matrix: the endpoint it connects to, the
// client it connects as unless a parameter set says otherwise, and the
// parameters every parameter set shares on it. Where it is (region, stage)
// and whether it is protected are its endpoint's (spec 2026-12-22 §5.4).
//
// ID 和 Name 是两件事：ID 是机器认它的键（参数集、计划、报告都按 ID 引用），
// 新建时随机生成、之后不变，界面上不出现；Name 是给人看的名字，随时可改。
// 两者分开，改名就不会断掉任何引用。没起名字的（手写的、旧的）显示 ID。
type Environment struct {
	ID   string `yaml:"id"`
	Name string `yaml:"name,omitempty"`
	// Endpoint is the ID of the endpoint the environment connects to.
	Endpoint string `yaml:"endpoint"`
	// Client is the ID of the client it connects as when no parameter set
	// names one; "" is the built-in anonymous default.
	Client string `yaml:"client,omitempty"`
	// Params 是这个环境的共用参数：所有参数集在这个环境上都一样的值（如 topic
	// 前缀）。解析顺序里它是第 2 层，参数集的值盖在它上面。
	Params    map[string]string `yaml:"params,omitempty"`
	TimeoutMS *int              `yaml:"timeoutMs,omitempty"`
}

// DisplayName is what people see the environment as: its name, or its ID
// when it has none.
func (t Environment) DisplayName() string {
	if t.Name != "" {
		return t.Name
	}
	return t.ID
}

// NewEnvID returns a new environment ID: six random hex digits that taken
// says are not in use yet.
func NewEnvID(taken func(string) bool) string {
	for {
		b := make([]byte, 3)
		rand.Read(b)
		if id := hex.EncodeToString(b); !taken(id) {
			return id
		}
	}
}

// Timeout returns the per-environment timeout if set, otherwise the provided default.
func (t Environment) Timeout(def time.Duration) time.Duration {
	if t.TimeoutMS == nil {
		return def
	}
	return time.Duration(*t.TimeoutMS) * time.Millisecond
}

// Config is everything about where and how to connect: the endpoints
// (endpoints.yaml), the clients (clients.yaml) and the environments with the
// workspace settings (environments.yaml). LoadDir reads all three and checks
// that every reference resolves.
type Config struct {
	Endpoints        []Endpoint    `yaml:"-"`
	Clients          []Client      `yaml:"-"`
	Environments     []Environment `yaml:"environments"`
	DefaultTimeoutMS int           `yaml:"defaultTimeoutMs,omitempty"`
	ClientIDPrefix   string        `yaml:"clientIdPrefix,omitempty"`
	// ConnectTimeoutMS 是连接（含握手）的期限，两种协议共用。
	// 零值交给 mqttx 的默认值。
	ConnectTimeoutMS int `yaml:"connectTimeoutMs,omitempty"`
	// TopicFormats 是各主题的负载格式，按顺序先匹配的生效（formats.go）。
	TopicFormats []TopicFormat `yaml:"topicFormats,omitempty"`
	// MatrixGroupBy is the endpoint tag the matrix groups its columns by;
	// "" is "region".
	MatrixGroupBy string `yaml:"matrixGroupBy,omitempty"`
}

// GroupBy is the tag key the matrix groups by.
func (c *Config) GroupBy() string {
	if c == nil || c.MatrixGroupBy == "" {
		return "region"
	}
	return c.MatrixGroupBy
}

// Endpoint looks up an endpoint by ID.
func (c *Config) Endpoint(id string) (Endpoint, bool) {
	for _, e := range c.Endpoints {
		if e.ID == id {
			return e, true
		}
	}
	return Endpoint{}, false
}

// Client looks up a client by ID.
func (c *Config) Client(id string) (Client, bool) {
	for _, cl := range c.Clients {
		if cl.ID == id {
			return cl, true
		}
	}
	return Client{}, false
}

// EnvEndpoint is e's endpoint; the zero Endpoint when it has none (only
// possible for a config LoadDir has not checked).
func (c *Config) EnvEndpoint(e Environment) Endpoint {
	ep, _ := c.Endpoint(e.Endpoint)
	return ep
}

// Protected reports whether e is protected: its endpoint is.
func (c *Config) Protected(e Environment) bool {
	return c.EnvEndpoint(e).Protected
}

// DefaultStepTimeoutMS is how long a waiting step waits when neither the
// step, its environment nor the file's defaultTimeoutMs says.
//
// 兜底不能是零：零交给计时器就是「还没等就超时」，每一格都会报超时，看起来
// 像 broker 出了问题。桌面端新建的工作区不写 defaultTimeoutMs，正是这种情况。
const DefaultStepTimeoutMS = 5000

// DefaultTimeout is how long a waiting step waits unless its environment or
// the step itself says otherwise: defaultTimeoutMs, or DefaultStepTimeoutMS
// when the file leaves it out.
func (c *Config) DefaultTimeout() time.Duration {
	if c == nil || c.DefaultTimeoutMS <= 0 {
		return DefaultStepTimeoutMS * time.Millisecond
	}
	return time.Duration(c.DefaultTimeoutMS) * time.Millisecond
}

// ConnectTimeout returns the configured connect timeout, or zero to let the
// transport layer apply its default.
func (c *Config) ConnectTimeout() time.Duration {
	if c == nil || c.ConnectTimeoutMS <= 0 {
		return 0
	}
	return time.Duration(c.ConnectTimeoutMS) * time.Millisecond
}

// validProtocols lists the allowed MQTT protocol versions.
var validProtocols = map[string]bool{
	"3.1.1": true,
	"5":     true,
}

// EnvironmentsFile is the file a workspace keeps its environments in.
const EnvironmentsFile = "environments.yaml"

// legacyTargetsFile is what EnvironmentsFile was called before 2026-11-24.
const legacyTargetsFile = "targets.yaml"

// ErrLegacyTargetsFile reports a workspace that still has only the old
// targets.yaml. 它不能被当成「没有环境」打开：那样用户看到的是一个空矩阵，
// 而不是「文件改名了」。
var ErrLegacyTargetsFile = errors.New("legacy targets.yaml")

// legacyTargetsError is ErrLegacyTargetsFile with the directory it was found
// in. Its text is the whole user-facing message; errors.Is still matches the
// sentinel.
type legacyTargetsError struct{ dir string }

func (e legacyTargetsError) Error() string        { return msgLegacyTargetsFile(e.dir) }
func (e legacyTargetsError) Is(target error) bool { return target == ErrLegacyTargetsFile }

// ErrNeedsMigration reports a data directory whose connections are still in
// the old shape: connect params inside each environment, connections.yaml,
// credentials.yaml. core/migrate converts it; nothing else reads it.
var ErrNeedsMigration = errors.New("needs migration")

type needsMigrationError struct{ dir string }

func (e needsMigrationError) Error() string        { return msgNeedsMigration(e.dir) }
func (e needsMigrationError) Is(target error) bool { return target == ErrNeedsMigration }

// legacyFiles are files only the old shape has.
var legacyFiles = []string{"connections.yaml", CredentialsFile}

// NeedsMigration reports whether dir holds connections in the old shape.
func NeedsMigration(dir string) bool {
	for _, f := range legacyFiles {
		if _, err := os.Stat(filepath.Join(dir, f)); err == nil {
			return true
		}
	}
	data, err := os.ReadFile(filepath.Join(dir, EnvironmentsFile))
	if err != nil {
		return false
	}
	var probe struct {
		Environments []struct {
			Connect any `yaml:"connect"`
		} `yaml:"environments"`
	}
	if goyaml.Unmarshal(data, &probe) != nil {
		return false
	}
	for _, e := range probe.Environments {
		if e.Connect != nil {
			return true
		}
	}
	return false
}

// LoadDir loads the endpoints, clients and environments in dir and checks
// them together. A directory with none of them has nothing yet, which is not
// an error; one that has only targets.yaml gets ErrLegacyTargetsFile, one in
// the old connections shape ErrNeedsMigration.
func LoadDir(dir string) (*Config, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		abs = dir
	}
	path := filepath.Join(dir, EnvironmentsFile)
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		if _, err := os.Stat(filepath.Join(dir, legacyTargetsFile)); err == nil {
			return nil, legacyTargetsError{dir: abs}
		}
	}
	if NeedsMigration(dir) {
		return nil, needsMigrationError{dir: abs}
	}

	var cfg Config
	data, err := os.ReadFile(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		return nil, fmt.Errorf("%s: %w", msgReadFailed(path), err)
	default:
		if err := goyaml.Unmarshal(data, &cfg); err != nil {
			return nil, fmt.Errorf("%s: %w", msgParseFailed(path), err)
		}
	}
	if cfg.Endpoints, err = LoadEndpoints(dir); err != nil {
		return nil, err
	}
	if cfg.Clients, err = LoadClients(dir, cfg.Endpoints); err != nil {
		return nil, err
	}
	if err := validate(&cfg); err != nil {
		return nil, err
	}
	return &cfg, nil
}

// Environment looks up an environment by its ID. Returns it and true if found,
// or the zero value and false if no environment has that ID.
func (c *Config) Environment(id string) (Environment, bool) {
	for _, t := range c.Environments {
		if t.ID == id {
			return t, true
		}
	}
	return Environment{}, false
}

// Lookup finds the environment a person means by ref: its ID, or else its
// name (DisplayName). It is for what people type, as --env; code that holds
// an ID uses Environment.
func (c *Config) Lookup(ref string) (Environment, bool) {
	if e, ok := c.Environment(ref); ok {
		return e, true
	}
	for _, e := range c.Environments {
		if e.DisplayName() == ref {
			return e, true
		}
	}
	return Environment{}, false
}

func validate(cfg *Config) error {
	if err := validateTopicFormats(cfg.TopicFormats); err != nil {
		return err
	}
	if err := checkEndpoints(cfg.Endpoints); err != nil {
		return err
	}
	if err := checkClients(cfg.Clients, cfg.Endpoints); err != nil {
		return err
	}
	seen := make(map[string]bool, len(cfg.Environments))
	names := make(map[string]bool, len(cfg.Environments))
	for i, t := range cfg.Environments {
		// 空 ID 会一路流进结果、报告排序键和归因结论，读出来是
		// 「"" 失败，同一时刻 … 正常」。
		if t.ID == "" {
			return errors.New(msgEmptyEnvID(i + 1))
		}
		// 重复 ID 下，--env dup 只跑第一个而 --all 两个都跑，报告还把
		// 两个不同的环境排到同一个键下。悄悄测了另一格是这个工具最不该
		// 出现的失败方式。
		if seen[t.ID] {
			return errors.New(msgDuplicateEnvID(t.ID))
		}
		seen[t.ID] = true
		// 界面上只有名字：同名的两个环境在列头、报告、--env 里都分不开。
		if names[t.DisplayName()] {
			return errors.New(msgDuplicateEnvName(t.DisplayName()))
		}
		names[t.DisplayName()] = true

		if t.Endpoint == "" {
			return errors.New(msgEnvNoEndpoint(t.DisplayName()))
		}
		ep, ok := cfg.Endpoint(t.Endpoint)
		if !ok {
			return errors.New(msgEnvUnknownEndpoint(t.DisplayName(), t.Endpoint))
		}
		if t.Client != "" {
			cl, ok := cfg.Client(t.Client)
			if !ok {
				return errors.New(msgEnvUnknownClient(t.DisplayName(), t.Client))
			}
			if !cl.Allows(ep.ID) {
				return errors.New(msgClientNotAllowed(cl.DisplayName(), ep.DisplayName(), msgWhereEnv(t.DisplayName())))
			}
		}
	}
	return nil
}

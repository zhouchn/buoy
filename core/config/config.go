package config

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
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

func msgEnvDupClient(env, client string) string {
	return fmt.Sprintf("环境 %s 把客户端 %s 列了两次", env, client)
}

func msgEnvDupRole(env, a, b, role string) string {
	return fmt.Sprintf("环境 %s 里客户端 %s 和 %s 的角色都是「%s」，同一环境里角色不能重复", env, a, b, role)
}

func msgWhereEnv(env string) string { return "环境 " + env }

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
	// Clients are the clients the environment is tested as, each in turn:
	// every case runs once per client. None runs once, anonymously. The
	// first is the default — the health check and 在工作台打开 use it.
	Clients []string `yaml:"clients,omitempty"`
	// Params 是这个环境共用的参数（如 topic 前缀）；客户端自己的 params 同名
	// 时盖在它上面。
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

// Config is everything about where and how to connect, kept in one file
// (ConfigFile): the workspace settings, the endpoints, the clients and the
// environments. They refer to each other, so they are read, checked and
// written together.
type Config struct {
	DefaultTimeoutMS int    `yaml:"defaultTimeoutMs,omitempty"`
	ClientIDPrefix   string `yaml:"clientIdPrefix,omitempty"`
	// ConnectTimeoutMS 是连接（含握手）的期限，两种协议共用。
	// 零值交给 mqttx 的默认值。
	ConnectTimeoutMS int `yaml:"connectTimeoutMs,omitempty"`
	// TopicFormats 是各主题的负载格式，按顺序先匹配的生效（formats.go）。
	TopicFormats []TopicFormat `yaml:"topicFormats,omitempty"`
	// MatrixGroupBy is the endpoint tag the matrix groups its columns by;
	// "" is "region".
	MatrixGroupBy string `yaml:"matrixGroupBy,omitempty"`

	Endpoints    []Endpoint    `yaml:"endpoints,omitempty"`
	Clients      []Client      `yaml:"clients,omitempty"`
	Environments []Environment `yaml:"environments"`

	// Source is the bytes of the file it was loaded from or last saved to,
	// nil when there is none: what the file must still hold when Save
	// replaces it.
	Source []byte `yaml:"-"`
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

// ConfigFile is the file in the data directory that holds the Config.
// Clients' passwords are in it, sealed, so it is written 0600.
const ConfigFile = "buoy.yaml"

// LoadDir loads dir/ConfigFile. A data directory without it has nothing
// yet, which is not an error.
func LoadDir(dir string) (*Config, error) {
	cfg, err := Load(filepath.Join(dir, ConfigFile))
	if errors.Is(err, os.ErrNotExist) {
		return &Config{}, nil
	}
	return cfg, err
}

// Load reads the config file at path and checks that everything in it
// fits together.
func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", msgReadFailed(path), err)
	}
	var cfg Config
	if err := goyaml.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("%s: %w", msgParseFailed(path), err)
	}
	// 手写的角色带了空格也还是那个角色：差一个空格就悄悄不比了。
	for i := range cfg.Clients {
		cfg.Clients[i].Role = strings.TrimSpace(cfg.Clients[i].Role)
	}
	if err := validate(&cfg); err != nil {
		return nil, err
	}
	cfg.Source = data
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
		roles := make(map[string]Client, len(t.Clients))
		for i, id := range t.Clients {
			if slices.Contains(t.Clients[:i], id) {
				return errors.New(msgEnvDupClient(t.DisplayName(), id))
			}
			cl, ok := cfg.Client(id)
			if !ok {
				return errors.New(msgEnvUnknownClient(t.DisplayName(), id))
			}
			if !cl.Allows(ep.ID) {
				return errors.New(msgClientNotAllowed(cl.DisplayName(), ep.DisplayName(), msgWhereEnv(t.DisplayName())))
			}
			if cl.Role == "" {
				continue
			}
			// 同一环境里两个「设备」，别的环境的「设备」就不知道该和哪个比。
			if other, dup := roles[cl.Role]; dup {
				return errors.New(msgEnvDupRole(t.DisplayName(), other.DisplayName(), cl.DisplayName(), cl.Role))
			}
			roles[cl.Role] = cl
		}
	}
	return nil
}

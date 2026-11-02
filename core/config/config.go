package config

import (
	"fmt"
	"os"
	"time"

	goyaml "github.com/goccy/go-yaml"
)

// BrokerConfig holds MQTT broker connection parameters for a single target.
type BrokerConfig struct {
	Host          string `yaml:"host"`
	Port          int    `yaml:"port"`
	TLS           bool   `yaml:"tls"`
	Protocol      string `yaml:"protocol"`
	CredentialRef string `yaml:"credentialRef"`
}

// Target represents one cell in the target matrix (a region x environment combination
// with its own broker connection configuration).
type Target struct {
	ID     string            `yaml:"id"`
	Labels map[string]string `yaml:"labels"`
	// Vars 是这一格自己的变量，在用例里通过 {{env.xxx}} 取用。
	// 规范 §5.4：跨环境期望值本就不同时用变量表达，而不是复制一份用例。
	// 优先级：目标的 vars > 进程环境变量（CI 仍可用环境变量注入）。
	Vars      map[string]string `yaml:"vars"`
	Broker    BrokerConfig      `yaml:"broker"`
	Protected bool              `yaml:"protected"`
	TimeoutMS *int              `yaml:"timeoutMs"`
}

// Timeout returns the per-target timeout if set, otherwise the provided default.
func (t Target) Timeout(def time.Duration) time.Duration {
	if t.TimeoutMS == nil {
		return def
	}
	return time.Duration(*t.TimeoutMS) * time.Millisecond
}

// Config is the top-level configuration loaded from a targets YAML file.
type Config struct {
	Targets          []Target `yaml:"targets"`
	DefaultTimeoutMS int      `yaml:"defaultTimeoutMs"`
	ClientIDPrefix   string   `yaml:"clientIdPrefix"`
	// ConnectTimeoutMS 是连接（含握手）的期限，两种协议共用。
	// 零值交给 mqttx 的默认值。
	ConnectTimeoutMS int `yaml:"connectTimeoutMs"`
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

// Load reads and validates a target matrix configuration from the given YAML file path.
func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("failed to read config file %q: %w", path, err)
	}

	var cfg Config
	if err := goyaml.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("failed to parse config file %q: %w", path, err)
	}

	if err := validate(&cfg); err != nil {
		return nil, err
	}

	return &cfg, nil
}

// Target looks up a target by its ID. Returns the target and true if found,
// or the zero value and false if no target has that ID.
func (c *Config) Target(id string) (Target, bool) {
	for _, t := range c.Targets {
		if t.ID == id {
			return t, true
		}
	}
	return Target{}, false
}

func validate(cfg *Config) error {
	for _, t := range cfg.Targets {
		if !validProtocols[t.Broker.Protocol] {
			return fmt.Errorf(
				"target %q: invalid broker protocol %q (allowed: \"3.1.1\", \"5\")",
				t.ID, t.Broker.Protocol,
			)
		}
	}
	return nil
}

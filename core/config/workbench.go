package config

import (
	"errors"
	"fmt"

	"github.com/morn/buoy/core/topic"
)

// ---------------------------------------------------------------------------
// User-facing message templates (centralized for future i18n)
// ---------------------------------------------------------------------------

func msgSubBadTopic(t string) string {
	return fmt.Sprintf("订阅主题 %q 不是合法的主题过滤器", t)
}
func msgSubBadQoS(t string, q byte) string {
	return fmt.Sprintf("订阅 %s 的 QoS %d 不在 0–2", t, q)
}
func msgSubDup(t string) string { return fmt.Sprintf("订阅主题 %s 重复了", t) }

// WorkbenchFile is where the 工作台's saved connections are kept.
const WorkbenchFile = "workbench.yaml"

// WorkbenchConn is a connection saved on the 工作台: which client to connect
// as and which endpoint to connect to, plus the 工作台's own state. It has
// no address or identity of its own (spec 2026-12-22 §5.5).
type WorkbenchConn struct {
	ID       string `yaml:"id"`
	Name     string `yaml:"name,omitempty"`
	Client   string `yaml:"client"`
	Endpoint string `yaml:"endpoint"`
	// Scope is the environment and parameter set a client with templates is
	// rendered for; nil when it has none.
	Scope *WorkbenchScope `yaml:"scope,omitempty"`
	// ClientID is the MQTT client ID made on first connect when the client
	// leaves it empty, kept so that it stays the same and two workbench
	// connections do not take each other's session.
	ClientID string `yaml:"clientId,omitempty"`
	// AutoReconnect is how the 工作台 behaves when the connection drops.
	AutoReconnect bool `yaml:"autoReconnect,omitempty"`
	// Subscriptions are what the 工作台 subscribes to on connecting, in the
	// order shown.
	Subscriptions []Subscription `yaml:"subscriptions,omitempty"`
}

// WorkbenchScope names what a client's templates are rendered with.
type WorkbenchScope struct {
	Env string `yaml:"env"`
	Set string `yaml:"set,omitempty"`
}

// Subscription is one row of a connection's subscriptions. A paused one is
// kept — topic, QoS and all — but not subscribed to: 暂时不收，以后还要。
type Subscription struct {
	Topic  string `yaml:"topic"`
	QoS    byte   `yaml:"qos"`
	Paused bool   `yaml:"paused,omitempty"`
}

func checkSubscriptions(subs []Subscription) error {
	seen := make(map[string]bool, len(subs))
	for _, s := range subs {
		switch {
		case !topic.ValidFilter(s.Topic):
			return errors.New(msgSubBadTopic(s.Topic))
		case s.QoS > 2:
			return errors.New(msgSubBadQoS(s.Topic, s.QoS))
		case seen[s.Topic]:
			return errors.New(msgSubDup(s.Topic))
		}
		seen[s.Topic] = true
	}
	return nil
}

// Title is what the 工作台 calls w: its name, or 客户端 @ 接入点.
func (w WorkbenchConn) Title(c *Config) string {
	if w.Name != "" {
		return w.Name
	}
	cl, ep := w.Client, w.Endpoint
	if x, ok := c.Client(w.Client); ok {
		cl = x.DisplayName()
	}
	if x, ok := c.Endpoint(w.Endpoint); ok {
		ep = x.DisplayName()
	}
	return cl + " @ " + ep
}

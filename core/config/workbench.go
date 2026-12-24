package config

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	goyaml "github.com/goccy/go-yaml"

	"github.com/morn/buoy/core/fsutil"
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
func msgWorkbenchRead(path string, err error) string {
	return fmt.Sprintf("读取工作台连接文件 %s 失败: %v", path, err)
}
func msgWorkbenchParse(path string, err error) string {
	return fmt.Sprintf("解析工作台连接文件 %s 失败: %v", path, err)
}
func msgWorkbenchSave(err error) string { return fmt.Sprintf("保存工作台连接失败: %v", err) }
func msgWorkbenchNoID(i int) string     { return fmt.Sprintf("第 %d 条工作台连接缺少 id", i) }
func msgWorkbenchDupID(id string) string {
	return fmt.Sprintf("工作台连接 id %q 重复了", id)
}
func msgWorkbenchBad(name string, err error) string {
	return fmt.Sprintf("工作台连接 %s: %v", name, err)
}
func msgUnknownClient(id string) string   { return fmt.Sprintf("客户端 %s 不存在", id) }
func msgUnknownEndpoint(id string) string { return fmt.Sprintf("接入点 %s 不存在", id) }
func msgWhereWorkbench() string           { return "工作台连接" }
func msgAnonymousClient() string          { return "匿名" }

// WorkbenchFile is where the 工作台's saved connections are kept.
const WorkbenchFile = "workbench.yaml"

// WorkbenchConn is a connection saved on the 工作台: which client to connect
// as and which endpoint to connect to, plus the 工作台's own state. It has
// no address or identity of its own (spec 2026-12-22 §5.5).
type WorkbenchConn struct {
	ID   string `yaml:"id"`
	Name string `yaml:"name,omitempty"`
	// Client is who it connects as; "" connects anonymously.
	Client   string `yaml:"client,omitempty"`
	Endpoint string `yaml:"endpoint"`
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
	if cl == "" {
		cl = msgAnonymousClient()
	}
	if x, ok := c.Client(w.Client); ok {
		cl = x.DisplayName()
	}
	if x, ok := c.Endpoint(w.Endpoint); ok {
		ep = x.DisplayName()
	}
	return cl + " @ " + ep
}

type workbenchFile struct {
	Connections []WorkbenchConn `yaml:"connections"`
}

// LoadWorkbench reads dir/workbench.yaml, checking its references against
// cfg. No file is no connections. source is the file's bytes, for
// SaveWorkbench.
func LoadWorkbench(dir string, cfg *Config) (ws []WorkbenchConn, source []byte, err error) {
	path := filepath.Join(dir, WorkbenchFile)
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, errors.New(msgWorkbenchRead(path, err))
	}
	var f workbenchFile
	if err := goyaml.Unmarshal(data, &f); err != nil {
		return nil, nil, errors.New(msgWorkbenchParse(path, err))
	}
	if err := checkWorkbench(f.Connections, cfg); err != nil {
		return nil, nil, err
	}
	return f.Connections, data, nil
}

// SaveWorkbench checks ws against cfg and writes them to dir/workbench.yaml
// whole, when the file is still loaded: the source LoadWorkbench or the last
// save gave. It returns the file's new source.
func SaveWorkbench(dir string, cfg *Config, ws []WorkbenchConn, loaded []byte) (source []byte, err error) {
	if err := checkWorkbench(ws, cfg); err != nil {
		return nil, err
	}
	data, err := goyaml.Marshal(workbenchFile{Connections: ws})
	if err != nil {
		return nil, errors.New(msgWorkbenchSave(err))
	}
	err = fsutil.Replace(filepath.Join(dir, WorkbenchFile), loaded, data, 0o644)
	if changed := (*fsutil.ChangedError)(nil); errors.As(err, &changed) {
		return nil, err
	}
	if err != nil {
		return nil, errors.New(msgWorkbenchSave(err))
	}
	return data, nil
}

func checkWorkbench(ws []WorkbenchConn, cfg *Config) error {
	seen := make(map[string]bool, len(ws))
	for i, w := range ws {
		if w.ID == "" {
			return errors.New(msgWorkbenchNoID(i + 1))
		}
		if seen[w.ID] {
			return errors.New(msgWorkbenchDupID(w.ID))
		}
		seen[w.ID] = true
		if err := w.check(cfg); err != nil {
			return errors.New(msgWorkbenchBad(w.Title(cfg), err))
		}
	}
	return nil
}

// check checks w's references. No client is an anonymous connection, as
// an environment with no default client is.
func (w WorkbenchConn) check(cfg *Config) error {
	ep, ok := cfg.Endpoint(w.Endpoint)
	if !ok {
		return errors.New(msgUnknownEndpoint(w.Endpoint))
	}
	if w.Client == "" {
		return checkSubscriptions(w.Subscriptions)
	}
	cl, ok := cfg.Client(w.Client)
	if !ok {
		return errors.New(msgUnknownClient(w.Client))
	}
	if !cl.Allows(ep.ID) {
		return errors.New(msgClientNotAllowed(cl.DisplayName(), ep.DisplayName(), msgWhereWorkbench()))
	}
	return checkSubscriptions(w.Subscriptions)
}

// NewWorkbenchID is a fresh workbench connection ID that taken says is free.
func NewWorkbenchID(taken func(string) bool) string {
	for {
		b := make([]byte, 3)
		rand.Read(b)
		if id := "w-" + hex.EncodeToString(b); !taken(id) {
			return id
		}
	}
}

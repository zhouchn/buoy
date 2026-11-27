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
)

// ---------------------------------------------------------------------------
// User-facing message templates (centralized for future i18n)
// ---------------------------------------------------------------------------

func msgConnectionsRead(path string, err error) string {
	return fmt.Sprintf("读取连接文件 %s 失败: %v", path, err)
}
func msgConnectionsParse(path string, err error) string {
	return fmt.Sprintf("解析连接文件 %s 失败: %v", path, err)
}
func msgConnectionNoID(i int) string { return fmt.Sprintf("第 %d 条连接缺少 id", i) }
func msgConnectionDupID(id string) string {
	return fmt.Sprintf("连接 id %q 重复了", id)
}
func msgConnectionBad(name string, err error) string {
	return fmt.Sprintf("连接 %s: %v", name, err)
}
func msgConnectionsSave(err error) string { return fmt.Sprintf("保存连接失败: %v", err) }

// ConnectionsFile is where the connections saved on the 连接 page are kept,
// in the data directory next to EnvironmentsFile.
const ConnectionsFile = "connections.yaml"

// Connection is one connection saved on the 连接 page: a developer's own
// record of a broker to poke at by hand. Its ConnectParams is the same
// structure an environment has, with every field a value (no {{params.x}}):
// spec §7.11 — 环境可以写模板，连接是具体值.
//
// 连接不进矩阵、不进导出：它是个人的工作记录，不是可分享的测试资产。密码按
// paramset.ConnPasswordKey(ID) 存，受保护的只进钥匙串。
type Connection struct {
	// ID is what the connection is known by; it does not change on rename.
	ID   string `yaml:"id"`
	Name string `yaml:"name,omitempty"`
	// Protected connections keep their password in the keychain only, and
	// the 连接 page asks for an explicit unlock before publishing. One made
	// from a protected environment is protected too.
	Protected bool `yaml:"protected,omitempty"`
	// AutoReconnect is how the 连接 page behaves when the connection drops.
	// 它不进 ConnectParams：跑用例时自动重连会掩盖掉线。
	AutoReconnect bool `yaml:"autoReconnect,omitempty"`
	// FromEnv is the environment this connection was made from, if any:
	// shown as 来自 …, never used to resolve anything.
	FromEnv string        `yaml:"fromEnv,omitempty"`
	Connect ConnectParams `yaml:"connect"`
}

// DisplayName is the connection's name, or its ID when it has none.
func (c Connection) DisplayName() string {
	if c.Name != "" {
		return c.Name
	}
	return c.ID
}

type connectionsFile struct {
	Connections []Connection `yaml:"connections"`
}

// LoadConnections reads dir/connections.yaml. No file is no connections,
// not an error.
func LoadConnections(dir string) ([]Connection, error) {
	path := filepath.Join(dir, ConnectionsFile)
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, errors.New(msgConnectionsRead(path, err))
	}
	var f connectionsFile
	if err := goyaml.Unmarshal(data, &f); err != nil {
		return nil, errors.New(msgConnectionsParse(path, err))
	}
	if err := checkConnections(f.Connections); err != nil {
		return nil, err
	}
	for i := range f.Connections {
		f.Connections[i].Connect.legacyTLS = nil
	}
	return f.Connections, nil
}

// SaveConnections checks conns and writes them to dir/connections.yaml,
// replacing it whole.
func SaveConnections(dir string, conns []Connection) error {
	if err := checkConnections(conns); err != nil {
		return err
	}
	data, err := goyaml.Marshal(connectionsFile{Connections: conns})
	if err != nil {
		return errors.New(msgConnectionsSave(err))
	}
	if err := fsutil.WriteAtomic(filepath.Join(dir, ConnectionsFile), data, 0o644); err != nil {
		return errors.New(msgConnectionsSave(err))
	}
	return nil
}

func checkConnections(conns []Connection) error {
	seen := make(map[string]bool, len(conns))
	for i, c := range conns {
		if c.ID == "" {
			return errors.New(msgConnectionNoID(i + 1))
		}
		if seen[c.ID] {
			return errors.New(msgConnectionDupID(c.ID))
		}
		seen[c.ID] = true
		if c.Connect.legacyTLSConflict() {
			return errors.New(msgConnectionBad(c.DisplayName(), errors.New(msgLegacyTLSConflict(c.DisplayName(), c.Connect.Transport))))
		}
		if err := c.Connect.Validate(true); err != nil {
			return errors.New(msgConnectionBad(c.DisplayName(), err))
		}
	}
	return nil
}

// NewConnectionID is a fresh connection ID that taken says is free.
func NewConnectionID(taken func(string) bool) string {
	for {
		b := make([]byte, 3)
		rand.Read(b)
		if id := "c-" + hex.EncodeToString(b); !taken(id) {
			return id
		}
	}
}

package main

import (
	"bytes"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	goyaml "github.com/goccy/go-yaml"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/creds"
	"github.com/morn/buoy/core/mqttx/testbroker"
)

// writeConfig writes a data directory from fixture, environments written
// the old way — each with its own connect and protected — as one endpoint
// (ep-<id>) and one client (cl-<id>) per environment, and returns the
// environments.yaml path. 样例照旧写在一处好读；落盘的是新格式。
func writeConfig(t *testing.T, dir, fixture string) string {
	t.Helper()
	var f struct {
		config.Config `yaml:",inline"`
		Environments  []struct {
			ID     string            `yaml:"id"`
			Name   string            `yaml:"name"`
			Params map[string]string `yaml:"params"`
			// ClientParams are the environment's client's own params.
			ClientParams map[string]string `yaml:"clientParams"`
			// MoreClients are further clients on the same endpoint, by id,
			// each with its own params.
			MoreClients map[string]map[string]string `yaml:"moreClients"`
			Protected   bool                         `yaml:"protected"`
			Connect     config.ConnectParams         `yaml:"connect"`
		} `yaml:"environments"`
	}
	if err := goyaml.Unmarshal([]byte(fixture), &f); err != nil {
		t.Fatal(err)
	}
	cfg := f.Config
	cfg.Environments = nil
	for _, e := range f.Environments {
		p := e.Connect
		ep := config.Endpoint{ID: "ep-" + e.ID, Name: "ep " + e.ID, Transport: p.Transport, Host: p.Host, Port: p.Port, Path: p.Path, Protected: e.Protected}
		cl := config.Client{ID: "cl-" + e.ID, Name: "cl " + e.ID, Protocol: p.Protocol, ClientID: p.ClientID, Username: p.Username,
			Session: p.Session, Will: p.Will, V5: p.V5, Endpoints: []string{ep.ID}, Params: e.ClientParams}
		cfg.Endpoints = append(cfg.Endpoints, ep)
		cfg.Clients = append(cfg.Clients, cl)
		ids := []string{cl.ID}
		for _, id := range slices.Sorted(maps.Keys(e.MoreClients)) {
			more := cl
			more.ID, more.Name, more.Params = id, id, e.MoreClients[id]
			cfg.Clients = append(cfg.Clients, more)
			ids = append(ids, id)
		}
		cfg.Environments = append(cfg.Environments, config.Environment{ID: e.ID, Name: e.Name, Endpoint: ep.ID, Clients: ids, Params: e.Params})
	}
	if err := config.Save(dir, &cfg); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(dir, config.EnvironmentsFile)
}

// fakeKeychain keeps the test off the login keychain: a fixed master key.
func fakeKeychain(t *testing.T) {
	key := loadMasterKey
	t.Cleanup(func() { loadMasterKey = key })
	loadMasterKey = func(string) (creds.MasterKey, bool, error) { return creds.MasterKey{7}, true, nil }
}

// 密码由 BUOY_PASSWORD_<客户端 id> 给出：CI 上没有主密钥也能跑。
func TestCLIRunUsesClientPassword(t *testing.T) {
	host, port := testbroker.StartWithAuth(t, "alice", "pw", nil)
	dir := t.TempDir()
	cfg := writeConfig(t, dir, fmt.Sprintf(`defaultTimeoutMs: 3000
environments:
  - id: e
    connect: {host: %s, port: %d, protocol: "5", username: alice}
`, host, port))
	t.Setenv("BUOY_PASSWORD_CL_E", "pw")
	var stdout, stderr bytes.Buffer
	if code := run([]string{"check", "--config", cfg}, &stdout, &stderr); code != exitOK {
		t.Fatalf("exit %d\nstdout: %s\nstderr: %s", code, stdout.String(), stderr.String())
	}
}

// --config 现在指的是一个数据目录（接入点、客户端、环境三个文件在一起）：
// 给别的文件名不能悄悄改读同目录的 environments.yaml。
func TestCLIConfigMustBeEnvironmentsFile(t *testing.T) {
	dir := t.TempDir()
	writeConfig(t, dir, "environments: []\n")
	other := writeFile(t, dir, "buoy.yaml", "environments: []\n")
	var stdout, stderr bytes.Buffer
	if code := run([]string{"check", "--config", other}, &stdout, &stderr); code != exitUsageError {
		t.Errorf("exit %d，想要 %d", code, exitUsageError)
	}
	if !strings.Contains(stderr.String(), "environments.yaml") {
		t.Errorf("stderr = %q", stderr.String())
	}
}

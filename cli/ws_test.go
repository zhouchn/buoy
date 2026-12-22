package main

import (
	"bytes"
	"fmt"
	"path/filepath"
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
			ID        string               `yaml:"id"`
			Name      string               `yaml:"name"`
			Params    map[string]string    `yaml:"params"`
			Protected bool                 `yaml:"protected"`
			Connect   config.ConnectParams `yaml:"connect"`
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
			Session: p.Session, Will: p.Will, V5: p.V5, Endpoints: []string{ep.ID}}
		cfg.Endpoints = append(cfg.Endpoints, ep)
		cfg.Clients = append(cfg.Clients, cl)
		cfg.Environments = append(cfg.Environments, config.Environment{ID: e.ID, Name: e.Name, Endpoint: ep.ID, Client: cl.ID, Params: e.Params})
	}
	if err := config.Save(dir, &cfg); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(dir, config.EnvironmentsFile)
}

// fakeKeychain keeps the test off the login keychain: a fixed master key
// and an empty keychain.
func fakeKeychain(t *testing.T) {
	key, kc := loadMasterKey, keychain
	t.Cleanup(func() { loadMasterKey, keychain = key, kc })
	loadMasterKey = func(string) (creds.MasterKey, bool, error) { return creds.MasterKey{7}, true, nil }
	keychain = func() creds.Store { return nil }
}

func TestCLINeedsMigration(t *testing.T) {
	dir := t.TempDir()
	cfg := writeFile(t, dir, "environments.yaml", `environments:
  - id: a
    connect: {host: h, port: 1883, protocol: "5"}
`)
	for _, args := range [][]string{{"check", "--config", cfg}, {"run", writeFile(t, dir, "s.yaml", "name: s\ncases: []\n"), "--config", cfg}} {
		var stdout, stderr bytes.Buffer
		if code := run(args, &stdout, &stderr); code != exitError {
			t.Errorf("%v: exit %d，想要 %d", args[0], code, exitError)
		}
		if !strings.Contains(stderr.String(), "数据目录还是旧格式：用桌面端打开一次，或运行 buoy migrate") {
			t.Errorf("%v: stderr = %q", args[0], stderr.String())
		}
	}
}

func TestCLIMigrate(t *testing.T) {
	dir := t.TempDir()
	fakeKeychain(t)
	cfg := writeFile(t, dir, "environments.yaml", `environments:
  - id: a
    name: A
    connect: {host: h, port: 1883, protocol: "5"}
`)
	var stdout, stderr bytes.Buffer
	if code := run([]string{"migrate", "--config", cfg}, &stdout, &stderr); code != exitOK {
		t.Fatalf("exit %d: %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "1 个接入点") || !strings.Contains(stdout.String(), "1 个客户端") {
		t.Errorf("报告 = %q", stdout.String())
	}
	if _, err := config.LoadDir(dir); err != nil {
		t.Errorf("转换后读不出来: %v", err)
	}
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

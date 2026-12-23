package config

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func refsCfg() *Config {
	return &Config{
		Endpoints: []Endpoint{
			{ID: "ep-us", Name: "美国", Host: "us", Port: 1883, Tags: Tags{"region": "us"}},
			{ID: "ep-us2", Name: "美国二", Host: "us2", Port: 1883, Tags: Tags{"region": "us"}},
			{ID: "ep-x", Name: "无标签", Host: "x", Port: 1883, Protected: true},
		},
		Clients: []Client{
			{ID: "dev-a", Name: "dev-a", Protocol: "5", Endpoints: []string{"ep-us"}},
			{ID: "ops", Name: "ops", Protocol: "5", Endpoints: []string{"ep-us", "ep-us2", "ep-x"}},
		},
		Environments: []Environment{
			{ID: "us-prod", Name: "us-prod", Endpoint: "ep-us2"},
			{ID: "us-dev", Name: "us-dev", Endpoint: "ep-us", Clients: []string{"dev-a"}},
			{ID: "x", Name: "x", Endpoint: "ep-x"},
		},
	}
}

func TestLoadDirRefs(t *testing.T) {
	cfg, err := LoadDir("testdata/ws")
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Endpoints) != 2 || len(cfg.Clients) != 2 || len(cfg.Environments) != 2 {
		t.Fatalf("载入不全: %+v", cfg)
	}
	if !cfg.Protected(cfg.Environments[1]) || cfg.Protected(cfg.Environments[0]) {
		t.Error("受保护应取自接入点")
	}

	for name, c := range map[string]struct {
		edit func(*Config)
		want []string
	}{
		"接入点不存在": {func(c *Config) { c.Environments[0].Endpoint = "ep-zz" }, []string{"us-prod", "ep-zz"}},
		"客户端不允许": {func(c *Config) { c.Environments[0].Clients = []string{"ops", "dev-a"} }, []string{"us-prod", "dev-a", "美国二"}},
		"客户端不存在": {func(c *Config) { c.Environments[0].Clients = []string{"nope"} }, []string{"us-prod", "nope"}},
		"客户端列两次": {func(c *Config) { c.Environments[0].Clients = []string{"ops", "ops"} }, []string{"us-prod", "ops"}},
	} {
		cfg := refsCfg()
		c.edit(cfg)
		dir := t.TempDir()
		err := Save(dir, cfg)
		if err == nil {
			t.Errorf("%s: Save 应拒绝", name)
			continue
		}
		for _, w := range c.want {
			if !strings.Contains(err.Error(), w) {
				t.Errorf("%s: 报错 %q 缺 %q", name, err, w)
			}
		}
	}
}

func TestSaveLoadRoundTrip(t *testing.T) {
	cfg := refsCfg()
	ms := 2500
	cfg.Environments[0].TimeoutMS = &ms
	cfg.Environments[0].Params = map[string]string{"topicPrefix": "us"}
	cfg.MatrixGroupBy = "biz"
	dir := t.TempDir()
	if err := Save(dir, cfg); err != nil {
		t.Fatal(err)
	}
	got, err := LoadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, cfg) {
		t.Errorf("往返后不等:\n%+v\n%+v", got, cfg)
	}
}

// 连接参数还写在环境里的旧文件不会被当成空配置默默读进来：环境没有接入点，
// 载入报错。
func TestLoadDirRejectsOldShape(t *testing.T) {
	dir := t.TempDir()
	old := "environments:\n  - id: e1\n    connect: {host: h, port: 1, protocol: \"5\"}\n"
	if err := os.WriteFile(filepath.Join(dir, ConfigFile), []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadDir(dir); err == nil || !strings.Contains(err.Error(), "没有选接入点") {
		t.Errorf("旧格式应报没有接入点，得到 %v", err)
	}
}

func TestUsersOfEndpoint(t *testing.T) {
	cfg := refsCfg()
	cfg.Environments = append(cfg.Environments, Environment{ID: "us-dev2", Name: "us-dev2", Endpoint: "ep-us"})
	wb := []WorkbenchConn{{ID: "w1", Client: "ops", Endpoint: "ep-us"}, {ID: "w2", Client: "ops", Endpoint: "ep-x"}}
	u := cfg.UsersOfEndpoint("ep-us", wb)
	want := Users{Clients: []string{"dev-a", "ops"}, Envs: []string{"us-dev", "us-dev2"}, Workbench: []string{"ops @ 美国"}}
	if !reflect.DeepEqual(u, want) {
		t.Errorf("got %+v\nwant %+v", u, want)
	}
	if u := cfg.UsersOfEndpoint("ep-none", wb); !u.Empty() {
		t.Errorf("没人用应为空: %+v", u)
	}
}

func TestUsersOfClient(t *testing.T) {
	cfg := refsCfg()
	cfg.Environments[0].Clients = []string{"ops", "dev-a"}
	wb := []WorkbenchConn{{ID: "w1", Client: "dev-a", Endpoint: "ep-us"}}
	u := cfg.UsersOfClient("dev-a", wb)
	want := Users{Envs: []string{"us-prod", "us-dev"}, Workbench: []string{"dev-a @ 美国"}}
	if !reflect.DeepEqual(u, want) {
		t.Errorf("got %+v\nwant %+v", u, want)
	}
}

func TestTagValues(t *testing.T) {
	cfg := refsCfg()
	got := cfg.TagValues("region")
	want := []TagCount{{"us", 2}, {"", 1}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v want %v", got, want)
	}
	if !reflect.DeepEqual(cfg.TagKeys(), []string{"region"}) {
		t.Errorf("TagKeys = %v", cfg.TagKeys())
	}
}

func TestGroupByDefault(t *testing.T) {
	if (&Config{}).GroupBy() != "region" || (&Config{MatrixGroupBy: "biz"}).GroupBy() != "biz" {
		t.Error("GroupBy 不对")
	}
}

// 工作台连接也引用客户端与接入点：去掉允许名单里它在用的接入点同样要拦。
func TestValidateRefsWorkbench(t *testing.T) {
	cfg := refsCfg()
	ok := []WorkbenchConn{{ID: "w1", Client: "ops", Endpoint: "ep-us"}}
	if err := cfg.ValidateRefs(ok); err != nil {
		t.Errorf("合法的工作台连接报错: %v", err)
	}
	bad := []WorkbenchConn{{ID: "w1", Client: "dev-a", Endpoint: "ep-x"}}
	if err := cfg.ValidateRefs(bad); err == nil {
		t.Error("dev-a 不允许 ep-x，应报错")
	}
}

// saveParts saves a config of just endpoints and clients.
func saveParts(dir string, eps []Endpoint, cs []Client) error {
	return Save(dir, &Config{Endpoints: eps, Clients: cs})
}

func loadEndpoints(dir string) ([]Endpoint, error) {
	cfg, err := LoadDir(dir)
	if err != nil {
		return nil, err
	}
	return cfg.Endpoints, nil
}

func loadClients(dir string) ([]Client, error) {
	cfg, err := LoadDir(dir)
	if err != nil {
		return nil, err
	}
	return cfg.Clients, nil
}

// 接入点、客户端、环境存进同一个 buoy.yaml：一次写完，权限 0600（里面有
// 加密后的密码），目录里不会多出别的文件。
func TestSaveWritesOneFile(t *testing.T) {
	dir := t.TempDir()
	if err := Save(dir, refsCfg()); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != ConfigFile {
		t.Fatalf("目录里应只有 %s，得到 %v", ConfigFile, entries)
	}
	info, _ := entries[0].Info()
	if info.Mode().Perm() != 0o600 {
		t.Errorf("权限 %v，想要 0600", info.Mode().Perm())
	}
}

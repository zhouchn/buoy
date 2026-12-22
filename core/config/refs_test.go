package config

import (
	"errors"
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
			{ID: "us-dev", Name: "us-dev", Endpoint: "ep-us", Client: "dev-a"},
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
		"客户端不允许": {func(c *Config) { c.Environments[0].Client = "dev-a" }, []string{"us-prod", "dev-a", "美国二"}},
		"客户端不存在": {func(c *Config) { c.Environments[0].Client = "nope" }, []string{"us-prod", "nope"}},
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

func TestLoadDirNeedsMigration(t *testing.T) {
	dir := t.TempDir()
	old := "environments:\n  - id: e1\n    connect: {host: h, port: 1, protocol: \"5\"}\n"
	if err := os.WriteFile(filepath.Join(dir, EnvironmentsFile), []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadDir(dir); !errors.Is(err, ErrNeedsMigration) {
		t.Errorf("旧格式应 ErrNeedsMigration，得到 %v", err)
	}
	dir2 := t.TempDir()
	os.WriteFile(filepath.Join(dir2, "connections.yaml"), []byte("connections: []\n"), 0o644)
	if _, err := LoadDir(dir2); !errors.Is(err, ErrNeedsMigration) {
		t.Errorf("有 connections.yaml 应 ErrNeedsMigration，得到 %v", err)
	}
}

func TestValidateClientNotAllowed(t *testing.T) {
	cfg := refsCfg()
	sets := []SetRefs{{ID: "fw21", Name: "fw21", ByEnv: map[string]string{"us-prod": "dev-a"}}}
	err := cfg.ValidateRefs(sets, nil)
	if err == nil {
		t.Fatal("应报错")
	}
	for _, w := range []string{"fw21", "us-prod", "dev-a"} {
		if !strings.Contains(err.Error(), w) {
			t.Errorf("报错 %q 缺 %q", err, w)
		}
	}
	// 所有环境那一层：受保护的 x 上不生效，us-prod 上不允许 → 报错；
	// 只跑 us-dev 时合法。
	if err := cfg.ValidateRefs([]SetRefs{{ID: "s", Client: "dev-a"}}, nil); err == nil {
		t.Error("dev-a 在所有环境上，us-prod 不允许，应报错")
	}
	if err := cfg.ValidateRefs([]SetRefs{{ID: "s", Client: "dev-a", Envs: []string{"us-dev"}}}, nil); err != nil {
		t.Errorf("只跑 us-dev 应合法: %v", err)
	}
	if err := cfg.ValidateRefs([]SetRefs{{ID: "s", Client: "ops"}}, nil); err != nil {
		t.Errorf("ops 全允许: %v", err)
	}
}

func TestUsersOfEndpoint(t *testing.T) {
	cfg := refsCfg()
	cfg.Environments = append(cfg.Environments, Environment{ID: "us-dev2", Name: "us-dev2", Endpoint: "ep-us"})
	wb := []WorkbenchConn{{ID: "w1", Client: "ops", Endpoint: "ep-us"}, {ID: "w2", Client: "ops", Endpoint: "ep-x"}}
	u := cfg.UsersOfEndpoint("ep-us", nil, wb)
	want := Users{Clients: []string{"dev-a", "ops"}, Envs: []string{"us-dev", "us-dev2"}, Workbench: []string{"ops @ 美国"}}
	if !reflect.DeepEqual(u, want) {
		t.Errorf("got %+v\nwant %+v", u, want)
	}
	if u := cfg.UsersOfEndpoint("ep-none", nil, wb); !u.Empty() {
		t.Errorf("没人用应为空: %+v", u)
	}
}

func TestUsersOfClient(t *testing.T) {
	cfg := refsCfg()
	sets := []SetRefs{{ID: "s1", Name: "固件", Client: "dev-a", ByEnv: map[string]string{"us-prod": "dev-a"}}}
	u := cfg.UsersOfClient("dev-a", sets, nil)
	want := Users{Envs: []string{"us-dev"}, SetEnvs: [][2]string{{"固件", ""}, {"固件", "us-prod"}}}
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
	if err := cfg.ValidateRefs(nil, ok); err != nil {
		t.Errorf("合法的工作台连接报错: %v", err)
	}
	bad := []WorkbenchConn{{ID: "w1", Client: "dev-a", Endpoint: "ep-x"}}
	if err := cfg.ValidateRefs(nil, bad); err == nil {
		t.Error("dev-a 不允许 ep-x，应报错")
	}
}

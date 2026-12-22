package config

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestWorkbenchRoundTrip(t *testing.T) {
	cfg := refsCfg()
	in := []WorkbenchConn{
		{ID: "w-1", Client: "ops", Endpoint: "ep-us", AutoReconnect: true, ClientID: "buoy-abc",
			Scope:         &WorkbenchScope{Env: "us-dev", Set: "fw21"},
			Subscriptions: []Subscription{{Topic: "devices/+/status"}, {Topic: "devices/#", QoS: 1, Paused: true}}},
		{ID: "w-2", Name: "生产调试", Client: "ops", Endpoint: "ep-x"},
	}
	dir := t.TempDir()
	if err := SaveWorkbench(dir, cfg, in); err != nil {
		t.Fatal(err)
	}
	out, err := LoadWorkbench(dir, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(in, out) {
		t.Errorf("往返后不等:\n%+v\n%+v", in, out)
	}
	if got, err := LoadWorkbench(t.TempDir(), cfg); err != nil || got != nil {
		t.Errorf("没有文件应得 nil, nil: %v %v", got, err)
	}
}

func TestWorkbenchRefs(t *testing.T) {
	cfg := refsCfg()
	for name, c := range map[string]struct {
		w    WorkbenchConn
		want string
	}{
		"不允许":    {WorkbenchConn{ID: "w", Client: "dev-a", Endpoint: "ep-x"}, "dev-a"},
		"客户端不存在": {WorkbenchConn{ID: "w", Client: "nope", Endpoint: "ep-us"}, "nope"},
		"接入点不存在": {WorkbenchConn{ID: "w", Client: "ops", Endpoint: "ep-zz"}, "ep-zz"},
		"没有 id":  {WorkbenchConn{Client: "ops", Endpoint: "ep-us"}, "id"},
	} {
		err := SaveWorkbench(t.TempDir(), cfg, []WorkbenchConn{c.w})
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: 想要提到 %s，得到 %v", name, c.want, err)
		}
	}
	if err := SaveWorkbench(t.TempDir(), cfg, []WorkbenchConn{{ID: "w", Client: "ops", Endpoint: "ep-us"}, {ID: "w", Client: "ops", Endpoint: "ep-us"}}); err == nil {
		t.Error("重复 id 应报错")
	}
}

func TestWorkbenchTitle(t *testing.T) {
	cfg := refsCfg()
	if got := (WorkbenchConn{Client: "ops", Endpoint: "ep-us"}).Title(cfg); got != "ops @ 美国" {
		t.Errorf("Title = %q", got)
	}
	if got := (WorkbenchConn{Name: "甲", Client: "ops", Endpoint: "ep-us"}).Title(cfg); got != "甲" {
		t.Errorf("Title = %q", got)
	}
}

func TestWorkbenchSubscriptions(t *testing.T) {
	cfg := refsCfg()
	for name, subs := range map[string]string{
		"坏主题":   "[{topic: \"a/#/b\"}]",
		"空主题":   "[{topic: \"\"}]",
		"QoS 3": "[{topic: a, qos: 3}]",
		"重复":    "[{topic: a}, {topic: a, paused: true}]",
	} {
		dir := t.TempDir()
		y := "connections:\n  - id: w-1\n    name: 甲\n    client: ops\n    endpoint: ep-us\n    subscriptions: " + subs + "\n"
		if err := os.WriteFile(filepath.Join(dir, WorkbenchFile), []byte(y), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadWorkbench(dir, cfg); err == nil || !strings.Contains(err.Error(), "甲") {
			t.Errorf("%s: 想要点名连接的报错，得到 %v", name, err)
		}
	}
}

func TestNewWorkbenchID(t *testing.T) {
	if id := NewWorkbenchID(func(string) bool { return false }); !strings.HasPrefix(id, "w-") || len(id) != 8 {
		t.Errorf("id = %q", id)
	}
}

// 客户端留空是匿名连接，和环境的默认客户端留空一样（不用先造一个空客户端）。
func TestWorkbenchAnonymous(t *testing.T) {
	cfg := refsCfg()
	ws := []WorkbenchConn{{ID: "w1", Endpoint: "ep-us"}}
	if err := cfg.ValidateRefs(nil, ws); err != nil {
		t.Errorf("匿名工作台连接报错: %v", err)
	}
	if got := ws[0].Title(cfg); got != "匿名 @ 美国" {
		t.Errorf("Title = %q", got)
	}
	ws[0].Endpoint = "nope"
	if err := cfg.ValidateRefs(nil, ws); err == nil {
		t.Error("接入点不存在应报错")
	}
}

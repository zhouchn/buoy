package paramset

import (
	"reflect"
	"testing"

	"github.com/morn/buoy/core/config"
)

// idCfg: us（不受保护）与 prod（受保护）两个环境，各有默认客户端。
func idCfg() *config.Config {
	return &config.Config{
		Endpoints: []config.Endpoint{
			{ID: "ep-us", Host: "us", Port: 1883},
			{ID: "ep-prod", Host: "prod", Port: 8883, Protected: true},
		},
		Clients: []config.Client{
			{ID: "env-us", Protocol: "5", Endpoints: []string{"ep-us"}},
			{ID: "env-prod", Protocol: "5", Endpoints: []string{"ep-prod"}},
			{ID: "qa", Protocol: "5", ClientID: "{{params.sn}}-buoy", Username: "{{params.account}}",
				Will: &config.WillParams{Topic: "d/{{params.region}}"}, Endpoints: []string{"ep-us", "ep-prod"}},
			{ID: "named", Protocol: "5", Endpoints: []string{"ep-prod"}},
		},
		Environments: []config.Environment{
			{ID: "us", Endpoint: "ep-us", Client: "env-us"},
			{ID: "prod", Endpoint: "ep-prod", Client: "env-prod"},
		},
	}
}

func TestIdentifyLayers(t *testing.T) {
	cfg := idCfg()
	us := cfg.Environments[0]
	for _, tc := range []struct {
		name string
		set  Set
		want Pick
	}{
		{"环境默认", Set{ID: "s"}, Pick{"env-us", FromEnv}},
		{"所有环境盖环境", Set{ID: "s", Client: "qa"}, Pick{"qa", FromSet}},
		{"按环境盖所有环境", Set{ID: "s", Client: "qa", ClientsByEnv: map[string]string{"us": "env-us"}}, Pick{"env-us", FromSetEnv}},
	} {
		if got := Identify(cfg, us, tc.set); got != tc.want {
			t.Errorf("%s: got %+v want %+v", tc.name, got, tc.want)
		}
	}
	bare := config.Environment{ID: "bare", Endpoint: "ep-us"}
	if got := Identify(cfg, bare, Set{}); got != (Pick{"", FromNone}) {
		t.Errorf("什么都没给: %+v", got)
	}
}

func TestIdentifyProtectedSkipsShared(t *testing.T) {
	cfg := idCfg()
	prod := cfg.Environments[1]
	if got := Identify(cfg, prod, Set{ID: "s", Client: "qa"}); got != (Pick{"env-prod", FromEnv}) {
		t.Errorf("受保护环境不吃所有环境层: %+v", got)
	}
	if got := Identify(cfg, prod, Set{ID: "s", ClientsByEnv: map[string]string{"prod": "named"}}); got != (Pick{"named", FromSetEnv}) {
		t.Errorf("按环境点名可以: %+v", got)
	}
}

func TestWithClient(t *testing.T) {
	s := Set{ID: "s"}
	s = s.WithClient("", "qa")
	s = s.WithClient("us", "env-us")
	if s.Client != "qa" || s.ClientsByEnv["us"] != "env-us" {
		t.Fatalf("设置后 %+v", s)
	}
	orig := s
	s = s.WithClient("us", "")
	if s.ClientsByEnv != nil {
		t.Errorf("清空后应删掉 map: %+v", s.ClientsByEnv)
	}
	if orig.ClientsByEnv["us"] != "env-us" {
		t.Error("WithClient 改了原值")
	}
	if s = s.WithClient("", ""); s.Client != "" {
		t.Errorf("清所有环境层: %+v", s)
	}
}

func TestClientsByEnvDoesNotChangeApplies(t *testing.T) {
	s := Set{ID: "s", Environments: map[string]map[string]string{"us": {}}, ClientsByEnv: map[string]string{"eu": "x"}}
	if s.Applies("eu") {
		t.Error("按环境选客户端不该改变适用范围")
	}
}

func TestCopyAndWithoutEnvCarryClients(t *testing.T) {
	s := Set{ID: "s", Client: "qa", ClientsByEnv: map[string]string{"us": "a", "eu": "b"}}
	cp := s.clone()
	cp.ClientsByEnv["us"] = "changed"
	if s.ClientsByEnv["us"] != "a" {
		t.Error("clone 共用了 map")
	}
	got := s.WithoutEnv("us")
	if !reflect.DeepEqual(got.ClientsByEnv, map[string]string{"eu": "b"}) || got.Client != "qa" {
		t.Errorf("WithoutEnv = %+v", got)
	}
}

func TestSetRefs(t *testing.T) {
	s := Set{ID: "s", Name: "固件", Client: "qa", ClientsByEnv: map[string]string{"us": "a"},
		Environments: map[string]map[string]string{"us": {}}}
	want := config.SetRefs{ID: "s", Name: "固件", Envs: []string{"us"}, Client: "qa", ByEnv: map[string]string{"us": "a"}}
	if got := s.Refs(); !reflect.DeepEqual(got, want) {
		t.Errorf("Refs = %+v", got)
	}
	if got := (Set{ID: "x"}).Refs(); got.Envs != nil {
		t.Errorf("没列环境 = 全部，Envs 应为 nil: %+v", got)
	}
}

func TestIdentityTemplateRefsAreNeeds(t *testing.T) {
	cfg := idCfg()
	n := Needs(cfg, cfg.Environments, nil, Set{ID: "s", Client: "qa"})
	for _, k := range []string{"sn", "account", "region"} {
		if !n[k].Connects["us"] {
			t.Errorf("%s 应算 us 的连接需要: %+v", k, n[k])
		}
	}
	if n["sn"].Connects["prod"] {
		t.Error("prod 受保护，不吃所有环境层的 qa")
	}
}

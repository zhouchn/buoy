package config

import (
	"testing"
)

func TestSaveRefusesInvalid(t *testing.T) {
	cfg := refsCfg()
	cfg.Endpoints[0].Port = 0
	if err := Save(t.TempDir(), cfg); err == nil {
		t.Fatal("bad port must not be saved")
	}
}

// 名字是人认环境的唯一依据：不能空、不能和别的环境重名；改名时和自己
// 原来的名字一样不算重。
func TestCheckEnvName(t *testing.T) {
	cfg := &Config{Environments: []Environment{{ID: "e1a2b3", Name: "预发"}, {ID: "pre"}}}
	for _, tc := range []struct {
		name, except string
		ok           bool
	}{
		{"线上", "", true},
		{"", "", false},
		{"  ", "", false},
		{"预发", "", false},
		{"pre", "", false},
		{"预发", "e1a2b3", true},
	} {
		if got := cfg.CheckEnvName(tc.name, tc.except) == nil; got != tc.ok {
			t.Errorf("CheckEnvName(%q, %q) ok=%v, want %v", tc.name, tc.except, got, tc.ok)
		}
	}
}

func TestCloneDoesNotShareEnvironments(t *testing.T) {
	cfg := refsCfg()
	cp := cfg.Clone()
	cp.Environments[0].ID, cp.Endpoints[0].ID, cp.Clients[0].ID = "x", "x", "x"
	if cfg.Environments[0].ID == "x" || cfg.Endpoints[0].ID == "x" || cfg.Clients[0].ID == "x" {
		t.Fatal("clone shares a slice")
	}
}

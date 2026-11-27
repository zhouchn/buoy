package config

import (
	"reflect"
	"testing"
)

func TestSaveRoundTrip(t *testing.T) {
	dir := t.TempDir()
	ms := 2500
	cfg := &Config{
		DefaultTimeoutMS: 5000,
		Environments: []Environment{
			{ID: "us", Labels: map[string]string{"region": "us"}, Params: map[string]string{"topicPrefix": "us"},
				Connect:   ConnectParams{Host: "b.us", Port: 8883, Transport: "mqtts", Protocol: "5", ClientID: "{{params.sn}}-buoy"},
				Protected: true, TimeoutMS: &ms},
			{ID: "eu", Connect: ConnectParams{Host: "b.eu", Port: 1883, Protocol: "3.1.1"}},
		},
	}
	if err := Save(dir, cfg); err != nil {
		t.Fatal(err)
	}
	got, err := LoadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, cfg) {
		t.Errorf("round trip:\n got %+v\nwant %+v", got, cfg)
	}
}

func TestSaveRefusesInvalid(t *testing.T) {
	cfg := &Config{Environments: []Environment{{ID: "a", Connect: ConnectParams{Protocol: "4"}}}}
	if err := Save(t.TempDir(), cfg); err == nil {
		t.Fatal("bad protocol must not be saved")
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
	cfg := &Config{Environments: []Environment{{ID: "us"}}}
	cp := cfg.Clone()
	cp.Environments[0].ID = "x"
	if cfg.Environments[0].ID != "us" {
		t.Fatal("clone shares the slice")
	}
}

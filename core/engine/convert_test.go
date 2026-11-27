package engine

import (
	"strings"
	"testing"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/creds"
	"github.com/morn/buoy/core/paramset"
)

// fakePasswords is a PasswordStore that records how each key was written.
type fakePasswords struct {
	pw           map[string]string
	keychainOnly map[string]bool
}

func newFakePasswords(init map[string]string) *fakePasswords {
	if init == nil {
		init = map[string]string{}
	}
	return &fakePasswords{pw: init, keychainOnly: map[string]bool{}}
}

func (f *fakePasswords) Get(key string) (string, error) {
	if v, ok := f.pw[key]; ok {
		return v, nil
	}
	return "", creds.ErrMiss
}

func (f *fakePasswords) Set(key, pw string, keychainOnly bool) error {
	f.pw[key], f.keychainOnly[key] = pw, keychainOnly
	return nil
}

func templEnv(protected bool) config.Environment {
	return config.Environment{ID: "us-stg", Name: "美国预发", Protected: protected,
		Connect: config.ConnectParams{Host: "b", Port: 1883, Protocol: "5",
			ClientID: "{{params.sn}}-buoy", Username: "tester",
			Will: &config.WillParams{Topic: "lwt", Payload: "{{params.sn}}"}}}
}

func TestConnectionFromEnvRendersIdentityAndWill(t *testing.T) {
	set := paramset.Set{ID: "fw21", Name: "固件 2.1", Params: map[string]string{"sn": "SN1"}}
	pw := newFakePasswords(map[string]string{"env/us-stg": "secret"})
	c, blocked, err := ConnectionFromEnv(templEnv(false), set, nil, "c-1", pw, "buoy")
	if err != nil || blocked != "" {
		t.Fatalf("err %v blocked %q", err, blocked)
	}
	if c.ID != "c-1" || c.Connect.ClientID != "SN1-buoy" || c.Connect.Will.Payload != "SN1" || c.FromEnv != "us-stg" || c.Name != "美国预发 · 固件 2.1" {
		t.Errorf("连接 = %+v", c)
	}
	if err := c.Connect.Validate(true); err != nil {
		t.Errorf("新连接应全是具体值: %v", err)
	}
	if pw.pw["conn/c-1"] != "secret" || pw.keychainOnly["conn/c-1"] {
		t.Errorf("密码 = %q keychainOnly %v", pw.pw["conn/c-1"], pw.keychainOnly["conn/c-1"])
	}
}

func TestConnectionFromEnvMissingParamBlocks(t *testing.T) {
	pw := newFakePasswords(map[string]string{"env/us-stg": "secret"})
	_, blocked, err := ConnectionFromEnv(templEnv(false), paramset.Set{ID: "s"}, nil, "c-1", pw, "buoy")
	if err != nil || !strings.Contains(blocked, "sn") {
		t.Errorf("想要说明缺 sn 的阻塞，得到 %q %v", blocked, err)
	}
	if _, ok := pw.pw["conn/c-1"]; ok {
		t.Error("阻塞时不该写密码")
	}
}

func TestConnectionFromProtectedEnvKeychainOnly(t *testing.T) {
	set := paramset.Set{ID: "s", Params: map[string]string{"sn": "SN1"}}
	pw := newFakePasswords(map[string]string{"env/us-stg": "secret"})
	c, _, err := ConnectionFromEnv(templEnv(true), set, nil, "c-1", pw, "buoy")
	if err != nil {
		t.Fatal(err)
	}
	if !c.Protected || !pw.keychainOnly["conn/c-1"] {
		t.Errorf("受保护环境建的连接: protected %v keychainOnly %v", c.Protected, pw.keychainOnly["conn/c-1"])
	}
}

func TestConnectionFromEnvAutoClientID(t *testing.T) {
	e := config.Environment{ID: "e", Connect: config.ConnectParams{Host: "b", Port: 1, Protocol: "5"}}
	c, _, err := ConnectionFromEnv(e, paramset.Set{ID: "s"}, nil, "c-1", newFakePasswords(nil), "buoy")
	if err != nil || !strings.HasPrefix(c.Connect.ClientID, "buoy") {
		t.Errorf("clientId = %q err %v", c.Connect.ClientID, err)
	}
}

func TestEnvFromConnectionAppliesRewrites(t *testing.T) {
	conn := config.Connection{ID: "c-1", Connect: config.ConnectParams{Host: "b", Port: 1, Protocol: "5", ClientID: "SN1-buoy", Username: "u"}}
	pw := newFakePasswords(map[string]string{"conn/c-1": "secret"})
	e, err := EnvFromConnection(conn, "新环境", "us", "staging", []Rewrite{{Field: "clientId", Template: "{{params.sn}}-buoy"}},
		func(string) bool { return false }, true, pw)
	if err != nil {
		t.Fatal(err)
	}
	if e.Connect.ClientID != "{{params.sn}}-buoy" || e.Name != "新环境" || e.Labels["region"] != "us" || e.Labels["env"] != "staging" || !e.Protected {
		t.Errorf("环境 = %+v", e)
	}
	key := paramset.EnvPasswordKey(e.ID)
	if pw.pw[key] != "secret" || !pw.keychainOnly[key] {
		t.Errorf("密码复制到 %s = %q keychainOnly %v", key, pw.pw[key], pw.keychainOnly[key])
	}
}

func TestEnvFromConnectionRejectsBadRewrite(t *testing.T) {
	conn := config.Connection{ID: "c-1", Connect: config.ConnectParams{Host: "b", Port: 1, Protocol: "5"}}
	_, err := EnvFromConnection(conn, "x", "", "", []Rewrite{{Field: "host", Template: "{{params.h}}"}},
		func(string) bool { return false }, false, newFakePasswords(nil))
	if err == nil || !strings.Contains(err.Error(), "host") {
		t.Errorf("改写 host 应报错，得到 %v", err)
	}
}

// 受保护的连接存成不受保护的环境：密码仍只进钥匙串（review #5）。
func TestEnvFromProtectedConnectionKeychainOnly(t *testing.T) {
	conn := config.Connection{ID: "c-1", Protected: true, Connect: config.ConnectParams{Host: "b", Port: 1, Protocol: "5", Username: "u"}}
	pw := newFakePasswords(map[string]string{"conn/c-1": "prod"})
	e, err := EnvFromConnection(conn, "x", "", "", nil, func(string) bool { return false }, false, pw)
	if err != nil {
		t.Fatal(err)
	}
	if !pw.keychainOnly[paramset.EnvPasswordKey(e.ID)] {
		t.Error("受保护连接的密码被允许写进文件")
	}
}

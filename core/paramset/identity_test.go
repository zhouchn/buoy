package paramset

import (
	"testing"

	"github.com/morn/buoy/core/config"
)

func envWith(id string, protected bool, clientID, username string) config.Environment {
	return config.Environment{ID: id, Protected: protected,
		Connect: config.ConnectParams{ClientID: clientID, Username: username}}
}

// 三层从低到高：环境、参数集所有环境、参数集按环境；每个字段各自取最高的那层。
func TestIdentifyLayers(t *testing.T) {
	e := envWith("us", false, "env-cid", "env-user")
	cases := []struct {
		name string
		set  Set
		want Who
	}{
		{"只有环境", Set{ID: "s"},
			Who{ClientID: "env-cid", ClientIDFrom: FromEnv, Username: "env-user", UsernameFrom: FromEnv, PasswordKey: "env/us"}},
		{"所有环境盖环境", Set{ID: "s", Connect: Identity{Username: "qa"}},
			Who{ClientID: "env-cid", ClientIDFrom: FromEnv, Username: "qa", UsernameFrom: FromSet, PasswordKey: "set/s"}},
		{"按环境盖所有环境", Set{ID: "s", Connect: Identity{Username: "qa"},
			ConnectByEnv: map[string]Identity{"us": {ClientID: "{{params.sn}}-buoy", Username: "dev-us"}}},
			Who{ClientID: "{{params.sn}}-buoy", ClientIDFrom: FromSetEnv, Username: "dev-us", UsernameFrom: FromSetEnv, PasswordKey: "set/s/us"}},
	}
	for _, c := range cases {
		if got := Identify(e, c.set); got != c.want {
			t.Errorf("%s: got %+v, want %+v", c.name, got, c.want)
		}
	}
}

// 三层都没给用户名：匿名，没有密码可找。
func TestIdentifyAnonymous(t *testing.T) {
	got := Identify(envWith("us", false, "", ""), Set{ID: "s"})
	if got.Username != "" || got.UsernameFrom != FromNone || got.PasswordKey != "" || got.ClientIDFrom != FromNone {
		t.Errorf("got %+v", got)
	}
}

// 受保护环境不吃「所有环境」那一层：生产身份必须点名给。
func TestIdentifyProtectedSkipsAllEnvLayer(t *testing.T) {
	prod := envWith("prod", true, "", "prod-user")
	got := Identify(prod, Set{ID: "s", Connect: Identity{Username: "qa", ClientID: "qa-cid"}})
	if got.Username != "prod-user" || got.PasswordKey != "env/prod" || got.ClientIDFrom != FromNone {
		t.Errorf("got %+v", got)
	}
	got = Identify(prod, Set{ID: "s", ConnectByEnv: map[string]Identity{"prod": {Username: "named"}}})
	if got.Username != "named" || got.PasswordKey != "set/s/prod" {
		t.Errorf("按环境点名给的应生效, got %+v", got)
	}
}

// 身份模板里读的参数也算有人用到：只在参数集身份里出现的 sn 不该标成没用到。
func TestIdentityTemplateRefsAreNeeds(t *testing.T) {
	envs := []config.Environment{envWith("us", false, "", "")}
	s := Set{ID: "s", Params: map[string]string{"sn": "X"},
		ConnectByEnv: map[string]Identity{"us": {ClientID: "{{params.sn}}-buoy"}}}
	n := Needs(envs, nil, s)
	if !n["sn"].Connects["us"] {
		t.Fatalf("sn 应是 us 的连接需要的参数, got %+v", n["sn"])
	}
	if u := UnusedKeys(s, n); len(u) != 0 {
		t.Errorf("unused = %v", u)
	}
}

// 身份不影响「在哪些环境上跑」：只在 connect_by_env 里出现的环境不会因此适用。
func TestConnectByEnvDoesNotChangeApplies(t *testing.T) {
	s := Set{ID: "s", Environments: map[string]map[string]string{"us": {}},
		ConnectByEnv: map[string]Identity{"eu": {Username: "x"}}}
	if s.Applies("eu") {
		t.Error("connect_by_env 不该让 eu 适用")
	}
}

func TestCopyAndWithoutEnvCarryIdentity(t *testing.T) {
	s := Set{ID: "s", Connect: Identity{Username: "qa"},
		ConnectByEnv: map[string]Identity{"us": {Username: "u"}, "eu": {Username: "e"}}}
	cp := s.Copy("t")
	cp.ConnectByEnv["us"] = Identity{Username: "changed"}
	if cp.Connect.Username != "qa" || s.ConnectByEnv["us"].Username != "u" {
		t.Fatalf("复制应带上身份且互不影响: %+v / %+v", cp, s)
	}
	// 适用全部环境的参数集删掉一个环境：它在那个环境的身份一起删。
	got := s.WithoutEnv("us")
	if _, ok := got.ConnectByEnv["us"]; ok || got.ConnectByEnv["eu"].Username != "e" {
		t.Errorf("WithoutEnv = %+v", got.ConnectByEnv)
	}
}

func TestWithIdentity(t *testing.T) {
	s := Set{ID: "s"}
	s = s.WithIdentity(UsernameField, "", "qa")
	s = s.WithIdentity(ClientIDField, "us", "{{params.sn}}")
	if s.Connect.Username != "qa" || s.ConnectByEnv["us"].ClientID != "{{params.sn}}" {
		t.Fatalf("got %+v", s)
	}
	// 清空就是不给：按环境那一格空了整块删掉，不留 {}。
	s = s.WithIdentity(ClientIDField, "us", "")
	if s.ConnectByEnv != nil {
		t.Errorf("空了应删掉, got %+v", s.ConnectByEnv)
	}
	if got := s.IdentityValue(UsernameField, ""); got != "qa" {
		t.Errorf("IdentityValue = %q", got)
	}
}

func TestConnPasswordKey(t *testing.T) {
	if got := ConnPasswordKey("c-1"); got != "conn/c-1" {
		t.Errorf("ConnPasswordKey = %q", got)
	}
}

package engine

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/creds"
	"github.com/morn/buoy/core/mqttx/testbroker"
	"github.com/morn/buoy/core/paramset"
	"github.com/morn/buoy/core/suite"
)

func waitOnlyCase() suite.Case {
	return suite.Case{ID: "c", Steps: []suite.Step{{Name: "s",
		Wait: suite.Wait{Mode: "subscribe", Topic: "x", TimeoutMS: intPtr(50)}}}}
}

func passwordsWith(t *testing.T, kv map[string]string) creds.Passwords {
	t.Helper()
	p := creds.Passwords{File: filepath.Join(t.TempDir(), "credentials.yaml")}
	for k, v := range kv {
		if err := p.Set(k, v, false); err != nil {
			t.Fatal(err)
		}
	}
	return p
}

// 参数集按环境给的用户名，配上那一层存的密码连上去。
func TestRunCaseIdentityFromSetEnvLayer(t *testing.T) {
	host, port := testbroker.StartWithAuth(t, "dev-us", "pw", nil)
	runner := &Runner{Cfg: &config.Config{DefaultTimeoutMS: 300}, Creds: noopCreds{},
		Passwords: passwordsWith(t, map[string]string{"set/s/e": "pw", "env/e": "wrong"})}
	env := config.Environment{ID: "e", Connect: config.ConnectParams{Host: host, Port: port, Protocol: "5", Username: "shared"}}
	set := paramset.Set{ID: "s", ConnectByEnv: map[string]paramset.Identity{"e": {Username: "dev-us"}}}
	cr := runner.runCase(context.Background(), env, waitOnlyCase(), set, nil)
	if !cr.Connection.Connected {
		t.Fatalf("应当用 dev-us 和它那一层的密码连上: %+v", cr.Connection)
	}
}

// 有用户名、那一层没有密码：阻塞，不拨号，原因写明是哪个参数集、哪个环境。
func TestRunCaseMissingPasswordBlocks(t *testing.T) {
	host, port := testbroker.Start(t)
	runner := &Runner{Cfg: &config.Config{DefaultTimeoutMS: 300}, Creds: noopCreds{},
		Passwords: passwordsWith(t, nil)}
	env := config.Environment{ID: "e", Name: "美西", Connect: config.ConnectParams{Host: host, Port: port, Protocol: "5"}}
	set := paramset.Set{ID: "s", Name: "固件 2.1", ConnectByEnv: map[string]paramset.Identity{"e": {Username: "dev-us"}}}
	cr := runner.runCase(context.Background(), env, waitOnlyCase(), set, nil)
	if cr.Status != Blocked || cr.Connection.Dialed {
		t.Fatalf("status=%s dialed=%v, want blocked & not dialed", cr.Status, cr.Connection.Dialed)
	}
	if !strings.Contains(cr.Note, "固件 2.1") || !strings.Contains(cr.Note, "美西") || !strings.Contains(cr.Note, "密码") {
		t.Errorf("原因应写明参数集、环境和密码: %q", cr.Note)
	}
}

// 用户名模板读参数；读的参数没有值就阻塞。
func TestRunCaseUsernameTemplate(t *testing.T) {
	host, port := testbroker.StartWithAuth(t, "SN1-user", "pw", nil)
	runner := &Runner{Cfg: &config.Config{DefaultTimeoutMS: 300}, Creds: noopCreds{},
		Passwords: passwordsWith(t, map[string]string{"set/s": "pw"})}
	env := config.Environment{ID: "e", Connect: config.ConnectParams{Host: host, Port: port, Protocol: "5"}}
	set := paramset.Set{ID: "s", Params: map[string]string{"sn": "SN1"}, Connect: paramset.Identity{Username: "{{params.sn}}-user"}}
	if cr := runner.runCase(context.Background(), env, waitOnlyCase(), set, nil); !cr.Connection.Connected {
		t.Fatalf("应当用 SN1-user 连上: %+v", cr.Connection)
	}
	set.Params = nil
	if cr := runner.runCase(context.Background(), env, waitOnlyCase(), set, nil); cr.Status != Blocked {
		t.Errorf("sn 没给时应阻塞, got %s", cr.Status)
	}
}

// 健康检查没有参数集：用环境自己的用户名和 env/<id> 的密码。
func TestCheckUsesEnvIdentity(t *testing.T) {
	host, port := testbroker.StartWithAuth(t, "ops", "pw", nil)
	cfg := &config.Config{DefaultTimeoutMS: 300, Environments: []config.Environment{{ID: "e",
		Connect: config.ConnectParams{Host: host, Port: port, Protocol: "5", Username: "ops"}}}}
	runner := &Runner{Cfg: cfg, Creds: noopCreds{}, Passwords: passwordsWith(t, map[string]string{"env/e": "pw"})}
	res := runner.Check(context.Background(), nil)
	if len(res) != 1 || res[0].Status != Pass {
		t.Fatalf("应用环境的身份连上: %+v", res)
	}
}

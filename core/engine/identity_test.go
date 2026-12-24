package engine

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/creds"
	"github.com/morn/buoy/core/mqttx/testbroker"
	"github.com/morn/buoy/core/suite"
)

func waitOnlyCase() suite.Case {
	return suite.Case{ID: "c", Steps: []suite.Step{{Name: "s",
		Wait: suite.Wait{Mode: "subscribe", Topic: "x", TimeoutMS: intPtr(50)}}}}
}

// 环境的第二个客户端用它自己的用户名和密码连上去，不借第一个的。
func TestRunCaseSecondClientOwnPassword(t *testing.T) {
	host, port := testbroker.StartWithAuth(t, "dev-us", "pw", nil)
	cfg := &config.Config{DefaultTimeoutMS: 300}
	env := add(cfg, tenv{ID: "e", Connect: config.ConnectParams{Host: host, Port: port, Protocol: "5", Username: "shared"}})
	cfg.Clients = append(cfg.Clients, config.Client{ID: "dev-us", Protocol: "5", Username: "dev-us", Endpoints: []string{env.Endpoint}})
	runner := &Runner{Cfg: cfg, Passwords: memPasswords{"dev-us": "pw", "cl-e": "wrong"}}
	cr := runner.runCase(context.Background(), env, waitOnlyCase(), "dev-us", nil)
	if !cr.Connection.Connected {
		t.Fatalf("应当用 dev-us 和它的密码连上: %+v", cr.Connection)
	}
}

// 客户端有用户名、没有密码：阻塞，不拨号，原因写明是哪个客户端。
func TestRunCaseMissingPasswordBlocks(t *testing.T) {
	host, port := testbroker.Start(t)
	cfg := &config.Config{DefaultTimeoutMS: 300}
	env := add(cfg, tenv{ID: "e", Name: "美西", Connect: config.ConnectParams{Host: host, Port: port, Protocol: "5", Username: "dev-us"}})
	runner := &Runner{Cfg: cfg, Passwords: memPasswords{}}
	cr := runner.runCase(context.Background(), env, waitOnlyCase(), env.Clients[0], nil)
	if cr.Status != Blocked || cr.Connection.Dialed {
		t.Fatalf("status=%s dialed=%v, want blocked & not dialed", cr.Status, cr.Connection.Dialed)
	}
	if !strings.Contains(cr.Note, "cl-e") || !strings.Contains(cr.Note, "密码") {
		t.Errorf("原因应写明客户端和密码: %q", cr.Note)
	}
}

type undecryptable struct{}

func (undecryptable) Get(config.Client) (string, error) {
	return "", errors.Join(errors.New("x"), creds.ErrUndecryptable)
}

func TestRunCaseUndecryptablePassword(t *testing.T) {
	host, port := testbroker.Start(t)
	cfg := &config.Config{DefaultTimeoutMS: 300}
	env := add(cfg, tenv{ID: "e", Connect: config.ConnectParams{Host: host, Port: port, Protocol: "5", Username: "u"}})
	runner := &Runner{Cfg: cfg, Passwords: undecryptable{}}
	cr := runner.runCase(context.Background(), env, waitOnlyCase(), env.Clients[0], nil)
	if cr.Status != Blocked || cr.Connection.Dialed || !strings.Contains(cr.Note, "重新输入") {
		t.Fatalf("status=%s dialed=%v note=%q", cr.Status, cr.Connection.Dialed, cr.Note)
	}
}

// 参数集选的客户端不允许这个环境的接入点：阻塞，不拨号。
func TestRunCaseClientNotAllowed(t *testing.T) {
	host, port := testbroker.Start(t)
	cfg := &config.Config{DefaultTimeoutMS: 300}
	env := add(cfg, tenv{ID: "e", Connect: config.ConnectParams{Host: host, Port: port, Protocol: "5"}})
	other := add(cfg, tenv{ID: "o", Connect: config.ConnectParams{Host: host, Port: port, Protocol: "5"}})
	_ = other
	runner := &Runner{Cfg: cfg}
	cr := runner.runCase(context.Background(), env, waitOnlyCase(), "cl-o", nil)
	if cr.Status != Blocked || cr.Connection.Dialed || !strings.Contains(cr.Note, "cl-o") {
		t.Fatalf("status=%s dialed=%v note=%q", cr.Status, cr.Connection.Dialed, cr.Note)
	}
}

// 巡检用环境的第一个客户端和它的密码。
func TestCheckUsesEnvIdentity(t *testing.T) {
	host, port := testbroker.StartWithAuth(t, "ops", "pw", nil)
	cfg := tcfg(config.Config{DefaultTimeoutMS: 300}, tenv{ID: "e",
		Connect: config.ConnectParams{Host: host, Port: port, Protocol: "5", Username: "ops"}})
	runner := &Runner{Cfg: cfg, Passwords: memPasswords{"cl-e": "pw"}}
	res := runner.Check(context.Background(), nil)
	if len(res) != 1 || res[0].Status != Pass {
		t.Fatalf("应用环境的身份连上: %+v", res)
	}
}

// 巡检和运行用同一句话说密码的问题：写明是哪个客户端、该做什么。
func TestCheckSaysPasswordFaultLikeRun(t *testing.T) {
	host, port := testbroker.Start(t)
	cfg := &config.Config{DefaultTimeoutMS: 300}
	env := add(cfg, tenv{ID: "e", Connect: config.ConnectParams{Host: host, Port: port, Protocol: "5", Username: "u"}})
	for name, pw := range map[string]PasswordSource{"没设": memPasswords{}, "解不开": undecryptable{}} {
		r := &Runner{Cfg: cfg, Passwords: pw}
		want := r.runCase(context.Background(), env, waitOnlyCase(), env.Clients[0], nil).Note
		res := r.Check(context.Background(), []string{"e"})
		if want == "" || len(res) != 1 || res[0].Error != want || res[0].Dialed {
			t.Errorf("%s: 巡检 %+v，运行说 %q", name, res, want)
		}
	}
}

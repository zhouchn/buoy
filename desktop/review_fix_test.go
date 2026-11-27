package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/engine"
	"github.com/morn/buoy/core/message"
)

// review I1：connections.yaml 坏着时打的草稿，修好文件按 ⌘R 之后还在。
func TestReloadRetryKeepsDrafts(t *testing.T) {
	a, tt := connLibApp(t)
	path := filepath.Join(a.lib.Dir, config.ConnectionsFile)
	tt.Frame()
	if err := os.WriteFile(path, []byte("connections: [\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("BUOY_DATA_DIR", a.lib.Dir)
	a.mock.conn.loadedDir = "" // 让下一帧按坏文件读
	tt.Frame()
	if a.mock.conn.loadErr == "" {
		t.Fatal("坏文件应有 loadErr")
	}
	a.mockNewConn()
	draft := a.mock.conn.cur()
	draft.form.host = "half-typed.local"
	id := draft.id
	ok := "connections:\n  - id: c1\n    name: 修好了\n    connect:\n      host: h\n      port: 1883\n      protocol: \"5\"\n"
	if err := os.WriteFile(path, []byte(ok), 0o644); err != nil {
		t.Fatal(err)
	}
	a.reload()
	tt.Frame()
	if len(a.mock.conn.saved) != 1 {
		t.Fatalf("应读到修好的连接: %d (%q)", len(a.mock.conn.saved), a.mock.conn.loadErr)
	}
	if s := a.mock.conn.sessions[id]; s == nil || s.form.host != "half-typed.local" {
		t.Errorf("草稿丢了: %+v", s)
	}
}

// review I2：抽屉里另一个环境有没存的改动时存成环境、密码又没写成——
// 不能先把那份改动盖掉；答「放弃」之后，密码没存上的原因在新环境的抽屉里。
func TestSaveAsEnvPasswordFailureWithDirtyDrawer(t *testing.T) {
	a, _, s := tempSession(t)
	a.api = &API{keychain: failingKeychain{fakeKeychain{}}}
	a.requestDrawer("alpha")
	a.drawerTarget()
	alpha, _ := a.lib.Cfg.Environment("alpha")
	a.envEditFor(alpha).draft.host = "half-typed"
	a.startSaveAsEnv(s)
	s.saveEnv.region, s.saveEnv.name, s.saveEnv.protected = "lab", "实验室", true
	_ = a.commitSaveAsEnv(s)
	if !a.delAsk.open {
		t.Fatal("抽屉有改动，应先问放弃修改")
	}
	if a.envEdit.draft.host != "half-typed" {
		t.Fatalf("还没答就盖掉了 alpha 的改动: %q", a.envEdit.draft.host)
	}
	a.delAsk.yes()
	e, ok := a.lib.Cfg.Environment(a.drawerEnv)
	if !ok || e.Name != "实验室" {
		t.Fatalf("放弃后抽屉应开在新环境上: %q", a.drawerEnv)
	}
	if a.envEdit.err != msgEnvSavedPasswordFailed(errors.New("钥匙串拒绝写入")) || a.envEdit.errField != "password" {
		t.Errorf("密码没存上的原因丢了: %q / %q", a.envEdit.err, a.envEdit.errField)
	}
}

// review I3：没有错误时，没有键的输入框不描红；遗嘱的 v5 文本框按 YAML 路径描红。
func TestOutlineNeedsAField(t *testing.T) {
	if errOn("", "") {
		t.Error("没有错误、没有键的框被描红了")
	}
	if !errOn("will.contentType", "will.contentType") || errOn("host", "port") {
		t.Error("errOn 判断错了")
	}
	src, _ := os.ReadFile("connectform.go")
	for _, k := range []string{`"will.contentType")`, `"will.responseTopic")`, `"will.correlationData")`} {
		if !strings.Contains(string(src), k) {
			t.Errorf("遗嘱 v5 行没按 %s 描红", k)
		}
	}
}

// review M1：错在收起的组里（TLS、会话、遗嘱）时，把那一组打开，描红才看得见。
func TestSaveConnOpensGroupOfErrorField(t *testing.T) {
	a, _ := connectApp(t, "预发 欧洲")
	s := a.mock.conn.cur()
	s.form.transport = transMQTTS
	s.form.caFile = "{{params.ca}}"
	s.groups = connGroups{}
	a.mockSaveConn()
	if s.formErrField != "tlsOptions.caFile" || !s.groups.tls {
		t.Errorf("errField %q，TLS 组开着 %v", s.formErrField, s.groups.tls)
	}
}

// review M3：复现的提示不盖掉「没存密码」——两句都要在。
func TestReproduceKeepsNoPasswordNote(t *testing.T) {
	a, _, k := reproApp(t, "", []engine.StepRun{
		{Name: "上报", Status: engine.Pass, Sent: &message.Message{Topic: "d/up", Raw: []byte("{}")}},
		{Name: "取配置", Status: engine.Timeout, Sent: &message.Message{Topic: "d/x", Raw: []byte("{}")}},
	}, engine.Timeout)
	withKeychain(a)
	cfg := a.lib.Cfg.Clone()
	for i := range cfg.Environments {
		if cfg.Environments[i].ID == "alpha" {
			cfg.Environments[i].Connect.Username = "ops"
			cfg.Environments[i].Connect.CredentialRef = ""
		}
	}
	a.lib.Cfg = cfg
	a.lib.Suites[0].Cases[0].Steps[1].Wait = suiteWait("correlation")
	if blocked := a.reproduce(a.shownReport(), k); blocked != "" {
		t.Fatal(blocked)
	}
	e, _ := cfg.Environment("alpha")
	note := a.mock.conn.cur().note
	if !strings.Contains(note, msgNoPasswordForEnv(e.DisplayName())) || !strings.Contains(note, msgCorrelationByHand()) {
		t.Errorf("两句提示都要在: %q", note)
	}
}

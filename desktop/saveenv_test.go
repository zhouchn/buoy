package main

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/morn/buoy/core/paramset"
)

// tempSession is a fresh workbench session pointed at lab.local.
func tempSession(t *testing.T) (*app, *ui.Tester, *connSession) {
	t.Helper()
	a, tt := bridgeApp(t)
	a.mockNewConn()
	s := a.mock.conn.cur()
	s.form.host, s.form.port, s.form.clientID, s.form.username = "lab.local", "1883", "SN1-buoy", "u"
	s.pass = "pw"
	return a, tt, s
}

func TestSaveAsEnvAppliesRewritesAndOpensDrawer(t *testing.T) {
	a, _, s := tempSession(t)
	before := len(a.lib.Cfg.Environments)
	a.startSaveAsEnv(s)
	s.saveEnv.region, s.saveEnv.name = "lab", "实验室"
	s.saveEnv.clientID = "{{params.sn}}-buoy"
	if err := a.commitSaveAsEnv(s); err != nil {
		t.Fatal(err)
	}
	envs := loadEnvs(t, a)
	if len(envs) != before+1 {
		t.Fatalf("应多一个环境: %d → %d", before, len(envs))
	}
	e := envs[len(envs)-1]
	if e.Labels["region"] != "lab" || e.Connect.ClientID != "{{params.sn}}-buoy" || e.Name != "实验室" {
		t.Errorf("新环境 %+v", e)
	}
	if got := storedPassword(t, a, paramset.EnvPasswordKey(e.ID)); got != "pw" {
		t.Errorf("密码 = %q", got)
	}
	if a.section != "reports" || a.drawerEnv != e.ID {
		t.Errorf("section %q drawer %q", a.section, a.drawerEnv)
	}
}

func TestSaveAsEnvRejectsBadRewrite(t *testing.T) {
	a, _, s := tempSession(t)
	before := len(loadEnvs(t, a))
	form := s.form
	a.startSaveAsEnv(s)
	if err := a.commitSaveAsEnv(s); err == nil || s.saveEnv.err != msgRegionRequired() {
		t.Errorf("没填区域应拒绝: %v / %q", err, s.saveEnv.err)
	}
	s.saveEnv.region = "lab"
	s.saveEnv.username = "{{params"
	if err := a.commitSaveAsEnv(s); err == nil || s.saveEnv.err == "" {
		t.Error("坏模板应拒绝")
	}
	if len(loadEnvs(t, a)) != before || s.form != form {
		t.Error("拒绝时什么都不该存、连接不该变")
	}
}

func TestSaveAsEnvOnlyForNonEnvSessions(t *testing.T) {
	a, tt, _ := tempSession(t)
	a.section = "connect"
	tt.Frame()
	if !tt.HasText(msgSaveAsEnv()) {
		t.Errorf("临时会话应有「存成环境」: %q", tt.Texts())
	}
	if blocked := a.openInWorkbench("alpha", "s1"); blocked != "" {
		t.Fatal(blocked)
	}
	tt.Frame()
	if tt.HasText(msgSaveAsEnv()) {
		t.Error("从环境来的会话不该有")
	}
}

func TestSaveAsProtectedEnvKeychainOnly(t *testing.T) {
	a, _, s := tempSession(t)
	kc := withKeychain(a)
	s.pass = "lab-secret-73" // 独特的串：fileHas 是子串匹配（review M7）
	a.startSaveAsEnv(s)
	s.saveEnv.region, s.saveEnv.protected = "lab", true
	if err := a.commitSaveAsEnv(s); err != nil {
		t.Fatal(err)
	}
	envs := loadEnvs(t, a)
	key := paramset.EnvPasswordKey(envs[len(envs)-1].ID)
	if _, ok := kc[key]; !ok || fileHas(t, a, "lab-secret-73") {
		t.Errorf("受保护环境的密码应只在钥匙串: keychain %v 文件有 %v", kc, fileHas(t, a, "lab-secret-73"))
	}
}

// 受保护的连接存成不受保护的环境：密码仍只进钥匙串，不进 credentials.yaml（review C2）。
func TestSaveProtectedConnectionAsPlainEnvKeepsKeychain(t *testing.T) {
	a, _, s := tempSession(t)
	withKeychain(a)
	s.form.Protected = true
	s.pass = "prod-secret-91"
	a.startSaveAsEnv(s)
	s.saveEnv.region, s.saveEnv.protected = "lab", false
	if err := a.commitSaveAsEnv(s); err != nil {
		t.Fatal(err)
	}
	if fileHas(t, a, "prod-secret-91") {
		t.Error("受保护连接的密码进了 credentials.yaml")
	}
}

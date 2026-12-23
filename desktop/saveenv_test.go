package main

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/session"
)

// tempSession is a fresh workbench session connecting as cl-lab (client ID
// SN1-buoy, user u) to ep-lab (lab.local:1883), both added to the library.
func tempSession(t *testing.T) (*app, *ui.Tester, *connSession) {
	t.Helper()
	a, tt := bridgeApp(t)
	cfg := a.lib.Cfg.Clone()
	cfg.Endpoints = append(cfg.Endpoints, config.Endpoint{ID: "ep-lab", Name: "实验室 broker", Host: "lab.local", Port: 1883})
	cfg.Clients = append(cfg.Clients, config.Client{ID: "cl-lab", Name: "实验室设备", Protocol: "5",
		ClientID: "SN1-buoy", Username: "u", Endpoints: []string{"ep-lab"}})
	a.lib.Cfg = cfg
	a.newConn()
	s := a.conn.cur()
	s.form.Client, s.form.Endpoint = "cl-lab", "ep-lab"
	return a, tt, s
}

// 存成环境只要一个名字：新环境连同一个接入点、默认用同一个客户端，存完去
// 矩阵的抽屉里看它。
func TestSaveAsEnvAppliesRewritesAndOpensDrawer(t *testing.T) {
	a, _, s := tempSession(t)
	before := len(a.lib.Cfg.Environments)
	connectedTo(a, s)
	a.startSaveAsEnv(s)
	s.saveEnv.name = "实验室"
	if err := a.commitSaveAsEnv(s); err != nil {
		t.Fatal(err)
	}
	envs := loadEnvs(t, a)
	if len(envs) != before+1 {
		t.Fatalf("应多一个环境: %d → %d", before, len(envs))
	}
	e := envs[len(envs)-1]
	if e.Endpoint != "ep-lab" || !slices.Equal(e.Clients, []string{"cl-lab"}) || e.Name != "实验室" {
		t.Errorf("新环境 %+v", e)
	}
	if a.section != "reports" || a.drawerEnv != e.ID {
		t.Errorf("section %q drawer %q", a.section, a.drawerEnv)
	}
}

// 名字不行（空的、和已有的重名）就不存，原因写在面板上，连接不变。
func TestSaveAsEnvRejectsBadRewrite(t *testing.T) {
	a, _, s := tempSession(t)
	before := len(loadEnvs(t, a))
	form := s.form
	connectedTo(a, s)
	a.startSaveAsEnv(s)
	s.saveEnv.name = "  "
	if err := a.commitSaveAsEnv(s); err == nil || s.saveEnv.err == "" {
		t.Errorf("没起名应拒绝: %v / %q", err, s.saveEnv.err)
	}
	alpha, _ := a.lib.Cfg.Environment("alpha")
	s.saveEnv.name, s.saveEnv.err = alpha.DisplayName(), ""
	if err := a.commitSaveAsEnv(s); err == nil || s.saveEnv.err == "" {
		t.Error("重名应拒绝")
	}
	if len(loadEnvs(t, a)) != before || s.form != form || !s.saveEnv.open {
		t.Error("拒绝时什么都不该存、连接不该变、面板不该关")
	}
}

// connectedTo puts s in the state of having connected as its form says.
func connectedTo(a *app, s *connSession) {
	s.phase, s.liveForm, s.liveAddr = connConnected, s.form, a.connAddr(s.form)
	s.stream = session.NewStream(session.DefaultLimit)
}

// 连上了才给「存成环境」：没连过的表单上不知道通不通，只留「连接」和「保存
// 连接」。从环境来的会话本来就是那个环境，连上了也没有。
func TestSaveAsEnvOnlyOnceConnected(t *testing.T) {
	a, tt, s := tempSession(t)
	a.section = "connect"
	tt.Frame()
	if tt.HasText(msgSaveAsEnv()) {
		t.Error("还没连接的表单不该有「存成环境」")
	}
	connectedTo(a, s)
	tt.Frame()
	if err := tt.Click(msgSaveAsEnv()); err != nil {
		t.Fatalf("连上后应有「存成环境」: %v; %q", err, tt.Texts())
	}
	tt.Frame()
	if !s.saveEnv.open || !tt.HasText(msgSaveEnvDo()) {
		t.Error("点了没打开面板")
	}
	if blocked := a.openInWorkbench("alpha", "cl-v5"); blocked != "" {
		t.Fatal(blocked)
	}
	connectedTo(a, a.conn.cur())
	tt.Frame()
	if tt.HasText(msgSaveAsEnv()) {
		t.Error("从环境来的会话不该有")
	}
}

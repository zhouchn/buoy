package main

import (
	"strings"
	"testing"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/engine"
)

// ranApp is matrixApp with a run in which every environment passed, folded
// in but not finished.
func ranApp(t *testing.T) (a *app, in *runInbox, all []engine.CaseRun) {
	t.Helper()
	a, _ = matrixApp(t)
	in = a.beginRun()
	for _, e := range a.lib.Cfg.Environments {
		for _, c := range a.lib.allCases() {
			for _, cl := range envClients(e) {
				all = append(all, engine.CaseRun{EnvID: e.ID, CaseID: c.ID, Client: cl, Status: engine.Pass})
			}
		}
	}
	return a, in, all
}

func envClients(e config.Environment) []string {
	if len(e.Clients) == 0 {
		return []string{""}
	}
	return e.Clients
}

func cellsOf(a *app, env string) (n int) {
	for k := range a.cells {
		if k.EnvID == env {
			n++
		}
	}
	return n
}

// moveEnv points the first environment at a new endpoint, and returns its ID.
func moveEnv(t *testing.T, a *app) string {
	t.Helper()
	cfg := a.lib.Cfg.Clone()
	cfg.Endpoints = append(cfg.Endpoints, config.Endpoint{ID: "ep-moved", Host: "elsewhere", Port: 1883})
	e := &cfg.Environments[0]
	e.Endpoint, e.Clients = "ep-moved", nil
	if err := a.saveEnvs(cfg); err != nil {
		t.Fatal(err)
	}
	return e.ID
}

// 环境换了接入点：矩阵上那是旧地址的结论，不能留着；别的环境不受影响。
func TestEnvChangeDropsItsResults(t *testing.T) {
	a, in, all := ranApp(t)
	in.finish(engine.RunReport{Cases: all, Summary: engine.Summarize(all)})
	a.drainRun()
	other := a.lib.Cfg.Environments[1].ID
	k := runCell(all[0])
	a.selectedCell = &k
	before := cellsOf(a, other)
	id := moveEnv(t, a)
	if n := cellsOf(a, id); n != 0 {
		t.Errorf("还留着 %d 格旧结论", n)
	}
	if a.selectedCell != nil {
		t.Error("还选着已经清掉的格子")
	}
	if before == 0 || cellsOf(a, other) != before {
		t.Errorf("别的环境的结论从 %d 格变成 %d 格", before, cellsOf(a, other))
	}
}

func TestEnvRenameKeepsResults(t *testing.T) {
	a, in, all := ranApp(t)
	in.finish(engine.RunReport{Cases: all, Summary: engine.Summarize(all)})
	a.drainRun()
	cfg := a.lib.Cfg.Clone()
	cfg.Environments[0].Name = "只改了名字"
	cfg.Endpoints[0].Protected = !cfg.Endpoints[0].Protected // 挡的是运行，不影响结论
	if err := a.saveEnvs(cfg); err != nil {
		t.Fatal(err)
	}
	if len(a.cells) != len(all) {
		t.Errorf("改名丢了结论: %d / %d", len(a.cells), len(all))
	}
}

// 跑到一半改了环境：之后到的那几格打的还是旧地址，也不上矩阵。
func TestEnvChangeDuringRunIgnoresOldResults(t *testing.T) {
	a, in, all := ranApp(t)
	id := moveEnv(t, a)
	in.finish(engine.RunReport{Cases: all, Summary: engine.Summarize(all)})
	a.drainRun()
	if n := cellsOf(a, id); n != 0 {
		t.Errorf("旧地址的 %d 格上了矩阵", n)
	}
	if a.summary.Total != len(a.cells) {
		t.Errorf("汇总 %d 条，矩阵 %d 格", a.summary.Total, len(a.cells))
	}
}

// 往带通配符的主题发布，broker 会断开连接：不让发，说明原因。
func TestPublishRejectsWildcardTopic(t *testing.T) {
	a, tt := connLibApp(t)
	s := savedOnBroker(t, a, tt)
	n := recordCount(s)
	s.pubTopic, s.pubBody = "a/+/b", "{}"
	tt.Frame()
	if !tt.HasText(msgBadPubTopic()) {
		t.Errorf("没说原因: %q", tt.Texts())
	}
	_ = tt.Click("发送")
	tt.Frame()
	if recordCount(s) != n {
		t.Error("还是发出去了")
	}
}

// 新连接的发布框是空的：没填就点发送，不该真发出一条示例。
func TestNewConnectionComposerIsEmpty(t *testing.T) {
	a, _ := connLibApp(t)
	a.newConn()
	if s := a.conn.cur(); s.pubTopic != "" || s.pubBody != "" {
		t.Errorf("预填了 %q %q", s.pubTopic, s.pubBody)
	}
}

// 没保存的连接起了名字：保存时默认就是它，断开后也不说「参数改过了」。
func TestUnsavedRenameCarriesIntoSave(t *testing.T) {
	a, tt := connLibApp(t)
	ep := brokerEndpoint(t, a)
	a.newConn()
	s := a.conn.cur()
	s.form.Endpoint = ep
	connectNow(t, a, tt)
	a.conn.rename(s.id, "我的连接")
	a.disconnect()
	tt.Frame()
	if tt.HasText("参数改过了，重新连接时生效") {
		t.Error("只改了名字，却说参数改过了")
	}
	a.saveLive()
	tt.Frame()
	a.commitNaming()
	if got := a.conn.title(a.conn.sel); got != "我的连接" || s.namingErr != "" {
		t.Errorf("存成了 %q，err %q", got, s.namingErr)
	}
}

func TestDuplicateTagRejected(t *testing.T) {
	rows := []tagRow{{"region", "中国"}, {" region ", "欧洲"}}
	a, _ := connLibApp(t)
	_, clErr := a.clientOf(&clientEditing{name: "x", tags: rows})
	_, epErr := a.endpointOf(&endpointEditing{name: "x", tags: rows})
	for what, err := range map[string]error{"客户端": clErr, "接入点": epErr} {
		if err == nil || !strings.Contains(err.Error(), "region") {
			t.Errorf("%s: 重复的标签没报: %v", what, err)
		}
	}
}

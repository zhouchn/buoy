package main

import (
	"errors"
	"testing"

	"github.com/morn/buoy/core/creds"
	"github.com/morn/buoy/core/engine"
	"github.com/morn/buoy/core/message"
	"github.com/morn/buoy/core/suite"
)

// failingKeychain refuses every write.
type failingKeychain struct{ fakeKeychain }

func (failingKeychain) Set(string, creds.Credential) error {
	return errors.New("钥匙串拒绝写入")
}

// 环境写成了、密码没写成：环境已经在了，再点一次「保存环境」只会撞名。照样
// 去抽屉，抽屉里说密码没存上、让人在那里重输。
func TestSaveAsEnvPasswordFailureStillOpensDrawer(t *testing.T) {
	a, _, s := tempSession(t)
	a.api = &API{keychain: failingKeychain{fakeKeychain{}}}
	a.startSaveAsEnv(s)
	s.saveEnv.region, s.saveEnv.name, s.saveEnv.protected = "lab", "实验室", true // 受保护：密码只进钥匙串
	_ = a.commitSaveAsEnv(s)
	e, ok := a.lib.Cfg.Environment(a.drawerEnv)
	if !ok || e.Name != "实验室" {
		t.Fatalf("环境应已存好、抽屉开在它上面: drawer %q", a.drawerEnv)
	}
	if s.saveEnv.open {
		t.Error("面板应已关上：环境存好了")
	}
	if a.section != "reports" {
		t.Errorf("应回到矩阵: %q", a.section)
	}
	if a.envEdit.err != msgEnvSavedPasswordFailed(errors.New("钥匙串拒绝写入")) {
		t.Errorf("抽屉应说密码没存上: %q", a.envEdit.err)
	}
}

// 复现带上失败那一步的 QoS 和 retain。
func TestReproduceCarriesQoSRetain(t *testing.T) {
	a, _, k := reproApp(t, "d/{{params.sn}}/cfg", []engine.StepRun{
		{Name: "上报", Status: engine.Pass, Sent: &message.Message{Topic: "d/up", Raw: []byte("{}")}},
		{Name: "取配置", Status: engine.Fail, Sent: &message.Message{Topic: "d/SN7/cfg/get", Raw: []byte(`{}`)}},
	}, engine.Fail)
	cs := &a.lib.Suites[0].Cases[0]
	cs.Steps[1].Publish.QoS, cs.Steps[1].Publish.Retain = 2, true
	if blocked := a.reproduce(a.shownReport(), k); blocked != "" {
		t.Fatal(blocked)
	}
	if s := a.mock.conn.cur(); s.pubQoS != 2 || !s.pubRetain {
		t.Errorf("QoS %d retain %v", s.pubQoS, s.pubRetain)
	}
}

// correlation 模式的等待没有主题可订：说清楚要自己看回包，不悄悄什么都不订。
func TestReproduceCorrelationNotes(t *testing.T) {
	a, _, k := reproApp(t, "", []engine.StepRun{
		{Name: "上报", Status: engine.Pass, Sent: &message.Message{Topic: "d/up", Raw: []byte("{}")}},
		{Name: "取配置", Status: engine.Timeout, Sent: &message.Message{Topic: "d/x", Raw: []byte("{}")}},
	}, engine.Timeout)
	a.lib.Suites[0].Cases[0].Steps[1].Wait = suiteWait("correlation")
	if blocked := a.reproduce(a.shownReport(), k); blocked != "" {
		t.Fatal(blocked)
	}
	s := a.mock.conn.cur()
	if s.note != msgCorrelationByHand() || len(s.subs) != 0 {
		t.Errorf("note %q subs %+v", s.note, s.subs)
	}
}

// 复现失败的原因只属于那一格：换一格就清掉，回来也不再挂着旧话。
func TestReproNoteFollowsCell(t *testing.T) {
	a, tt, k := reproApp(t, "d/{{params.sn}}/cfg", []engine.StepRun{
		{Name: "上报", Status: engine.Pass},
		{Name: "取配置", Status: engine.Fail},
	}, engine.Fail)
	k2 := cellKey{CaseID: "c1", ParamSetID: "s1", EnvID: "beta"}
	a.runs = append(a.runs, engine.CaseRun{EnvID: "beta", CaseID: "c1", ParamSetID: "s1", Status: engine.Fail,
		Steps: []engine.StepRun{{Name: "上报", Status: engine.Fail}}})
	a.cells[k2] = cellState{Status: engine.Fail}
	a.selectedCell = &k
	a.reproNote = reproNoteState{cell: k, text: "OLD-REPRO-NOTE"}
	tt.Frame()
	if !tt.HasText("OLD-REPRO-NOTE") {
		t.Fatalf("同一格应显示: %q", tt.Texts())
	}
	a.selectedCell = &k2
	tt.Frame()
	if tt.HasText("OLD-REPRO-NOTE") {
		t.Error("换了格子还显示上一格的原因")
	}
	a.selectedCell = &k
	tt.Frame()
	if tt.HasText("OLD-REPRO-NOTE") {
		t.Error("换格子即清：回来也不该再显示")
	}
}

// 复制环境：区域来自被复制的那个；新建：区域来自点的那一组。
func TestCopyEnvKeepsRegion(t *testing.T) {
	a, _ := drawerApp(t)
	e, _ := a.lib.Cfg.Environment("beta")
	a.requestCopyEnv(e)
	if a.envEdit.draft.region != e.Labels["region"] {
		t.Errorf("复制的区域 %q，要 %q", a.envEdit.draft.region, e.Labels["region"])
	}
	a.envEdit = envEditing{}
	a.drawerEnv = ""
	a.requestNewEnv("欧洲")
	if a.envEdit.draft.region != "欧洲" {
		t.Errorf("新建的区域 %q", a.envEdit.draft.region)
	}
}

func suiteWait(mode string) suite.Wait { return suite.Wait{Mode: mode} }

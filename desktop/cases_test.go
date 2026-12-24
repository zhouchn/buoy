package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/morn/buoy/core/assert"
	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/session"
	"github.com/morn/buoy/core/suite"
)

func casesApp(t *testing.T) (*app, *ui.Tester) {
	t.Helper()
	lib, _ := planLibrary(t)
	a := &app{lib: lib, section: "cases", api: &API{}, conn: testConnState(t)}
	return a, ui.NewTester(a.view, 1200, 800)
}

func clickText(t *testing.T, tt *ui.Tester, s string) {
	t.Helper()
	if err := tt.Click(s); err != nil {
		t.Fatalf("%v; %q", err, tt.Texts())
	}
	tt.Frame()
}

func suiteFile(t *testing.T, a *app, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(a.lib.Dir, "suites", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// reread is the library as the next start will load it: no warnings about
// the suites, and the same cases as in memory.
func reread(t *testing.T, a *app) *Library {
	t.Helper()
	suites, warn := loadSuites(a.lib.Dir)
	if len(warn) > 0 || len(suites) != len(a.lib.Suites) {
		t.Fatalf("重新读出 %d 个文件，内存里 %d 个，警告 %v", len(suites), len(a.lib.Suites), warn)
	}
	return &Library{Suites: suites}
}

func TestCasesPageShowsRealCases(t *testing.T) {
	a, tt := casesApp(t)
	wantTexts(t, tt, "basic.yaml", "上报一次", "t/1", "t/1/reply")
	if d := a.cases.drafts[a.cases.sel]; !strings.HasPrefix(d.text, "id: c1\n") {
		t.Errorf("编辑框里是 %q", d.text)
	}
	for _, s := range tt.Texts() {
		if strings.Contains(s, "草图") || strings.Contains(s, "battery") {
			t.Errorf("还有假数据 %q", s)
		}
	}
}

func TestNewCaseIsWrittenOnlyOnSave(t *testing.T) {
	a, tt := casesApp(t)
	before := suiteFile(t, a, "basic.yaml")
	clickText(t, tt, msgNewCaseIn("basic.yaml"))
	if suiteFile(t, a, "basic.yaml") != before || !a.casesDirty() {
		t.Fatal("没按保存就写了文件，或者没标未保存")
	}
	clickText(t, tt, msgSaveCase())
	if a.cases.err != "" || a.casesDirty() {
		t.Fatalf("err %q dirty %v", a.cases.err, a.casesDirty())
	}
	if after := suiteFile(t, a, "basic.yaml"); !strings.HasPrefix(after, strings.TrimRight(before, "\n")) {
		t.Errorf("原来的内容被动过:\n%s", after)
	}
	cs := reread(t, a).allCases()
	if len(cs) != 4 || cs[3].ID != "case-4" || a.caseTitle() != msgNewCaseName() {
		t.Errorf("得到 %d 条，页面停在 %q", len(cs), a.caseTitle())
	}
}

// 从空库开始：矩阵页点「新建用例」，存了以后矩阵有一行、能跑。
func TestFirstCaseFromAnEmptyLibrary(t *testing.T) {
	a, tt := casesApp(t)
	if err := os.RemoveAll(filepath.Join(a.lib.Dir, "suites")); err != nil {
		t.Fatal(err)
	}
	a.lib.Suites, a.section = nil, "reports"
	tt.Frame()
	if a.canRun() {
		t.Fatal("前提：没有用例")
	}
	clickText(t, tt, msgNewCase())
	if a.section != "cases" {
		t.Fatalf("section %q", a.section)
	}
	clickText(t, tt, msgSaveCase())
	if a.cases.err != "" || !a.canRun() || len(reread(t, a).allCases()) != 1 {
		t.Errorf("err %q canRun %v", a.cases.err, a.canRun())
	}
}

func edit(a *app, old, now string) {
	d, _ := a.draftOf(a.caseSelection())
	d.text = strings.Replace(d.text, old, now, 1)
}

// 写错时：存不了，说为什么，左边还是上一次读得懂的样子。
func TestBadYAMLCannotBeSaved(t *testing.T) {
	a, tt := casesApp(t)
	before := suiteFile(t, a, "basic.yaml")
	edit(a, "mode: subscribe", "mode: nope")
	tt.Frame()
	tt.Frame()
	wantTexts(t, tt, msgCaseOutOfSync(), "t/1/reply")
	_ = tt.Click(msgSaveCase())
	a.saveCase()
	if suiteFile(t, a, "basic.yaml") != before {
		t.Error("错的也写进去了")
	}
	clickText(t, tt, msgDiscardCase())
	if a.casesDirty() || tt.HasText(msgCaseOutOfSync()) {
		t.Error("放弃修改之后应回到文件里的样子")
	}
}

// 改了用例：上一轮对它的结论作废，别的留着；改了 ID，计划跟着改。
func TestSavingACaseDropsItsResultsAndFollowsPlans(t *testing.T) {
	a, tt := casesApp(t)
	k1, k2 := cellKey{CaseID: "c1", EnvID: "alpha", Client: "cl-a"}, cellKey{CaseID: "c2", EnvID: "alpha", Client: "cl-a"}
	finishRun(a, passed(k1, k2))
	edit(a, "id: c1", "id: renamed")
	a.saveCase()
	tt.Frame()
	if a.cases.err != "" {
		t.Fatal(a.cases.err)
	}
	if _, ok := a.cells[k1]; ok || len(a.runs) != 1 || a.summary.Passed != 1 || a.cells[k2].Status == "" {
		t.Errorf("cells %v summary %+v", a.cells, a.summary)
	}
	if p := loadPlans(t, a)[0]; !slices.Equal(p.Cases, []string{"renamed"}) {
		t.Errorf("计划里是 %v", p.Cases)
	}
}

func TestCaseIDUniqueAcrossFiles(t *testing.T) {
	a, _ := casesApp(t)
	step := []suite.Step{{Name: "x", Publish: suite.Publish{Topic: "t"}, Wait: suite.Wait{Mode: "correlation", Topic: "r"}}}
	if err := a.addCase("other.yaml", suite.Case{ID: "o1", Steps: step}); err != nil {
		t.Fatal(err)
	}
	edit(a, "id: o1", "id: c1")
	if d, _ := a.draftOf(a.caseSelection()); !strings.Contains(d.err, "basic.yaml") {
		t.Errorf("和另一个文件重名没说: %q", d.err)
	}
}

func TestDeleteCaseKeepsOtherDrafts(t *testing.T) {
	a, tt := casesApp(t)
	a.showCase("c2")
	edit(a, "topic: t/2", "topic: t/改过")
	a.showCase("c1")
	tt.Frame()
	clickText(t, tt, msgDeleteCase())
	if n := len(a.lib.allCases()); n != 3 {
		t.Fatalf("还没答应就删了，剩 %d", n)
	}
	a.delAsk.yes()
	if got := reread(t, a).allCases(); len(got) != 2 || got[0].ID != "c2" {
		t.Fatalf("剩下 %+v", got)
	}
	a.showCase("c2")
	if d, err := a.draftOf(a.cases.sel); err != nil || !strings.Contains(d.text, "t/改过") || d.err != "" {
		t.Errorf("c2 没存的修改丢了: %+v %v", d, err)
	}
}

func TestNoEditWhileRunning(t *testing.T) {
	a, _ := casesApp(t)
	before := suiteFile(t, a, "basic.yaml")
	a.running = true
	edit(a, "id: c1", "id: x")
	a.saveCase()
	a.deleteCase(a.cases.sel)
	if suiteFile(t, a, "basic.yaml") != before || a.cases.err != msgCaseWhileRunning() {
		t.Errorf("运行中改了文件，err %q", a.cases.err)
	}
}

// 工作台收发一次存成用例，再放到同一个 broker 上：文件里有它，断言是勾上的那些。
func TestSaveAsCaseWritesTheFile(t *testing.T) {
	a, tt := connectApp(t, "预发 欧洲")
	a.lib.Dir = t.TempDir()
	a.conn.loadedDir = a.lib.Dir // 连接列表留着夹具里的
	connectNow(t, a, tt)
	m := a.conn.cur()
	subscribeNow(t, a, tt, "devices/#")
	m.pubBody = `{"soc": 82, "note": "a: b"}`
	first := publishNow(t, a, tt, "devices/SN123/battery")
	publishNow(t, a, tt, "devices/SN123/config")
	waitUntil(t, tt, func() bool { return recordCount(m) == 4 })
	m.msgSel = first
	tt.Frame()
	clickText(t, tt, msgSaveAsCase())
	clickText(t, tt, "body.soc = 82")
	m.wire.file = "../坏"
	clickText(t, tt, msgSaveCaseAndOpen())
	if m.wire == nil || m.wire.err != msgBadCaseFile() {
		t.Fatalf("坏文件名应留在面板上说明: %+v", m.wire)
	}
	m.wire.name, m.wire.file = "电量", "battery"
	clickText(t, tt, msgSaveCaseAndOpen())
	if a.section != "cases" || a.caseTitle() != "电量" {
		t.Fatalf("没打开存的那条: section %q 标题 %q", a.section, a.caseTitle())
	}
	cs := reread(t, a).allCases()
	st := cs[0].Steps[0]
	if st.Publish.Topic != "devices/SN123/battery" || st.Publish.Payload != m.pubBody || st.Publish.QoS != 1 ||
		st.Wait.Topic != "devices/SN123/config" || !slices.Equal(st.Assertions, []assert.Assertion{{Path: "body.soc", Kind: assert.Equals, Expected: "82"}}) {
		t.Errorf("存成了 %+v\n%s", st, suiteFile(t, a, "battery.yaml"))
	}
}

// 写进文件、重新读出来、对着真的 broker 跑，矩阵上这一格通过。
func TestSavedCaseRuns(t *testing.T) {
	a, tt := connectApp(t, "预发 欧洲")
	a.lib.Dir = t.TempDir()
	a.conn.loadedDir = a.lib.Dir
	a.lib.Cfg.Environments = []config.Environment{{ID: "e", Endpoint: "ep-local"}}
	// 没有设备替它回包，就等自己发的那条。
	msg := session.Record{Topic: "echo/1", Raw: []byte(`{"soc": 82, "ok": true}`), QoS: 1}
	m := a.conn.cur()
	m.wire = a.startWireCase(msg, msg)
	for i := range m.wire.picked {
		m.wire.picked[i] = true
	}
	a.saveWireCase(m)
	if m.wire != nil {
		t.Fatal(m.wire.err)
	}
	a.lib.Suites = reread(t, a).Suites
	a.api = &API{}
	a.api.setLibrary(a.lib)
	a.section = "reports"
	a.startRun()
	waitUntil(t, tt, func() bool { return !a.running })
	if a.summary.Passed != 1 || a.summary.Total != 1 {
		t.Errorf("跑出 %+v; %+v", a.summary, a.runs)
	}
}

// 存下来的内容按引擎的规矩编码、解码，要还是原来那些字节。
func TestWireCaseRoundTripsPayloads(t *testing.T) {
	a, _ := casesApp(t)
	for _, tc := range []struct {
		raw                 string
		pubCodec, waitCodec string
	}{{`{"a":1}`, "", ""}, {"你好", "", "text"}, {"\xff\x00", "hex", "hex"}} {
		w := a.startWireCase(session.Record{Topic: "s", Raw: []byte(tc.raw)}, session.Record{Topic: "r", Raw: []byte(tc.raw)})
		if w.step.Publish.Codec != tc.pubCodec || w.step.Wait.Codec != tc.waitCodec || len(w.fields) != 1 {
			t.Errorf("%q: %+v %v", tc.raw, w.step, w.fields)
		}
	}
}

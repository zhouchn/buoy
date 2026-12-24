package suite

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/morn/buoy/core/assert"
)

const twoCases = `# 文件头注释
name: 电量 # 行尾注释
cases:
  # 第一条的说明
  - id: a
    name: 甲
    steps:
      - name: 发
        publish: {topic: t/1, payload: '{"x":1}'}
        wait:
          mode: subscribe
          topic: r/1 # 等回包

  # 第二条的说明
  - id: b
    name: 乙
    steps:
      - name: 发
        publish:
          topic: t/2
          payload: |
            - id: 不是用例
            第二行
        wait: {mode: subscribe, topic: r/2}
# 文件尾注释
owner: 某人
`

func load(t *testing.T, body string) *Suite {
	t.Helper()
	p := filepath.Join(t.TempDir(), "s.yaml")
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	s, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func caseText(t *testing.T, s *Suite, i int) string {
	t.Helper()
	txt, err := s.CaseText(i)
	if err != nil {
		t.Fatal(err)
	}
	return txt
}

func TestCaseTextIsTheCaseAlone(t *testing.T) {
	s := load(t, twoCases)
	a := caseText(t, s, 0)
	if !strings.HasPrefix(a, "id: a\nname: 甲\nsteps:\n  - name: 发\n") || !strings.HasSuffix(a, "topic: r/1 # 等回包\n") {
		t.Errorf("甲 = %q", a)
	}
	if b := caseText(t, s, 1); !strings.HasPrefix(b, "id: b\n") || !strings.HasSuffix(b, "topic: r/2}\n") {
		t.Errorf("乙 = %q", b)
	}
}

// 原样写回去，文件一个字节都不变；只改一条，别处（注释、空行）逐字不动。
func TestWithCaseTouchesOnlyThatCase(t *testing.T) {
	s := load(t, twoCases)
	for i := range s.Cases {
		same, err := s.WithCase(i, caseText(t, s, i))
		if err != nil {
			t.Fatal(err)
		}
		if string(same.Source) != twoCases {
			t.Errorf("第 %d 条原样写回，文件变成\n%s", i, same.Source)
		}
	}
	next, err := s.WithCase(0, strings.Replace(caseText(t, s, 0), "name: 甲", "name: 丙", 1))
	if err != nil {
		t.Fatal(err)
	}
	if want := strings.Replace(twoCases, "name: 甲", "name: 丙", 1); string(next.Source) != want {
		t.Errorf("得到\n%s", next.Source)
	}
	if next.Cases[0].Name != "丙" || s.Cases[0].Name != "甲" {
		t.Errorf("新的 %q，原来的 %q", next.Cases[0].Name, s.Cases[0].Name)
	}
}

func TestWithCaseAppends(t *testing.T) {
	c := Case{ID: "c", Name: "丁", Steps: []Step{{Name: "发", Publish: Publish{Topic: "t", Payload: "{\"a\": 1}\n第二行"},
		Wait: Wait{Mode: "subscribe", Topic: "r"}, Assertions: []assert.Assertion{{Path: "body.a", Kind: assert.Equals, Expected: "1"}}}}}
	txt, err := MarshalCase(c)
	if err != nil {
		t.Fatal(err)
	}
	for _, noise := range []string{"description", "tags", "inputs", "retain", "codec", "timeoutMs", "null", "min"} {
		if strings.Contains(txt, noise) {
			t.Errorf("没填的 %q 不该写出来:\n%s", noise, txt)
		}
	}
	for name, body := range map[string]string{
		"接在后面": twoCases, "零缩进": "cases:\n- id: a\n  steps: [{name: x, publish: {topic: t}, wait: {mode: correlation, topic: r}}]\nname: 尾\n",
		"空列表": "name: x\ncases: []\nowner: y\n", "没有 cases": "name: x\n", "写空了": "name: x\ncases:\n",
	} {
		s := load(t, body)
		next, err := s.WithCase(len(s.Cases), txt)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		got := next.Cases[len(next.Cases)-1]
		if len(next.Cases) != len(s.Cases)+1 || got.ID != "c" || got.Steps[0].Publish.Payload != c.Steps[0].Publish.Payload || got.Steps[0].Assertions[0] != c.Steps[0].Assertions[0] {
			t.Errorf("%s: 得到 %+v\n%s", name, got, next.Source)
		}
		if name == "接在后面" && !strings.Contains(string(next.Source), "# 文件尾注释\nowner: 某人\n") {
			t.Errorf("文件尾没留住:\n%s", next.Source)
		}
	}
	// 还没有的文件
	next, err := (&Suite{Path: "x.yaml", Name: "新的"}).WithCase(0, txt)
	if err != nil || next.Name != "新的" || len(next.Cases) != 1 {
		t.Errorf("新文件: %+v %v", next, err)
	}
}

func TestWithoutCase(t *testing.T) {
	s := load(t, twoCases)
	next, err := s.WithoutCase(0)
	if err != nil || len(next.Cases) != 1 || next.Cases[0].ID != "b" {
		t.Fatalf("%+v %v", next, err)
	}
	if next, err = next.WithoutCase(0); err != nil || len(next.Cases) != 0 {
		t.Fatalf("删到一条不剩: %+v %v", next, err)
	}
	if !strings.Contains(string(next.Source), "owner: 某人") {
		t.Errorf("别的内容没留住:\n%s", next.Source)
	}
}

// 写错了、或者文件的写法拆不开：报错，不给出一份改坏的。
func TestWithCaseRefuses(t *testing.T) {
	s := load(t, twoCases)
	for name, txt := range map[string]string{
		"不是 YAML": "id: [", "没有步骤": "id: a\nname: 甲\n", "空的": "", "没有 id": "name: 甲\nsteps: [{name: x, publish: {topic: t}, wait: {mode: correlation, topic: r}}]\n",
		"和别的撞 id": "id: b\nsteps: [{name: x, publish: {topic: t}, wait: {mode: correlation, topic: r}}]\n",
	} {
		if _, err := s.WithCase(0, txt); err == nil {
			t.Errorf("%s: 没有报错", name)
		}
	}
	flow := load(t, "cases: [{id: a, steps: [{name: x, publish: {topic: t}, wait: {mode: correlation, topic: r}}]}]\n")
	if _, err := flow.CaseText(0); err == nil {
		t.Error("写成一行的列表应说改不了")
	}
}

func TestUnknownFields(t *testing.T) {
	s := load(t, twoCases)
	next, err := s.WithCase(0, strings.Replace(caseText(t, s, 0), "name: 甲", "nmae: 甲", 1))
	if err != nil {
		t.Fatal(err)
	}
	if got := next.UnknownField(); got != "nmae" {
		t.Errorf("UnknownField = %q", got)
	}
	if got := load(t, "cases:\n  - id: a\n    steps: [{name: x, publish: {topic: t}, wait: {mode: correlation, topic: r}}]\n").UnknownField(); got != "" {
		t.Errorf("没有写错却说 %q", got)
	}
}

// 载入之后文件在别处被改过：不盖掉。
func TestSaveRefusesWhenFileChanged(t *testing.T) {
	s := load(t, twoCases)
	next, err := s.WithoutCase(0)
	if err != nil {
		t.Fatal(err)
	}
	if err := next.Save(s); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(s.Path); string(b) != string(next.Source) {
		t.Errorf("写出的是\n%s", b)
	}
	if err := next.Save(s); err == nil { // 磁盘上已经不是 s
		t.Error("文件变过却照写")
	}
	fresh := &Suite{Path: s.Path}
	n, err := fresh.WithCase(0, "id: z\nsteps: [{name: x, publish: {topic: t}, wait: {mode: correlation, topic: r}}]\n")
	if err != nil {
		t.Fatal(err)
	}
	if err := n.Save(fresh); err == nil {
		t.Error("以为是新文件、其实已经有了，却照写")
	}
}

func TestCRLFSurvives(t *testing.T) {
	body := strings.ReplaceAll(twoCases, "\n", "\r\n")
	s := load(t, body)
	txt := caseText(t, s, 0)
	if strings.Contains(txt, "\r") {
		t.Errorf("编辑框里有 \\r: %q", txt)
	}
	same, err := s.WithCase(0, txt)
	if err != nil || string(same.Source) != body {
		t.Errorf("%v\n%q", err, same.Source)
	}
}

// 存出来的内容要原样读回来，JSON 还不能写得满是反斜杠。
func TestMarshalCasePayloads(t *testing.T) {
	for _, p := range []string{`{"soc":82}`, `it's {"a":"b's"}`, "a\nb\n", "a\n\n  b", " 前后空格 ", "tab\there", "82", "null", "#x", "a\r\nb", "\n起头换行", `反斜杠 \n "q"`, ""} {
		c := Case{ID: "p", Steps: []Step{{Name: "x", Publish: Publish{Topic: "t", Payload: p}, Wait: Wait{Mode: "correlation", Topic: "r"}}}}
		txt, err := MarshalCase(c)
		if err != nil {
			t.Fatal(err)
		}
		next, err := (&Suite{Path: "x.yaml"}).WithCase(0, txt)
		if err != nil {
			t.Errorf("%q: %v\n%s", p, err, txt)
			continue
		}
		if got := next.Cases[0].Steps[0].Publish.Payload; got != p {
			t.Errorf("%q 读回来是 %q\n%s", p, got, txt)
		}
		if p == `{"soc":82}` && !strings.Contains(txt, `'{"soc":82}'`) {
			t.Errorf("写成了\n%s", txt)
		}
	}
}

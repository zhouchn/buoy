package suite

import (
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/morn/buoy/core/assert"
	"github.com/morn/buoy/core/vars"
)

func testdataPath(name string) string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(file), "testdata", name)
}

func TestLoadSample(t *testing.T) {
	s, err := Load(testdataPath("sample.yaml"))
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}

	if s.Name != "设备上报测试套件" {
		t.Errorf("suite name = %q, want %q", s.Name, "设备上报测试套件")
	}

	if len(s.Cases) != 1 {
		t.Fatalf("cases count = %d, want 1", len(s.Cases))
	}

	c := s.Cases[0]
	if c.ID != "smoke-report" {
		t.Errorf("case id = %q, want %q", c.ID, "smoke-report")
	}
	if len(c.Tags) != 2 {
		t.Errorf("tags count = %d, want 2", len(c.Tags))
	}
	if len(c.Inputs) != 2 {
		t.Errorf("inputs count = %d, want 2", len(c.Inputs))
	}
	if len(c.Steps) != 3 {
		t.Fatalf("steps count = %d, want 3", len(c.Steps))
	}

	// Check first input
	if c.Inputs[0].Name != "sn" || c.Inputs[0].Label != "设备编号" || !c.Inputs[0].Required {
		t.Errorf("first input: got name=%q label=%q required=%v", c.Inputs[0].Name, c.Inputs[0].Label, c.Inputs[0].Required)
	}

	// Check second input has default
	if c.Inputs[1].Default != "1.0.0" {
		t.Errorf("second input default = %q, want %q", c.Inputs[1].Default, "1.0.0")
	}

	// Check step 1 publish
	step1 := c.Steps[0]
	if step1.Publish.QoS != 1 {
		t.Errorf("step1 qos = %d, want 1", step1.Publish.QoS)
	}
	if step1.Wait.Mode != "subscribe" {
		t.Errorf("step1 wait mode = %q, want %q", step1.Wait.Mode, "subscribe")
	}
	if step1.Wait.TimeoutMS == nil || *step1.Wait.TimeoutMS != 3000 {
		t.Errorf("step1 wait timeoutMs unexpected")
	}
	if len(step1.Assertions) != 3 {
		t.Errorf("step1 assertions count = %d, want 3", len(step1.Assertions))
	}
	// 样例的 payload 是嵌套结构（主流形状），断言也要能穿进去。
	if step1.Assertions[1].Path != "body.meta.version" {
		t.Errorf("step1 第二条断言路径 = %q, want body.meta.version", step1.Assertions[1].Path)
	}

	// Check step 3 expectNone
	step3 := c.Steps[2]
	if !step3.Wait.ExpectNone {
		t.Error("step3 wait.expectNone should be true")
	}
}

func TestFilterByTags(t *testing.T) {
	s, err := Load(testdataPath("sample.yaml"))
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}

	// Empty tags → all cases
	all := s.FilterByTags(nil)
	if len(all) != 1 {
		t.Errorf("FilterByTags(nil) = %d cases, want 1", len(all))
	}

	// Matching tag
	smoke := s.FilterByTags([]string{"smoke"})
	if len(smoke) != 1 {
		t.Errorf("FilterByTags([smoke]) = %d cases, want 1", len(smoke))
	}

	// Non-matching tag
	nope := s.FilterByTags([]string{"nope"})
	if len(nope) != 0 {
		t.Errorf("FilterByTags([nope]) = %d cases, want 0", len(nope))
	}
}

func TestValidateRejectsEmptySteps(t *testing.T) {
	c := Case{ID: "empty-steps", Name: "test"}
	err := c.Validate()
	if err == nil {
		t.Fatal("expected error for empty steps")
	}
	if !strings.Contains(err.Error(), "empty-steps") {
		t.Errorf("error should contain case ID, got: %v", err)
	}
}

func TestValidateRejectsUnknownWaitMode(t *testing.T) {
	c := Case{
		ID:   "bad-mode",
		Name: "test",
		Steps: []Step{
			{
				Name: "step1",
				Wait: Wait{Mode: "rpc"},
			},
		},
	}
	err := c.Validate()
	if err == nil {
		t.Fatal("expected error for unknown wait mode")
	}
	errMsg := err.Error()
	if !strings.Contains(errMsg, "rpc") {
		t.Errorf("error should contain mode value 'rpc', got: %v", err)
	}
	if !strings.Contains(errMsg, "bad-mode") {
		t.Errorf("error should contain case ID 'bad-mode', got: %v", err)
	}
}

func TestValidateRejectsHandwrittenNoMessage(t *testing.T) {
	c := Case{
		ID:   "hand-no-msg",
		Name: "test",
		Steps: []Step{
			{
				Name: "step1",
				Wait: Wait{Mode: "subscribe", Topic: "t"},
				Assertions: []assert.Assertion{
					{Kind: assert.NoMessage},
				},
			},
		},
	}
	err := c.Validate()
	if err == nil {
		t.Fatal("expected error for hand-written no_message assertion")
	}
	errMsg := err.Error()
	if !strings.Contains(errMsg, "expectNone") {
		t.Errorf("error should mention expectNone, got: %v", err)
	}
}

func TestResolveInputsAppliesDefaults(t *testing.T) {
	c := Case{
		Inputs: []Input{
			{Name: "sn", Label: "设备编号", Required: true},
			{Name: "firmware", Label: "固件版本", Default: "1.0.0"},
		},
	}
	result, err := c.ResolveInputs(map[string]string{"sn": "ABC123"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result["sn"] != "ABC123" {
		t.Errorf("sn = %q, want %q", result["sn"], "ABC123")
	}
	if result["firmware"] != "1.0.0" {
		t.Errorf("firmware = %q, want %q", result["firmware"], "1.0.0")
	}
}

func TestResolveInputsRequiresRequired(t *testing.T) {
	c := Case{
		Inputs: []Input{
			{Name: "sn", Label: "设备编号", Required: true},
		},
	}
	_, err := c.ResolveInputs(map[string]string{})
	if err == nil {
		t.Fatal("expected error for missing required input")
	}
	errMsg := err.Error()
	// Must use Label, not Name
	if !strings.Contains(errMsg, "设备编号") {
		t.Errorf("error should contain label '设备编号', got: %v", err)
	}
	// Should NOT contain internal name
	if strings.Contains(errMsg, "sn") {
		t.Errorf("error should not contain internal name 'sn', got: %v", err)
	}
}

func TestValidateRejectsMissingWaitMode(t *testing.T) {
	c := Case{
		ID:   "no-mode",
		Name: "test",
		Steps: []Step{
			{
				Name: "step1",
				Wait: Wait{Topic: "t"},
			},
		},
	}
	err := c.Validate()
	if err == nil {
		t.Fatal("expected error for missing wait mode")
	}
	errMsg := err.Error()
	if !strings.Contains(errMsg, "no-mode") {
		t.Errorf("error should contain case ID 'no-mode', got: %v", err)
	}
	if !strings.Contains(errMsg, "step1") {
		t.Errorf("error should contain step name 'step1', got: %v", err)
	}
	if !strings.Contains(errMsg, "subscribe") || !strings.Contains(errMsg, "correlation") {
		t.Errorf("error should mention valid modes, got: %v", err)
	}
}

func TestCaseLookup(t *testing.T) {
	s, err := Load(testdataPath("sample.yaml"))
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}

	c, ok := s.Case("smoke-report")
	if !ok {
		t.Fatal("Case('smoke-report') not found")
	}
	if c.Name != "设备正常上报" {
		t.Errorf("case name = %q, want %q", c.Name, "设备正常上报")
	}

	_, ok = s.Case("nonexistent")
	if ok {
		t.Error("Case('nonexistent') should not be found")
	}
}

func TestSampleTemplatesRender(t *testing.T) {
	s, err := Load(testdataPath("sample.yaml"))
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}

	for _, c := range s.Cases {
		// Build scope from case inputs (use defaults or test values)
		resolved, err := c.ResolveInputs(map[string]string{"sn": "TEST-SN-001"})
		if err != nil {
			t.Fatalf("case %s: ResolveInputs failed: %v", c.ID, err)
		}
		scope := vars.Scope{Params: resolved}

		for _, step := range c.Steps {
			templates := []struct {
				field string
				tmpl  string
			}{
				{"publish.topic", step.Publish.Topic},
				{"publish.payload", step.Publish.Payload},
				{"wait.topic", step.Wait.Topic},
			}
			for _, a := range step.Assertions {
				if a.Expected != "" {
					templates = append(templates, struct {
						field string
						tmpl  string
					}{"assertion.expected", a.Expected})
				}
			}

			for _, tt := range templates {
				if tt.tmpl == "" {
					continue
				}
				result, err := vars.Render(tt.tmpl, scope)
				if err != nil {
					t.Errorf("case %s step %q %s: vars.Render(%q) failed: %v",
						c.ID, step.Name, tt.field, tt.tmpl, err)
				}
				if strings.Contains(result, "{{") {
					t.Errorf("case %s step %q %s: unresolved template in %q",
						c.ID, step.Name, tt.field, result)
				}
			}
		}
	}
}

// ---------------------------------------------------------------------------
// Minor: 模板写坏了会被当成普通字符串原样发给 broker
//
// 渲染用的正则是 \{\{(.+?)\}\}：{{}} 匹配不上，{{sn} 永远闭不上，两者都会
// 原样发出去。测试工具里这不会崩，它只会让断言比较错东西然后报绿，
// 所以必须在装载期就拒绝——在拨号之前让作者看见。
// ---------------------------------------------------------------------------

func TestValidateRejectsMalformedTemplates(t *testing.T) {
	cases := []struct {
		name string
		step Step
	}{
		{"publish.topic 没闭合", Step{Name: "s", Publish: Publish{Topic: "cmd/{{params.sn}/report"}, Wait: Wait{Mode: "subscribe"}}},
		{"payload 空表达式", Step{Name: "s", Publish: Publish{Payload: `{"v":"{{}}"}`}, Wait: Wait{Mode: "subscribe"}}},
		{"wait.topic 没闭合", Step{Name: "s", Wait: Wait{Mode: "subscribe", Topic: "data/{{params.sn"}}},
		{"断言期望值没闭合", Step{Name: "s", Wait: Wait{Mode: "subscribe"},
			Assertions: []assert.Assertion{{Path: "body.ttl", Kind: assert.Equals, Expected: "{{params.expected_ttl"}}}},
		{"match 条件没闭合", Step{Name: "s", Wait: Wait{Mode: "subscribe",
			Match: []assert.Assertion{{Path: "body.sn", Kind: assert.Equals, Expected: "{{params.sn"}}}}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := Case{ID: "c1", Steps: []Step{c.step}}.Validate()
			if err == nil {
				t.Fatal("期望校验失败")
			}
			if !strings.Contains(err.Error(), "c1") {
				t.Errorf("错误里应当点名用例: %v", err)
			}
		})
	}
}

func TestValidateAcceptsWellFormedTemplates(t *testing.T) {
	c := Case{ID: "c1", Steps: []Step{{
		Name:    "s",
		Publish: Publish{Topic: "cmd/{{params.sn}}/report", Payload: `{"v":"{{params.firmware}}","t":{{nowms()}}}`},
		Wait:    Wait{Mode: "subscribe", Topic: "data/{{params.sn}}/status"},
		Assertions: []assert.Assertion{
			{Path: "body.ttl", Kind: assert.Equals, Expected: "{{params.expected_ttl}}"},
		},
	}}}
	if err := c.Validate(); err != nil {
		t.Fatalf("合法模板不应报错: %v", err)
	}
}

// ---------------------------------------------------------------------------
// 回归: 模板校验不能把嵌套 JSON 的 }} 当成「孤立的右括号」
//
// 第一版 templateFault 会从一个没有 {{ 配对的 }} 反推出错误，而 }} 正是
// 普通嵌套 JSON 的收尾方式——任何发送嵌套 JSON 的用例根本加载不了，
// buoy run 在拨号之前就退出。而嵌套 JSON 恰恰是这个工具最主流的 payload 形状。
// 它能溜过守门检查，只是因为当时所有夹具的 payload 都是单层的。
// ---------------------------------------------------------------------------

func TestValidateAcceptsNestedJSONPayloads(t *testing.T) {
	payloads := []string{
		`{"cmd":"set","data":{"ttl":60}}`, // 纯嵌套 JSON，没有模板
		`{"a":{"b":1}}`,                   // 最小嵌套
		`{"a":{"b":"{{params.sn}}"}}`,     // 合法模板嵌在对象里
		`{"cmd":"set","data":{"sn":"{{params.sn}}","ttl":{{params.expected_ttl}}}}`, // 两个模板 + 嵌套收尾
		`{"list":[{"id":1},{"id":2}]}`, // 数组里嵌对象
	}
	for _, p := range payloads {
		t.Run(p, func(t *testing.T) {
			c := Case{ID: "c1", Steps: []Step{{
				Name:    "s",
				Publish: Publish{Topic: "cmd/x", Payload: p},
				Wait:    Wait{Mode: "subscribe", Topic: "data/x"},
			}}}
			if err := c.Validate(); err != nil {
				t.Fatalf("嵌套 JSON 的 payload 不应被拒: %v", err)
			}
		})
	}
}

// 真正未闭合的 {{ 仍然必须被拒——这才是这条校验原本要堵的洞。
func TestValidateStillRejectsUnclosedTemplates(t *testing.T) {
	bad := []string{
		`{"v":"{{}}"}`,       // 空表达式
		`cmd/{{params.sn}/x`, // 没闭合
		`{{a{{b}}`,           // 嵌套的 {{
		`{"a":{"b":"{{sn"}`,  // 嵌套 JSON 里有一个始终没闭合的模板
	}
	for _, p := range bad {
		t.Run(p, func(t *testing.T) {
			c := Case{ID: "c1", Steps: []Step{{
				Name:    "s",
				Publish: Publish{Topic: "cmd/x", Payload: p},
				Wait:    Wait{Mode: "subscribe", Topic: "data/x"},
			}}}
			if err := c.Validate(); err == nil {
				t.Fatal("期望校验失败")
			}
		})
	}
}

// I1 复现：必填项判的是「键存在」而不是「有值」，于是一个被清空的必填框
// 一路通过到引擎，渲染出 devices//battery 这样的地址。如果该用例的断言
// 恰好不依赖它，这次运行会在什么都没测到的情况下报绿。
func TestResolveInputsRejectsEmptyRequiredValue(t *testing.T) {
	c := Case{
		ID: "c1",
		Inputs: []Input{
			{Name: "sn", Label: "设备编号", Required: true},
		},
	}

	if _, err := c.ResolveInputs(map[string]string{"sn": ""}); err == nil {
		t.Fatal("清空的必填项被接受了")
	}
}

// 规则必须三处一致：有效值 = 给了键就用给的值，没给才落到默认值；
// 必填指的是有效值非空。显式给空值不等于「用默认值」——界面上那个框里
// 显示的就是空，运行却用默认值跑，是「界面说一套、实际跑另一套」。
func TestResolveInputsGivenValueWinsOverDefault(t *testing.T) {
	c := Case{
		ID: "c1",
		Inputs: []Input{
			{Name: "sn", Label: "设备编号", Default: "SN-DEFAULT", Required: true},
			{Name: "note", Label: "备注", Default: "none"},
		},
	}

	// 键缺席 → 落到默认值。
	got, err := c.ResolveInputs(nil)
	if err != nil {
		t.Fatalf("缺席的必填项有默认值，不该报错: %v", err)
	}
	if got["sn"] != "SN-DEFAULT" {
		t.Errorf("sn = %q, want %q", got["sn"], "SN-DEFAULT")
	}

	// 显式给了空值的必填项 → 报错，而不是悄悄用默认值。
	if _, err := c.ResolveInputs(map[string]string{"sn": ""}); err == nil {
		t.Fatal("被清空的必填项（有默认值）被接受了")
	}

	// 非必填项显式给空值 → 就是空，不回落默认值。
	got, err = c.ResolveInputs(map[string]string{"sn": "SN-1", "note": ""})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got["note"] != "" {
		t.Errorf("note = %q, want \"\"（显式给空就是空）", got["note"])
	}
}

// 旧写法在载入时就拒掉并给出新写法：否则用例要跑到那一步才报「无法识别的变量来源」。
func TestValidateRejectsLegacyRoots(t *testing.T) {
	for _, tmpl := range []string{"d/{{inputs.sn}}", "d/{{ env.sn }}"} {
		c := Case{ID: "c1", Steps: []Step{{
			Name: "上报", Publish: Publish{Topic: tmpl}, Wait: Wait{Mode: "subscribe"},
		}}}
		err := c.Validate()
		if err == nil {
			t.Fatalf("%s: 期望校验失败", tmpl)
		}
		for _, s := range []string{"{{params.sn}}", "上报"} {
			if !strings.Contains(err.Error(), s) {
				t.Errorf("%s: 错误应包含 %q: %v", tmpl, s, err)
			}
		}
	}
}

func TestCaseTemplates(t *testing.T) {
	c := Case{ID: "c1", Steps: []Step{
		{Name: "a", Publish: Publish{Topic: "t1", Payload: "p1"}, Wait: Wait{Mode: "subscribe", Topic: "w1",
			Match: []assert.Assertion{{Path: "body.x", Kind: assert.Equals, Expected: "m1"}}}},
		{Name: "b", Wait: Wait{Mode: "subscribe", Topic: "w2"},
			Assertions: []assert.Assertion{{Path: "body.y", Kind: assert.Equals, Expected: "e2"}}},
	}}
	got := strings.Join(c.Templates(), ",")
	if got != "t1,p1,w1,m1,w2,e2" {
		t.Errorf("Templates() = %s", got)
	}
}

// 写错了就一定跑不成的值，载入和保存时就说，不等跑起来才变成错误或超时。
func TestValidateRejectsValuesThatCannotRun(t *testing.T) {
	good := func() Case {
		return Case{ID: "c", Steps: []Step{{Name: "s",
			Publish:    Publish{Topic: "d/{{params.sn}}/cmd", QoS: 2},
			Wait:       Wait{Mode: "subscribe", Topic: "d/+/reply", Match: []assert.Assertion{{Path: "body.a", Kind: assert.Exists}}},
			Assertions: []assert.Assertion{{Path: "body.ok", Kind: assert.Equals, Expected: "1"}}}}}
	}
	if err := good().Validate(); err != nil {
		t.Fatalf("合法用例报错: %v", err)
	}
	ms := func(n int) *int { return &n }
	for want, edit := range map[string]func(*Step){
		`assertions 的 kind "equal"`: func(s *Step) { s.Assertions[0].Kind = "equal" },
		`wait.match 的 kind ""`:      func(s *Step) { s.Wait.Match[0].Kind = "" },
		"publish.qos":               func(s *Step) { s.Publish.QoS = 7 },
		"publish.topic 为必填":         func(s *Step) { s.Publish.Topic = "" },
		"publish.topic 不能带":         func(s *Step) { s.Publish.Topic = "d/+/{{params.sn}}" },
		"wait.topic 为必填":            func(s *Step) { s.Wait.Topic = "" },
		"wait.timeoutMs":            func(s *Step) { s.Wait.TimeoutMS = ms(-5) },
	} {
		c := good()
		edit(&c.Steps[0])
		if err := c.Validate(); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("想要提到 %q，得到 %v", want, err)
		}
	}
	// 别的步骤订阅了，这一步不写 wait.topic 就是「哪条都认」。
	c := good()
	second := c.Steps[0]
	second.Wait.Topic = ""
	c.Steps = append(c.Steps, second)
	if err := c.Validate(); err != nil {
		t.Errorf("第二步沿用第一步的订阅: %v", err)
	}
}

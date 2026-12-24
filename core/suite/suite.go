// Package suite defines the YAML case-file model for Buoy test cases.
package suite

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/morn/buoy/core/assert"
	"github.com/morn/buoy/core/topic"
	"github.com/morn/buoy/core/vars"
)

// ---------------------------------------------------------------------------
// User-facing message templates (centralized for future i18n)
// ---------------------------------------------------------------------------

func msgNoSteps(caseID string) string {
	return fmt.Sprintf("用例 %s: 至少需要一个步骤", caseID)
}

func msgMissingWaitMode(caseID, stepName string) string {
	return fmt.Sprintf("用例 %s 步骤 %q: wait.mode 为必填，请填写 subscribe 或 correlation", caseID, stepName)
}

func msgUnknownWaitMode(caseID, stepName, mode string) string {
	return fmt.Sprintf("用例 %s 步骤 %q: wait.mode %q 无效，仅支持 subscribe 或 correlation", caseID, stepName, mode)
}

func msgHandwrittenNoMessage(caseID, stepName string) string {
	return fmt.Sprintf("用例 %s 步骤 %q: 不要手写 no_message 类型的断言，请使用 expectNone: true", caseID, stepName)
}

func msgBadStep(caseID, stepName, fault string) string {
	return fmt.Sprintf("用例 %s 步骤 %q: %s", caseID, stepName, fault)
}

func msgUnknownKind(field string, k assert.Kind) string {
	return fmt.Sprintf("%s 的 kind %q 无效，仅支持 equals、exists、type、range、matches、length", field, k)
}
func msgBadQoS(q byte) string   { return fmt.Sprintf("publish.qos %d 无效，仅支持 0、1、2", q) }
func msgNoPublishTopic() string { return "publish.topic 为必填" }
func msgWildcardPublish(t string) string {
	return fmt.Sprintf("publish.topic 不能带 + 或 #（%s）", t)
}
func msgNoWaitTopic() string {
	return "wait.topic 为必填：没有一步订阅了主题，等不到回应"
}
func msgBadTimeout(ms int) string {
	return fmt.Sprintf("wait.timeoutMs 要大于 0，现在是 %d", ms)
}

func msgBadTemplate(caseID, stepName, field, text, reason string) string {
	return fmt.Sprintf("用例 %s 步骤 %q 的 %s 模板有误: %s（%s）", caseID, stepName, field, reason, text)
}

func msgUnclosedTemplate() string {
	return "有 {{ 没有对应的 }}"
}

func msgLegacyRoot(expr, replacement string) string {
	return fmt.Sprintf("{{%s}} 是旧写法，请改为 {{%s}}", expr, replacement)
}

func msgEmptyTemplate() string {
	return "{{}} 里面是空的"
}

func msgMissingInput(label string) string {
	return fmt.Sprintf("请填写: %s", label)
}

func msgLoadRead(path string, err error) string {
	return fmt.Sprintf("读取用例文件 %s 失败: %v", path, err)
}

func msgLoadParse(path string, err error) string {
	return fmt.Sprintf("解析用例文件 %s 失败: %v", path, err)
}

func msgLoadValidate(path, caseID string, err error) string {
	return fmt.Sprintf("用例文件 %s 中用例 %s 校验失败: %v", path, caseID, err)
}

// Input describes a user-supplied parameter for a test case.
type Input struct {
	Name        string `yaml:"name,omitempty"`
	Label       string `yaml:"label,omitempty"`
	Description string `yaml:"description,omitempty"`
	Default     string `yaml:"default,omitempty"`
	Required    bool   `yaml:"required,omitempty"`
}

// Publish describes the message to send in a step.
type Publish struct {
	Topic   string `yaml:"topic,omitempty"`
	Payload string `yaml:"payload,omitempty"`
	QoS     byte   `yaml:"qos,omitempty"`
	Retain  bool   `yaml:"retain,omitempty"`
	Codec   string `yaml:"codec,omitempty"` // "" 原样发送；json 只校验；见 message.Encode
}

// Wait describes what to wait for after publishing.
type Wait struct {
	Verifier   string             `yaml:"verifier,omitempty"` // "" 视为 "mqtt"
	Mode       string             `yaml:"mode"`               // "subscribe" | "correlation"
	Topic      string             `yaml:"topic,omitempty"`    // subscribe 模式的订阅 topic
	Match      []assert.Assertion `yaml:"match,omitempty"`    // subscribe 模式下用于认领消息的内容特征
	Codec      string             `yaml:"codec,omitempty"`    // 响应解码方式，"" 视为 "json"
	TimeoutMS  *int               `yaml:"timeoutMs,omitempty"`
	ExpectNone bool               `yaml:"expectNone,omitempty"`
}

// Step is one publish-wait-assert cycle.
type Step struct {
	Name       string             `yaml:"name,omitempty"`
	Publish    Publish            `yaml:"publish,omitempty"`
	Wait       Wait               `yaml:"wait,omitempty"`
	Assertions []assert.Assertion `yaml:"assertions,omitempty"`
}

// Case is a single test case with ordered steps.
type Case struct {
	ID          string   `yaml:"id"`
	Name        string   `yaml:"name,omitempty"`
	Description string   `yaml:"description,omitempty"`
	Tags        []string `yaml:"tags,omitempty"`
	Inputs      []Input  `yaml:"inputs,omitempty"`
	Steps       []Step   `yaml:"steps"`
}

// Suite is the top-level container loaded from a YAML file.
type Suite struct {
	Name  string `yaml:"name,omitempty"`
	Cases []Case `yaml:"cases,omitempty"`

	// Path is the file it was loaded from, Source that file's bytes as they
	// were: what an edit is spliced into, and what the file must still hold
	// when the edit is saved.
	Path   string `yaml:"-"`
	Source []byte `yaml:"-"`
}

// Validate checks that a case is well-formed.
func (c Case) Validate() error {
	if len(c.Steps) == 0 {
		return errors.New(msgNoSteps(c.ID))
	}

	// 不写 wait.topic 是「哪条都认」，前提是有别的步骤订阅了：等待的主题在连上
	// 时一起订好。
	subscribes := slices.ContainsFunc(c.Steps, func(s Step) bool { return s.Wait.Topic != "" })

	for _, step := range c.Steps {
		// Validate wait mode (required)
		mode := step.Wait.Mode
		if mode == "" {
			return errors.New(msgMissingWaitMode(c.ID, step.Name))
		}
		if mode != "subscribe" && mode != "correlation" {
			return errors.New(msgUnknownWaitMode(c.ID, step.Name, mode))
		}

		// Reject hand-written no_message assertions
		for _, a := range step.Assertions {
			if a.Kind == assert.NoMessage {
				return errors.New(msgHandwrittenNoMessage(c.ID, step.Name))
			}
		}

		// 模板括号必须配对。渲染用的正则是 \{\{(.+?)\}\}：{{}} 匹配不上、
		// {{sn} 永远闭不上，两者都会原样发给 broker。在拨号之前拒掉，
		// 让作者看见自己写错了，而不是看到一条报绿的用例。
		fields := stepTemplates(step)
		for _, f := range fields {
			if reason := templateFault(f.text); reason != "" {
				return errors.New(msgBadTemplate(c.ID, step.Name, f.name, f.text, reason))
			}
			if reason := legacyFault(f.text); reason != "" {
				return errors.New(msgBadTemplate(c.ID, step.Name, f.name, f.text, reason))
			}
		}

		if fault := stepFault(step); fault != "" {
			return errors.New(msgBadStep(c.ID, step.Name, fault))
		}
		if !subscribes {
			return errors.New(msgBadStep(c.ID, step.Name, msgNoWaitTopic()))
		}
	}

	return nil
}

// stepFault is what in step can never run, whatever the parameters are, or
// "": 不拦下来，跑起来只会看到 broker 断开连接、超时或「未知的断言类型」。
func stepFault(step Step) string {
	for _, f := range []struct {
		name string
		list []assert.Assertion
	}{{"wait.match", step.Wait.Match}, {"assertions", step.Assertions}} {
		for _, a := range f.list {
			if !a.Kind.Valid() {
				return msgUnknownKind(f.name, a.Kind)
			}
		}
	}
	p := step.Publish
	switch {
	case p.QoS > 2:
		return msgBadQoS(p.QoS)
	case p.Topic == "":
		return msgNoPublishTopic()
	case !topic.ValidName(templateExprRe.ReplaceAllString(p.Topic, "x")): // 模板的值跑起来才知道
		return msgWildcardPublish(p.Topic)
	}
	if ms := step.Wait.TimeoutMS; ms != nil && *ms <= 0 {
		return msgBadTimeout(*ms)
	}
	return ""
}

// templateField is one templated field of a step: its name for error messages
// and its text.
type templateField struct{ name, text string }

// stepTemplates lists the fields of step that may hold {{…}}, in a fixed order.
func stepTemplates(step Step) []templateField {
	fields := []templateField{
		{"publish.topic", step.Publish.Topic},
		{"publish.payload", step.Publish.Payload},
		{"wait.topic", step.Wait.Topic},
	}
	for _, a := range step.Wait.Match {
		fields = append(fields, templateField{"wait.match.expected", a.Expected})
	}
	for _, a := range step.Assertions {
		fields = append(fields, templateField{"assertions.expected", a.Expected})
	}
	return fields
}

// Templates returns the text of every templated field of every step, in step
// order, skipping empty ones. Checks that need to know which parameters a case
// reads walk this instead of knowing the step layout.
func (c Case) Templates() []string {
	var out []string
	for _, step := range c.Steps {
		for _, f := range stepTemplates(step) {
			if f.text != "" {
				out = append(out, f.text)
			}
		}
	}
	return out
}

// legacyFault reports the first {{inputs.x}} / {{env.x}} in s with what to
// write instead, or "" if there is none.
func legacyFault(s string) string {
	for _, m := range templateExprRe.FindAllStringSubmatch(s, -1) {
		expr := strings.TrimSpace(m[1])
		if _, repl, ok := vars.LegacyRoot(expr); ok {
			_, rest, _ := strings.Cut(expr, ".")
			return msgLegacyRoot(expr, repl+"."+rest)
		}
	}
	return ""
}

// templateExprRe matches one {{…}} expression, the same shape vars renders.
var templateExprRe = regexp.MustCompile(`\{\{(.+?)\}\}`)

// templateFault reports why a template string is malformed, or "" if it is fine.
//
// 只检测真正未闭合的 {{，绝不从一个「孤立的」}} 反推错误：}} 正是普通嵌套
// JSON 的收尾方式（`{"data":{"ttl":60}}`），而嵌套 JSON 是这个工具最主流的
// payload 形状。反推一次就会让这类用例根本加载不了。
func templateFault(s string) string {
	for i := 0; i < len(s); {
		open := strings.Index(s[i:], "{{")
		if open < 0 {
			return ""
		}
		rest := s[i+open+2:]
		end := strings.Index(rest, "}}")
		if end < 0 {
			return msgUnclosedTemplate()
		}
		if strings.TrimSpace(rest[:end]) == "" {
			return msgEmptyTemplate()
		}
		if strings.Contains(rest[:end], "{{") {
			return msgUnclosedTemplate()
		}
		i = i + open + 2 + end + 2
	}
	return ""
}

// ResolveInputs merges user-given values with defaults and checks required inputs.
//
// 规则只有一条，界面、绑定层和这里都用它：有效值 = 给了这个键就用给的值，
// 没给才落到默认值；「必填」指的是有效值非空。
//
// 判「键存在」而不判「有值」会放过一个被清空的必填框：`--input sn=` 和界面上
// 清空的输入框都会一路通到引擎，把 devices/{{sn}}/battery 渲染成
// devices//battery，发给「没有设备」这个地址。如果该用例的断言恰好不依赖它，
// 这次运行会在什么都没测到的情况下报绿。
//
// 空值不回落到默认值也是有意的：界面上那个框显示的就是空，运行却偷偷用默认值
// 跑，是另一种「界面说一套、实际跑另一套」。
func (c Case) ResolveInputs(given map[string]string) (map[string]string, error) {
	result := make(map[string]string, len(c.Inputs))

	for _, inp := range c.Inputs {
		v, ok := given[inp.Name]
		if !ok {
			v = inp.Default
		}
		if inp.Required && v == "" {
			return nil, errors.New(msgMissingInput(inp.Label))
		}
		if !ok && v == "" {
			// 没给也没默认值的非必填项：保持键缺席，与此前的行为一致。
			continue
		}
		result[inp.Name] = v
	}

	return result, nil
}

// FilterByTags returns cases matching any of the given tags (union).
// Empty tags returns all cases.
func (s *Suite) FilterByTags(tags []string) []Case {
	if len(tags) == 0 {
		return s.Cases
	}

	tagSet := make(map[string]struct{}, len(tags))
	for _, t := range tags {
		tagSet[t] = struct{}{}
	}

	var result []Case
	for _, c := range s.Cases {
		for _, ct := range c.Tags {
			if _, ok := tagSet[ct]; ok {
				result = append(result, c)
				break
			}
		}
	}
	return result
}

// Case looks up a case by ID.
func (s *Suite) Case(id string) (Case, bool) {
	for _, c := range s.Cases {
		if c.ID == id {
			return c, true
		}
	}
	return Case{}, false
}

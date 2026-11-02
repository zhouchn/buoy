// Package suite defines the YAML case-file model for Buoy test cases.
package suite

import (
	"errors"
	"fmt"
	"strings"

	"github.com/morn/buoy/core/assert"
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

func msgBadTemplate(caseID, stepName, field, text, reason string) string {
	return fmt.Sprintf("用例 %s 步骤 %q 的 %s 模板有误: %s（%s）", caseID, stepName, field, reason, text)
}

func msgUnclosedTemplate() string {
	return "有 {{ 没有对应的 }}"
}

func msgUnopenedTemplate() string {
	return "有 }} 没有对应的 {{"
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
	Name        string `yaml:"name"`
	Label       string `yaml:"label"`
	Description string `yaml:"description"`
	Default     string `yaml:"default"`
	Required    bool   `yaml:"required"`
}

// Publish describes the message to send in a step.
type Publish struct {
	Topic   string `yaml:"topic"`
	Payload string `yaml:"payload"`
	QoS     byte   `yaml:"qos"`
	Retain  bool   `yaml:"retain"`
	Codec   string `yaml:"codec"`
}

// Wait describes what to wait for after publishing.
type Wait struct {
	Verifier   string             `yaml:"verifier"` // "" 视为 "mqtt"
	Mode       string             `yaml:"mode"`     // "subscribe" | "correlation"
	Topic      string             `yaml:"topic"`    // subscribe 模式的订阅 topic
	Match      []assert.Assertion `yaml:"match"`    // subscribe 模式下用于认领消息的内容特征
	Codec      string             `yaml:"codec"`    // 响应解码方式，"" 视为 "json"
	TimeoutMS  *int               `yaml:"timeoutMs"`
	ExpectNone bool               `yaml:"expectNone"`
}

// Step is one publish-wait-assert cycle.
type Step struct {
	Name       string             `yaml:"name"`
	Publish    Publish            `yaml:"publish"`
	Wait       Wait               `yaml:"wait"`
	Assertions []assert.Assertion `yaml:"assertions"`
}

// Case is a single test case with ordered steps.
type Case struct {
	ID          string   `yaml:"id"`
	Name        string   `yaml:"name"`
	Description string   `yaml:"description"`
	Tags        []string `yaml:"tags"`
	Inputs      []Input  `yaml:"inputs"`
	Steps       []Step   `yaml:"steps"`
}

// Suite is the top-level container loaded from a YAML file.
type Suite struct {
	Name  string `yaml:"name"`
	Cases []Case `yaml:"cases"`
}

// Validate checks that a case is well-formed.
func (c Case) Validate() error {
	if len(c.Steps) == 0 {
		return errors.New(msgNoSteps(c.ID))
	}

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
		fields := []struct{ name, text string }{
			{"publish.topic", step.Publish.Topic},
			{"publish.payload", step.Publish.Payload},
			{"wait.topic", step.Wait.Topic},
		}
		for _, a := range step.Wait.Match {
			fields = append(fields, struct{ name, text string }{"wait.match.expected", a.Expected})
		}
		for _, a := range step.Assertions {
			fields = append(fields, struct{ name, text string }{"assertions.expected", a.Expected})
		}
		for _, f := range fields {
			if reason := templateFault(f.text); reason != "" {
				return errors.New(msgBadTemplate(c.ID, step.Name, f.name, f.text, reason))
			}
		}
	}

	return nil
}

// templateFault reports why a template string is malformed, or "" if it is fine.
func templateFault(s string) string {
	for i := 0; i < len(s); {
		open := strings.Index(s[i:], "{{")
		closeAt := strings.Index(s[i:], "}}")
		if open < 0 {
			if closeAt >= 0 {
				return msgUnopenedTemplate()
			}
			return ""
		}
		if closeAt >= 0 && closeAt < open {
			return msgUnopenedTemplate()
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
func (c Case) ResolveInputs(given map[string]string) (map[string]string, error) {
	result := make(map[string]string, len(c.Inputs))

	for _, inp := range c.Inputs {
		if v, ok := given[inp.Name]; ok {
			result[inp.Name] = v
			continue
		}
		if inp.Default != "" {
			result[inp.Name] = inp.Default
			continue
		}
		if inp.Required {
			return nil, errors.New(msgMissingInput(inp.Label))
		}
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

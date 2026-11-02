package valpath

import (
	"testing"

	"github.com/morn/buoy/core/message"
)

func TestFormat(t *testing.T) {
	cases := []struct {
		name string
		in   any
		want string
	}{
		{"大整数", float64(1762070400000), "1762070400000"},
		{"超过 2^53 的序列号", float64(1.2345678901234567e19), "12345678901234567000"},
		{"小数", 2.5, "2.5"},
		{"零", float64(0), "0"},
		{"负整数", float64(-7), "-7"},
		{"字符串", "abc", "abc"},
		{"布尔", true, "true"},
		{"空值", nil, "null"},
		{"对象", map[string]any{"b": "x", "a": float64(1)}, `{"a":1,"b":"x"}`},
		{"数组", []any{float64(1), "two", nil}, `[1,"two",null]`},
		{"嵌套", map[string]any{"a": []any{map[string]any{"ts": float64(1762070400000)}}}, `{"a":[{"ts":1762070400000}]}`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := Format(c.in); got != c.want {
				t.Errorf("Format(%v) = %q, 期望 %q", c.in, got, c.want)
			}
		})
	}
}

func TestLookupMessage(t *testing.T) {
	m := &message.Message{
		Topic:      "data/SN1/status",
		Body:       map[string]any{"items": []any{map[string]any{"id": float64(7)}}, "ts": float64(1762070400000)},
		Properties: map[string]string{"a.b": "literal", "trace": "t1"},
	}

	if v, err := LookupMessage([]string{"topic"}, m); err != nil || v != "data/SN1/status" {
		t.Errorf("topic: %v, %v", v, err)
	}
	if v, err := LookupMessage([]string{"body", "items", "0", "id"}, m); err != nil || v != float64(7) {
		t.Errorf("body.items.0.id: %v, %v", v, err)
	}
	if v, err := LookupMessage([]string{"properties", "trace"}, m); err != nil || v != "t1" {
		t.Errorf("properties.trace: %v, %v", v, err)
	}

	// topic.x 必须报错，不能静悄悄返回整个 topic（assert 以前就是这样）。
	if v, err := LookupMessage([]string{"topic", "x"}, m); err == nil {
		t.Errorf("topic.x 期望报错，实际返回 %v", v)
	}
	// properties.a.b 不能被当成一个名叫 "a.b" 的键（assert 以前用 SplitN 就是这样）。
	if v, err := LookupMessage([]string{"properties", "a", "b"}, m); err == nil {
		t.Errorf("properties.a.b 期望报错，实际返回 %v", v)
	}
	if _, err := LookupMessage([]string{"body", "nope"}, m); err == nil {
		t.Error("body.nope 期望报错")
	}
	if _, err := LookupMessage([]string{"headers"}, m); err == nil {
		t.Error("未知消息字段期望报错")
	}
}

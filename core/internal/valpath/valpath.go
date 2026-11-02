// Package valpath holds the one canonical value formatter and the one
// container traversal used by both core/vars and core/assert.
//
// 这两件事以前在两个包里各写了一份：vars 用 fmt.Sprintf("%v") 把 JSON 数字
// 渲染成 1.7620704e+12，assert 却渲染成 1762070400000。测试工具里一个被悄悄
// 改写的值不会崩溃，它只会让断言比较错东西然后报绿。所以两边必须共用同一份。
package valpath

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/morn/buoy/core/message"
)

// Format renders a decoded JSON value as the single canonical string used
// everywhere in Buoy: templates, assertion expected/actual, and reports.
//
//	float64 整数   → 1762070400000（绝不写成 1.7620704e+12）
//	float64 小数   → 2.5
//	string        → 原样
//	bool          → true / false
//	nil           → null
//	object/array  → JSON（绝不是 Go 的 map[a:1] 语法）
func Format(v any) string {
	switch t := v.(type) {
	case nil:
		return "null"
	case string:
		return t
	case bool:
		return strconv.FormatBool(t)
	case float64:
		// 'f' 永不使用指数形式；精度 -1 取能够原样回读的最短表示。
		return strconv.FormatFloat(t, 'f', -1, 64)
	case float32:
		return strconv.FormatFloat(float64(t), 'f', -1, 32)
	case json.Number:
		return t.String()
	case map[string]any, []any:
		if b, err := json.Marshal(t); err == nil {
			return string(b)
		}
		return fmt.Sprintf("%v", t)
	default:
		return fmt.Sprintf("%v", t)
	}
}

// Error describes a traversal failure at one path segment. Callers wrap it
// into their own package-level error type so the user sees the full path.
type Error struct {
	Consumed string // 已经走通的片段，用 "." 连接
	Segment  string // 走不通的那一段
	Reason   string // 面向非研发的原因
}

func (e *Error) Error() string {
	if e.Consumed == "" {
		return fmt.Sprintf("%s: %s", e.Segment, e.Reason)
	}
	return fmt.Sprintf("%s.%s: %s", e.Consumed, e.Segment, e.Reason)
}

// Traverse walks parts into nested map[string]any / []any containers.
// Numeric segments index arrays; everything else is an object key.
func Traverse(parts []string, current any) (any, error) {
	for i, seg := range parts {
		consumed := strings.Join(parts[:i], ".")
		if current == nil {
			return nil, &Error{Consumed: consumed, Segment: seg, Reason: "上一级的值为空（null），无法继续取字段"}
		}
		switch c := current.(type) {
		case map[string]any:
			v, ok := c[seg]
			if !ok {
				return nil, &Error{Consumed: consumed, Segment: seg, Reason: fmt.Sprintf("对象里没有字段 %q", seg)}
			}
			current = v
		case []any:
			idx, err := strconv.Atoi(seg)
			if err != nil {
				return nil, &Error{Consumed: consumed, Segment: seg, Reason: fmt.Sprintf("数组下标 %q 不是数字", seg)}
			}
			if idx < 0 || idx >= len(c) {
				return nil, &Error{Consumed: consumed, Segment: seg, Reason: fmt.Sprintf("数组下标 %d 越界（长度为 %d）", idx, len(c))}
			}
			current = c[idx]
		default:
			return nil, &Error{Consumed: consumed, Segment: seg, Reason: fmt.Sprintf("%s 不是对象也不是数组，无法取字段 %q", Format(current), seg)}
		}
	}
	return current, nil
}

// ---------------------------------------------------------------------------
// Message field lookup (shared by core/vars and core/assert)
// ---------------------------------------------------------------------------

// LookupMessage resolves a path such as ["body","items","0","id"],
// ["topic"] or ["properties","trace-id"] against a message.
//
// 以前 vars 和 assert 各有一份：assert 的 properties 用 SplitN 切两段，
// 于是 properties.a.b 会去找一个名叫 "a.b" 的键；topic.x 在 vars 里报错、
// 在 assert 里却静悄悄返回整个 topic。共用一份就不会再各说各话。
func LookupMessage(parts []string, m *message.Message) (any, error) {
	if len(parts) == 0 {
		return nil, &Error{Segment: "", Reason: "需要指定 body、topic 或 properties"}
	}
	switch parts[0] {
	case "topic":
		if len(parts) > 1 {
			return nil, &Error{Consumed: "topic", Segment: parts[1], Reason: "topic 是一个字符串，不能再往下取字段"}
		}
		return m.Topic, nil
	case "body":
		if len(parts) == 1 {
			return m.Body, nil
		}
		v, err := Traverse(parts[1:], m.Body)
		if err != nil {
			return nil, prefixErr("body", err)
		}
		return v, nil
	case "properties":
		if len(parts) == 1 {
			return nil, &Error{Segment: "properties", Reason: "需要在 properties 后面指定属性名"}
		}
		if len(parts) > 2 {
			return nil, &Error{Consumed: "properties." + parts[1], Segment: parts[2], Reason: "消息属性是字符串，不能再往下取字段"}
		}
		if m.Properties == nil {
			return nil, &Error{Consumed: "properties", Segment: parts[1], Reason: "这条消息没有任何属性"}
		}
		v, ok := m.Properties[parts[1]]
		if !ok {
			return nil, &Error{Consumed: "properties", Segment: parts[1], Reason: fmt.Sprintf("消息里没有属性 %q", parts[1])}
		}
		return v, nil
	default:
		return nil, &Error{Segment: parts[0], Reason: fmt.Sprintf("无法识别的消息字段 %q（可用: topic、body、properties）", parts[0])}
	}
}

func prefixErr(prefix string, err error) error {
	var e *Error
	if errors.As(err, &e) {
		consumed := prefix
		if e.Consumed != "" {
			consumed = prefix + "." + e.Consumed
		}
		return &Error{Consumed: consumed, Segment: e.Segment, Reason: e.Reason}
	}
	return err
}

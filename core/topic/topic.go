// Package topic is MQTT topic filter matching, with no dependencies: the
// verifier, the message stream and the topic format rules all match on it.
package topic

import "strings"

// Match reports whether a received topic matches an MQTT topic filter.
//
// MQTT 通配语义：
//   - "+" 匹配恰好一层（可以是空串那一层）
//   - "#" 只能出现在最后一段，匹配剩下的零层或多层
//   - 其余按层精确比较
//
// 空过滤器表示"本步骤没有声明 wait.topic"，不做过滤。
//
// 这里不引入第三方依赖：规则只有三条，自己写一份带测试的小函数比拉一个
// 库更便宜，也更容易在报告里解释。
func Match(filter, topic string) bool {
	if filter == "" {
		return true
	}
	f := strings.Split(filter, "/")
	t := strings.Split(topic, "/")

	for i, seg := range f {
		if seg == "#" {
			// "#" 必须是最后一段，否则不是合法过滤器。
			if i != len(f)-1 {
				return false
			}
			// 匹配剩下的零层或多层。
			return true
		}
		if i >= len(t) {
			return false
		}
		if seg == "+" {
			continue
		}
		if seg != t[i] {
			return false
		}
	}
	return len(f) == len(t)
}

// ValidFilter reports whether filter is a well-formed MQTT topic filter:
// not empty, "+" and "#" only as whole levels, "#" only as the last one.
func ValidFilter(filter string) bool {
	if filter == "" {
		return false
	}
	levels := strings.Split(filter, "/")
	for i, l := range levels {
		switch {
		case l == "#":
			if i != len(levels)-1 {
				return false
			}
		case l == "+":
		case strings.ContainsAny(l, "+#"):
			return false
		}
	}
	return true
}

// ValidName reports whether name can be published to: not empty, no
// wildcards — 带了的话 broker 会直接断开连接 — and no NUL.
func ValidName(name string) bool {
	return name != "" && !strings.ContainsAny(name, "+#\x00")
}

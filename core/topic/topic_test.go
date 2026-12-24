package topic

import "testing"

// C2: 引擎会把一条用例所有步骤的 wait topic 一次性订阅到同一条连接上，
// 所有消息汇入同一个 Incoming() 通道。验证器必须按 topic 分辨消息，
// 否则步骤 1 会认领步骤 2 的响应，而步骤 3（expectNone）会认领上一步的
// 残留消息并报出一个归错 topic 的失败。
func TestMatch(t *testing.T) {
	cases := []struct {
		filter, topic string
		want          bool
	}{
		// 精确匹配
		{"data/SN1/status", "data/SN1/status", true},
		{"data/SN1/status", "data/SN2/status", false},
		{"data/SN1/status", "data/SN1/status/extra", false},
		{"data/SN1/status", "data/SN1", false},

		// 单层通配 +
		{"data/+/status", "data/SN1/status", true},
		{"data/+/status", "data/SN1/sub/status", false},
		{"data/+/status", "data//status", true},
		{"+", "data", true},
		{"+", "data/x", false},
		{"data/+", "data/SN1", true},
		{"data/+", "data", false},

		// 多层通配 #（只能在末尾，匹配零层或多层）
		{"error/SN1/#", "error/SN1/fatal", true},
		{"error/SN1/#", "error/SN1/a/b/c", true},
		{"error/SN1/#", "error/SN1", true},
		{"error/SN1/#", "error/SN2/fatal", false},
		{"#", "anything/at/all", true},
		{"#", "a", true},

		// 组合
		{"data/+/#", "data/SN1/a/b", true},
		{"data/+/#", "data/SN1", true},
		{"data/+/#", "data", false},

		// 空过滤器：没有声明 wait.topic，不做 topic 过滤
		{"", "whatever", true},

		// 非末尾的 # 不是合法过滤器，不匹配任何东西（校验在装载期，这里兜底）
		{"a/#/b", "a/x/b", false},
	}
	for _, c := range cases {
		if got := Match(c.filter, c.topic); got != c.want {
			t.Errorf("Match(%q, %q) = %v, 期望 %v", c.filter, c.topic, got, c.want)
		}
	}
}

func TestValidFilter(t *testing.T) {
	for _, f := range []string{"a", "a/b", "a/+/c", "+", "#", "a/#", "+/+/#", "a//b"} {
		if !ValidFilter(f) {
			t.Errorf("ValidFilter(%q) = false, want true", f)
		}
	}
	for _, f := range []string{"", "a/#/b", "a/b#", "a+/b", "a/+b"} {
		if ValidFilter(f) {
			t.Errorf("ValidFilter(%q) = true, want false", f)
		}
	}
}

func TestValidName(t *testing.T) {
	for name, want := range map[string]bool{
		"a/b": true, "/": true, "设备/1": true,
		"": false, "a/+/b": false, "a/#": false, "a+b": false, "a\x00b": false,
	} {
		if got := ValidName(name); got != want {
			t.Errorf("ValidName(%q) = %v", name, got)
		}
	}
}

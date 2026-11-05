package report

import (
	"bytes"
	"encoding/json"
	"testing"
	"time"

	"github.com/morn/buoy/core/engine"
)

// TestDialedSurvivesJSONRoundTrip：拨号与否必须落在存档里。
//
// 这个事实此前只存在于实时事件流里，于是从磁盘重建泳道的消费方会把每一格都
// 当成「从未拨号」，按整条轴铺满。写出再读回之后 Dialed 必须原样保持。
//
// 字段不许带 omitempty——与 param_set_id 同一裁决：持久化格式里「字段缺席」
// 和「字段为 false」不该是同一件事。存档的读者必须能分辨「这一格没拨号」和
// 「这是一份还不知道拨号与否的旧存档」。
func TestDialedSurvivesJSONRoundTrip(t *testing.T) {
	eu := map[string]string{"region": "欧洲", "env": "线上"}
	us := map[string]string{"region": "美国", "env": "线上"}

	dialed := psCase("tgt-eu", "c1", "set-a", eu, false, psFailStep("verify", "ttl 不对"))
	dialed.Connection.Dialed = true
	dialed.Connection.Elapsed = 300 * time.Millisecond

	// 受保护未解锁：没拨号，Elapsed 没有意义。
	blocked := psCase("tgt-us", "c1", "set-a", us, true)
	blocked.Connection = engine.ConnResult{TargetID: "tgt-us", Status: engine.Blocked}
	blocked.Status = engine.Blocked
	blocked.Note = "受保护未解锁"

	rep := psReport(dialed, blocked)

	var buf bytes.Buffer
	if err := WriteJSON(&buf, rep, nil); err != nil {
		t.Fatalf("WriteJSON: %v", err)
	}

	var got struct {
		Cases []struct {
			TargetID   string `json:"target_id"`
			Connection struct {
				Dialed    bool `json:"dialed"`
				Connected bool `json:"connected"`
			} `json:"connection"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(buf.Bytes(), &got); err != nil {
		t.Fatalf("Unmarshal: %v\n%s", err, buf.String())
	}
	if len(got.Cases) != 2 {
		t.Fatalf("期望 2 条结果，实际 %d: %s", len(got.Cases), buf.String())
	}

	byTarget := map[string]bool{}
	for _, c := range got.Cases {
		byTarget[c.TargetID] = c.Connection.Dialed
	}
	if !byTarget["tgt-eu"] {
		t.Errorf("拨号失败那一格读回来 dialed = false:\n%s", buf.String())
	}
	if byTarget["tgt-us"] {
		t.Errorf("从未拨号那一格读回来 dialed = true:\n%s", buf.String())
	}

	// dialed 这个键必须始终在场，包括它为 false 的时候。
	var raw struct {
		Cases []struct {
			Connection map[string]json.RawMessage `json:"connection"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(buf.Bytes(), &raw); err != nil {
		t.Fatalf("Unmarshal(raw): %v", err)
	}
	for i, c := range raw.Cases {
		v, ok := c.Connection["dialed"]
		if !ok {
			t.Fatalf("cases[%d].connection 没有 dialed 键（omitempty?）:\n%s", i, buf.String())
		}
		if string(v) != "true" && string(v) != "false" {
			t.Fatalf("cases[%d].connection.dialed = %s，期望布尔值", i, v)
		}
	}
}

package report

import (
	"bytes"
	"reflect"
	"testing"
	"time"

	"github.com/morn/buoy/core/assert"
	"github.com/morn/buoy/core/engine"
	"github.com/morn/buoy/core/message"
)

// 历史靠它重画泳道、详情和对比：这些页面用到的字段一个都不能在存盘时丢。
func TestReadJSONRoundTrip(t *testing.T) {
	rep := engine.RunReport{
		StartedAt: time.Date(2026, 12, 24, 14, 33, 0, 0, time.Local), Elapsed: 1200 * time.Millisecond,
		Cases: []engine.CaseRun{
			{EnvID: "a", EnvName: "甲", EnvLabels: map[string]string{"region": "cn"}, CaseID: "c1", Client: "cl", ClientName: "设备", ClientRole: "主机",
				Connection: engine.ConnResult{EnvID: "a", Dialed: true, Connected: true, Subscribed: true, Elapsed: 40 * time.Millisecond, Status: engine.Pass},
				Status:     engine.Fail, Elapsed: 90 * time.Millisecond,
				Steps: []engine.StepRun{{Name: "s", Elapsed: 50 * time.Millisecond, Status: engine.Fail, Error: "e", Detail: "d", SkippedUndecodable: 2,
					Sent:       &message.Message{Topic: "t", Raw: []byte{0xff, 0}},
					Received:   &message.Message{Topic: "r", Raw: []byte(`{"n":1}`), Body: map[string]any{"n": 1.0}, Properties: map[string]string{"k": "v"}},
					Assertions: []assert.Result{{Assertion: assert.Assertion{Path: "body.n", Kind: assert.Equals}, Expected: "2", Actual: "1", Message: "m"}},
				}}},
			{EnvID: "b", CaseID: "c1", Connection: engine.ConnResult{EnvID: "b", Status: engine.Error, Error: "连不上", Detail: "refused"}, Status: engine.Error, Note: "n"},
		},
	}
	rep.Summary = engine.Summarize(rep.Cases)
	var b bytes.Buffer
	if err := WriteJSON(&b, rep, nil); err != nil {
		t.Fatal(err)
	}
	got, err := ReadJSON(&b)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, rep) {
		t.Errorf("读回来不一样\n got %+v\nwant %+v", got, rep)
	}
}

package assert

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/morn/buoy/core/message"
	"github.com/morn/buoy/core/vars"
)

func TestFields(t *testing.T) {
	var body any
	raw := `{"ts": 1762070400000, "ok": true, "meta": {"sn": "S1", "empty": null}, "list": [{"v": 2.5}], "a.b": 1}`
	if err := json.Unmarshal([]byte(raw), &body); err != nil {
		t.Fatal(err)
	}
	got := Fields(body)
	want := []Field{{"body.list.0.v", "2.5"}, {"body.meta.empty", "null"}, {"body.meta.sn", "S1"}, {"body.ok", "true"}, {"body.ts", "1762070400000"}}
	if !reflect.DeepEqual(got, want) { // a.b 用点分路径指不到，不列
		t.Errorf("got %v\nwant %v", got, want)
	}
	for _, f := range got {
		r, err := Evaluate(Assertion{Path: f.Path, Kind: Equals, Expected: f.Value}, &message.Message{Body: body}, vars.Scope{})
		if err != nil || !r.Passed {
			t.Errorf("%s 等于 %s 不成立: %+v %v", f.Path, f.Value, r, err)
		}
	}
	if got := Fields("纯文本"); !reflect.DeepEqual(got, []Field{{"body", "纯文本"}}) {
		t.Errorf("文本回包 %v", got)
	}
}

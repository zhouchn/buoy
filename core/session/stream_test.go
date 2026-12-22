package session

import (
	"errors"
	"testing"
	"time"

	"github.com/morn/buoy/core/codec"
	"github.com/morn/buoy/core/message"
	"github.com/morn/buoy/core/mqttx"
)

func recv(topic, payload string, corr ...string) Event {
	m := &message.Message{Topic: topic, Raw: []byte(payload), At: time.Now()}
	if len(corr) > 0 {
		m.CorrelationData = []byte(corr[0])
	}
	return Event{Kind: EvReceived, Msg: m}
}

func TestStreamLimitCountsDropped(t *testing.T) {
	st := NewStream(3)
	for _, p := range []string{"1", "2", "3", "4", "5"} {
		st.Apply(recv("t", p))
	}
	rs := st.Records()
	if len(rs) != 3 || string(rs[0].Raw) != "3" || string(rs[2].Raw) != "5" {
		t.Fatalf("Records = %v", rs)
	}
	if rs[0].Seq != 3 || rs[2].Seq != 5 {
		t.Errorf("seq 应单调、从 1 起：%d..%d", rs[0].Seq, rs[2].Seq)
	}
	if st.Dropped() != 2 {
		t.Errorf("Dropped = %d，想要 2", st.Dropped())
	}
	st.Apply(Event{Kind: EvOverflow, N: 4})
	if st.Dropped() != 6 {
		t.Errorf("加上溢出后 Dropped = %d，想要 6", st.Dropped())
	}
}

func TestReplyToSkipsExactEcho(t *testing.T) {
	st := NewStream(DefaultLimit)
	sent := st.AddSent(mqttx.PublishMsg{Topic: "a/b", Payload: []byte(`{"x":1}`)}, time.Now())
	st.Apply(recv("a/b", `{"x":1}`))
	st.Apply(recv("a/c", "ok"))
	got, ok := st.ReplyTo(sent)
	if r, _ := st.Get(got); !ok || r.Topic != "a/c" {
		t.Errorf("回显应被跳过，配到 %q", r.Topic)
	}
}

func TestReplyToSameTopicDifferentPayload(t *testing.T) {
	st := NewStream(DefaultLimit)
	sent := st.AddSent(mqttx.PublishMsg{Topic: "rpc", Payload: []byte(`{"q":1}`)}, time.Now())
	st.Apply(recv("rpc", `{"r":2}`))
	got, ok := st.ReplyTo(sent)
	if r, _ := st.Get(got); !ok || string(r.Raw) != `{"r":2}` {
		t.Errorf("同主题不同内容应配上，得到 ok=%v %q", ok, r.Raw)
	}
}

func TestReplyToByCorrelationData(t *testing.T) {
	st := NewStream(DefaultLimit)
	sent := st.AddSent(mqttx.PublishMsg{Topic: "req", Payload: []byte("q"), CorrelationData: []byte("c1")}, time.Now())
	st.Apply(recv("resp", "plain"))
	st.Apply(recv("resp", "other", "c2"))
	st.Apply(recv("resp", "mine", "c1"))
	got, ok := st.ReplyTo(sent)
	if r, _ := st.Get(got); !ok || string(r.Raw) != "mine" {
		t.Errorf("应按关联数据配到 mine，得到 %q", r.Raw)
	}
}

func TestReplyToNone(t *testing.T) {
	st := NewStream(DefaultLimit)
	sent := st.AddSent(mqttx.PublishMsg{Topic: "a"}, time.Now())
	if _, ok := st.ReplyTo(sent); ok {
		t.Error("没有收到任何消息却配上了")
	}
	if _, ok := st.ReplyTo(999); ok {
		t.Error("不存在的 seq 配上了")
	}
}

func TestPubAckSetsState(t *testing.T) {
	st := NewStream(DefaultLimit)
	a := st.AddSent(mqttx.PublishMsg{Topic: "a", QoS: 1}, time.Now())
	b := st.AddSent(mqttx.PublishMsg{Topic: "b", QoS: 1}, time.Now())
	if r, _ := st.Get(a); r.Pub != PubPending || r.Dir != Sent {
		t.Fatalf("新发的应是 Sent/PubPending: %+v", r)
	}
	if p := st.PendingPubs(); len(p) != 2 {
		t.Errorf("PendingPubs = %v", p)
	}
	st.Apply(Event{Kind: EvPubAck, Seq: a})
	st.Apply(Event{Kind: EvPubAck, Seq: b, Err: errors.New("超时")})
	if r, _ := st.Get(a); r.Pub != PubDone {
		t.Errorf("a = %v", r.Pub)
	}
	if r, _ := st.Get(b); r.Pub != PubFailed || r.PubErr != "超时" {
		t.Errorf("b = %v %q", r.Pub, r.PubErr)
	}
	if p := st.PendingPubs(); len(p) != 0 {
		t.Errorf("PendingPubs = %v", p)
	}
}

func TestSubRows(t *testing.T) {
	st := NewStream(DefaultLimit)
	if !st.AddSub("a/#", 1) || st.AddSub("a/#", 0) {
		t.Fatal("AddSub 应接受新的、拒绝重复的")
	}
	st.AddSub("deny", 0)
	if s := st.Subs(); len(s) != 2 || s[0].State != SubPending || s[0].QoS != 1 {
		t.Fatalf("Subs = %+v", s)
	}
	st.Apply(Event{Kind: EvSubAck, Topic: "a/#", Granted: 0})
	st.Apply(Event{Kind: EvSubAck, Topic: "deny", Err: &mqttx.SubscribeError{Topic: "deny", Reason: "无权限"}})
	s := st.Subs()
	if s[0].State != SubGranted || s[0].Granted != 0 {
		t.Errorf("a/# = %+v", s[0])
	}
	if s[1].State != SubDenied || s[1].Reason != "无权限" {
		t.Errorf("deny = %+v", s[1])
	}
	st.Apply(recv("a/x", "1"))
	st.Apply(recv("b", "2"))
	if n := st.SubCount("a/#"); n != 1 {
		t.Errorf("SubCount = %d", n)
	}
	st.RemoveSub("deny")
	if len(st.Subs()) != 1 {
		t.Errorf("RemoveSub 后 Subs = %+v", st.Subs())
	}
}

type failing struct{}

func (failing) Name() string                  { return "proto" }
func (failing) Decode([]byte) (any, error)    { return nil, errors.New("boom") }
func (failing) Encode(string) ([]byte, error) { return nil, nil }

func TestRedecodeUsesDecoder(t *testing.T) {
	st := NewStream(DefaultLimit)
	st.Apply(recv("t", `{"a":1}`))
	if r := st.Records()[0]; r.View.As != "json" || r.View.Line != `{"a":1}` {
		t.Fatalf("自动解码: %+v", r.View)
	}
	st.SetDecoder(func(string) codec.Codec { return failing{} })
	if r := st.Records()[0]; r.View.Err == "" {
		t.Errorf("换解码器后应重算并报失败: %+v", r.View)
	}
}

// 详情全文用到才算，按同一个解码器（review I3）。
func TestStreamFull(t *testing.T) {
	st := NewStream(DefaultLimit)
	st.Apply(recv("t", `{"a":1}`))
	if got := st.Full(1); got != "{\n  \"a\": 1\n}" {
		t.Errorf("Full = %q", got)
	}
	if got := st.Full(99); got != "" {
		t.Errorf("不存在的 seq 的 Full = %q", got)
	}
}

func TestSubPauseResume(t *testing.T) {
	st := NewStream(DefaultLimit)
	st.AddSub("a/#", 1)
	st.Apply(Event{Kind: EvSubAck, Topic: "a/#", Granted: 1})
	st.Apply(recv("a/x", "1"))
	if !st.PauseSub("a/#") || st.PauseSub("a/#") || st.PauseSub("none") {
		t.Fatal("PauseSub 应只对订阅中的那条生效一次")
	}
	if s := st.Subs()[0]; s.State != SubPaused || s.QoS != 1 {
		t.Fatalf("暂停后 = %+v", s)
	}
	if st.SubCount("a/#") != 1 {
		t.Error("暂停不该丢掉已收的条数")
	}
	// 暂停前发出的订阅迟到的 SubAck 不能把它改回订阅中。
	st.Apply(Event{Kind: EvSubAck, Topic: "a/#", Granted: 1})
	if st.Subs()[0].State != SubPaused {
		t.Error("迟到的 SubAck 改掉了暂停")
	}
	if !st.ResumeSub("a/#") || st.ResumeSub("a/#") {
		t.Fatal("ResumeSub 应只对暂停的那条生效一次")
	}
	if st.Subs()[0].State != SubPending {
		t.Errorf("恢复后应等 SubAck: %+v", st.Subs()[0])
	}
}

func TestSubSetQoS(t *testing.T) {
	st := NewStream(DefaultLimit)
	st.AddSub("a", 0)
	st.Apply(Event{Kind: EvSubAck, Topic: "a", Granted: 0})
	if st.SetSubQoS("a", 0) || st.SetSubQoS("none", 1) {
		t.Fatal("QoS 没变或没有这条时不该改")
	}
	if !st.SetSubQoS("a", 2) {
		t.Fatal("SetSubQoS 没生效")
	}
	if s := st.Subs()[0]; s.QoS != 2 || s.State != SubPending {
		t.Errorf("订着的改 QoS 应回到订阅中: %+v", s)
	}
	st.PauseSub("a")
	st.SetSubQoS("a", 1)
	if s := st.Subs()[0]; s.QoS != 1 || s.State != SubPaused {
		t.Errorf("暂停的改 QoS 应仍暂停: %+v", s)
	}
}

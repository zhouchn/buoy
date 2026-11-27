package verify

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/morn/buoy/core/assert"
	"github.com/morn/buoy/core/codec"
	"github.com/morn/buoy/core/message"
	"github.com/morn/buoy/core/mqttx"
	"github.com/morn/buoy/core/suite"
	"github.com/morn/buoy/core/vars"
)

// ---------------------------------------------------------------------------
// fakeClient — hand-controlled mqttx.Client for deterministic tests
// ---------------------------------------------------------------------------

type fakeClient struct {
	incoming chan *message.Message
}

func newFakeClient() *fakeClient {
	return &fakeClient{incoming: make(chan *message.Message, 256)}
}

func (f *fakeClient) Subscribe(_ context.Context, _ string, q byte) (byte, error) { return q, nil }
func (f *fakeClient) Unsubscribe(_ context.Context, _ string) error               { return nil }
func (f *fakeClient) Dropped() uint64                                             { return 0 }
func (f *fakeClient) Done() <-chan struct{}                                       { return nil }
func (f *fakeClient) Err() error                                                  { return nil }
func (f *fakeClient) Publish(_ context.Context, _ mqttx.PublishMsg) error         { return nil }
func (f *fakeClient) Incoming() <-chan *message.Message                           { return f.incoming }
func (f *fakeClient) Close() error                                                { return nil }

// send pushes a message into the fake incoming channel.
func (f *fakeClient) send(m *message.Message) { f.incoming <- m }

// ---------------------------------------------------------------------------
// helpers
// ---------------------------------------------------------------------------

func newMsg(topic string, raw []byte, correlation []byte) *message.Message {
	return &message.Message{
		Topic:           topic,
		Raw:             raw,
		CorrelationData: correlation,
		At:              time.Now(),
	}
}

// ---------------------------------------------------------------------------
// Tests
// ---------------------------------------------------------------------------

func TestCorrelationModeClaimsMatchingMessage(t *testing.T) {
	fc := newFakeClient()
	corr := []byte("step-1-corr")
	fc.send(newMsg("reply/topic", []byte(`{"status":"ok"}`), corr))

	v := &MQTT{}
	out, err := v.Verify(context.Background(), Request{
		Client:      fc,
		Wait:        suite.Wait{Mode: "correlation"},
		Correlation: corr,
		Timeout:     500 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if out.TimedOut {
		t.Fatal("expected message to be claimed, got timeout")
	}
	if out.Message == nil {
		t.Fatal("expected non-nil message")
	}
	if !bytes.Equal(out.Message.CorrelationData, corr) {
		t.Fatalf("correlation mismatch: got %x, want %x", out.Message.CorrelationData, corr)
	}
	if out.Message.Body == nil {
		t.Fatal("expected decoded Body, got nil")
	}
}

func TestCorrelationModeIgnoresOtherCorrelation(t *testing.T) {
	fc := newFakeClient()
	myCorr := []byte("my-step")
	otherCorr := []byte("other-step")

	// Wrong correlation first, then correct one.
	fc.send(newMsg("reply/topic", []byte(`{"who":"other"}`), otherCorr))
	fc.send(newMsg("reply/topic", []byte(`{"who":"me"}`), myCorr))

	v := &MQTT{}
	out, err := v.Verify(context.Background(), Request{
		Client:      fc,
		Wait:        suite.Wait{Mode: "correlation"},
		Correlation: myCorr,
		Timeout:     500 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if out.TimedOut {
		t.Fatal("wrong correlation message should be ignored; expected to claim the correct one")
	}
	if out.Message == nil {
		t.Fatal("expected non-nil message")
	}
	body, ok := out.Message.Body.(map[string]any)
	if !ok {
		t.Fatalf("expected map body, got %T", out.Message.Body)
	}
	if body["who"] != "me" {
		t.Fatalf("claimed wrong message: body.who = %v, want \"me\"", body["who"])
	}
}

func TestSubscribeModeClaimsByMatchAssertions(t *testing.T) {
	fc := newFakeClient()
	fc.send(newMsg("device/status", []byte(`{"device_id":"dev-1","online":true}`), nil))

	v := &MQTT{}
	out, err := v.Verify(context.Background(), Request{
		Client: fc,
		Wait: suite.Wait{
			Mode:  "subscribe",
			Topic: "device/status",
			Match: []assert.Assertion{
				{Path: "body.device_id", Kind: assert.Equals, Expected: "dev-1"},
			},
		},
		Scope:   vars.Scope{},
		Timeout: 500 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if out.TimedOut {
		t.Fatal("expected message to be claimed, got timeout")
	}
	if out.Message == nil {
		t.Fatal("expected non-nil message")
	}
	body, ok := out.Message.Body.(map[string]any)
	if !ok {
		t.Fatalf("expected map body, got %T", out.Message.Body)
	}
	if body["device_id"] != "dev-1" {
		t.Fatalf("wrong device_id: %v", body["device_id"])
	}
}

func TestSubscribeModeIgnoresCrosstalk(t *testing.T) {
	fc := newFakeClient()

	// Crosstalk first, then correct message.
	fc.send(newMsg("device/status", []byte(`{"device_id":"dev-other","online":false}`), nil))
	fc.send(newMsg("device/status", []byte(`{"device_id":"dev-1","online":true}`), nil))

	v := &MQTT{}
	out, err := v.Verify(context.Background(), Request{
		Client: fc,
		Wait: suite.Wait{
			Mode:  "subscribe",
			Topic: "device/status",
			Match: []assert.Assertion{
				{Path: "body.device_id", Kind: assert.Equals, Expected: "dev-1"},
			},
		},
		Scope:   vars.Scope{},
		Timeout: 500 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if out.TimedOut {
		t.Fatal("crosstalk message should be ignored; expected to claim the correct one")
	}
	if out.Message == nil {
		t.Fatal("expected non-nil message")
	}
	body, ok := out.Message.Body.(map[string]any)
	if !ok {
		t.Fatalf("expected map body, got %T", out.Message.Body)
	}
	if body["device_id"] != "dev-1" {
		t.Fatalf("claimed wrong message: device_id = %v, want dev-1", body["device_id"])
	}
}

func TestTimeoutProducesTimedOut(t *testing.T) {
	fc := newFakeClient()

	v := &MQTT{}
	out, err := v.Verify(context.Background(), Request{
		Client:      fc,
		Wait:        suite.Wait{Mode: "correlation"},
		Correlation: []byte("nobody-sends-this"),
		Timeout:     50 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !out.TimedOut {
		t.Fatal("expected TimedOut to be true")
	}
	if out.Message != nil {
		t.Fatal("expected nil message on timeout")
	}
	if out.Elapsed < 50*time.Millisecond {
		t.Fatalf("Elapsed %v is less than timeout 50ms", out.Elapsed)
	}
}

func TestExpectNoneReturnsNilOnSilence(t *testing.T) {
	fc := newFakeClient()

	v := &MQTT{}
	out, err := v.Verify(context.Background(), Request{
		Client: fc,
		Wait: suite.Wait{
			Mode:       "correlation",
			ExpectNone: true,
		},
		Correlation: []byte("quiet-corr"),
		Timeout:     50 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if out.Message != nil {
		t.Fatal("expected nil message when no message arrives during ExpectNone")
	}
	if out.TimedOut {
		t.Fatal("ExpectNone with silence should not report TimedOut")
	}
}

func TestExpectNoneReturnsMessageWhenOneArrives(t *testing.T) {
	fc := newFakeClient()
	corr := []byte("expect-none-corr")
	fc.send(newMsg("reply/topic", []byte(`{"bad":"surprise"}`), corr))

	timeout := 100 * time.Millisecond
	v := &MQTT{}
	out, err := v.Verify(context.Background(), Request{
		Client: fc,
		Wait: suite.Wait{
			Mode:       "correlation",
			ExpectNone: true,
		},
		Correlation: corr,
		Timeout:     timeout,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if out.Message == nil {
		t.Fatal("expected non-nil message when one arrives during ExpectNone")
	}
	if out.TimedOut {
		t.Fatal("should not report TimedOut when a message was claimed")
	}
	// ExpectNone must wait the full timeout even after claiming a message.
	if out.Elapsed < timeout {
		t.Fatalf("ExpectNone returned early: Elapsed %v < timeout %v", out.Elapsed, timeout)
	}
}

func TestDecodeFailureSkipsMessage(t *testing.T) {
	fc := newFakeClient()
	corr := []byte("decode-test")

	// First message: invalid payload (not JSON) — must be skipped.
	fc.send(newMsg("reply/topic", []byte{0xFF, 0xFE, 0x00, 0x01}, corr))
	// Second message: valid JSON — must be claimed.
	fc.send(newMsg("reply/topic", []byte(`{"status":"ok"}`), corr))

	v := &MQTT{}
	out, err := v.Verify(context.Background(), Request{
		Client:      fc,
		Wait:        suite.Wait{Mode: "correlation"},
		Correlation: corr,
		Timeout:     500 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if out.TimedOut {
		t.Fatal("decode failure should not cause timeout; valid message should be claimed")
	}
	if out.Message == nil {
		t.Fatal("expected non-nil message")
	}
	body, ok := out.Message.Body.(map[string]any)
	if !ok {
		t.Fatalf("expected map body, got %T", out.Message.Body)
	}
	if body["status"] != "ok" {
		t.Fatalf("claimed wrong message: status = %v, want \"ok\"", body["status"])
	}
	if out.SkippedUndecodable != 1 {
		t.Fatalf("SkippedUndecodable = %d, want 1", out.SkippedUndecodable)
	}
}

// ---------------------------------------------------------------------------
// C2: topic 过滤
// ---------------------------------------------------------------------------

// 同一条连接上预订阅了多个 topic，subscribe 模式且没有 match 条件时，
// 本步骤只能认领自己 wait.topic 上的消息。
func TestSubscribeModeIgnoresOtherTopic(t *testing.T) {
	fc := newFakeClient()
	fc.send(newMsg("reply/SN1/query", []byte(`{"status":"online"}`), nil))
	fc.send(newMsg("data/SN1/status", []byte(`{"action":"report"}`), nil))

	v := &MQTT{}
	out, err := v.Verify(context.Background(), Request{
		Client:  fc,
		Wait:    suite.Wait{Mode: "subscribe", Topic: "data/SN1/status"},
		Timeout: 500 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if out.TimedOut || out.Message == nil {
		t.Fatal("期望认领到 data/SN1/status 上的消息")
	}
	if out.Message.Topic != "data/SN1/status" {
		t.Errorf("认领了 %q，期望 data/SN1/status", out.Message.Topic)
	}
}

// wait.topic 带通配符时按 MQTT 语义匹配。
func TestSubscribeModeMatchesWildcardTopic(t *testing.T) {
	fc := newFakeClient()
	fc.send(newMsg("data/SN1/status", []byte(`{"a":1}`), nil))
	fc.send(newMsg("error/SN1/fatal/disk", []byte(`{"code":5}`), nil))

	v := &MQTT{}
	out, err := v.Verify(context.Background(), Request{
		Client:  fc,
		Wait:    suite.Wait{Mode: "subscribe", Topic: "error/SN1/#"},
		Timeout: 500 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if out.Message == nil || out.Message.Topic != "error/SN1/fatal/disk" {
		t.Fatalf("期望认领 error/SN1/fatal/disk，实际 %+v", out.Message)
	}
}

// Gap 4: subscribe 模式的 expectNone（sample.yaml 用的就是这个组合，
// 而且没有任何 match 过滤条件）。别的 topic 上的残留消息不能被认领，
// 否则会报出一个归错 topic 的失败。
func TestExpectNoneSubscribeModeIgnoresOtherTopic(t *testing.T) {
	fc := newFakeClient()
	fc.send(newMsg("data/SN1/status", []byte(`{"action":"report"}`), nil))

	v := &MQTT{}
	out, err := v.Verify(context.Background(), Request{
		Client:  fc,
		Wait:    suite.Wait{Mode: "subscribe", Topic: "error/SN1/#", ExpectNone: true},
		Timeout: 200 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if out.Message != nil {
		t.Errorf("期望没有认领任何消息，实际认领了 topic %q", out.Message.Topic)
	}
}

// expectNone 下本 topic 上真的来了消息，必须被认领以便上层判失败。
func TestExpectNoneSubscribeModeClaimsOwnTopic(t *testing.T) {
	fc := newFakeClient()
	fc.send(newMsg("error/SN1/fatal", []byte(`{"code":5}`), nil))

	v := &MQTT{}
	out, err := v.Verify(context.Background(), Request{
		Client:  fc,
		Wait:    suite.Wait{Mode: "subscribe", Topic: "error/SN1/#", ExpectNone: true},
		Timeout: 200 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if out.Message == nil || out.Message.Topic != "error/SN1/fatal" {
		t.Fatalf("期望认领 error/SN1/fatal，实际 %+v", out.Message)
	}
}

// ---------------------------------------------------------------------------
// I2: 编解码插槽以前只接在请求侧（suite.Publish 有 Codec，suite.Wait 没有），
// 注册一个 protobuf 编解码器能编请求、却永远解不了响应。
// ---------------------------------------------------------------------------

// rot13Codec 是一个只在测试里注册的非 JSON 编解码器。
type rot13Codec struct{}

func (rot13Codec) Name() string { return "test-rot13" }
func (rot13Codec) Decode(raw []byte) (any, error) {
	out := make([]byte, len(raw))
	for i, b := range raw {
		switch {
		case b >= 'a' && b <= 'z':
			out[i] = 'a' + (b-'a'+13)%26
		default:
			out[i] = b
		}
	}
	return map[string]any{"text": string(out)}, nil
}
func (rot13Codec) Encode(v any) ([]byte, error) { return []byte(fmt.Sprint(v)), nil }

func TestWaitCodecDecodesResponse(t *testing.T) {
	codec.Register(rot13Codec{})

	fc := newFakeClient()
	fc.send(newMsg("res/topic", []byte("uryyb"), nil))

	v := &MQTT{}
	out, err := v.Verify(context.Background(), Request{
		Client:  fc,
		Wait:    suite.Wait{Mode: "subscribe", Topic: "res/topic", Codec: "test-rot13"},
		Timeout: 500 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if out.Message == nil {
		t.Fatal("期望认领到消息")
	}
	body, ok := out.Message.Body.(map[string]any)
	if !ok || body["text"] != "hello" {
		t.Errorf("响应没有用 wait.codec 解码，Body = %#v", out.Message.Body)
	}
}

func TestWaitCodecUnknownIsReported(t *testing.T) {
	v := &MQTT{}
	_, err := v.Verify(context.Background(), Request{
		Client:  newFakeClient(),
		Wait:    suite.Wait{Mode: "subscribe", Topic: "x", Codec: "no-such-codec"},
		Timeout: 50 * time.Millisecond,
	})
	if err == nil {
		t.Fatal("期望报出编解码器不存在的错误")
	}
	if !strings.Contains(err.Error(), "no-such-codec") {
		t.Errorf("错误里应当点名 no-such-codec: %v", err)
	}
}

package verify

import (
	"bytes"
	"context"
	"testing"
	"time"

	"github.com/morn/buoy/core/assert"
	_ "github.com/morn/buoy/core/codec" // registers json codec via init()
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

func (f *fakeClient) Subscribe(_ context.Context, _ string, _ byte) error { return nil }
func (f *fakeClient) Publish(_ context.Context, _ mqttx.PublishMsg) error  { return nil }
func (f *fakeClient) Incoming() <-chan *message.Message                    { return f.incoming }
func (f *fakeClient) Close() error                                         { return nil }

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

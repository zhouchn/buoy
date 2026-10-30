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

// jsonMsg creates a message with JSON-encoded raw payload.
func jsonMsg(topic string, raw []byte, correlation []byte) *message.Message {
	return &message.Message{
		Topic:           topic,
		Raw:             raw,
		CorrelationData: correlation,
		At:              time.Now(),
	}
}

func mustJSON(v string) []byte { return []byte(v) }

// ---------------------------------------------------------------------------
// Tests
// ---------------------------------------------------------------------------

func TestCorrelationModeClaimsMatchingMessage(t *testing.T) {
	fc := newFakeClient()
	corr := []byte("step-1-corr")
	// Send matching message after a tiny delay so Verify is already reading.
	go func() {
		time.Sleep(5 * time.Millisecond)
		fc.send(jsonMsg("reply/topic", mustJSON(`{"status":"ok"}`), corr))
	}()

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
	// Body should be decoded (correlation mode also decodes before returning).
	if out.Message.Body == nil {
		t.Fatal("expected decoded Body, got nil")
	}
}

func TestCorrelationModeIgnoresOtherCorrelation(t *testing.T) {
	fc := newFakeClient()
	myCorr := []byte("my-step")
	otherCorr := []byte("other-step")

	go func() {
		time.Sleep(5 * time.Millisecond)
		// First: wrong correlation — must be ignored.
		fc.send(jsonMsg("reply/topic", mustJSON(`{"who":"other"}`), otherCorr))
		time.Sleep(5 * time.Millisecond)
		// Second: matching correlation — must be claimed.
		fc.send(jsonMsg("reply/topic", mustJSON(`{"who":"me"}`), myCorr))
	}()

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
	// Verify the claimed message is the right one.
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

	go func() {
		time.Sleep(5 * time.Millisecond)
		fc.send(jsonMsg("device/status", mustJSON(`{"device_id":"dev-1","online":true}`), nil))
	}()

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

	go func() {
		time.Sleep(5 * time.Millisecond)
		// Crosstalk: different device — Match won't pass, must be ignored.
		fc.send(jsonMsg("device/status", mustJSON(`{"device_id":"dev-other","online":false}`), nil))
		time.Sleep(5 * time.Millisecond)
		// Correct message: Match passes.
		fc.send(jsonMsg("device/status", mustJSON(`{"device_id":"dev-1","online":true}`), nil))
	}()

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
	// No messages sent — should time out.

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
	// No messages — ExpectNone should succeed with nil Message.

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

	go func() {
		time.Sleep(5 * time.Millisecond)
		fc.send(jsonMsg("reply/topic", mustJSON(`{"bad":"surprise"}`), corr))
	}()

	v := &MQTT{}
	out, err := v.Verify(context.Background(), Request{
		Client: fc,
		Wait: suite.Wait{
			Mode:       "correlation",
			ExpectNone: true,
		},
		Correlation: corr,
		Timeout:     200 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// Should return the message so the upper layer can judge failure.
	if out.Message == nil {
		t.Fatal("expected non-nil message when one arrives during ExpectNone")
	}
	if out.TimedOut {
		t.Fatal("should not report TimedOut when a message was claimed")
	}
}

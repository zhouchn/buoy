package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/morn/buoy/core/assert"
	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/creds"
	"github.com/morn/buoy/core/mqttx"
	"github.com/morn/buoy/core/mqttx/testbroker"
	"github.com/morn/buoy/core/suite"

	// Force registration of codecs and verifiers.
	_ "github.com/morn/buoy/core/codec"
	_ "github.com/morn/buoy/core/verify"
)

// --------------------------------------------------------------------------
// echo responder: subscribes to a request topic, publishes back on a
// response topic with the same payload. Used to build complete round-trips.
// --------------------------------------------------------------------------

func startEchoResponder(t *testing.T, host string, port int, reqTopic, resTopic, protocol string) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)

	c, err := mqttx.Dial(ctx, mqttx.Options{ConnectParams: config.ConnectParams{Host: host, Port: port, Protocol: protocol, ClientID: mqttx.NewClientID("echo")}})
	if err != nil {
		t.Fatalf("echo responder: dial failed: %v", err)
	}
	t.Cleanup(func() { c.Close() })

	if _, err := c.Subscribe(ctx, reqTopic, 0); err != nil {
		t.Fatalf("echo responder: subscribe failed: %v", err)
	}

	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case msg, ok := <-c.Incoming():
				if !ok {
					return
				}
				_ = c.Publish(ctx, mqttx.PublishMsg{
					Topic:   resTopic,
					Payload: msg.Raw,
					QoS:     0,
				})
			}
		}
	}()
}

// startCorrelationResponder subscribes to reqTopic and echoes back on the
// message's ResponseTopic with the same CorrelationData and payload + a
// "status" field.
func startCorrelationResponder(t *testing.T, host string, port int, reqTopic, protocol string) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)

	c, err := mqttx.Dial(ctx, mqttx.Options{ConnectParams: config.ConnectParams{Host: host, Port: port, Protocol: protocol, ClientID: mqttx.NewClientID("echo-corr")}})
	if err != nil {
		t.Fatalf("correlation responder: dial failed: %v", err)
	}
	t.Cleanup(func() { c.Close() })

	if _, err := c.Subscribe(ctx, reqTopic, 0); err != nil {
		t.Fatalf("correlation responder: subscribe failed: %v", err)
	}

	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case msg, ok := <-c.Incoming():
				if !ok {
					return
				}
				// We need to read ResponseTopic from the incoming message's
				// properties. The mqttx layer exposes CorrelationData on
				// message.Message but ResponseTopic comes via properties.
				// For testing, we know the responder receives correlation data
				// and needs to echo it back on the response topic.
				// The v5 client stores ResponseTopic in properties if present.
				respTopic := ""
				if msg.Properties != nil {
					respTopic = msg.Properties["ResponseTopic"]
				}
				if respTopic == "" {
					continue
				}
				var body map[string]any
				_ = json.Unmarshal(msg.Raw, &body)
				body["status"] = "ok"
				out, _ := json.Marshal(body)
				_ = c.Publish(ctx, mqttx.PublishMsg{
					Topic:           respTopic,
					Payload:         out,
					QoS:             0,
					CorrelationData: msg.CorrelationData,
				})
			}
		}
	}()
}

// intPtr is a helper to create *int.
func intPtr(v int) *int { return &v }

// noopCreds is a Store that always returns not-found.
type noopCreds struct{}

func (noopCreds) Resolve(alias string) (creds.Credential, error) {
	return creds.Credential{}, &creds.NotFoundError{Alias: alias}
}

// deadPort returns a port guaranteed to have nothing listening.
func deadPort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("deadPort: %v", err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	return port
}

// --------------------------------------------------------------------------
// Tests
// --------------------------------------------------------------------------

func TestRunCaseAllPass(t *testing.T) {
	host, port := testbroker.Start(t)

	reqTopic := "test/req/allpass"
	resTopic := "test/res/allpass"
	startEchoResponder(t, host, port, reqTopic, resTopic, "5")

	cfg := &config.Config{
		DefaultTimeoutMS: 5000,
		ClientIDPrefix:   "buoy-test",
	}
	target := config.Environment{
		ID:      "local",
		Connect: config.ConnectParams{Host: host, Port: port, Protocol: "5"},
	}
	tc := suite.Case{
		ID:   "all-pass",
		Name: "All Pass",
		Steps: []suite.Step{
			{
				Name:    "step-1",
				Publish: suite.Publish{Topic: reqTopic, Payload: `{"msg":"hello"}`, Codec: "json"},
				Wait:    suite.Wait{Mode: "subscribe", Topic: resTopic, TimeoutMS: intPtr(3000)},
				Assertions: []assert.Assertion{
					{Path: "body.msg", Kind: assert.Equals, Expected: "hello"},
				},
			},
			{
				Name:    "step-2",
				Publish: suite.Publish{Topic: reqTopic, Payload: `{"msg":"world"}`, Codec: "json"},
				Wait:    suite.Wait{Mode: "subscribe", Topic: resTopic, TimeoutMS: intPtr(3000)},
				Assertions: []assert.Assertion{
					{Path: "body.msg", Kind: assert.Equals, Expected: "world"},
				},
			},
		},
	}

	runner := &Runner{Cfg: cfg, Creds: noopCreds{}}
	result := runner.RunCase(context.Background(), target, tc, nil)

	if result.Status != Pass {
		t.Fatalf("expected case status Pass, got %s (conn error: %q)", result.Status, result.Connection.Error)
	}
	if !result.Connection.Connected {
		t.Fatal("expected Connected=true")
	}
	if len(result.Steps) != 2 {
		t.Fatalf("expected 2 steps, got %d", len(result.Steps))
	}
	for i, sr := range result.Steps {
		if sr.Status != Pass {
			t.Errorf("step %d: expected Pass, got %s (error: %s)", i, sr.Status, sr.Error)
		}
	}
}

func TestVariableFlowsBetweenSteps(t *testing.T) {
	host, port := testbroker.Start(t)

	reqTopic := "test/req/varflow"
	resTopic := "test/res/varflow"

	// Echo responder that adds a "token" field.
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	ec, err := mqttx.Dial(ctx, mqttx.Options{ConnectParams: config.ConnectParams{Host: host, Port: port, Protocol: "5", ClientID: mqttx.NewClientID("echo-var")}})
	if err != nil {
		t.Fatalf("echo dial: %v", err)
	}
	t.Cleanup(func() { ec.Close() })
	if _, err := ec.Subscribe(ctx, reqTopic, 0); err != nil {
		t.Fatalf("echo subscribe: %v", err)
	}
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case msg, ok := <-ec.Incoming():
				if !ok {
					return
				}
				var body map[string]any
				_ = json.Unmarshal(msg.Raw, &body)
				body["token"] = "abc123"
				out, _ := json.Marshal(body)
				_ = ec.Publish(ctx, mqttx.PublishMsg{
					Topic: resTopic, Payload: out, QoS: 0,
				})
			}
		}
	}()

	cfg := &config.Config{DefaultTimeoutMS: 5000, ClientIDPrefix: "buoy-test"}
	target := config.Environment{
		ID:      "local",
		Connect: config.ConnectParams{Host: host, Port: port, Protocol: "5"},
	}
	tc := suite.Case{
		ID:   "var-flow",
		Name: "Variable Flow",
		Steps: []suite.Step{
			{
				Name:    "get-token",
				Publish: suite.Publish{Topic: reqTopic, Payload: `{"action":"login"}`, Codec: "json"},
				Wait:    suite.Wait{Mode: "subscribe", Topic: resTopic, TimeoutMS: intPtr(3000)},
				Assertions: []assert.Assertion{
					{Path: "body.token", Kind: assert.Exists},
				},
			},
			{
				Name: "use-token",
				Publish: suite.Publish{
					Topic:   reqTopic,
					Payload: `{"token":"{{steps.1.response.body.token}}"}`,
					Codec:   "json",
				},
				Wait: suite.Wait{Mode: "subscribe", Topic: resTopic, TimeoutMS: intPtr(3000)},
				Assertions: []assert.Assertion{
					{Path: "body.token", Kind: assert.Equals, Expected: "abc123"},
				},
			},
		},
	}

	runner := &Runner{Cfg: cfg, Creds: noopCreds{}}
	result := runner.RunCase(context.Background(), target, tc, nil)

	if result.Status != Pass {
		t.Fatalf("expected Pass, got %s (conn: %q, step errors: %v)", result.Status,
			result.Connection.Error, stepErrors(result.Steps))
	}
	if result.Steps[1].Sent == nil {
		t.Fatal("step 2 sent is nil")
	}
	if !strings.Contains(string(result.Steps[1].Sent.Raw), "abc123") {
		t.Errorf("step 2 sent payload should contain abc123, got %s", string(result.Steps[1].Sent.Raw))
	}
}

func TestInputsRenderIntoPayload(t *testing.T) {
	host, port := testbroker.Start(t)

	baseTopic := "test/inputs"
	startEchoResponder(t, host, port, baseTopic+"/SN001", baseTopic+"/res", "5")

	cfg := &config.Config{DefaultTimeoutMS: 5000, ClientIDPrefix: "buoy-test"}
	target := config.Environment{
		ID:      "local",
		Connect: config.ConnectParams{Host: host, Port: port, Protocol: "5"},
	}
	tc := suite.Case{
		ID:   "input-render",
		Name: "Inputs Render",
		Inputs: []suite.Input{
			{Name: "sn", Label: "Serial Number", Required: true},
		},
		Steps: []suite.Step{
			{
				Name:    "send",
				Publish: suite.Publish{Topic: baseTopic + "/{{params.sn}}", Payload: `{"sn":"{{params.sn}}"}`, Codec: "json"},
				Wait:    suite.Wait{Mode: "subscribe", Topic: baseTopic + "/res", TimeoutMS: intPtr(3000)},
				Assertions: []assert.Assertion{
					{Path: "body.sn", Kind: assert.Equals, Expected: "SN001"},
				},
			},
		},
	}

	runner := &Runner{Cfg: cfg, Creds: noopCreds{}}
	result := runner.RunCase(context.Background(), target, tc, map[string]string{"sn": "SN001"})

	if result.Status != Pass {
		t.Fatalf("expected Pass, got %s (conn: %q, step errors: %v)", result.Status,
			result.Connection.Error, stepErrors(result.Steps))
	}
	if result.Steps[0].Sent == nil {
		t.Fatal("sent is nil")
	}
	if result.Steps[0].Sent.Topic != baseTopic+"/SN001" {
		t.Errorf("expected topic %s/SN001, got %s", baseTopic, result.Steps[0].Sent.Topic)
	}
}

// 用例发出去的字节就是写的那段文字，和工作台的发布一致：不给纯文本加引号，
// 不把 JSON 解析再序列化（那会重排字段、让大整数丢精度）。
func TestPublishSendsPayloadBytesAsWritten(t *testing.T) {
	host, port := testbroker.Start(t)
	cfg := &config.Config{DefaultTimeoutMS: 5000, ClientIDPrefix: "buoy-test"}
	target := config.Environment{
		ID:      "local",
		Connect: config.ConnectParams{Host: host, Port: port, Protocol: "5"},
	}
	for _, tt := range []struct{ name, payload, codec string }{
		{"text-no-codec", "hello", ""},
		{"json-no-codec", `{"b": 1, "a": 12345678901234567890}`, ""},
		{"json-codec", `{"b": 1, "a": 12345678901234567890}`, "json"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			topic := "test/bytes/" + tt.name
			tc := suite.Case{
				ID: "bytes-" + tt.name,
				Steps: []suite.Step{{
					Name:    "send",
					Publish: suite.Publish{Topic: topic, Payload: tt.payload, Codec: tt.codec},
					Wait:    suite.Wait{Mode: "subscribe", Topic: topic + "/none", TimeoutMS: intPtr(200), ExpectNone: true},
				}},
			}
			runner := &Runner{Cfg: cfg, Creds: noopCreds{}}
			result := runner.RunCase(context.Background(), target, tc, nil)
			if len(result.Steps) == 0 || result.Steps[0].Sent == nil {
				t.Fatalf("nothing sent (conn: %q, step errors: %v)", result.Connection.Error, stepErrors(result.Steps))
			}
			if got := string(result.Steps[0].Sent.Raw); got != tt.payload {
				t.Errorf("sent %q, want %q", got, tt.payload)
			}
		})
	}
}

// 用例没写 codec 时按配置里的主题格式：请求主题是 hex，发出去的是解析后的
// 字节；回包主题是 text，断言拿到的 body 是那段文字。
func TestTopicFormatsApplyWhenCaseLeavesCodecOut(t *testing.T) {
	host, port := testbroker.Start(t)
	reqTopic, resTopic := "test/fmt/req", "test/fmt/res"
	startEchoResponder(t, host, port, reqTopic, resTopic, "5")

	cfg := &config.Config{DefaultTimeoutMS: 5000, ClientIDPrefix: "buoy-test", TopicFormats: []config.TopicFormat{
		{Topic: "test/fmt/req", Codec: "hex"},
		{Topic: "test/fmt/+", Codec: "text"},
	}}
	target := config.Environment{
		ID:      "local",
		Connect: config.ConnectParams{Host: host, Port: port, Protocol: "5"},
	}
	tc := suite.Case{
		ID: "fmt-rules",
		Steps: []suite.Step{{
			Name:    "ping",
			Publish: suite.Publish{Topic: reqTopic, Payload: "70 6f 6e 67"},
			Wait:    suite.Wait{Mode: "subscribe", Topic: resTopic, TimeoutMS: intPtr(3000)},
			Assertions: []assert.Assertion{
				{Path: "body", Kind: assert.Equals, Expected: "pong"},
			},
		}},
	}
	runner := &Runner{Cfg: cfg, Creds: noopCreds{}}
	result := runner.RunCase(context.Background(), target, tc, nil)
	if result.Status != Pass {
		t.Fatalf("expected Pass, got %s (conn: %q, step errors: %v)", result.Status,
			result.Connection.Error, stepErrors(result.Steps))
	}
	if got := string(result.Steps[0].Sent.Raw); got != "pong" {
		t.Errorf("sent %q, want the hex decoded: pong", got)
	}
}

// 用例明确写了 codec 就以用例为准，规则不管。
func TestCaseCodecOverridesTopicFormat(t *testing.T) {
	host, port := testbroker.Start(t)
	cfg := &config.Config{DefaultTimeoutMS: 5000, ClientIDPrefix: "buoy-test", TopicFormats: []config.TopicFormat{
		{Topic: "#", Codec: "hex"},
	}}
	target := config.Environment{
		ID:      "local",
		Connect: config.ConnectParams{Host: host, Port: port, Protocol: "5"},
	}
	tc := suite.Case{
		ID: "fmt-override",
		Steps: []suite.Step{{
			Name:    "send",
			Publish: suite.Publish{Topic: "test/fmt/override", Payload: "hello", Codec: "text"},
			Wait:    suite.Wait{Mode: "subscribe", Topic: "test/fmt/override/none", TimeoutMS: intPtr(200), ExpectNone: true},
		}},
	}
	runner := &Runner{Cfg: cfg, Creds: noopCreds{}}
	result := runner.RunCase(context.Background(), target, tc, nil)
	if len(result.Steps) == 0 || result.Steps[0].Sent == nil {
		t.Fatalf("nothing sent: %v", stepErrors(result.Steps))
	}
	if got := string(result.Steps[0].Sent.Raw); got != "hello" {
		t.Errorf("sent %q, want hello", got)
	}
}

func TestPublishJSONCodecRejectsNonJSON(t *testing.T) {
	host, port := testbroker.Start(t)
	cfg := &config.Config{DefaultTimeoutMS: 5000, ClientIDPrefix: "buoy-test"}
	target := config.Environment{
		ID:      "local",
		Connect: config.ConnectParams{Host: host, Port: port, Protocol: "5"},
	}
	tc := suite.Case{
		ID: "bytes-bad-json",
		Steps: []suite.Step{{
			Name:    "send",
			Publish: suite.Publish{Topic: "test/bytes/bad", Payload: "hello", Codec: "json"},
			Wait:    suite.Wait{Mode: "subscribe", Topic: "test/bytes/bad/none", TimeoutMS: intPtr(200), ExpectNone: true},
		}},
	}
	runner := &Runner{Cfg: cfg, Creds: noopCreds{}}
	result := runner.RunCase(context.Background(), target, tc, nil)
	if len(result.Steps) == 0 || result.Steps[0].Status != Error {
		t.Fatalf("want step Error for non-JSON payload with codec json, got %+v", result.Steps)
	}
	if result.Steps[0].Sent != nil {
		t.Errorf("nothing should be sent, got %q", result.Steps[0].Sent.Raw)
	}
}

func TestWaitTopicRendersTemplate(t *testing.T) {
	host, port := testbroker.Start(t)

	// The echo responder listens on the fully rendered topics.
	reqTopic := "test/req/dev42"
	resTopic := "test/res/dev42"
	startEchoResponder(t, host, port, reqTopic, resTopic, "5")

	cfg := &config.Config{DefaultTimeoutMS: 5000, ClientIDPrefix: "buoy-test"}
	target := config.Environment{
		ID:      "local",
		Connect: config.ConnectParams{Host: host, Port: port, Protocol: "5"},
	}
	tc := suite.Case{
		ID:   "wait-topic-render",
		Name: "Wait Topic Render",
		Inputs: []suite.Input{
			{Name: "device", Label: "Device ID", Required: true},
		},
		Steps: []suite.Step{
			{
				Name:    "send",
				Publish: suite.Publish{Topic: "test/req/{{params.device}}", Payload: `{"ok":true}`, Codec: "json"},
				Wait: suite.Wait{
					Mode:      "subscribe",
					Topic:     "test/res/{{params.device}}",
					TimeoutMS: intPtr(3000),
				},
				Assertions: []assert.Assertion{
					{Path: "body.ok", Kind: assert.Equals, Expected: "true"},
				},
			},
		},
	}

	runner := &Runner{Cfg: cfg, Creds: noopCreds{}}
	result := runner.RunCase(context.Background(), target, tc, map[string]string{"device": "dev42"})

	if result.Status != Pass {
		t.Fatalf("expected Pass, got %s (conn: %q, step errors: %v)", result.Status,
			result.Connection.Error, stepErrors(result.Steps))
	}
}

func TestAssertionFailureMarksCaseFail(t *testing.T) {
	host, port := testbroker.Start(t)

	reqTopic := "test/req/assertfail"
	resTopic := "test/res/assertfail"
	startEchoResponder(t, host, port, reqTopic, resTopic, "5")

	cfg := &config.Config{DefaultTimeoutMS: 5000, ClientIDPrefix: "buoy-test"}
	target := config.Environment{
		ID:      "local",
		Connect: config.ConnectParams{Host: host, Port: port, Protocol: "5"},
	}
	tc := suite.Case{
		ID:   "assert-fail",
		Name: "Assertion Fail",
		Steps: []suite.Step{
			{
				Name:    "step-1",
				Publish: suite.Publish{Topic: reqTopic, Payload: `{"val":42}`, Codec: "json"},
				Wait:    suite.Wait{Mode: "subscribe", Topic: resTopic, TimeoutMS: intPtr(3000)},
				Assertions: []assert.Assertion{
					{Path: "body.val", Kind: assert.Equals, Expected: "999"},
				},
			},
			{
				Name:    "step-2",
				Publish: suite.Publish{Topic: reqTopic, Payload: `{"val":1}`, Codec: "json"},
				Wait:    suite.Wait{Mode: "subscribe", Topic: resTopic, TimeoutMS: intPtr(3000)},
				Assertions: []assert.Assertion{
					{Path: "body.val", Kind: assert.Equals, Expected: "1"},
				},
			},
		},
	}

	runner := &Runner{Cfg: cfg, Creds: noopCreds{}}
	result := runner.RunCase(context.Background(), target, tc, nil)

	if result.Status != Fail {
		t.Fatalf("expected case status Fail, got %s", result.Status)
	}
	if len(result.Steps) < 2 {
		t.Fatalf("expected 2 steps, got %d", len(result.Steps))
	}
	if result.Steps[0].Status != Fail {
		t.Errorf("step 1: expected Fail, got %s", result.Steps[0].Status)
	}
	if result.Steps[1].Status != Skipped {
		t.Errorf("step 2: expected Skipped, got %s", result.Steps[1].Status)
	}
}

func TestStepTimeoutMarksCaseTimeout(t *testing.T) {
	host, port := testbroker.Start(t)

	// No echo responder — nothing will reply.
	cfg := &config.Config{DefaultTimeoutMS: 5000, ClientIDPrefix: "buoy-test"}
	target := config.Environment{
		ID:      "local",
		Connect: config.ConnectParams{Host: host, Port: port, Protocol: "5"},
	}
	tc := suite.Case{
		ID:   "step-timeout",
		Name: "Step Timeout",
		Steps: []suite.Step{
			{
				Name:    "step-1",
				Publish: suite.Publish{Topic: "test/req/timeout", Payload: `{"x":1}`, Codec: "json"},
				Wait:    suite.Wait{Mode: "subscribe", Topic: "test/res/timeout", TimeoutMS: intPtr(200)},
				Assertions: []assert.Assertion{
					{Path: "body.x", Kind: assert.Equals, Expected: "1"},
				},
			},
			{
				Name:    "step-2",
				Publish: suite.Publish{Topic: "test/req/timeout", Payload: `{"x":2}`, Codec: "json"},
				Wait:    suite.Wait{Mode: "subscribe", Topic: "test/res/timeout", TimeoutMS: intPtr(200)},
			},
		},
	}

	runner := &Runner{Cfg: cfg, Creds: noopCreds{}}
	result := runner.RunCase(context.Background(), target, tc, nil)

	if result.Status != Timeout {
		t.Fatalf("expected case status Timeout, got %s", result.Status)
	}
	if result.Steps[0].Status != Timeout {
		t.Errorf("step 1: expected Timeout, got %s", result.Steps[0].Status)
	}
	// Timeout step should have an informative error message.
	if result.Steps[0].Error == "" {
		t.Error("step 1: timeout should have an error message")
	}
	if !strings.Contains(result.Steps[0].Error, "超时") {
		t.Errorf("step 1: error should mention 超时, got: %s", result.Steps[0].Error)
	}
	if result.Steps[1].Status != Skipped {
		t.Errorf("step 2: expected Skipped, got %s", result.Steps[1].Status)
	}
}

func TestTimeoutPrecedence(t *testing.T) {
	t.Run("default_only", func(t *testing.T) {
		w := suite.Wait{}
		tgt := config.Environment{}
		got := resolveTimeout(w, tgt, 5*time.Second)
		if got != 5*time.Second {
			t.Errorf("expected 5s (default), got %v", got)
		}
	})

	t.Run("target_overrides_default", func(t *testing.T) {
		w := suite.Wait{}
		tgt := config.Environment{TimeoutMS: intPtr(2000)}
		got := resolveTimeout(w, tgt, 5*time.Second)
		if got != 2*time.Second {
			t.Errorf("expected 2s (target), got %v", got)
		}
	})

	t.Run("step_overrides_all", func(t *testing.T) {
		w := suite.Wait{TimeoutMS: intPtr(500)}
		tgt := config.Environment{TimeoutMS: intPtr(2000)}
		got := resolveTimeout(w, tgt, 5*time.Second)
		if got != 500*time.Millisecond {
			t.Errorf("expected 500ms (step), got %v", got)
		}
	})
}

func TestConnectionFailureIsErrorNotTimeout(t *testing.T) {
	// Bind then close to guarantee the port is dead.
	port := deadPort(t)

	cfg := &config.Config{DefaultTimeoutMS: 1000, ClientIDPrefix: "buoy-test"}
	target := config.Environment{
		ID:      "dead",
		Connect: config.ConnectParams{Host: "127.0.0.1", Port: port, Protocol: "5"},
	}
	tc := suite.Case{
		ID:   "conn-fail",
		Name: "Connection Failure",
		Steps: []suite.Step{
			{
				Name:    "step-1",
				Publish: suite.Publish{Topic: "t", Payload: `{}`, Codec: "json"},
				Wait:    suite.Wait{Mode: "subscribe", Topic: "t/res", TimeoutMS: intPtr(500)},
			},
		},
	}

	runner := &Runner{Cfg: cfg, Creds: noopCreds{}}
	result := runner.RunCase(context.Background(), target, tc, nil)

	if result.Connection.Status != Error {
		t.Errorf("connection: expected Error, got %s", result.Connection.Status)
	}
	if result.Connection.Connected {
		t.Error("expected Connected=false")
	}
	if result.Status != Error {
		t.Fatalf("case: expected Error, got %s", result.Status)
	}
	if len(result.Steps) != 0 {
		t.Errorf("expected 0 steps, got %d", len(result.Steps))
	}
}

func TestSubscribeDeniedIsConnectionLayer(t *testing.T) {
	deniedTopic := "secret/data"
	host, port := testbroker.StartWithAuth(t, "user", "pass", []string{deniedTopic})

	cfg := &config.Config{DefaultTimeoutMS: 2000, ClientIDPrefix: "buoy-test"}
	target := config.Environment{
		ID: "acl",
		Connect: config.ConnectParams{
			Host:          host,
			Port:          port,
			Protocol:      "5",
			CredentialRef: "broker-cred",
		},
	}
	tc := suite.Case{
		ID:   "sub-denied",
		Name: "Subscribe Denied",
		Steps: []suite.Step{
			{
				Name:    "step-1",
				Publish: suite.Publish{Topic: "req", Payload: `{}`, Codec: "json"},
				Wait:    suite.Wait{Mode: "subscribe", Topic: deniedTopic, TimeoutMS: intPtr(500)},
			},
		},
	}

	store := &staticCreds{creds: map[string]creds.Credential{
		"broker-cred": {Username: "user", Password: "pass"},
	}}
	runner := &Runner{Cfg: cfg, Creds: store}
	result := runner.RunCase(context.Background(), target, tc, nil)

	if !result.Connection.Connected {
		t.Error("expected Connected=true (auth OK)")
	}
	if result.Connection.Subscribed {
		t.Error("expected Subscribed=false (ACL deny)")
	}
	if result.Connection.Status != Error {
		t.Errorf("connection: expected Error, got %s", result.Connection.Status)
	}
	if result.Status != Error {
		t.Fatalf("case: expected Error, got %s", result.Status)
	}
	if len(result.Steps) != 0 {
		t.Errorf("expected 0 steps (connection layer failure), got %d", len(result.Steps))
	}
}

func TestProtocolPrecheckCorrelationOn311(t *testing.T) {
	// Use a dead port to prove the precheck fires BEFORE dialing.
	port := deadPort(t)

	cfg := &config.Config{DefaultTimeoutMS: 5000, ClientIDPrefix: "buoy-test"}
	target := config.Environment{
		ID:      "v311",
		Connect: config.ConnectParams{Host: "127.0.0.1", Port: port, Protocol: "3.1.1"},
	}
	tc := suite.Case{
		ID:   "proto-check",
		Name: "Protocol Check",
		Steps: []suite.Step{
			{
				Name:    "corr-step",
				Publish: suite.Publish{Topic: "req", Payload: `{}`, Codec: "json"},
				Wait:    suite.Wait{Mode: "correlation", Topic: "res", TimeoutMS: intPtr(500)},
			},
		},
	}

	runner := &Runner{Cfg: cfg, Creds: noopCreds{}}
	start := time.Now()
	result := runner.RunCase(context.Background(), target, tc, nil)
	elapsed := time.Since(start)

	if result.Status != Error {
		t.Fatalf("expected Error, got %s", result.Status)
	}
	if result.Connection.Status != Error {
		t.Errorf("connection: expected Error, got %s", result.Connection.Status)
	}
	if len(result.Steps) != 0 {
		t.Errorf("expected 0 steps (pre-check failure), got %d", len(result.Steps))
	}
	// Error 直接上屏，受众是 QA：协议名词只允许出现在 Detail 的「详细信息」里。
	if strings.Contains(result.Connection.Error, "correlation") {
		t.Errorf("面向界面的结论里出现了协议名词: %s", result.Connection.Error)
	}
	if !strings.Contains(result.Connection.Detail, "correlation-data") {
		t.Errorf("Detail should mention correlation-data, got: %s", result.Connection.Detail)
	}
	if !strings.Contains(result.Connection.Detail, "3.1.1") {
		t.Errorf("Detail should mention 3.1.1, got: %s", result.Connection.Detail)
	}
	// CLI 的受众是开发者，err.Error() 必须仍然带上细节。
	if err := ProtocolPrecheck(tc, target); err == nil ||
		!strings.Contains(err.Error(), "correlation-data") {
		t.Errorf("ProtocolPrecheck 的 error 文本丢了细节: %v", err)
	}
	// Must complete near-instantly — no dial attempt.
	if elapsed > 500*time.Millisecond {
		t.Errorf("precheck should be instant, took %v (likely attempted dial)", elapsed)
	}
}

func TestCorrelationModeRoundTrip(t *testing.T) {
	host, port := testbroker.Start(t)

	reqTopic := "test/req/correlation"
	resTopic := "test/res/correlation"
	startCorrelationResponder(t, host, port, reqTopic, "5")

	cfg := &config.Config{DefaultTimeoutMS: 5000, ClientIDPrefix: "buoy-test"}
	target := config.Environment{
		ID:      "local",
		Connect: config.ConnectParams{Host: host, Port: port, Protocol: "5"},
	}
	tc := suite.Case{
		ID:   "corr-roundtrip",
		Name: "Correlation Round Trip",
		Steps: []suite.Step{
			{
				Name:    "corr-step",
				Publish: suite.Publish{Topic: reqTopic, Payload: `{"data":"test"}`, Codec: "json"},
				Wait:    suite.Wait{Mode: "correlation", Topic: resTopic, TimeoutMS: intPtr(3000)},
				Assertions: []assert.Assertion{
					{Path: "body.status", Kind: assert.Equals, Expected: "ok"},
					{Path: "body.data", Kind: assert.Equals, Expected: "test"},
				},
			},
		},
	}

	runner := &Runner{Cfg: cfg, Creds: noopCreds{}}
	result := runner.RunCase(context.Background(), target, tc, nil)

	if result.Status != Pass {
		t.Fatalf("expected Pass, got %s (conn: %q, step errors: %v)", result.Status,
			result.Connection.Error, stepErrors(result.Steps))
	}
	// Verify the sent message carried correlation data.
	if result.Steps[0].Sent == nil {
		t.Fatal("sent is nil")
	}
	if len(result.Steps[0].Sent.CorrelationData) == 0 {
		t.Error("sent should carry correlation data")
	}
	// Verify the received message echoed the same correlation data.
	if result.Steps[0].Received == nil {
		t.Fatal("received is nil")
	}
	if !bytes.Equal(result.Steps[0].Sent.CorrelationData, result.Steps[0].Received.CorrelationData) {
		t.Error("received correlation data should match sent")
	}
}

func TestExpectNoneAutoAssertion(t *testing.T) {
	host, port := testbroker.Start(t)

	// No echo responder — nothing will reply. expectNone should pass.
	cfg := &config.Config{DefaultTimeoutMS: 5000, ClientIDPrefix: "buoy-test"}
	target := config.Environment{
		ID:      "local",
		Connect: config.ConnectParams{Host: host, Port: port, Protocol: "5"},
	}
	tc := suite.Case{
		ID:   "expect-none",
		Name: "Expect None",
		Steps: []suite.Step{
			{
				Name:    "no-reply",
				Publish: suite.Publish{Topic: "test/req/none", Payload: `{}`, Codec: "json"},
				Wait:    suite.Wait{Mode: "subscribe", Topic: "test/res/none", TimeoutMS: intPtr(200), ExpectNone: true},
			},
		},
	}

	runner := &Runner{Cfg: cfg, Creds: noopCreds{}}
	result := runner.RunCase(context.Background(), target, tc, nil)

	if result.Status != Pass {
		t.Fatalf("expected Pass, got %s (step errors: %v)", result.Status, stepErrors(result.Steps))
	}
	if len(result.Steps[0].Assertions) != 1 {
		t.Fatalf("expected 1 auto-generated assertion, got %d", len(result.Steps[0].Assertions))
	}
	a := result.Steps[0].Assertions[0]
	if a.Assertion.Kind != assert.NoMessage {
		t.Errorf("expected NoMessage assertion kind, got %s", a.Assertion.Kind)
	}
	if !a.Passed {
		t.Error("NoMessage assertion should have passed")
	}
}

func TestExpectNoneCtxCancelIsNotPass(t *testing.T) {
	host, port := testbroker.Start(t)

	cfg := &config.Config{DefaultTimeoutMS: 5000, ClientIDPrefix: "buoy-test"}
	target := config.Environment{
		ID:      "local",
		Connect: config.ConnectParams{Host: host, Port: port, Protocol: "5"},
	}
	tc := suite.Case{
		ID:   "expect-none-cancel",
		Name: "Expect None Cancel",
		Steps: []suite.Step{
			{
				Name:    "no-reply",
				Publish: suite.Publish{Topic: "test/req/cancel", Payload: `{}`, Codec: "json"},
				Wait:    suite.Wait{Mode: "subscribe", Topic: "test/res/cancel", TimeoutMS: intPtr(5000), ExpectNone: true},
			},
		},
	}

	ctx, cancel := context.WithCancel(context.Background())
	// Cancel immediately after a brief delay to simulate Ctrl-C.
	go func() {
		time.Sleep(100 * time.Millisecond)
		cancel()
	}()

	runner := &Runner{Cfg: cfg, Creds: noopCreds{}}
	result := runner.RunCase(ctx, target, tc, nil)

	// Must NOT be Pass — ctx was cancelled.
	if result.Status == Pass {
		t.Fatal("expected non-Pass status when ctx is cancelled during expectNone")
	}
}

func TestInputResolveFailure(t *testing.T) {
	cfg := &config.Config{DefaultTimeoutMS: 5000, ClientIDPrefix: "buoy-test"}
	target := config.Environment{
		ID:      "local",
		Connect: config.ConnectParams{Host: "127.0.0.1", Port: 1883, Protocol: "5"},
	}
	tc := suite.Case{
		ID:   "missing-input",
		Name: "Missing Input",
		Inputs: []suite.Input{
			{Name: "sn", Label: "设备编号", Required: true},
		},
		Steps: []suite.Step{
			{
				Name:    "step-1",
				Publish: suite.Publish{Topic: "t", Payload: `{}`, Codec: "json"},
				Wait:    suite.Wait{Mode: "subscribe", Topic: "t/res", TimeoutMS: intPtr(500)},
			},
		},
	}

	runner := &Runner{Cfg: cfg, Creds: noopCreds{}}
	result := runner.RunCase(context.Background(), target, tc, nil)

	// 缺必填参数是阻塞，不是故障：这一格没跑，但被测系统没有出问题。
	if result.Status != Blocked {
		t.Fatalf("expected Blocked, got %s", result.Status)
	}
	if result.Connection.Status != Blocked {
		t.Errorf("connection status = %s, want blocked", result.Connection.Status)
	}
	if len(result.Steps) != 0 {
		t.Errorf("expected 0 steps (pre-dial short-circuit), got %d", len(result.Steps))
	}
	if !strings.Contains(result.Note, "设备编号") {
		t.Errorf("note should contain the input Label '设备编号', got: %s", result.Note)
	}
}

func TestSkippedUndecodablePropagated(t *testing.T) {
	host, port := testbroker.Start(t)

	reqTopic := "test/req/undecodable"
	resTopic := "test/res/undecodable"

	// Custom responder: sends a garbage message first, then a valid one.
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	ec, err := mqttx.Dial(ctx, mqttx.Options{ConnectParams: config.ConnectParams{Host: host, Port: port, Protocol: "5", ClientID: mqttx.NewClientID("echo-garbage")}})
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	t.Cleanup(func() { ec.Close() })
	if _, err := ec.Subscribe(ctx, reqTopic, 0); err != nil {
		t.Fatalf("subscribe: %v", err)
	}
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case _, ok := <-ec.Incoming():
				if !ok {
					return
				}
				// Send an undecodable message first.
				_ = ec.Publish(ctx, mqttx.PublishMsg{
					Topic:   resTopic,
					Payload: []byte("not-valid-json{{{"),
					QoS:     0,
				})
				// Then send the valid response.
				_ = ec.Publish(ctx, mqttx.PublishMsg{
					Topic:   resTopic,
					Payload: []byte(`{"ok":true}`),
					QoS:     0,
				})
			}
		}
	}()

	cfg := &config.Config{DefaultTimeoutMS: 5000, ClientIDPrefix: "buoy-test"}
	target := config.Environment{
		ID:      "local",
		Connect: config.ConnectParams{Host: host, Port: port, Protocol: "5"},
	}
	tc := suite.Case{
		ID:   "undecodable",
		Name: "Undecodable",
		Steps: []suite.Step{
			{
				Name:    "step-1",
				Publish: suite.Publish{Topic: reqTopic, Payload: `{"x":1}`, Codec: "json"},
				Wait:    suite.Wait{Mode: "subscribe", Topic: resTopic, TimeoutMS: intPtr(3000)},
				Assertions: []assert.Assertion{
					{Path: "body.ok", Kind: assert.Equals, Expected: "true"},
				},
			},
		},
	}

	runner := &Runner{Cfg: cfg, Creds: noopCreds{}}
	result := runner.RunCase(context.Background(), target, tc, nil)

	if result.Status != Pass {
		t.Fatalf("expected Pass, got %s (step errors: %v)", result.Status, stepErrors(result.Steps))
	}
	if result.Steps[0].SkippedUndecodable < 1 {
		t.Errorf("expected SkippedUndecodable >= 1, got %d", result.Steps[0].SkippedUndecodable)
	}
}

func TestSysEnvResolves(t *testing.T) {
	t.Setenv("BUOY_TEST_VALUE", "hello_from_env")

	host, port := testbroker.Start(t)
	startEchoResponder(t, host, port, "test/req/env", "test/res/env", "5")

	cfg := &config.Config{DefaultTimeoutMS: 5000, ClientIDPrefix: "buoy-test"}
	target := config.Environment{
		ID:      "local",
		Connect: config.ConnectParams{Host: host, Port: port, Protocol: "5"},
	}
	tc := suite.Case{
		ID:   "env-resolve",
		Name: "Env Resolve",
		Steps: []suite.Step{
			{
				Name:    "step-1",
				Publish: suite.Publish{Topic: "test/req/env", Payload: `{"val":"{{sysenv.BUOY_TEST_VALUE}}"}`, Codec: "json"},
				Wait:    suite.Wait{Mode: "subscribe", Topic: "test/res/env", TimeoutMS: intPtr(3000)},
				Assertions: []assert.Assertion{
					{Path: "body.val", Kind: assert.Equals, Expected: "hello_from_env"},
				},
			},
		},
	}

	runner := &Runner{Cfg: cfg, Creds: noopCreds{}}
	result := runner.RunCase(context.Background(), target, tc, nil)

	if result.Status != Pass {
		t.Fatalf("expected Pass, got %s (conn: %q, step errors: %v)", result.Status,
			result.Connection.Error, stepErrors(result.Steps))
	}
}

// --------------------------------------------------------------------------
// helpers
// --------------------------------------------------------------------------

type staticCreds struct {
	creds map[string]creds.Credential
}

func (s *staticCreds) Resolve(alias string) (creds.Credential, error) {
	c, ok := s.creds[alias]
	if !ok {
		return creds.Credential{}, &creds.NotFoundError{Alias: alias}
	}
	return c, nil
}

func stepErrors(steps []StepRun) []string {
	var errs []string
	for _, s := range steps {
		if s.Error != "" {
			errs = append(errs, s.Name+": "+s.Error)
		}
	}
	return errs
}

// --------------------------------------------------------------------------
// C2: 同一条用例的步骤之间不能串台
//
// 引擎在连接时就把本用例所有步骤的 wait topic 订阅到同一条连接上，全部汇入
// 同一个 Incoming() 通道。两个步骤等在不同 topic 上、而且步骤 2 的响应先到
// 时，topic 盲的验证器会让步骤 1 认领步骤 2 的响应。
// --------------------------------------------------------------------------

// startTwoTopicResponder 订阅 reqPrefix/+：
// 收到 reqPrefix/1 时先发 res2 再发 res1（故意让步骤 2 的响应先到），
// 收到 reqPrefix/2 时只发 res2。
func startTwoTopicResponder(t *testing.T, host string, port int, reqPrefix, res1, res2 string) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)

	c, err := mqttx.Dial(ctx, mqttx.Options{ConnectParams: config.ConnectParams{Host: host, Port: port, Protocol: "5", ClientID: mqttx.NewClientID("echo-two-topic")}})
	if err != nil {
		t.Fatalf("two-topic responder: dial failed: %v", err)
	}
	t.Cleanup(func() { c.Close() })

	if _, err := c.Subscribe(ctx, reqPrefix+"/+", 0); err != nil {
		t.Fatalf("two-topic responder: subscribe failed: %v", err)
	}

	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case msg, ok := <-c.Incoming():
				if !ok {
					return
				}
				pub := func(topic, payload string) {
					_ = c.Publish(ctx, mqttx.PublishMsg{Topic: topic, Payload: []byte(payload), QoS: 0})
				}
				switch msg.Topic {
				case reqPrefix + "/1":
					// 同一条连接、同样 QoS 0，broker 按发送顺序投递：
					// 步骤 2 的响应确定先于步骤 1 的响应到达。
					pub(res2, `{"which":"two"}`)
					pub(res1, `{"which":"one"}`)
				case reqPrefix + "/2":
					pub(res2, `{"which":"two"}`)
				}
			}
		}
	}()
}

func TestStepsOnDifferentWaitTopicsDoNotCrosstalk(t *testing.T) {
	host, port := testbroker.Start(t)

	reqPrefix := "test/req/xtalk"
	res1 := "test/res/xtalk/one"
	res2 := "test/res/xtalk/two"
	startTwoTopicResponder(t, host, port, reqPrefix, res1, res2)

	cfg := &config.Config{DefaultTimeoutMS: 5000, ClientIDPrefix: "buoy-test"}
	target := config.Environment{
		ID:      "local",
		Connect: config.ConnectParams{Host: host, Port: port, Protocol: "5"},
	}
	// wait.topic 里带模板，和真实用例一样：验证器拿到的必须是渲染后的 topic。
	tc := suite.Case{
		ID:     "crosstalk",
		Name:   "两个步骤等在不同 topic 上",
		Inputs: []suite.Input{{Name: "sn", Label: "设备编号", Default: "xtalk"}},
		Steps: []suite.Step{
			{
				Name:    "step-1",
				Publish: suite.Publish{Topic: reqPrefix + "/1", Payload: `{"n":1}`, Codec: "json"},
				Wait:    suite.Wait{Mode: "subscribe", Topic: "test/res/{{params.sn}}/one", TimeoutMS: intPtr(3000)},
				Assertions: []assert.Assertion{
					{Path: "body.which", Kind: assert.Equals, Expected: "one"},
				},
			},
			{
				Name:    "step-2",
				Publish: suite.Publish{Topic: reqPrefix + "/2", Payload: `{"n":2}`, Codec: "json"},
				Wait:    suite.Wait{Mode: "subscribe", Topic: "test/res/{{params.sn}}/two", TimeoutMS: intPtr(3000)},
				Assertions: []assert.Assertion{
					{Path: "body.which", Kind: assert.Equals, Expected: "two"},
				},
			},
		},
	}

	runner := &Runner{Cfg: cfg, Creds: noopCreds{}}
	result := runner.RunCase(context.Background(), target, tc, nil)

	if result.Status != Pass {
		t.Fatalf("期望用例通过，实际 %s（连接错误: %q）", result.Status, result.Connection.Error)
	}
	for i, sr := range result.Steps {
		if sr.Status != Pass {
			t.Errorf("步骤 %d (%s): 期望通过，实际 %s（错误: %s）", i+1, sr.Name, sr.Status, sr.Error)
		}
		if sr.Received == nil {
			t.Fatalf("步骤 %d: 没有收到消息", i+1)
		}
	}
	if result.Steps[0].Received.Topic != res1 {
		t.Errorf("步骤 1 认领了 %q，期望 %q", result.Steps[0].Received.Topic, res1)
	}
	if result.Steps[1].Received.Topic != res2 {
		t.Errorf("步骤 2 认领了 %q，期望 %q", result.Steps[1].Received.Topic, res2)
	}
}

// --------------------------------------------------------------------------
// C3: 每格环境自己的变量
//
// 规范 §5.4 要求用 {{params.expected_ttl}} 表达「跨环境期望值本就不同」，
// 而不是复制一份用例。但 {{params.*}} 以前是进程环境变量，--all 跑下来每个
// 环境拿到的是同一份，于是复制用例成了唯一出路——正中反环境。
// --------------------------------------------------------------------------

func TestPerTargetVarsReachTemplatesAndAssertions(t *testing.T) {
	host, port := testbroker.Start(t)

	reqTopic := "test/req/tgtvars"
	resTopic := "test/res/tgtvars"
	startEchoResponder(t, host, port, reqTopic, resTopic, "5")

	// 进程环境里也有同名变量：环境自己的 vars 必须覆盖它。
	t.Setenv("expected_ttl", "999")

	broker := config.ConnectParams{Host: host, Port: port, Protocol: "5"}
	cfg := &config.Config{
		DefaultTimeoutMS: 5000,
		ClientIDPrefix:   "buoy-test",
		Environments: []config.Environment{
			{ID: "tgt-eu", Labels: map[string]string{"region": "欧洲", "env": "线上"},
				Params: map[string]string{"expected_ttl": "60"}, Connect: broker},
			{ID: "tgt-us", Labels: map[string]string{"region": "美国", "env": "线上"},
				Params: map[string]string{"expected_ttl": "30"}, Connect: broker},
		},
	}
	tc := suite.Case{
		ID:   "ttl",
		Name: "每格期望值不同",
		Steps: []suite.Step{{
			Name:    "查询 TTL",
			Publish: suite.Publish{Topic: reqTopic, Payload: `{"ttl":{{params.expected_ttl}}}`, Codec: "json"},
			Wait:    suite.Wait{Mode: "subscribe", Topic: resTopic, TimeoutMS: intPtr(3000)},
			Assertions: []assert.Assertion{
				{Path: "body.ttl", Kind: assert.Equals, Expected: "{{params.expected_ttl}}"},
			},
		}},
	}

	runner := &Runner{Cfg: cfg, Creds: noopCreds{}}
	want := map[string]string{"tgt-eu": "60", "tgt-us": "30"}
	for id, ttl := range want {
		tgt, _ := cfg.Environment(id)
		result := runner.RunCase(context.Background(), tgt, tc, nil)
		if result.Status != Pass {
			t.Fatalf("环境 %s: 期望通过，实际 %s（连接错误 %q，步骤错误 %q）",
				id, result.Status, result.Connection.Error, result.Steps[0].Error)
		}
		got := result.Steps[0].Assertions[0].Expected
		if got != ttl {
			t.Errorf("环境 %s: 断言期望值渲染为 %q，应当是该环境自己的 %q", id, got, ttl)
		}
	}
}

// Labels 必须随结果一路带到报告里，否则人看到的只是 tgt-b 这种不透明 ID。
func TestTargetLabelsReachCaseRun(t *testing.T) {
	cfg := &config.Config{DefaultTimeoutMS: 100, ClientIDPrefix: "buoy-test"}
	target := config.Environment{
		ID:      "tgt-b",
		Labels:  map[string]string{"region": "欧洲", "env": "线上"},
		Connect: config.ConnectParams{Host: "127.0.0.1", Port: deadPort(t), Protocol: "5"},
	}
	tc := suite.Case{ID: "c1", Steps: []suite.Step{{
		Name: "s1", Wait: suite.Wait{Mode: "subscribe", Topic: "x"},
	}}}

	runner := &Runner{Cfg: cfg, Creds: noopCreds{}}
	result := runner.RunCase(context.Background(), target, tc, nil)

	if result.EnvLabels["region"] != "欧洲" || result.EnvLabels["env"] != "线上" {
		t.Errorf("CaseRun.TargetLabels = %v，期望带上环境的 region/env", result.EnvLabels)
	}
	if result.EnvID != "tgt-b" {
		t.Errorf("TargetID = %q，ID 仍应作为稳定的机器键保留", result.EnvID)
	}
}

// C3：core 的错误字符串会被桌面端原样渲染进详情面板和泳道。受众从开发者
// 变成了 QA，字符串就必须跟着变——协议名词和 CLI 参数只允许留在 Detail 里。
func TestUserFacingMessagesCarryNoProtocolJargon(t *testing.T) {
	banned := []string{
		"topic", "payload", "qos", "retain", "correlation",
		"clean session", "订阅", "--unlock", "subscribe",
	}

	msgs := map[string]string{
		"msgProtocolPrecheck": msgProtocolPrecheck("c1", "s1", "t1"),
		"msgCredResolve":      msgCredResolve("t1", "alias"),
		"msgDial":             msgDial("t1"),
		"msgSubscribe":        msgSubscribe("t1"),
		"msgRenderTopic":      msgRenderTopic("c1", "s1"),
		"msgRenderPayload":    msgRenderPayload("c1", "s1"),
		"msgEncode":           msgEncode("c1", "s1"),
		"msgPublish":          msgPublish("c1", "s1"),
		"msgVerify":           msgVerify("c1", "s1"),
		"msgGetVerifier":      msgGetVerifier("c1", "s1"),
		"msgGetCodec":         msgGetCodec("c1", "s1"),
		"msgRenderWaitTopic":  msgRenderWaitTopic("c1", "s1"),
		"msgAssert":           msgAssert("c1", "s1", "t1"),
		"msgTimeout":          msgTimeout("c1", "s1", "t1", 10*time.Second),
		"msgTargetBlocked":    msgEnvBlocked("t1", "c1"),
		"msgTargetNotFound":   msgEnvNotFound("t1"),
		"msgCancelled":        msgCancelled("c1", "s1"),
		"msgCheckDial":        msgCheckDial("t1", errors.New("boom")),
	}

	for name, m := range msgs {
		low := strings.ToLower(m)
		for _, b := range banned {
			if strings.Contains(low, b) {
				t.Errorf("%s 把 %q 带上了屏幕: %s", name, b, m)
			}
		}
	}
}

// 失败结论与技术细节必须分开：超时是这个工具最常见的失败路径，它的结论
// 直接渲染进详情面板，而具体等的是哪个地址只属于「详细信息」。
func TestTimeoutSplitsConclusionFromDetail(t *testing.T) {
	host, port := testbroker.Start(t)
	cfg := &config.Config{
		Environments:     []config.Environment{makeTarget("t1", host, port, false)},
		DefaultTimeoutMS: 150,
		ClientIDPrefix:   "buoy-test",
	}
	tc := makeCase("quiet-case", "jargon/req", "jargon/res", `{"v":1}`, nil)

	runner := &Runner{Cfg: cfg, Creds: creds.Chain{}}
	result := runner.RunCase(context.Background(), cfg.Environments[0], tc, nil)

	if len(result.Steps) != 1 {
		t.Fatalf("step count = %d, want 1", len(result.Steps))
	}
	step := result.Steps[0]
	if step.Status != Timeout {
		t.Fatalf("status = %s, want timeout", step.Status)
	}
	if strings.Contains(step.Error, "jargon/res") {
		t.Errorf("等待地址出现在了上屏的结论里: %s", step.Error)
	}
	if !strings.Contains(step.Detail, "jargon/res") {
		t.Errorf("Detail 里没有等待地址，细节无处可查: %s", step.Detail)
	}
}

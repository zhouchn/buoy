package engine

import (
	"context"
	"encoding/json"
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

	c, err := mqttx.Dial(ctx, mqttx.Options{
		Host:     host,
		Port:     port,
		Protocol: protocol,
		ClientID: mqttx.NewClientID("echo"),
	})
	if err != nil {
		t.Fatalf("echo responder: dial failed: %v", err)
	}
	t.Cleanup(func() { c.Close() })

	if err := c.Subscribe(ctx, reqTopic, 0); err != nil {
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

// intPtr is a helper to create *int.
func intPtr(v int) *int { return &v }

// noopCreds is a Store that always returns not-found.
type noopCreds struct{}

func (noopCreds) Resolve(alias string) (creds.Credential, error) {
	return creds.Credential{}, &creds.NotFoundError{Alias: alias}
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
	target := config.Target{
		ID:     "local",
		Broker: config.BrokerConfig{Host: host, Port: port, Protocol: "5"},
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
	ec, err := mqttx.Dial(ctx, mqttx.Options{
		Host: host, Port: port, Protocol: "5",
		ClientID: mqttx.NewClientID("echo-var"),
	})
	if err != nil {
		t.Fatalf("echo dial: %v", err)
	}
	t.Cleanup(func() { ec.Close() })
	if err := ec.Subscribe(ctx, reqTopic, 0); err != nil {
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
				// Parse and add a token.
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
	target := config.Target{
		ID:     "local",
		Broker: config.BrokerConfig{Host: host, Port: port, Protocol: "5"},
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
	// Verify the second step's sent payload actually contains the token.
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
	target := config.Target{
		ID:     "local",
		Broker: config.BrokerConfig{Host: host, Port: port, Protocol: "5"},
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
				Publish: suite.Publish{Topic: baseTopic + "/{{inputs.sn}}", Payload: `{"sn":"{{inputs.sn}}"}`, Codec: "json"},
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

func TestAssertionFailureMarksCaseFail(t *testing.T) {
	host, port := testbroker.Start(t)

	reqTopic := "test/req/assertfail"
	resTopic := "test/res/assertfail"
	startEchoResponder(t, host, port, reqTopic, resTopic, "5")

	cfg := &config.Config{DefaultTimeoutMS: 5000, ClientIDPrefix: "buoy-test"}
	target := config.Target{
		ID:     "local",
		Broker: config.BrokerConfig{Host: host, Port: port, Protocol: "5"},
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
	target := config.Target{
		ID:     "local",
		Broker: config.BrokerConfig{Host: host, Port: port, Protocol: "5"},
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
	if result.Steps[1].Status != Skipped {
		t.Errorf("step 2: expected Skipped, got %s", result.Steps[1].Status)
	}
}

func TestTimeoutPrecedence(t *testing.T) {
	// This test verifies the three-level timeout override:
	// Step.Wait.TimeoutMS > Target.TimeoutMS > Config.DefaultTimeoutMS

	t.Run("default_only", func(t *testing.T) {
		w := suite.Wait{}
		tgt := config.Target{}
		got := resolveTimeout(w, tgt, 5*time.Second)
		if got != 5*time.Second {
			t.Errorf("expected 5s (default), got %v", got)
		}
	})

	t.Run("target_overrides_default", func(t *testing.T) {
		w := suite.Wait{}
		tgt := config.Target{TimeoutMS: intPtr(2000)}
		got := resolveTimeout(w, tgt, 5*time.Second)
		if got != 2*time.Second {
			t.Errorf("expected 2s (target), got %v", got)
		}
	})

	t.Run("step_overrides_all", func(t *testing.T) {
		w := suite.Wait{TimeoutMS: intPtr(500)}
		tgt := config.Target{TimeoutMS: intPtr(2000)}
		got := resolveTimeout(w, tgt, 5*time.Second)
		if got != 500*time.Millisecond {
			t.Errorf("expected 500ms (step), got %v", got)
		}
	})
}

func TestConnectionFailureIsErrorNotTimeout(t *testing.T) {
	// Point to a port with no broker — connection must fail.
	cfg := &config.Config{DefaultTimeoutMS: 1000, ClientIDPrefix: "buoy-test"}
	target := config.Target{
		ID:     "dead",
		Broker: config.BrokerConfig{Host: "127.0.0.1", Port: 19999, Protocol: "5"},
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

	// Connection layer: must be Error, not Timeout.
	if result.Connection.Status != Error {
		t.Errorf("connection: expected Error, got %s", result.Connection.Status)
	}
	if result.Connection.Connected {
		t.Error("expected Connected=false")
	}

	// Case level: Error, not Timeout.
	if result.Status != Error {
		t.Fatalf("case: expected Error, got %s", result.Status)
	}

	// Steps must be empty — we never reached the business layer.
	if len(result.Steps) != 0 {
		t.Errorf("expected 0 steps, got %d", len(result.Steps))
	}
}

func TestSubscribeDeniedIsConnectionLayer(t *testing.T) {
	// Start a broker that denies subscribe on a specific topic.
	deniedTopic := "secret/data"
	host, port := testbroker.StartWithAuth(t, "user", "pass", []string{deniedTopic})

	cfg := &config.Config{DefaultTimeoutMS: 2000, ClientIDPrefix: "buoy-test"}
	target := config.Target{
		ID: "acl",
		Broker: config.BrokerConfig{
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

	// Provide credentials that match the broker auth.
	store := &staticCreds{creds: map[string]creds.Credential{
		"broker-cred": {Username: "user", Password: "pass"},
	}}
	runner := &Runner{Cfg: cfg, Creds: store}
	result := runner.RunCase(context.Background(), target, tc, nil)

	// Connection layer: connected but subscribe denied.
	if !result.Connection.Connected {
		t.Error("expected Connected=true (auth OK)")
	}
	if result.Connection.Subscribed {
		t.Error("expected Subscribed=false (ACL deny)")
	}
	if result.Connection.Status != Error {
		t.Errorf("connection: expected Error, got %s", result.Connection.Status)
	}

	// Case level: Error, NOT Timeout.
	if result.Status != Error {
		t.Fatalf("case: expected Error, got %s", result.Status)
	}
	if len(result.Steps) != 0 {
		t.Errorf("expected 0 steps (connection layer failure), got %d", len(result.Steps))
	}
}

func TestProtocolPrecheckCorrelationOn311(t *testing.T) {
	// correlation mode + 3.1.1 protocol should fail fast at connection layer
	// without even attempting to dial.
	cfg := &config.Config{DefaultTimeoutMS: 5000, ClientIDPrefix: "buoy-test"}
	target := config.Target{
		ID:     "v311",
		Broker: config.BrokerConfig{Host: "127.0.0.1", Port: 1883, Protocol: "3.1.1"},
	}
	tc := suite.Case{
		ID:   "proto-check",
		Name: "Protocol Check",
		Steps: []suite.Step{
			{
				Name:    "corr-step",
				Publish: suite.Publish{Topic: "req", Payload: `{}`, Codec: "json"},
				Wait:    suite.Wait{Mode: "correlation", TimeoutMS: intPtr(500)},
			},
		},
	}

	runner := &Runner{Cfg: cfg, Creds: noopCreds{}}
	result := runner.RunCase(context.Background(), target, tc, nil)

	if result.Status != Error {
		t.Fatalf("expected Error, got %s", result.Status)
	}
	if result.Connection.Status != Error {
		t.Errorf("connection: expected Error, got %s", result.Connection.Status)
	}
	if len(result.Steps) != 0 {
		t.Errorf("expected 0 steps (pre-check failure), got %d", len(result.Steps))
	}
	if !strings.Contains(result.Connection.Error, "correlation") {
		t.Errorf("error should mention correlation, got: %s", result.Connection.Error)
	}
	if !strings.Contains(result.Connection.Error, "3.1.1") {
		t.Errorf("error should mention 3.1.1, got: %s", result.Connection.Error)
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

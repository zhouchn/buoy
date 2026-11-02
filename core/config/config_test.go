package config

import (
	"strings"
	"testing"
	"time"
)

func TestLoadTargets(t *testing.T) {
	c, err := Load("testdata/targets.yaml")
	if err != nil {
		t.Fatalf("Load returned unexpected error: %v", err)
	}
	if len(c.Targets) != 2 {
		t.Fatalf("expected 2 targets, got %d", len(c.Targets))
	}
	if c.DefaultTimeoutMS != 5000 {
		t.Errorf("expected DefaultTimeoutMS 5000, got %d", c.DefaultTimeoutMS)
	}
	if c.ClientIDPrefix != "buoy-test" {
		t.Errorf("expected ClientIDPrefix %q, got %q", "buoy-test", c.ClientIDPrefix)
	}

	a := c.Targets[0]
	if a.ID != "tgt-a" {
		t.Errorf("expected first target ID %q, got %q", "tgt-a", a.ID)
	}
	if a.Labels["region"] == "" {
		t.Error("tgt-a: region label must not be empty")
	}
	if a.Labels["env"] == "" {
		t.Error("tgt-a: env label must not be empty")
	}
	if a.Broker.Host != "broker-a.example.com" {
		t.Errorf("tgt-a: expected broker host %q, got %q", "broker-a.example.com", a.Broker.Host)
	}
	if a.Broker.Port != 1883 {
		t.Errorf("tgt-a: expected broker port 1883, got %d", a.Broker.Port)
	}
	if a.Broker.TLS != false {
		t.Error("tgt-a: expected TLS false")
	}
	if a.Broker.Protocol != "5" {
		t.Errorf("tgt-a: expected protocol %q, got %q", "5", a.Broker.Protocol)
	}
	// C3: 每格自己的变量，用例里通过 {{env.*}} 取用。
	if a.Vars["expected_ttl"] != "300" {
		t.Errorf("tgt-a: expected vars.expected_ttl %q, got %q", "300", a.Vars["expected_ttl"])
	}
	if a.Broker.CredentialRef != "cred-a" {
		t.Errorf("tgt-a: expected credentialRef %q, got %q", "cred-a", a.Broker.CredentialRef)
	}
	if a.Protected != false {
		t.Error("tgt-a: expected protected=false")
	}
	if a.TimeoutMS != nil {
		t.Error("tgt-a: expected TimeoutMS to be nil")
	}

	b := c.Targets[1]
	if b.ID != "tgt-b" {
		t.Errorf("expected second target ID %q, got %q", "tgt-b", b.ID)
	}
	if b.Protected != true {
		t.Error("tgt-b: expected protected=true")
	}
	if b.TimeoutMS == nil || *b.TimeoutMS != 9000 {
		t.Errorf("tgt-b: expected TimeoutMS=9000, got %v", b.TimeoutMS)
	}
	if b.Vars["expected_ttl"] != "600" {
		t.Errorf("tgt-b: expected vars.expected_ttl %q, got %q", "600", b.Vars["expected_ttl"])
	}
}

func TestTimeoutOverride(t *testing.T) {
	c, err := Load("testdata/targets.yaml")
	if err != nil {
		t.Fatalf("Load returned unexpected error: %v", err)
	}

	a, _ := c.Target("tgt-a")
	def := 5 * time.Second
	if got := a.Timeout(def); got != def {
		t.Errorf("tgt-a.Timeout(%v) = %v, want %v", def, got, def)
	}

	b, _ := c.Target("tgt-b")
	want := 9 * time.Second
	if got := b.Timeout(def); got != want {
		t.Errorf("tgt-b.Timeout(%v) = %v, want %v", def, got, want)
	}
}

func TestUnknownTargetID(t *testing.T) {
	c, err := Load("testdata/targets.yaml")
	if err != nil {
		t.Fatalf("Load returned unexpected error: %v", err)
	}

	_, ok := c.Target("nope")
	if ok {
		t.Error("expected ok=false for unknown target ID")
	}
}

func TestRejectsInvalidProtocol(t *testing.T) {
	_, err := Load("testdata/invalid_protocol.yaml")
	if err == nil {
		t.Fatal("expected error for invalid protocol, got nil")
	}
	errMsg := err.Error()
	if !strings.Contains(errMsg, "protocol") {
		t.Errorf("error should mention 'protocol', got: %s", errMsg)
	}
	if !strings.Contains(errMsg, "tgt-bad") {
		t.Errorf("error should mention target ID 'tgt-bad', got: %s", errMsg)
	}
}

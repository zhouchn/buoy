package assert

import (
	"strings"
	"testing"
	"time"

	"github.com/morn/buoy/core/message"
	"github.com/morn/buoy/core/vars"
)

func msg(body any) *message.Message {
	return &message.Message{
		Topic: "test/topic",
		Raw:   []byte(`{}`),
		Body:  body,
		At:    time.Now(),
	}
}

func scope() vars.Scope {
	return vars.Scope{}
}

func scopeWithEnv(k, v string) vars.Scope {
	return vars.Scope{Env: map[string]string{k: v}}
}

// --- Equals ---

func TestEqualsPassAndFail(t *testing.T) {
	m := msg(map[string]any{"status": "ok"})

	// Pass
	r, err := Evaluate(Assertion{Path: "body.status", Kind: Equals, Expected: "ok"}, m, scope())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !r.Passed {
		t.Fatalf("expected pass, got fail: %s", r.Message)
	}

	// Fail
	r, err = Evaluate(Assertion{Path: "body.status", Kind: Equals, Expected: "error"}, m, scope())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if r.Passed {
		t.Fatal("expected fail, got pass")
	}
	if r.Message == "" {
		t.Fatal("failure message must not be empty")
	}
}

func TestEqualsRendersExpectedTemplate(t *testing.T) {
	m := msg(map[string]any{"ttl": float64(300)})
	s := scopeWithEnv("expected_ttl", "300")

	r, err := Evaluate(Assertion{Path: "body.ttl", Kind: Equals, Expected: "{{env.expected_ttl}}"}, m, s)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !r.Passed {
		t.Fatalf("expected pass after template rendering, got fail: %s", r.Message)
	}
}

func TestNumericEqualsIgnoresJSONFloatForm(t *testing.T) {
	// JSON decode yields float64(600); expected string is "600" — must be equal.
	m := msg(map[string]any{"ttl": float64(600)})

	r, err := Evaluate(Assertion{Path: "body.ttl", Kind: Equals, Expected: "600"}, m, scope())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !r.Passed {
		t.Fatalf("600 (float64) should equal '600' (string): %s", r.Message)
	}

	// Also: "600.0" should equal float64(600)
	r, err = Evaluate(Assertion{Path: "body.ttl", Kind: Equals, Expected: "600.0"}, m, scope())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !r.Passed {
		t.Fatalf("600 (float64) should equal '600.0' (string): %s", r.Message)
	}
}

// --- Exists ---

func TestExists(t *testing.T) {
	m := msg(map[string]any{"name": "alice"})

	r, err := Evaluate(Assertion{Path: "body.name", Kind: Exists}, m, scope())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !r.Passed {
		t.Fatal("expected pass for existing field")
	}

	// Field does not exist
	r, err = Evaluate(Assertion{Path: "body.missing", Kind: Exists}, m, scope())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if r.Passed {
		t.Fatal("expected fail for missing field")
	}
}

// --- IsType ---

func TestIsType(t *testing.T) {
	m := msg(map[string]any{
		"name":  "alice",
		"age":   float64(30),
		"admin": true,
		"tags":  []any{"a", "b"},
		"meta":  map[string]any{"x": 1},
	})

	cases := []struct {
		path     string
		expected string
		pass     bool
	}{
		{"body.name", "string", true},
		{"body.age", "number", true},
		{"body.admin", "bool", true},
		{"body.tags", "array", true},
		{"body.meta", "object", true},
		{"body.name", "number", false},
	}

	for _, tc := range cases {
		r, err := Evaluate(Assertion{Path: tc.path, Kind: IsType, Expected: tc.expected}, m, scope())
		if err != nil {
			t.Fatalf("path=%s expected=%s: unexpected error: %v", tc.path, tc.expected, err)
		}
		if r.Passed != tc.pass {
			t.Errorf("path=%s expected=%s: want passed=%v, got passed=%v: %s",
				tc.path, tc.expected, tc.pass, r.Passed, r.Message)
		}
	}
}

// --- InRange ---

func TestInRange(t *testing.T) {
	m := msg(map[string]any{"ttl": float64(300)})
	min, max := 100.0, 500.0

	r, err := Evaluate(Assertion{Path: "body.ttl", Kind: InRange, Min: &min, Max: &max}, m, scope())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !r.Passed {
		t.Fatalf("300 should be in [100,500]: %s", r.Message)
	}

	// Out of range
	high := 200.0
	r, err = Evaluate(Assertion{Path: "body.ttl", Kind: InRange, Min: &min, Max: &high}, m, scope())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if r.Passed {
		t.Fatal("300 should not be in [100,200]")
	}
}

// --- Matches ---

func TestMatches(t *testing.T) {
	m := msg(map[string]any{"id": "order-12345"})

	r, err := Evaluate(Assertion{Path: "body.id", Kind: Matches, Expected: `^order-\d+$`}, m, scope())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !r.Passed {
		t.Fatalf("expected match: %s", r.Message)
	}

	r, err = Evaluate(Assertion{Path: "body.id", Kind: Matches, Expected: `^user-`}, m, scope())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if r.Passed {
		t.Fatal("expected no match")
	}
}

// --- Length ---

func TestLength(t *testing.T) {
	m := msg(map[string]any{
		"items": []any{"a", "b", "c"},
		"name":  "hello",
	})

	// Array length
	r, err := Evaluate(Assertion{Path: "body.items", Kind: Length, Expected: "3"}, m, scope())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !r.Passed {
		t.Fatalf("array length should be 3: %s", r.Message)
	}

	// String length
	r, err = Evaluate(Assertion{Path: "body.name", Kind: Length, Expected: "5"}, m, scope())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !r.Passed {
		t.Fatalf("string length should be 5: %s", r.Message)
	}

	// Fail
	r, err = Evaluate(Assertion{Path: "body.items", Kind: Length, Expected: "2"}, m, scope())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if r.Passed {
		t.Fatal("length 3 should not equal expected 2")
	}
}

// --- NoMessage ---

func TestNoMessagePassesWhenNil(t *testing.T) {
	r, err := Evaluate(Assertion{Kind: NoMessage}, nil, scope())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !r.Passed {
		t.Fatal("NoMessage should pass when message is nil")
	}
}

func TestNoMessageFailsWhenReceived(t *testing.T) {
	m := msg(map[string]any{})

	r, err := Evaluate(Assertion{Kind: NoMessage}, m, scope())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if r.Passed {
		t.Fatal("NoMessage should fail when message is present")
	}
}

// --- Human-readable messages ---

func TestFailureMessageIsHumanReadable(t *testing.T) {
	m := msg(map[string]any{"ttl": float64(600)})

	r, err := Evaluate(Assertion{Path: "body.ttl", Kind: Equals, Expected: "300"}, m, scope())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if r.Passed {
		t.Fatal("should fail: 600 != 300")
	}

	// Must contain the field name and both values
	if !strings.Contains(r.Message, "ttl") {
		t.Errorf("message should contain field name 'ttl': %s", r.Message)
	}
	if !strings.Contains(r.Message, "600") {
		t.Errorf("message should contain actual value '600': %s", r.Message)
	}
	if !strings.Contains(r.Message, "300") {
		t.Errorf("message should contain expected value '300': %s", r.Message)
	}
	// Must NOT contain robotic phrasing
	lower := strings.ToLower(r.Message)
	if strings.Contains(lower, "assertion failed") {
		t.Errorf("message should not contain 'assertion failed': %s", r.Message)
	}
	// Must be Chinese (contains 期望 and 实际)
	if !strings.Contains(r.Message, "期望") {
		t.Errorf("message should be in Chinese (contain '期望'): %s", r.Message)
	}
	if !strings.Contains(r.Message, "实际") {
		t.Errorf("message should be in Chinese (contain '实际'): %s", r.Message)
	}
}

// --- String length counts runes, not bytes ---

func TestLengthCountsRunesNotBytes(t *testing.T) {
	m := msg(map[string]any{"name": "你好"}) // 2 runes, 6 bytes

	r, err := Evaluate(Assertion{Path: "body.name", Kind: Length, Expected: "2"}, m, scope())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !r.Passed {
		t.Fatalf("'你好' should have rune length 2, not byte length: %s", r.Message)
	}

	// Explicitly check that byte length (6) does NOT pass
	r, err = Evaluate(Assertion{Path: "body.name", Kind: Length, Expected: "6"}, m, scope())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if r.Passed {
		t.Fatal("'你好' rune length is 2, not byte length 6")
	}
}

// --- InRange with only Min or only Max ---

func TestInRangeMinOnly(t *testing.T) {
	m := msg(map[string]any{"ttl": float64(300)})
	min := 100.0

	// 300 >= 100 → pass
	r, err := Evaluate(Assertion{Path: "body.ttl", Kind: InRange, Min: &min}, m, scope())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !r.Passed {
		t.Fatalf("300 should be >= 100 (min only): %s", r.Message)
	}

	// 300 >= 500 → fail
	high := 500.0
	r, err = Evaluate(Assertion{Path: "body.ttl", Kind: InRange, Min: &high}, m, scope())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if r.Passed {
		t.Fatal("300 should not be >= 500 (min only)")
	}
}

func TestInRangeMaxOnly(t *testing.T) {
	m := msg(map[string]any{"ttl": float64(300)})
	max := 500.0

	// 300 <= 500 → pass
	r, err := Evaluate(Assertion{Path: "body.ttl", Kind: InRange, Max: &max}, m, scope())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !r.Passed {
		t.Fatalf("300 should be <= 500 (max only): %s", r.Message)
	}

	// 300 <= 200 → fail
	low := 200.0
	r, err = Evaluate(Assertion{Path: "body.ttl", Kind: InRange, Max: &low}, m, scope())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if r.Passed {
		t.Fatal("300 should not be <= 200 (max only)")
	}
}

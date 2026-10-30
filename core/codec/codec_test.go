package codec_test

import (
	"strings"
	"testing"

	"github.com/morn/buoy/core/codec"
)

func TestJSONRoundTrip(t *testing.T) {
	c, err := codec.Get("json")
	if err != nil {
		t.Fatalf("Get(\"json\"): %v", err)
	}

	original := map[string]any{"key": "value", "num": float64(42)}
	encoded, err := c.Encode(original)
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}

	decoded, err := c.Decode(encoded)
	if err != nil {
		t.Fatalf("Decode: %v", err)
	}

	m, ok := decoded.(map[string]any)
	if !ok {
		t.Fatalf("expected map[string]any, got %T", decoded)
	}
	if m["key"] != "value" {
		t.Errorf("key: got %v, want \"value\"", m["key"])
	}
	if m["num"] != float64(42) {
		t.Errorf("num: got %v, want 42", m["num"])
	}
}

func TestGetDefaultsToJSON(t *testing.T) {
	c, err := codec.Get("")
	if err != nil {
		t.Fatalf("Get(\"\"): %v", err)
	}
	if c.Name() != "json" {
		t.Errorf("Name(): got %q, want \"json\"", c.Name())
	}
}

func TestGetUnknownCodecNamesIt(t *testing.T) {
	_, err := codec.Get("protobuf")
	if err == nil {
		t.Fatal("expected error for unknown codec, got nil")
	}
	if !strings.Contains(err.Error(), "protobuf") {
		t.Errorf("error should contain codec name \"protobuf\", got: %v", err)
	}
}

func TestDecodeInvalidJSONKeepsRaw(t *testing.T) {
	c, err := codec.Get("json")
	if err != nil {
		t.Fatalf("Get(\"json\"): %v", err)
	}

	raw := []byte("not valid json {{{")
	_, err = c.Decode(raw)
	if err == nil {
		t.Fatal("expected error for invalid JSON, got nil")
	}
	// The caller still has raw bytes — this test confirms Decode returns
	// an error without panic, and the caller can fall back to Raw.
}

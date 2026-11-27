package message

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/morn/buoy/core/codec"
)

func TestEncodeNoCodecSendsTextAsIs(t *testing.T) {
	for _, text := range []string{"hello", `{"b":1,"a":2}`, "", "  {\n \"x\": 1 }\n"} {
		got, err := Encode(text, nil)
		if err != nil {
			t.Fatalf("Encode(%q, nil): %v", text, err)
		}
		if string(got) != text {
			t.Errorf("Encode(%q, nil) = %q, want unchanged", text, got)
		}
	}
}

// json 只校验不重编：字段顺序、空白、大整数都和写的一模一样。
func TestEncodeJSONKeepsBytes(t *testing.T) {
	c, _ := codec.Get("json")
	text := "{\"b\": 1,\n \"a\": 12345678901234567890}"
	got, err := Encode(text, c)
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	if string(got) != text {
		t.Errorf("Encode = %q, want %q", got, text)
	}
}

func TestEncodeJSONRejectsNonJSON(t *testing.T) {
	c, _ := codec.Get("json")
	if _, err := Encode("hello", c); err == nil {
		t.Fatal("Encode(hello, json) should fail: it is not JSON")
	}
}

// 其他 codec 拿到的是 JSON 解析出的值，数字是 json.Number，不丢精度。
type recordCodec struct{ got any }

func (*recordCodec) Name() string               { return "record" }
func (*recordCodec) Decode([]byte) (any, error) { return nil, errors.New("unused") }
func (r *recordCodec) Encode(v any) ([]byte, error) {
	r.got = v
	return []byte("encoded"), nil
}

func TestEncodeOtherCodecGetsParsedValue(t *testing.T) {
	r := &recordCodec{}
	got, err := Encode(`{"n":12345678901234567890}`, r)
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	if string(got) != "encoded" {
		t.Errorf("Encode = %q, want the codec's bytes", got)
	}
	m, ok := r.got.(map[string]any)
	if !ok || m["n"] != json.Number("12345678901234567890") {
		t.Errorf("codec got %#v, want n as json.Number", r.got)
	}
}

func TestEncodeOtherCodecRejectsNonJSON(t *testing.T) {
	if _, err := Encode("hello", &recordCodec{}); err == nil {
		t.Fatal("a structural codec needs JSON text to encode")
	}
}

package message

import (
	"errors"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestRenderJSONCompactsAndIndents(t *testing.T) {
	r := Render([]byte("{\n  \"b\": 1,\n  \"a\": [1, 2]\n}"), nil)
	if r.As != "json" {
		t.Errorf("As = %q", r.As)
	}
	if r.Line != `{"b":1,"a":[1,2]}` {
		t.Errorf("Line = %q（字段顺序要保住）", r.Line)
	}
	if want := "{\n  \"b\": 1,\n  \"a\": [\n    1,\n    2\n  ]\n}"; r.Full != want {
		t.Errorf("Full = %q，想要 %q", r.Full, want)
	}
}

func TestRenderLineIsOneLine(t *testing.T) {
	r := Render([]byte("a\tb\nc\x01d"), nil)
	if r.As != "text" || r.Line != "a b cd" || r.Full != "a\tb\nc\x01d" {
		t.Errorf("文本: As %q Line %q Full %q", r.As, r.Line, r.Full)
	}

	r = Render([]byte{0xff, 0x00, 0x10}, nil)
	if r.As != "hex" || r.Line != "hex ff 00 10" || r.Full != "00000000  ff 00 10" {
		t.Errorf("二进制: As %q Line %q Full %q", r.As, r.Line, r.Full)
	}

	long := make([]byte, 40)
	long[0] = 0xff
	r = Render(long, nil)
	if !strings.HasSuffix(r.Line, " …") || strings.Count(r.Line, " ") != 32+1 {
		t.Errorf("长二进制的 Line 应是 32 组加 …: %q", r.Line)
	}
	if strings.Count(r.Full, "\n") != 2 || !strings.HasPrefix(strings.Split(r.Full, "\n")[1], "00000010  ") {
		t.Errorf("Full 应每行 16 字节、带偏移: %q", r.Full)
	}

	r = Render([]byte(strings.Repeat("x", 600)), nil)
	if utf8.RuneCountInString(r.Line) != 513 || !strings.HasSuffix(r.Line, "…") {
		t.Errorf("长文本 Line 应截成 512 个字加 …，得到 %d 个字", utf8.RuneCountInString(r.Line))
	}
	if strings.ContainsAny(r.Line, "\n\r\t") {
		t.Errorf("Line 有换行")
	}
}

type fakeCodec struct {
	name string
	v    any
	err  error
}

func (f fakeCodec) Name() string                   { return f.name }
func (f fakeCodec) Decode(raw []byte) (any, error) { return f.v, f.err }
func (f fakeCodec) Encode(v any) ([]byte, error)   { return nil, nil }

func TestRenderWithCodecFallsBack(t *testing.T) {
	r := Render([]byte("plain"), fakeCodec{name: "proto", err: errors.New("boom")})
	if r.As != "text" || r.Err != "按 proto 解码失败：boom" || r.Line != "plain" {
		t.Errorf("解码失败应退回自动: %+v", r)
	}

	r = Render([]byte{1, 2}, fakeCodec{name: "fake", v: map[string]any{"k": "v"}})
	if r.As != "fake" || r.Line != `{"k":"v"}` || r.Err != "" {
		t.Errorf("codec 解出的结构: %+v", r)
	}
	if r.Full != "{\n  \"k\": \"v\"\n}" {
		t.Errorf("Full = %q", r.Full)
	}
}

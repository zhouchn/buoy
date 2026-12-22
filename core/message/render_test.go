package message

import (
	"errors"
	"github.com/morn/buoy/core/codec"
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
	if want := "{\n  \"b\": 1,\n  \"a\": [\n    1,\n    2\n  ]\n}"; Full([]byte("{\n  \"b\": 1,\n  \"a\": [1, 2]\n}"), nil) != want {
		t.Errorf("Full 不对")
	}
}

func TestRenderLineIsOneLine(t *testing.T) {
	r := Render([]byte("a\tb\nc\x01d"), nil)
	if full := Full([]byte("a\tb\nc\x01d"), nil); r.As != "text" || r.Line != "a b cd" || full != "a\tb\nc\x01d" {
		t.Errorf("文本: As %q Line %q Full %q", r.As, r.Line, full)
	}

	r = Render([]byte{0xff, 0x00, 0x10}, nil)
	if full := Full([]byte{0xff, 0x00, 0x10}, nil); r.As != "hex" || r.Line != "hex ff 00 10" || full != "00000000  ff 00 10" {
		t.Errorf("二进制: As %q Line %q Full %q", r.As, r.Line, full)
	}

	long := make([]byte, 40)
	long[0] = 0xff
	r = Render(long, nil)
	if !strings.HasSuffix(r.Line, " …") || strings.Count(r.Line, " ") != 32+1 {
		t.Errorf("长二进制的 Line 应是 32 组加 …: %q", r.Line)
	}
	if full := Full(long, nil); strings.Count(full, "\n") != 2 || !strings.HasPrefix(strings.Split(full, "\n")[1], "00000010  ") {
		t.Errorf("Full 应每行 16 字节、带偏移: %q", full)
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
func (f fakeCodec) Encode(string) ([]byte, error)  { return nil, nil }

func TestRenderWithCodecFallsBack(t *testing.T) {
	r := Render([]byte("plain"), fakeCodec{name: "proto", err: errors.New("boom")})
	if r.As != "text" || r.Err != "按 proto 解码失败：boom" || r.Line != "plain" {
		t.Errorf("解码失败应退回自动: %+v", r)
	}

	r = Render([]byte{1, 2}, fakeCodec{name: "fake", v: map[string]any{"k": "v"}})
	if r.As != "fake" || r.Line != `{"k":"v"}` || r.Err != "" {
		t.Errorf("codec 解出的结构: %+v", r)
	}
	if full := Full([]byte{1, 2}, fakeCodec{name: "fake", v: map[string]any{"k": "v"}}); full != "{\n  \"k\": \"v\"\n}" {
		t.Errorf("Full = %q", full)
	}
}

// 指定 json 而内容不是 JSON：退回自动显示，但要说出来。
func TestRenderJSONCodecOnNonJSONSaysSo(t *testing.T) {
	c, _ := codec.Get("json")
	if r := Render([]byte("plain"), c); r.Line != "plain" || r.Err == "" {
		t.Errorf("Render = %+v, want plain with an Err", r)
	}
}

// 字节类 codec（hex、base64、text）解出的是字符串：原样显示，不加 JSON 引号。
func TestRenderStringValueAsIs(t *testing.T) {
	c := fakeCodec{name: "hex", v: "01 a4 ff"}
	if r := Render([]byte{1, 0xa4, 0xff}, c); r.Line != "01 a4 ff" || r.As != "hex" || r.Err != "" {
		t.Errorf("Render = %+v", r)
	}
	if full := Full([]byte{1, 0xa4, 0xff}, c); full != "01 a4 ff" {
		t.Errorf("Full = %q", full)
	}
}

// 收消息时只算列表那一行；详情全文用到才算，而且大的二进制也不按字节
// 分配内存（review I3）。
func TestRenderIsCheapForLargeBinary(t *testing.T) {
	big := make([]byte, 64<<10)
	big[0] = 0xff
	if n := testing.AllocsPerRun(5, func() { Render(big, nil) }); n > 50 {
		t.Errorf("Render 64KB 二进制分配了 %v 次", n)
	}
	if n := testing.AllocsPerRun(5, func() { Full(big, nil) }); n > 50 {
		t.Errorf("Full 64KB 二进制分配了 %v 次", n)
	}
}

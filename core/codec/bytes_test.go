package codec_test

import (
	"strings"
	"testing"

	"github.com/morn/buoy/core/codec"
)

// 字节类 codec：写的文字和线上字节之间的一种写法，解出来是同一种写法的字符串。
func TestByteCodecs(t *testing.T) {
	cases := []struct {
		name  string
		text  string // 用户写的
		raw   []byte // 线上的
		shown string // 解出来显示的
	}{
		{"text", "温度 21℃", []byte("温度 21℃"), "温度 21℃"},
		{"hex", "01 a4 00 10 FF", []byte{0x01, 0xa4, 0x00, 0x10, 0xff}, "01 a4 00 10 ff"},
		{"hex", "01a40010ff", []byte{0x01, 0xa4, 0x00, 0x10, 0xff}, "01 a4 00 10 ff"},
		{"base64", "AaQAEP8=", []byte{0x01, 0xa4, 0x00, 0x10, 0xff}, "AaQAEP8="},
	}
	for _, tc := range cases {
		c, err := codec.Get(tc.name)
		if err != nil {
			t.Fatalf("Get(%q): %v", tc.name, err)
		}
		raw, err := c.Encode(tc.text)
		if err != nil {
			t.Errorf("%s.Encode(%q): %v", tc.name, tc.text, err)
			continue
		}
		if string(raw) != string(tc.raw) {
			t.Errorf("%s.Encode(%q) = % x, want % x", tc.name, tc.text, raw, tc.raw)
		}
		v, err := c.Decode(tc.raw)
		if err != nil {
			t.Errorf("%s.Decode: %v", tc.name, err)
			continue
		}
		if v != tc.shown {
			t.Errorf("%s.Decode = %#v, want %q", tc.name, v, tc.shown)
		}
	}
}

func TestByteCodecsRejectBadInput(t *testing.T) {
	bad := []struct{ name, text string }{
		{"hex", "01 a4 0"}, // 奇数位
		{"hex", "zz"},      // 不是十六进制
		{"base64", "AaQ*"}, // 非法字符
	}
	for _, b := range bad {
		c, _ := codec.Get(b.name)
		if _, err := c.Encode(b.text); err == nil {
			t.Errorf("%s.Encode(%q) should fail", b.name, b.text)
		}
	}
	text, _ := codec.Get("text")
	if _, err := text.Decode([]byte{0xff, 0xfe}); err == nil {
		t.Error("text.Decode of invalid UTF-8 should fail: it is not text")
	}
}

// 错误要说人话：不能把 encoding/hex 的英文原样漏给界面。
func TestByteCodecErrorsAreReadable(t *testing.T) {
	hex, _ := codec.Get("hex")
	if _, err := hex.Encode("70 6f 6"); err == nil || !strings.Contains(err.Error(), "一位") {
		t.Errorf("odd hex: %v", err)
	}
	if _, err := hex.Encode("7z"); err == nil || !strings.Contains(err.Error(), "'z'") {
		t.Errorf("bad hex char: %v", err)
	}
	b64, _ := codec.Get("base64")
	if _, err := b64.Encode("AaQ*"); err == nil || strings.Contains(err.Error(), "illegal") {
		t.Errorf("bad base64: %v", err)
	}
}

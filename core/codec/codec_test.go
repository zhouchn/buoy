package codec_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/morn/buoy/core/codec"
)

// json 的 Encode 只校验：发出去的字节就是写的那段，字段顺序、空白、大整数
// 都不动。
func TestJSONEncodeKeepsText(t *testing.T) {
	c, err := codec.Get("json")
	if err != nil {
		t.Fatalf("Get(\"json\"): %v", err)
	}
	text := "{\"b\": 1,\n \"a\": 12345678901234567890}"
	got, err := c.Encode(text)
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	if string(got) != text {
		t.Errorf("Encode = %q, want %q", got, text)
	}
	if _, err := c.Encode("hello"); err == nil {
		t.Error("Encode(hello) should fail: it is not JSON")
	}

	decoded, err := c.Decode(got)
	if err != nil {
		t.Fatalf("Decode: %v", err)
	}
	if m, ok := decoded.(map[string]any); !ok || m["b"] != float64(1) {
		t.Errorf("Decode = %#v", decoded)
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

// ---------------------------------------------------------------------------
// Minor + I7: 注册表的名字列表以前用 fmt.Sprintf("%v", names)，打出来是
// [json]；而且 map 迭代顺序随机，多注册几个之后每次输出都不一样。
// 文案也必须是中文（Global Constraints）。
// ---------------------------------------------------------------------------

func TestUnknownCodecErrorListsNamesSortedAndInChinese(t *testing.T) {
	codec.Register(stubCodec{"zzz"})
	codec.Register(stubCodec{"aaa"})

	_, err := codec.Get("no-such")
	if err == nil {
		t.Fatal("期望报错")
	}
	msg := err.Error()
	if strings.Contains(msg, "[") || strings.Contains(msg, "]") {
		t.Errorf("名字列表不该是 Go 的切片写法: %s", msg)
	}
	if strings.Index(msg, "aaa") > strings.Index(msg, "zzz") {
		t.Errorf("名字列表应当排序: %s", msg)
	}
	if !strings.Contains(msg, "no-such") {
		t.Errorf("错误里应当点名请求的编解码器: %s", msg)
	}
	var han bool
	for _, r := range msg {
		if r >= 0x4E00 && r <= 0x9FFF {
			han = true
			break
		}
	}
	if !han {
		t.Errorf("错误文案应当是中文: %s", msg)
	}
}

type stubCodec struct{ name string }

func (c stubCodec) Name() string                  { return c.name }
func (c stubCodec) Decode(_ []byte) (any, error)  { return nil, nil }
func (c stubCodec) Encode(string) ([]byte, error) { return nil, nil }

func TestNamesListBuiltinsPlainestFirst(t *testing.T) {
	names := codec.Names()
	if !slices.Equal(names[:4], []string{"text", "hex", "base64", "json"}) {
		t.Errorf("Names() = %v, want text, hex, base64, json first", names)
	}
	if !slices.IsSorted(names[4:]) {
		t.Errorf("Names() = %v, want the rest sorted", names)
	}
}

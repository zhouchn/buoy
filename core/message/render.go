package message

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/morn/buoy/core/codec"
)

func msgDecodeFailed(name string, err error) string {
	return fmt.Sprintf("按 %s 解码失败：%v", name, err)
}

// Rendered 是一条负载在列表里的样子。详情全文用 Full 另算：它可能很大，
// 只在选中时才需要，不该每条消息收进来都算一遍（review I3）。
type Rendered struct {
	Line string // 一行：无换行、无控制字符，至多 lineRunes 个字
	As   string // 实际用的解码："json" / "text" / "hex" / codec 名
	Err  string // 指定的 codec 解码失败时的原因（已退回自动）；否则 ""
}

const (
	lineRunes   = 512 // Line 的字数上限，超出截断加 …
	lineHexMax  = 32  // Line 里十六进制最多显示的字节
	fullHexWide = 16  // Full 里十六进制每行的字节
)

// Render 渲染 raw 的列表一行。c 为 nil 表示「自动」：能解析成 JSON 走 json，
// 否则合法 UTF-8 走 text，否则 hex。c 非 nil 时先用它解码，失败退回自动并
// 写 Err；解出字符串（字节类 codec）原样显示，其他按 JSON。
//
// 名为 json 的 codec 与自动里的 JSON 走同一条路：直接压缩原始字节，字段顺序
// 不变（解码成 map 再序列化会打乱）。其他 codec 解出的结构按 JSON 的样子渲染。
func Render(raw []byte, c codec.Codec) Rendered {
	if v, ok, err := decode(raw, c); ok {
		if str, isStr := v.(string); isStr {
			return Rendered{Line: oneLine(str), As: c.Name()}
		}
		line, merr := json.Marshal(v)
		if merr == nil {
			return Rendered{Line: oneLine(string(line)), As: c.Name()}
		}
		r := autoLine(raw)
		r.Err = msgDecodeFailed(c.Name(), merr)
		return r
	} else if err != nil {
		r := autoLine(raw)
		r.Err = msgDecodeFailed(c.Name(), err)
		return r
	}
	return autoLine(raw)
}

// Full 是 raw 在详情里的全文：JSON 缩进、文本原样、二进制按行十六进制；
// c 的含义同 Render。
func Full(raw []byte, c codec.Codec) string {
	if v, ok, _ := decode(raw, c); ok {
		if str, isStr := v.(string); isStr {
			return str
		}
		if full, err := json.MarshalIndent(v, "", "  "); err == nil {
			return string(full)
		}
	}
	if json.Valid(raw) {
		var full bytes.Buffer
		_ = json.Indent(&full, raw, "", "  ")
		return full.String()
	}
	if utf8.Valid(raw) {
		return string(raw)
	}
	return hexFull(raw)
}

// decode runs c on raw when c is a codec other than json: ok is whether it
// gave a value; err is why it did not.
//
// json 不走 c：合法的 JSON 交给自动那条路原样压缩（保字段顺序）；不合法的
// 要报出来，否则按 json 显示一段文字会悄悄退回自动，看不出规则没对上。
func decode(raw []byte, c codec.Codec) (v any, ok bool, err error) {
	if c == nil {
		return nil, false, nil
	}
	if c.Name() == "json" {
		if json.Valid(raw) {
			return nil, false, nil
		}
		_, err = c.Decode(raw)
		return nil, false, err
	}
	v, err = c.Decode(raw)
	return v, err == nil, err
}

func autoLine(raw []byte) Rendered {
	if json.Valid(raw) {
		var line bytes.Buffer
		_ = json.Compact(&line, raw)
		return Rendered{Line: oneLine(line.String()), As: "json"}
	}
	if utf8.Valid(raw) {
		return Rendered{Line: oneLine(string(raw)), As: "text"}
	}
	return Rendered{Line: hexLine(raw), As: "hex"}
}

// oneLine turns s into one line: tabs and line breaks become spaces, other
// control characters go, and it is cut at lineRunes.
func oneLine(s string) string {
	var b strings.Builder
	n := 0
	for _, r := range s {
		switch {
		case r == '\t' || r == '\n' || r == '\r':
			r = ' '
		case unicode.IsControl(r):
			continue
		}
		if n == lineRunes {
			b.WriteString("…")
			break
		}
		b.WriteRune(r)
		n++
	}
	return b.String()
}

const hexDigits = "0123456789abcdef"

func hexLine(raw []byte) string {
	var b strings.Builder
	b.Grow(4 + 3*lineHexMax + 4)
	b.WriteString("hex")
	for i, x := range raw {
		if i == lineHexMax {
			b.WriteString(" …")
			break
		}
		b.WriteByte(' ')
		b.WriteByte(hexDigits[x>>4])
		b.WriteByte(hexDigits[x&0xf])
	}
	return b.String()
}

func hexFull(raw []byte) string {
	var b strings.Builder
	rows := (len(raw) + fullHexWide - 1) / fullHexWide
	b.Grow(rows*(10+1) + 3*len(raw))
	for off := 0; off < len(raw); off += fullHexWide {
		if off > 0 {
			b.WriteByte('\n')
		}
		for shift := 28; shift >= 0; shift -= 4 {
			b.WriteByte(hexDigits[(off>>shift)&0xf])
		}
		b.WriteByte(' ')
		for _, x := range raw[off:min(off+fullHexWide, len(raw))] {
			b.WriteByte(' ')
			b.WriteByte(hexDigits[x>>4])
			b.WriteByte(hexDigits[x&0xf])
		}
	}
	return b.String()
}

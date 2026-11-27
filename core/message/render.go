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

// Rendered 是一条负载的两种显示：列表里的一行与详情里的全文。
type Rendered struct {
	Line string // 一行：无换行、无控制字符，至多 lineRunes 个字
	Full string // 详情：JSON 缩进、文本原样、二进制按行十六进制
	As   string // 实际用的解码："json" / "text" / "hex" / codec 名
	Err  string // 指定的 codec 解码失败时的原因（已退回自动）；否则 ""
}

const (
	lineRunes   = 512 // Line 的字数上限，超出截断加 …
	lineHexMax  = 32  // Line 里十六进制最多显示的字节
	fullHexWide = 16  // Full 里十六进制每行的字节
)

// Render 渲染 raw。c 为 nil 表示「自动」：能解析成 JSON 走 json，否则合法
// UTF-8 走 text，否则 hex。c 非 nil 时先用它解码，失败退回自动并写 Err。
//
// 名为 json 的 codec 与自动里的 JSON 走同一条路：直接压缩 / 缩进原始字节，
// 字段顺序不变（解码成 map 再序列化会打乱）。其他 codec 解出的结构按 JSON
// 的样子渲染。
func Render(raw []byte, c codec.Codec) Rendered {
	if c != nil && c.Name() != "json" {
		v, err := c.Decode(raw)
		if err == nil {
			line, err1 := json.Marshal(v)
			full, err2 := json.MarshalIndent(v, "", "  ")
			if err1 == nil && err2 == nil {
				return Rendered{Line: oneLine(string(line)), Full: string(full), As: c.Name()}
			}
			err = err1
			if err == nil {
				err = err2
			}
		}
		r := auto(raw)
		r.Err = msgDecodeFailed(c.Name(), err)
		return r
	}
	return auto(raw)
}

func auto(raw []byte) Rendered {
	if json.Valid(raw) {
		var line, full bytes.Buffer
		_ = json.Compact(&line, raw)
		_ = json.Indent(&full, raw, "", "  ")
		return Rendered{Line: oneLine(line.String()), Full: full.String(), As: "json"}
	}
	if utf8.Valid(raw) {
		return Rendered{Line: oneLine(string(raw)), Full: string(raw), As: "text"}
	}
	return Rendered{Line: hexLine(raw), Full: hexFull(raw), As: "hex"}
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

func hexLine(raw []byte) string {
	var b strings.Builder
	b.WriteString("hex")
	for i, x := range raw {
		if i == lineHexMax {
			b.WriteString(" …")
			break
		}
		fmt.Fprintf(&b, " %02x", x)
	}
	return b.String()
}

func hexFull(raw []byte) string {
	var b strings.Builder
	for off := 0; off < len(raw); off += fullHexWide {
		if off > 0 {
			b.WriteByte('\n')
		}
		fmt.Fprintf(&b, "%08x ", off)
		for _, x := range raw[off:min(off+fullHexWide, len(raw))] {
			fmt.Fprintf(&b, " %02x", x)
		}
	}
	return b.String()
}

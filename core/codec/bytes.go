package codec

import (
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// 字节类 codec：不解释结构，只是写的文字和线上字节之间的一种写法。解出的
// 值是同一种写法的字符串，显示时原样显示。

func init() {
	Register(textCodec{})
	Register(hexCodec{})
	Register(base64Codec{})
}

func msgNotUTF8() string { return "不是 UTF-8 文本" }
func msgHexOdd() string  { return "Hex 要两位一个字节，最后一个只有一位" }
func msgHexBadChar(r rune) string {
	return fmt.Sprintf("Hex 里只能有 0-9、a-f 和空白，%q 不是", r)
}
func msgBadBase64(at int64) string {
	return fmt.Sprintf("不是合法的 Base64：第 %d 个字符处出错", at+1)
}

type textCodec struct{}

func (textCodec) Name() string { return "text" }

func (textCodec) Decode(raw []byte) (any, error) {
	if !utf8.Valid(raw) {
		return nil, errors.New(msgNotUTF8())
	}
	return string(raw), nil
}

func (textCodec) Encode(text string) ([]byte, error) { return []byte(text), nil }

type hexCodec struct{}

func (hexCodec) Name() string { return "hex" }

// Decode 每字节两位小写、空格分开：和输入时可以写的样子一致。
func (hexCodec) Decode(raw []byte) (any, error) {
	var b strings.Builder
	for i, c := range raw {
		if i > 0 {
			b.WriteByte(' ')
		}
		fmt.Fprintf(&b, "%02x", c)
	}
	return b.String(), nil
}

// Encode 允许空白分隔（空格、换行），大小写都行。
func (hexCodec) Encode(text string) ([]byte, error) {
	compact := strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, text)
	raw, err := hex.DecodeString(compact)
	var bad hex.InvalidByteError
	switch {
	case errors.As(err, &bad):
		return nil, errors.New(msgHexBadChar(rune(bad)))
	case err != nil:
		return nil, errors.New(msgHexOdd())
	}
	return raw, nil
}

type base64Codec struct{}

func (base64Codec) Name() string { return "base64" }

func (base64Codec) Decode(raw []byte) (any, error) {
	return base64.StdEncoding.EncodeToString(raw), nil
}

func (base64Codec) Encode(text string) ([]byte, error) {
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(text))
	var bad base64.CorruptInputError
	if errors.As(err, &bad) {
		return nil, errors.New(msgBadBase64(int64(bad)))
	}
	if err != nil {
		return nil, errors.New(msgBadBase64(0))
	}
	return raw, nil
}

package message

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/morn/buoy/core/codec"
)

func msgNotJSON(name string) string {
	return fmt.Sprintf("按 %s 编码要求消息内容是 JSON", name)
}

// Encode 把要发的那段文字变成线上的字节。工作台的发布和用例的发布都走这里，
// 两处发出去的同一段文字必须是同一份字节。
//
//   - c 为 nil：原样发送，文字就是字节。
//   - json：只校验是不是 JSON，字节仍是写的那段——解析再序列化会重排字段、
//     让超出 float64 的整数丢精度，那发出去的就不是用户写的了。
//   - 其他 codec（结构编解码，如 msgpack）：文字是该结构的 JSON 写法，解析
//     （数字保留为 json.Number）后交给 c.Encode。
func Encode(text string, c codec.Codec) ([]byte, error) {
	if c == nil {
		return []byte(text), nil
	}
	if c.Name() == "json" {
		if !json.Valid([]byte(text)) {
			return nil, errors.New(msgNotJSON(c.Name()))
		}
		return []byte(text), nil
	}
	dec := json.NewDecoder(bytes.NewReader([]byte(text)))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, fmt.Errorf("%s: %w", msgNotJSON(c.Name()), err)
	}
	if dec.More() {
		return nil, errors.New(msgNotJSON(c.Name()))
	}
	return c.Encode(v)
}

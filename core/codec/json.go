package codec

import (
	"encoding/json"
	"errors"
	"fmt"
)

func init() {
	Register(jsonCodec{})
}

func msgNotJSON() string { return "消息内容不是合法的 JSON" }

type jsonCodec struct{}

func (jsonCodec) Name() string { return "json" }

func (jsonCodec) Decode(raw []byte) (any, error) {
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil, fmt.Errorf("JSON decode failed: %w", err)
	}
	return v, nil
}

// Encode 只校验不重编：解析再序列化会重排字段、让超出 float64 的整数丢精度，
// 发出去的就不是用户写的了。
func (jsonCodec) Encode(text string) ([]byte, error) {
	if !json.Valid([]byte(text)) {
		return nil, errors.New(msgNotJSON())
	}
	return []byte(text), nil
}

// Package codec provides a pluggable payload encoding/decoding layer.
// Register codecs at init time; retrieve them concurrently at runtime.
package codec

import (
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"
)

// ---------------------------------------------------------------------------
// User-facing message templates (centralized for future i18n)
// ---------------------------------------------------------------------------

func msgUnknownCodec(name, available string) string {
	return fmt.Sprintf("无法识别的编解码器 %q，仅支持: %s", name, available)
}

func msgNoCodecs() string { return "（无）" }

// Codec encodes and decodes MQTT message payloads.
//
// Encode 的输入是用户写的那段文字（用例的 payload、工作台的输入框），各
// codec 自己解释它：json 校验后原样发，hex 按十六进制解析，结构编解码把它当
// 该结构的 JSON 写法。Decode 出的值给断言和显示用：字符串原样显示，其他按
// JSON 显示。
type Codec interface {
	Name() string
	Decode(raw []byte) (any, error)
	Encode(text string) ([]byte, error)
}

var (
	mu       sync.RWMutex
	registry = make(map[string]Codec)
)

// Register adds a Codec to the global registry.
// It is intended to be called from init functions.
func Register(c Codec) {
	mu.Lock()
	defer mu.Unlock()
	registry[c.Name()] = c
}

// Get returns the Codec registered under name.
// An empty name is treated as "json".
// If no codec is found, the error message includes the requested name.
func Get(name string) (Codec, error) {
	if name == "" {
		name = "json"
	}
	mu.RLock()
	defer mu.RUnlock()
	c, ok := registry[name]
	if !ok {
		return nil, errors.New(msgUnknownCodec(name, available()))
	}
	return c, nil
}

// builtinOrder is how the built-in codecs are listed: the plainest first.
var builtinOrder = []string{"text", "hex", "base64", "json"}

// Names are the registered codec names as a format picker lists them: the
// built-in ones from plainest to most structured, then the rest by name.
func Names() []string {
	mu.RLock()
	defer mu.RUnlock()
	names := make([]string, 0, len(registry))
	for _, n := range builtinOrder {
		if _, ok := registry[n]; ok {
			names = append(names, n)
		}
	}
	var rest []string
	for n := range registry {
		if !slices.Contains(builtinOrder, n) {
			rest = append(rest, n)
		}
	}
	sort.Strings(rest)
	return append(names, rest...)
}

// available returns a comma-separated list of registered codec names.
// Caller must hold mu (at least RLock).
func available() string {
	if len(registry) == 0 {
		return msgNoCodecs()
	}
	names := make([]string, 0, len(registry))
	for n := range registry {
		names = append(names, n)
	}
	// 排序：map 的迭代顺序是随机的，不排的话同一条错误每次打出来都不一样。
	sort.Strings(names)
	return strings.Join(names, ", ")
}

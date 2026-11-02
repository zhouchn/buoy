// Package codec provides a pluggable payload encoding/decoding layer.
// Register codecs at init time; retrieve them concurrently at runtime.
package codec

import (
	"errors"
	"fmt"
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
type Codec interface {
	Name() string
	Decode(raw []byte) (any, error)
	Encode(v any) ([]byte, error)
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

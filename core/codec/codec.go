// Package codec provides a pluggable payload encoding/decoding layer.
// Register codecs at init time; retrieve them concurrently at runtime.
package codec

import (
	"fmt"
	"sync"
)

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
		return nil, fmt.Errorf("unknown codec %q; available codecs: %s", name, available())
	}
	return c, nil
}

// available returns a comma-separated list of registered codec names.
// Caller must hold mu (at least RLock).
func available() string {
	if len(registry) == 0 {
		return "(none)"
	}
	var names []string
	for n := range registry {
		names = append(names, n)
	}
	// Single element is the common case; no need to sort for v1.
	return fmt.Sprintf("%v", names)
}

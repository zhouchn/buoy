// Package verify defines the Verifier interface for claiming response messages
// from a message stream, and a global registry for verifier lookup.
package verify

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/morn/buoy/core/message"
	"github.com/morn/buoy/core/mqttx"
	"github.com/morn/buoy/core/suite"
	"github.com/morn/buoy/core/vars"
)

// ---------------------------------------------------------------------------
// User-facing message templates (centralized for future i18n)
// ---------------------------------------------------------------------------

func msgUnknownVerifier(name string) string {
	return fmt.Sprintf("未知的验证器 %q，仅支持: %s", name, registeredNames())
}

func msgDecodePayloadFailed(topic string, err error) string {
	return fmt.Sprintf("topic %s 的消息体解码失败，跳过该消息: %v", topic, err)
}

func msgCodecNotFound(name string, err error) string {
	return fmt.Sprintf("获取编解码器 %q 失败: %v", name, err)
}

// Request carries everything a Verifier needs to claim a response message.
type Request struct {
	Client      mqttx.Client
	Wait        suite.Wait
	Correlation []byte // correlation 模式下本步使用的 correlation-data
	Scope       vars.Scope
	Timeout     time.Duration
}

// Outcome is the result of a Verify call.
type Outcome struct {
	Message *message.Message
	TimedOut bool
	Elapsed  time.Duration
}

// Verifier claims a response message from a stream.
type Verifier interface {
	Name() string
	Verify(ctx context.Context, r Request) (Outcome, error)
}

// ---------------------------------------------------------------------------
// Registry
// ---------------------------------------------------------------------------

var (
	mu       sync.RWMutex
	registry = make(map[string]Verifier)
)

// Register adds a Verifier to the global registry.
func Register(v Verifier) {
	mu.Lock()
	defer mu.Unlock()
	registry[v.Name()] = v
}

// Get returns the Verifier registered under name.
// An empty name is treated as "mqtt".
func Get(name string) (Verifier, error) {
	if name == "" {
		name = "mqtt"
	}
	mu.RLock()
	defer mu.RUnlock()
	v, ok := registry[name]
	if !ok {
		return nil, fmt.Errorf("%s", msgUnknownVerifier(name))
	}
	return v, nil
}

// registeredNames returns a comma-separated list of registered verifier names.
// Caller must hold mu (at least RLock).
func registeredNames() string {
	if len(registry) == 0 {
		return "(无)"
	}
	var names []string
	for n := range registry {
		names = append(names, n)
	}
	return fmt.Sprintf("%v", names)
}

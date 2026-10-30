// Package testbroker provides an in-process MQTT broker for testing.
package testbroker

import (
	"io"
	"log/slog"
	"net"
	"sync/atomic"
	"testing"
	"time"

	mqtt "github.com/mochi-mqtt/server/v2"
	"github.com/mochi-mqtt/server/v2/hooks/auth"
	"github.com/mochi-mqtt/server/v2/listeners"
	"github.com/mochi-mqtt/server/v2/packets"
)

// Start 启动一个允许所有连接的进程内 MQTT broker。
// 端口动态分配，t.Cleanup 自动关闭。
func Start(t *testing.T) (string, int) {
	return startBroker(t, true, "", "", nil)
}

// StartWithAuth 启动一个需要身份验证的进程内 broker。
// denySubscribe 列出需要拒绝订阅的 topic。
func StartWithAuth(t *testing.T, username, password string, denySubscribe []string) (string, int) {
	return startBroker(t, false, username, password, denySubscribe)
}

func startBroker(t *testing.T, allowAll bool, username, password string, denySubscribe []string) (string, int) {
	t.Helper()

	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("testbroker: 监听失败: %v", err)
	}
	port := l.Addr().(*net.TCPAddr).Port

	server := mqtt.New(&mqtt.Options{
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})

	if allowAll {
		if err := server.AddHook(new(auth.AllowHook), nil); err != nil {
			l.Close()
			t.Fatalf("testbroker: 添加认证钩子失败: %v", err)
		}
	} else {
		hook := &testAuthHook{
			username:      username,
			password:      password,
			denySubscribe: make(map[string]bool),
		}
		for _, topic := range denySubscribe {
			hook.denySubscribe[topic] = true
		}
		if err := server.AddHook(hook, nil); err != nil {
			l.Close()
			t.Fatalf("testbroker: 添加认证钩子失败: %v", err)
		}
	}

	nl := listeners.NewNet("test", l)
	if err := server.AddListener(nl); err != nil {
		l.Close()
		t.Fatalf("testbroker: 添加监听器失败: %v", err)
	}

	serveErr := make(chan error, 1)
	go func() { serveErr <- server.Serve() }()

	t.Cleanup(func() {
		_ = server.Close()
		select {
		case err := <-serveErr:
			if err != nil {
				t.Errorf("testbroker: broker 异常退出: %v", err)
			}
		case <-time.After(3 * time.Second):
			t.Error("testbroker: broker 关闭超时")
		}
	})

	return "127.0.0.1", port
}

// PublishCounter 统计 broker 收到的 PUBLISH 消息数量。
// 通过 StartWithCounter 返回，调用 Count() 获取当前计数。
type PublishCounter struct {
	n atomic.Int64
}

// Count 返回 broker 收到的 PUBLISH 消息总数。
func (c *PublishCounter) Count() int64 {
	return c.n.Load()
}

// publishCountHook 在每次收到 PUBLISH 时递增计数器。
type publishCountHook struct {
	mqtt.HookBase
	counter *PublishCounter
}

func (h *publishCountHook) ID() string { return "publish-counter" }

func (h *publishCountHook) Provides(b byte) bool {
	return b == mqtt.OnPublish
}

func (h *publishCountHook) OnPublish(cl *mqtt.Client, pk packets.Packet) (packets.Packet, error) {
	h.counter.n.Add(1)
	return pk, nil
}

// StartWithCounter 启动一个允许所有连接的进程内 broker，并返回一个 PublishCounter
// 用于统计 broker 侧收到的 PUBLISH 消息数量。
func StartWithCounter(t *testing.T) (string, int, *PublishCounter) {
	t.Helper()

	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("testbroker: 监听失败: %v", err)
	}
	port := l.Addr().(*net.TCPAddr).Port

	server := mqtt.New(&mqtt.Options{
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})

	if err := server.AddHook(new(auth.AllowHook), nil); err != nil {
		l.Close()
		t.Fatalf("testbroker: 添加认证钩子失败: %v", err)
	}

	counter := &PublishCounter{}
	if err := server.AddHook(&publishCountHook{counter: counter}, nil); err != nil {
		l.Close()
		t.Fatalf("testbroker: 添加计数钩子失败: %v", err)
	}

	nl := listeners.NewNet("test", l)
	if err := server.AddListener(nl); err != nil {
		l.Close()
		t.Fatalf("testbroker: 添加监听器失败: %v", err)
	}

	serveErr := make(chan error, 1)
	go func() { serveErr <- server.Serve() }()

	t.Cleanup(func() {
		_ = server.Close()
		select {
		case err := <-serveErr:
			if err != nil {
				t.Errorf("testbroker: broker 异常退出: %v", err)
			}
		case <-time.After(3 * time.Second):
			t.Error("testbroker: broker 关闭超时")
		}
	})

	return "127.0.0.1", port, counter
}

// testAuthHook 实现测试用 MQTT broker 的认证和 ACL 检查。
type testAuthHook struct {
	mqtt.HookBase
	username      string
	password      string
	denySubscribe map[string]bool
}

func (h *testAuthHook) ID() string { return "test-auth" }

func (h *testAuthHook) Provides(b byte) bool {
	return b == mqtt.OnConnectAuthenticate || b == mqtt.OnACLCheck
}

func (h *testAuthHook) OnConnectAuthenticate(cl *mqtt.Client, pk packets.Packet) bool {
	return string(pk.Connect.Username) == h.username &&
		string(pk.Connect.Password) == h.password
}

func (h *testAuthHook) OnACLCheck(cl *mqtt.Client, topic string, write bool) bool {
	if write {
		return true
	}
	return !h.denySubscribe[topic]
}

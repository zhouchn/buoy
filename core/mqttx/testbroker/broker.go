// Package testbroker provides an in-process MQTT broker for testing.
package testbroker

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"log/slog"
	"net"
	"sync"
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

// extra hooks observe the broker for a test (publish counts, client IDs).
func startBroker(t *testing.T, allowAll bool, username, password string, denySubscribe []string, extra ...mqtt.Hook) (string, int) {
	t.Helper()
	h, p, _ := start(t, TCP, brokerOpts{allowAll: allowAll, username: username, password: password, denySubscribe: denySubscribe, hooks: extra})
	return h, p
}

// Listener is how a testbroker takes connections.
type Listener int

const (
	TCP Listener = iota // mqtt
	TLS                 // mqtts
	WS                  // ws，任何路径都接（mochi 挂在 /）
	WSS                 // wss
)

func (l Listener) String() string { return [...]string{"tcp", "tls", "ws", "wss"}[l] }

// Opt adjusts a broker started with StartOn.
type Opt func(*brokerOpts)

type brokerOpts struct {
	allowAll          bool
	username          string
	password          string
	denySubscribe     []string
	hooks             []mqtt.Hook
	requireClientCert bool
	kicker            *Kicker
	gate              *Gate
}

// Gate turns a broker started with Gated from letting everyone in to
// turning every new connection away as not authorised — 像 broker 那边改了
// 密码：连着的照旧，断了再连就进不来。
type Gate struct{ closed atomic.Bool }

// Close turns new connections away from now on.
func (g *Gate) Close() { g.closed.Store(true) }

// Gated lets g turn the broker's new connections away. It takes the place
// of the allow-all hook.
func Gated(g *Gate) Opt { return func(o *brokerOpts) { o.gate = g } }

type gateHook struct {
	mqtt.HookBase
	g *Gate
}

func (h *gateHook) ID() string { return "gate" }
func (h *gateHook) Provides(b byte) bool {
	return b == mqtt.OnConnectAuthenticate || b == mqtt.OnACLCheck
}
func (h *gateHook) OnConnectAuthenticate(*mqtt.Client, packets.Packet) bool {
	return !h.g.closed.Load()
}
func (h *gateHook) OnACLCheck(*mqtt.Client, string, bool) bool { return true }

// Kicker drops clients of a broker started with Kickable, as a network
// failure would: the socket is closed without a DISCONNECT, so the broker
// publishes the client's will.
type Kicker struct {
	mu     sync.Mutex
	server *mqtt.Server
}

// HoldPublishes makes the broker sit on every PUBLISH it receives until
// release is closed: no PUBACK goes back meanwhile, so a QoS 1 publish stays
// in flight. 测试要在 broker 关闭前关掉 release（在 StartOn 之后注册的
// t.Cleanup 先跑）。
func HoldPublishes(release <-chan struct{}) Opt {
	return func(o *brokerOpts) { o.hooks = append(o.hooks, &holdHook{release: release}) }
}

type holdHook struct {
	mqtt.HookBase
	release <-chan struct{}
}

func (h *holdHook) ID() string           { return "hold-publishes" }
func (h *holdHook) Provides(b byte) bool { return b == mqtt.OnPublish }
func (h *holdHook) OnPublish(cl *mqtt.Client, pk packets.Packet) (packets.Packet, error) {
	<-h.release
	return pk, nil
}

// Kickable lets k drop clients of the broker.
func Kickable(k *Kicker) Opt { return func(o *brokerOpts) { o.kicker = k } }

// Kick drops the client with clientID; false if it is not connected.
func (k *Kicker) Kick(clientID string) bool {
	k.mu.Lock()
	s := k.server
	k.mu.Unlock()
	if s == nil {
		return false
	}
	cl, ok := s.Clients.Get(clientID)
	if !ok {
		return false
	}
	cl.Stop(errKicked)
	return true
}

// Connected reports whether the client with clientID is connected now.
func (k *Kicker) Connected(clientID string) bool {
	k.mu.Lock()
	s := k.server
	k.mu.Unlock()
	if s == nil {
		return false
	}
	cl, ok := s.Clients.Get(clientID)
	return ok && !cl.Closed()
}

var errKicked = errors.New("testbroker: kicked")

// RequireClientCert makes a TLS or WSS broker ask for a client certificate
// signed by its CA (Certs.ClientCertFile / ClientKeyFile).
func RequireClientCert() Opt { return func(o *brokerOpts) { o.requireClientCert = true } }

// RecordConnects keeps every CONNECT packet the broker receives in c.
func RecordConnects(c *Connects) Opt {
	return func(o *brokerOpts) { o.hooks = append(o.hooks, &connectHook{c: c}) }
}

// StartOn starts an allow-all broker taking connections over l. certs is
// set for TLS and WSS only.
func StartOn(t *testing.T, l Listener, opts ...Opt) (host string, port int, certs *Certs) {
	t.Helper()
	o := brokerOpts{allowAll: true}
	for _, f := range opts {
		f(&o)
	}
	return start(t, l, o)
}

func start(t *testing.T, kind Listener, o brokerOpts) (string, int, *Certs) {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("testbroker: 监听失败: %v", err)
	}
	port := l.Addr().(*net.TCPAddr).Port

	var certs *Certs
	var tlsCfg *tls.Config
	if kind == TLS || kind == WSS {
		var srv tls.Certificate
		var pool *x509.CertPool
		certs, srv, pool = newCerts(t)
		tlsCfg = &tls.Config{Certificates: []tls.Certificate{srv}, MinVersion: tls.VersionTLS12}
		if o.requireClientCert {
			tlsCfg.ClientAuth, tlsCfg.ClientCAs = tls.RequireAndVerifyClientCert, pool
		}
	}

	server := mqtt.New(&mqtt.Options{
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	if o.kicker != nil {
		o.kicker.mu.Lock()
		o.kicker.server = server
		o.kicker.mu.Unlock()
	}
	if o.allowAll && o.gate != nil {
		if err := server.AddHook(&gateHook{g: o.gate}, nil); err != nil {
			l.Close()
			t.Fatalf("testbroker: 添加认证钩子失败: %v", err)
		}
	} else if o.allowAll {
		if err := server.AddHook(new(auth.AllowHook), nil); err != nil {
			l.Close()
			t.Fatalf("testbroker: 添加认证钩子失败: %v", err)
		}
	} else {
		hook := &testAuthHook{
			username:      o.username,
			password:      o.password,
			denySubscribe: make(map[string]bool),
		}
		for _, topic := range o.denySubscribe {
			hook.denySubscribe[topic] = true
		}
		if err := server.AddHook(hook, nil); err != nil {
			l.Close()
			t.Fatalf("testbroker: 添加认证钩子失败: %v", err)
		}
	}
	for _, h := range o.hooks {
		if err := server.AddHook(h, nil); err != nil {
			l.Close()
			t.Fatalf("testbroker: 添加钩子 %s 失败: %v", h.ID(), err)
		}
	}

	var listener listeners.Listener
	switch kind {
	case TCP:
		listener = listeners.NewNet("test", l)
	case TLS:
		listener = listeners.NewNet("test", tls.NewListener(l, tlsCfg))
	case WS, WSS:
		// mochi 的 WebSocket 监听器要自己按地址监听：先占到一个空闲端口再
		// 放开交给它。中间被别的进程抢走的窗口在测试里可以接受。
		l.Close()
		listener = listeners.NewWebsocket(listeners.Config{ID: "test", Address: l.Addr().String(), TLSConfig: tlsCfg})
	}
	if err := server.AddListener(listener); err != nil {
		l.Close()
		t.Fatalf("testbroker: 添加监听器失败: %v", err)
	}

	serveErr := make(chan error, 1)
	go func() { serveErr <- server.Serve() }()
	if kind == WS || kind == WSS {
		// WebSocket 监听器在 Serve 的 goroutine 里才开始 ListenAndServe：等端口
		// 真的接得了连接再返回，否则测试第一下拨号会被拒。
		addr := l.Addr().String()
		deadline := time.Now().Add(2 * time.Second)
		for {
			c, err := net.DialTimeout("tcp", addr, 100*time.Millisecond)
			if err == nil {
				c.Close()
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("testbroker: WebSocket 监听 %s 没起来: %v", addr, err)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}

	t.Cleanup(func() {
		// 先等客户端都走完再关：mochi 的 Close 不加锁地改它的状态，而一条
		// WebSocket 连接的 handler 在 http.Server.Shutdown 之后仍在跑（升级后
		// 的连接不归 Shutdown 管），两边在 -race 下撞上。客户端从 Clients 里
		// 删掉时持锁，这里持锁读一次 Len，就给了「handler 读过的」到「Close
		// 写的」之间一条先后关系。等不到也照关：只是退回原来的样子。
		for deadline := time.Now().Add(time.Second); server.Clients.Len() > 0 && time.Now().Before(deadline); {
			time.Sleep(5 * time.Millisecond)
		}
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

	return "127.0.0.1", port, certs
}

// Connects records the CONNECT packets a broker receives, in order: what
// keepalive, clean flag, will and properties a client actually sent.
type Connects struct {
	mu  sync.Mutex
	pks []packets.Packet
}

// Last is the most recent CONNECT, or the zero packet if none came.
func (c *Connects) Last() packets.Packet {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.pks) == 0 {
		return packets.Packet{}
	}
	return c.pks[len(c.pks)-1]
}

type connectHook struct {
	mqtt.HookBase
	c *Connects
}

func (h *connectHook) ID() string           { return "connects" }
func (h *connectHook) Provides(b byte) bool { return b == mqtt.OnConnect }
func (h *connectHook) OnConnect(cl *mqtt.Client, pk packets.Packet) error {
	h.c.mu.Lock()
	h.c.pks = append(h.c.pks, pk)
	h.c.mu.Unlock()
	return nil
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
	counter := &PublishCounter{}
	h, p := startBroker(t, true, "", "", nil, &publishCountHook{counter: counter})
	return h, p, counter
}

// ClientIDs 记录连上 broker 的客户端 ID，按连接顺序。
type ClientIDs struct {
	mu  sync.Mutex
	ids []string
}

// All 返回目前为止连上来的全部客户端 ID 的副本。
func (c *ClientIDs) All() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.ids...)
}

type clientIDHook struct {
	mqtt.HookBase
	ids *ClientIDs
}

func (h *clientIDHook) ID() string { return "client-ids" }

func (h *clientIDHook) Provides(b byte) bool { return b == mqtt.OnConnect }

func (h *clientIDHook) OnConnect(cl *mqtt.Client, pk packets.Packet) error {
	h.ids.mu.Lock()
	h.ids.ids = append(h.ids.ids, cl.ID)
	h.ids.mu.Unlock()
	return nil
}

// StartWithClientIDs 启动一个允许所有连接的进程内 broker，并记录每个连上来的
// 客户端 ID——用来断言连接参数里的 clientId 模板渲染成了什么。
func StartWithClientIDs(t *testing.T) (string, int, *ClientIDs) {
	t.Helper()
	ids := &ClientIDs{}
	h, p := startBroker(t, true, "", "", nil, &clientIDHook{ids: ids})
	return h, p, ids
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

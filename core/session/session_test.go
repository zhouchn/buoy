package session

import (
	"context"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/mqttx"
	"github.com/morn/buoy/core/mqttx/testbroker"
)

var protocols = []string{"5", "3.1.1"}

func optsFor(proto, host string, port int) Options {
	return Options{Options: mqttx.Options{ConnectParams: config.ConnectParams{
		Transport: config.TransportMQTT, Host: host, Port: port, Protocol: proto,
		ClientID: mqttx.NewClientID("sess")}, ConnectTimeout: 3 * time.Second}}
}

func newPool(t *testing.T) *Pool {
	t.Helper()
	p := NewPool(nil)
	t.Cleanup(func() { p.Shutdown(2 * time.Second) })
	return p
}

// next reads p's events until one of kind arrives (others are skipped), or
// fails after 5s.
func next(t *testing.T, p *Pool, kind EventKind) Event {
	t.Helper()
	deadline := time.After(5 * time.Second)
	for {
		select {
		case ev := <-p.Events():
			if ev.Kind == kind {
				return ev
			}
		case <-deadline:
			t.Fatalf("5s 内没等到事件 %d", kind)
		}
	}
}

// client is a plain mqttx client on host:port for the other side of a test.
func client(t *testing.T, proto, host string, port int) mqttx.Client {
	t.Helper()
	c, err := mqttx.Dial(context.Background(), mqttx.Options{ConnectParams: config.ConnectParams{
		Transport: config.TransportMQTT, Host: host, Port: port, Protocol: proto,
		ClientID: mqttx.NewClientID("peer")}})
	if err != nil {
		t.Fatalf("peer Dial: %v", err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

func TestStartConnectsAndSubscribes(t *testing.T) {
	for _, proto := range protocols {
		host, port := testbroker.Start(t)
		p := newPool(t)
		o := optsFor(proto, host, port)
		o.Subs = []Sub{{Topic: "t/#", QoS: 1}}
		s := p.Start(o)
		if ev := next(t, p, EvConnected); ev.S != s {
			t.Fatalf("%s: 事件的 S 不是这个会话", proto)
		}
		if ev := next(t, p, EvSubAck); ev.Topic != "t/#" || ev.Granted != 1 || ev.Err != nil {
			t.Fatalf("%s: SubAck = %+v", proto, ev)
		}
		if err := client(t, proto, host, port).Publish(context.Background(), mqttx.PublishMsg{Topic: "t/x", Payload: []byte("hi")}); err != nil {
			t.Fatal(err)
		}
		if ev := next(t, p, EvReceived); ev.Msg.Topic != "t/x" || string(ev.Msg.Raw) != "hi" {
			t.Errorf("%s: Received = %+v", proto, ev.Msg)
		}
	}
}

func TestPublishAcks(t *testing.T) {
	for _, proto := range protocols {
		host, port := testbroker.Start(t)
		p := newPool(t)
		s := p.Start(optsFor(proto, host, port))
		next(t, p, EvConnected)
		s.Publish(7, mqttx.PublishMsg{Topic: "p", Payload: []byte("x"), QoS: 1})
		if ev := next(t, p, EvPubAck); ev.Seq != 7 || ev.Err != nil {
			t.Errorf("%s: PubAck = %+v", proto, ev)
		}
	}
}

func TestSubscribeDeniedReported(t *testing.T) {
	host, port := testbroker.StartWithAuth(t, "u", "pw", []string{"deny"})
	p := newPool(t)
	o := optsFor("5", host, port)
	o.Username, o.Password = "u", "pw"
	s := p.Start(o)
	next(t, p, EvConnected)
	s.Subscribe("deny", 0)
	ev := next(t, p, EvSubAck)
	if _, ok := ev.Err.(*mqttx.SubscribeError); !ok || ev.Topic != "deny" {
		t.Errorf("SubAck = %+v", ev)
	}
}

func TestUnsubscribe(t *testing.T) {
	for _, proto := range protocols {
		host, port := testbroker.Start(t)
		p := newPool(t)
		s := p.Start(optsFor(proto, host, port))
		next(t, p, EvConnected)
		s.Subscribe("u/1", 0)
		next(t, p, EvSubAck)
		s.Unsubscribe("u/1")
		if ev := next(t, p, EvUnsubAck); ev.Topic != "u/1" || ev.Err != nil {
			t.Fatalf("%s: UnsubAck = %+v", proto, ev)
		}
		if err := client(t, proto, host, port).Publish(context.Background(), mqttx.PublishMsg{Topic: "u/1", Payload: []byte("x")}); err != nil {
			t.Fatal(err)
		}
		select {
		case ev := <-p.Events():
			if ev.Kind == EvReceived {
				t.Errorf("%s: 退订后还收到", proto)
			}
		case <-time.After(500 * time.Millisecond):
		}
	}
}

// closedPort is a port nothing listens on.
func closedPort(t *testing.T) int {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	return port
}

func TestFirstConnectFailureDoesNotRetry(t *testing.T) {
	p := newPool(t)
	o := optsFor("5", "127.0.0.1", closedPort(t))
	o.AutoReconnect = true
	p.Start(o)
	if ev := next(t, p, EvConnectFailed); !ev.RetryAt.IsZero() || ev.Err == nil {
		t.Errorf("首次失败不应重试: %+v", ev)
	}
	next(t, p, EvExited)
}

// silentListener accepts connections and never answers.
func silentListener(t *testing.T) int {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var conns []net.Conn
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			mu.Lock()
			conns = append(conns, c)
			mu.Unlock()
		}
	}()
	t.Cleanup(func() {
		l.Close()
		mu.Lock()
		for _, c := range conns {
			c.Close()
		}
		mu.Unlock()
	})
	return l.Addr().(*net.TCPAddr).Port
}

func TestCancelWhileDialing(t *testing.T) {
	for _, proto := range protocols {
		p := newPool(t)
		s := p.Start(optsFor(proto, "127.0.0.1", silentListener(t)))
		next(t, p, EvConnecting)
		time.Sleep(100 * time.Millisecond)
		start := time.Now()
		s.Disconnect()
		next(t, p, EvExited)
		if d := time.Since(start); d > time.Second {
			t.Errorf("%s: 取消拨号用了 %v", proto, d)
		}
	}
}

func TestDisconnectFailsInFlightPublish(t *testing.T) {
	for _, proto := range protocols {
		release := make(chan struct{})
		host, port, _ := testbroker.StartOn(t, testbroker.TCP, testbroker.HoldPublishes(release))
		t.Cleanup(func() { close(release) })
		p := newPool(t)
		s := p.Start(optsFor(proto, host, port))
		next(t, p, EvConnected)
		s.Publish(1, mqttx.PublishMsg{Topic: "hold", Payload: []byte("x"), QoS: 1})
		time.Sleep(100 * time.Millisecond)
		start := time.Now()
		s.Disconnect()
		ev := next(t, p, EvPubAck)
		if ev.Seq != 1 || ev.Err == nil || !strings.Contains(ev.Err.Error(), "已断开") {
			t.Errorf("%s: 在途发布应以「已断开」失败: %+v", proto, ev)
		}
		next(t, p, EvExited)
		if d := time.Since(start); d > time.Second {
			t.Errorf("%s: 断开用了 %v", proto, d)
		}
	}
}

func TestDisconnectIsGraceful(t *testing.T) {
	for _, proto := range protocols {
		host, port := testbroker.Start(t)
		watch := client(t, proto, host, port)
		if _, err := watch.Subscribe(context.Background(), "will/s", 0); err != nil {
			t.Fatal(err)
		}
		p := newPool(t)
		o := optsFor(proto, host, port)
		o.Will = &config.WillParams{Topic: "will/s", Payload: "gone"}
		s := p.Start(o)
		next(t, p, EvConnected)
		s.Disconnect()
		next(t, p, EvExited)
		select {
		case <-watch.Incoming():
			t.Errorf("%s: 正常断开触发了遗嘱", proto)
		case <-time.After(time.Second):
		}
	}
}

func TestFloodDoesNotBlock(t *testing.T) {
	host, port := testbroker.Start(t)
	p := newPool(t)
	o := optsFor("5", host, port)
	o.Subs = []Sub{{Topic: "f", QoS: 0}}
	s := p.Start(o)
	next(t, p, EvSubAck)
	pub := client(t, "5", host, port)
	for i := 0; i < 5000; i++ {
		if err := pub.Publish(context.Background(), mqttx.PublishMsg{Topic: "f", Payload: []byte("x")}); err != nil {
			t.Fatal(err)
		}
	}
	time.Sleep(300 * time.Millisecond)
	s.Disconnect()
	var overflow uint64
	deadline := time.After(2 * time.Second)
	for {
		select {
		case ev := <-p.Events():
			if ev.Kind == EvOverflow {
				overflow += ev.N
			}
			if ev.Kind == EvExited {
				if overflow == 0 {
					t.Error("事件通道满了却没有报溢出")
				}
				return
			}
		case <-deadline:
			t.Fatal("会话被洪峰卡住，2s 内没退出")
		}
	}
}

func TestShutdownWaitsForAll(t *testing.T) {
	host, port := testbroker.Start(t)
	p := NewPool(nil)
	for i := 0; i < 3; i++ {
		p.Start(optsFor("5", host, port))
	}
	for i := 0; i < 3; i++ {
		next(t, p, EvConnected)
	}
	if !p.Shutdown(2 * time.Second) {
		t.Fatal("Shutdown 没等到全部退出")
	}
	s := p.Start(optsFor("5", host, port))
	for ev := next(t, p, EvExited); ev.S != s; ev = next(t, p, EvExited) {
	} // 前三条会话的 EvExited 也在通道里；next 等不到会 Fatal
}

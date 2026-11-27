package session

import (
	"context"
	"net"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/morn/buoy/core/mqttx"
	"github.com/morn/buoy/core/mqttx/testbroker"
)

func fast(int) time.Duration { return 10 * time.Millisecond }

func TestDefaultBackoff(t *testing.T) {
	want := []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second, 16 * time.Second, 30 * time.Second, 30 * time.Second}
	for i, w := range want {
		if got := DefaultBackoff(i + 1); got != w {
			t.Errorf("DefaultBackoff(%d) = %v，想要 %v", i+1, got, w)
		}
	}
}

func TestReconnectsAndResubscribes(t *testing.T) {
	for _, proto := range protocols {
		k := &testbroker.Kicker{}
		host, port, _ := testbroker.StartOn(t, testbroker.TCP, testbroker.Kickable(k))
		p := newPool(t)
		o := optsFor(proto, host, port)
		o.AutoReconnect, o.Backoff = true, fast
		s := p.Start(o)
		next(t, p, EvConnected)
		s.Subscribe("r/#", 0)
		next(t, p, EvSubAck)
		if !k.Kick(o.ClientID) {
			t.Fatalf("%s: 踢不到", proto)
		}
		if ev := next(t, p, EvDropped); ev.Err == nil {
			t.Errorf("%s: Dropped 没有原因", proto)
		}
		if ev := next(t, p, EvConnecting); ev.Attempt != 1 {
			t.Errorf("%s: 重连 Attempt = %d，想要 1", proto, ev.Attempt)
		}
		next(t, p, EvConnected)
		if ev := next(t, p, EvSubAck); ev.Topic != "r/#" || ev.Err != nil {
			t.Fatalf("%s: 补订 = %+v", proto, ev)
		}
		if err := client(t, proto, host, port).Publish(context.Background(), mqttx.PublishMsg{Topic: "r/1", Payload: []byte("x")}); err != nil {
			t.Fatal(err)
		}
		next(t, p, EvReceived)
	}
}

func TestNoReconnectWhenOff(t *testing.T) {
	k := &testbroker.Kicker{}
	host, port, _ := testbroker.StartOn(t, testbroker.TCP, testbroker.Kickable(k))
	p := newPool(t)
	o := optsFor("5", host, port)
	o.Backoff = fast
	p.Start(o)
	next(t, p, EvConnected)
	k.Kick(o.ClientID)
	next(t, p, EvDropped)
	for {
		ev := <-p.Events()
		if ev.Kind == EvConnecting {
			t.Fatal("AutoReconnect 关着却重连了")
		}
		if ev.Kind == EvExited {
			return
		}
	}
}

// proxy forwards one port to the broker and can stop listening, so a
// reconnect finds nobody home.
type proxy struct {
	l     net.Listener
	conns chan net.Conn
}

func startProxy(t *testing.T, target string) (*proxy, int) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	px := &proxy{l: l, conns: make(chan net.Conn, 16)}
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			b, err := net.Dial("tcp", target)
			if err != nil {
				c.Close()
				continue
			}
			px.conns <- c
			px.conns <- b
			go func() { defer c.Close(); defer b.Close(); copyConn(b, c) }()
			go func() { defer c.Close(); defer b.Close(); copyConn(c, b) }()
		}
	}()
	t.Cleanup(func() { px.down() })
	return px, l.Addr().(*net.TCPAddr).Port
}

func copyConn(dst, src net.Conn) {
	buf := make([]byte, 4096)
	for {
		n, err := src.Read(buf)
		if n > 0 {
			if _, werr := dst.Write(buf[:n]); werr != nil {
				return
			}
		}
		if err != nil {
			return
		}
	}
}

// down stops listening and cuts every connection made through it.
func (px *proxy) down() {
	px.l.Close()
	for {
		select {
		case c := <-px.conns:
			c.Close()
		default:
			return
		}
	}
}

func TestDisconnectStopsRetrying(t *testing.T) {
	host, port := testbroker.Start(t)
	px, pport := startProxy(t, net.JoinHostPort(host, strconv.Itoa(port)))
	p := newPool(t)
	o := optsFor("5", "127.0.0.1", pport)
	o.AutoReconnect = true
	o.Backoff = func(int) time.Duration { return 200 * time.Millisecond }
	s := p.Start(o)
	next(t, p, EvConnected)
	px.down()
	next(t, p, EvDropped)
	if ev := next(t, p, EvConnectFailed); ev.RetryAt.IsZero() {
		t.Errorf("重连失败应带下次重试时间: %+v", ev)
	}
	s.Disconnect()
	deadline := time.After(time.Second)
	for {
		select {
		case ev := <-p.Events():
			if ev.Kind == EvConnecting {
				t.Fatal("断开后还在重连")
			}
			if ev.Kind == EvExited {
				return
			}
		case <-deadline:
			t.Fatal("断开后 1s 内没退出")
		}
	}
}

func TestDropFailsInFlightPublish(t *testing.T) {
	release := make(chan struct{})
	k := &testbroker.Kicker{}
	host, port, _ := testbroker.StartOn(t, testbroker.TCP, testbroker.Kickable(k), testbroker.HoldPublishes(release))
	t.Cleanup(func() { close(release) })
	p := newPool(t)
	o := optsFor("5", host, port)
	o.AutoReconnect, o.Backoff = true, fast
	s := p.Start(o)
	next(t, p, EvConnected)
	s.Publish(3, mqttx.PublishMsg{Topic: "hold", Payload: []byte("x"), QoS: 1})
	time.Sleep(100 * time.Millisecond)
	k.Kick(o.ClientID)
	ev := next(t, p, EvPubAck)
	if ev.Seq != 3 || ev.Err == nil || strings.Contains(ev.Err.Error(), "已断开") {
		t.Errorf("掉线时在途发布应以掉线原因失败: %+v", ev)
	}
}

// 断线后、重连前点的发布：马上以「未连接」失败，不排着队等重连后补发
// （review I5）。订阅照样留着，重连后补订。
func TestPublishWhileReconnectingFailsAtOnce(t *testing.T) {
	k := &testbroker.Kicker{}
	host, port, _ := testbroker.StartOn(t, testbroker.TCP, testbroker.Kickable(k))
	p := newPool(t)
	o := optsFor("5", host, port)
	o.AutoReconnect = true
	o.Backoff = func(int) time.Duration { return 3 * time.Second }
	s := p.Start(o)
	next(t, p, EvConnected)
	k.Kick(o.ClientID)
	next(t, p, EvDropped)
	s.Publish(9, mqttx.PublishMsg{Topic: "late", Payload: []byte("x"), QoS: 1})
	deadline := time.After(time.Second)
	for {
		select {
		case ev := <-p.Events():
			if ev.Kind == EvPubAck {
				if ev.Seq != 9 || ev.Err == nil {
					t.Fatalf("PubAck = %+v", ev)
				}
				return
			}
		case <-deadline:
			t.Fatal("重连等待中点的发布 1s 内没有结果：会一直「发送中」，重连后还会被补发")
		}
	}
}

// 断线后重连时 broker 明确拒绝（这里是登录被拒，像那边改了密码）：报一次
// 连接失败、不带下次重试的时间，就此停下，不再每 30 秒撞一次。
func TestNoReconnectAfterRefusal(t *testing.T) {
	for _, proto := range protocols {
		k, g := &testbroker.Kicker{}, &testbroker.Gate{}
		host, port, _ := testbroker.StartOn(t, testbroker.TCP, testbroker.Kickable(k), testbroker.Gated(g))
		p := newPool(t)
		o := optsFor(proto, host, port)
		o.AutoReconnect, o.Backoff = true, fast
		p.Start(o)
		next(t, p, EvConnected)
		g.Close()
		k.Kick(o.ClientID)
		next(t, p, EvDropped)
		ev := next(t, p, EvConnectFailed)
		if !ev.RetryAt.IsZero() || !mqttx.Permanent(ev.Err) {
			t.Fatalf("%s: 被拒后 RetryAt=%v err=%v，想要不再重试、错误是 Permanent", proto, ev.RetryAt, ev.Err)
		}
		for ev := range p.Events() {
			if ev.Kind == EvConnecting {
				t.Fatalf("%s: 被拒以后还在重连", proto)
			}
			if ev.Kind == EvExited {
				break
			}
		}
	}
}

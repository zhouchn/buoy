package mqttx_test

import (
	"context"
	"testing"
	"time"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/mqttx"
	"github.com/morn/buoy/core/mqttx/testbroker"
)

// dialWithWill dials host:port with clientID and, when willTopic is set, a
// will on it.
func dialWithWill(t *testing.T, protocol, host string, port int, clientID, willTopic string) mqttx.Client {
	t.Helper()
	p := config.ConnectParams{Transport: config.TransportMQTT, Host: host, Port: port, Protocol: protocol, ClientID: clientID}
	if willTopic != "" {
		p.Will = &config.WillParams{Topic: willTopic, Payload: "gone"}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, err := mqttx.Dial(ctx, mqttx.Options{ConnectParams: p})
	if err != nil {
		t.Fatalf("%s: Dial: %v", protocol, err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

func waitDone(t *testing.T, proto string, c mqttx.Client, within time.Duration) {
	t.Helper()
	select {
	case <-c.Done():
	case <-time.After(within):
		t.Fatalf("%s: %v 内 Done 没关", proto, within)
	}
}

func TestDoneOnClose(t *testing.T) {
	for _, proto := range protocols {
		host, port := testbroker.Start(t)
		c := dialWithWill(t, proto, host, port, mqttx.NewClientID("close"), "")
		if c.Err() != nil {
			t.Errorf("%s: 连着时 Err = %v", proto, c.Err())
		}
		c.Close()
		waitDone(t, proto, c, time.Second)
		if c.Err() != nil {
			t.Errorf("%s: 主动 Close 后 Err = %v，想要 nil", proto, c.Err())
		}
	}
}

func TestDoneOnKick(t *testing.T) {
	for _, proto := range protocols {
		k := &testbroker.Kicker{}
		host, port, _ := testbroker.StartOn(t, testbroker.TCP, testbroker.Kickable(k))
		id := mqttx.NewClientID("kick")
		c := dialWithWill(t, proto, host, port, id, "")
		if !k.Kick(id) {
			t.Fatalf("%s: broker 上找不到 %s", proto, id)
		}
		waitDone(t, proto, c, 3*time.Second)
		if c.Err() == nil {
			t.Errorf("%s: 被踢后 Err 为 nil", proto)
		}
	}
}

// willWatcher subscribes to topic on host:port and reports whether anything
// arrives within d after trigger runs.
func willArrives(t *testing.T, proto, host string, port int, topic string, trigger func(), d time.Duration) bool {
	t.Helper()
	w := dialTo(t, proto, host, port, "watch")
	if _, err := w.Subscribe(context.Background(), topic, 0); err != nil {
		t.Fatalf("%s: Subscribe: %v", proto, err)
	}
	trigger()
	select {
	case <-w.Incoming():
		return true
	case <-time.After(d):
		return false
	}
}

func TestCloseIsGracefulNoWill(t *testing.T) {
	for _, proto := range protocols {
		host, port := testbroker.Start(t)
		c := dialWithWill(t, proto, host, port, mqttx.NewClientID("graceful"), "will/a")
		if willArrives(t, proto, host, port, "will/a", func() { c.Close() }, time.Second) {
			t.Errorf("%s: 正常 Close 触发了遗嘱", proto)
		}
	}
}

func TestKickFiresWill(t *testing.T) {
	for _, proto := range protocols {
		k := &testbroker.Kicker{}
		host, port, _ := testbroker.StartOn(t, testbroker.TCP, testbroker.Kickable(k))
		id := mqttx.NewClientID("kickwill")
		dialWithWill(t, proto, host, port, id, "will/b")
		if !willArrives(t, proto, host, port, "will/b", func() { k.Kick(id) }, 3*time.Second) {
			t.Errorf("%s: 被踢没触发遗嘱（对照组：说明遗嘱测试本身有效）", proto)
		}
	}
}

// broker 不再读这条连接（半死）、发送缓冲塞满时，Close 也要很快返回：
// 否则删掉的连接的 goroutine 与 socket 会一直挂着（review M7）。
func TestCloseReturnsOnStuckConn(t *testing.T) {
	for _, proto := range protocols {
		release := make(chan struct{})
		host, port, _ := testbroker.StartOn(t, testbroker.TCP, testbroker.HoldPublishes(release))
		t.Cleanup(func() { close(release) })
		c := dialWithWill(t, proto, host, port, mqttx.NewClientID("stuck"), "")
		big := make([]byte, 64<<10)
		go func() {
			for i := 0; i < 400; i++ { // 约 25MB，远超两端的 socket 缓冲
				ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
				_ = c.Publish(ctx, mqttx.PublishMsg{Topic: "stuck", Payload: big})
				cancel()
			}
		}()
		time.Sleep(time.Second)
		done := make(chan struct{})
		go func() { c.Close(); close(done) }()
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			t.Errorf("%s: 半死连接上 Close 3s 没返回", proto)
		}
	}
}

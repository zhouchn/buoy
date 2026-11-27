package mqttx_test

import (
	"context"
	"testing"
	"time"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/mqttx"
	"github.com/morn/buoy/core/mqttx/testbroker"
)

var protocols = []string{"5", "3.1.1"}

// dialTo dials the broker at host:port with protocol; it is closed when the
// test ends.
func dialTo(t *testing.T, protocol, host string, port int, prefix string) mqttx.Client {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, err := mqttx.Dial(ctx, mqttx.Options{ConnectParams: config.ConnectParams{
		Transport: config.TransportMQTT, Host: host, Port: port, Protocol: protocol,
		ClientID: mqttx.NewClientID(prefix)}})
	if err != nil {
		t.Fatalf("%s: Dial: %v", protocol, err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

func TestSubscribeReturnsGrantedQoS(t *testing.T) {
	for _, proto := range protocols {
		host, port := testbroker.Start(t)
		c := dialTo(t, proto, host, port, "granted")
		granted, err := c.Subscribe(context.Background(), "g/#", 2)
		if err != nil {
			t.Fatalf("%s: Subscribe: %v", proto, err)
		}
		if granted != 2 {
			t.Errorf("%s: granted = %d，想要 2", proto, granted)
		}
	}
}

func TestUnsubscribeStopsDelivery(t *testing.T) {
	for _, proto := range protocols {
		host, port := testbroker.Start(t)
		c := dialTo(t, proto, host, port, "unsub")
		ctx := context.Background()
		if _, err := c.Subscribe(ctx, "a/b", 1); err != nil {
			t.Fatalf("%s: Subscribe: %v", proto, err)
		}
		pub := func() {
			if err := c.Publish(ctx, mqttx.PublishMsg{Topic: "a/b", Payload: []byte("x"), QoS: 1}); err != nil {
				t.Fatalf("%s: Publish: %v", proto, err)
			}
		}
		pub()
		select {
		case <-c.Incoming():
		case <-time.After(3 * time.Second):
			t.Fatalf("%s: 退订前没收到", proto)
		}
		if err := c.Unsubscribe(ctx, "a/b"); err != nil {
			t.Fatalf("%s: Unsubscribe: %v", proto, err)
		}
		pub()
		select {
		case m := <-c.Incoming():
			t.Errorf("%s: 退订后还收到 %q", proto, m.Topic)
		case <-time.After(500 * time.Millisecond):
		}
	}
}

func TestDroppedCountsOverflow(t *testing.T) {
	for _, proto := range protocols {
		host, port := testbroker.Start(t)
		c := dialTo(t, proto, host, port, "drop")
		ctx := context.Background()
		if _, err := c.Subscribe(ctx, "f", 0); err != nil {
			t.Fatalf("%s: Subscribe: %v", proto, err)
		}
		pub := dialTo(t, proto, host, port, "flood")
		const n = 256 + 10 // incomingCap + 10
		for i := 0; i < n; i++ {
			if err := pub.Publish(ctx, mqttx.PublishMsg{Topic: "f", Payload: []byte("x")}); err != nil {
				t.Fatalf("%s: Publish: %v", proto, err)
			}
		}
		deadline := time.Now().Add(2 * time.Second)
		for c.Dropped() < 10 && time.Now().Before(deadline) {
			time.Sleep(10 * time.Millisecond)
		}
		if got := c.Dropped(); got < 10 {
			t.Errorf("%s: Dropped = %d，想要 ≥ 10", proto, got)
		}
	}
}

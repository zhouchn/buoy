package session

import (
	"context"
	"strconv"
	"testing"
	"time"

	"github.com/morn/buoy/core/mqttx"
	"github.com/morn/buoy/core/mqttx/testbroker"
)

// 连点几次发布：对端收到的顺序就是点的顺序（review I1）。
func TestPublishesGoOutInOrder(t *testing.T) {
	for _, proto := range protocols {
		host, port := testbroker.Start(t)
		peer := client(t, proto, host, port)
		if _, err := peer.Subscribe(context.Background(), "ord", 1); err != nil {
			t.Fatal(err)
		}
		p := newPool(t)
		s := p.Start(optsFor(proto, host, port))
		next(t, p, EvConnected)
		const n = 100
		for i := 0; i < n; i++ {
			s.Publish(uint64(i+1), mqttx.PublishMsg{Topic: "ord", Payload: []byte(strconv.Itoa(i)), QoS: 1})
		}
		for i := 0; i < n; i++ {
			select {
			case m := <-peer.Incoming():
				if got := string(m.Raw); got != strconv.Itoa(i) {
					t.Fatalf("%s: 第 %d 条收到的是 %s：发出的顺序乱了", proto, i, got)
				}
			case <-time.After(5 * time.Second):
				t.Fatalf("%s: 只收到 %d 条", proto, i)
			}
		}
	}
}

// 退订后马上再订同一个主题：broker 上最后是订着的。
func TestUnsubscribeThenSubscribeEndsSubscribed(t *testing.T) {
	for _, proto := range protocols {
		host, port := testbroker.Start(t)
		p := newPool(t)
		s := p.Start(optsFor(proto, host, port))
		next(t, p, EvConnected)
		for i := 0; i < 20; i++ {
			s.Subscribe("re", 0)
			s.Unsubscribe("re")
		}
		s.Subscribe("re", 0)
		time.Sleep(500 * time.Millisecond)
		if err := client(t, proto, host, port).Publish(context.Background(), mqttx.PublishMsg{Topic: "re", Payload: []byte("x")}); err != nil {
			t.Fatal(err)
		}
		next(t, p, EvReceived)
	}
}

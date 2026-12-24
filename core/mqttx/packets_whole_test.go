package mqttx_test

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/mqttx"
	"github.com/morn/buoy/core/mqttx/testbroker"
)

// paho 把一个 MQTT 5 报文拆成几次 Write：几个 goroutine 一起发（心跳和订阅就是
// 这样撞上的），报文之间不能交错，否则 broker 收到坏包、断开连接。
func TestConcurrentPacketsStayWhole(t *testing.T) {
	will := &config.WillParams{Topic: "w", Payload: "bye", ContentType: "text/plain"}
	for _, tc := range []struct {
		transport string
		will      *config.WillParams
	}{
		{config.TransportMQTT, nil}, {config.TransportMQTT, will},
		{config.TransportMQTTS, nil}, {config.TransportWS, nil}, {config.TransportWSS, will},
	} {
		t.Run(fmt.Sprintf("%s/will=%v", tc.transport, tc.will != nil), func(t *testing.T) {
			t.Parallel()
			host, port, certs := testbroker.StartOn(t, listenerOf[tc.transport])
			p := config.ConnectParams{Transport: tc.transport, Host: host, Port: port, Protocol: "5",
				ClientID: mqttx.NewClientID("whole"), Will: tc.will}
			if certs != nil {
				p.TLS = &config.TLSParams{CAFile: certs.CAFile}
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			c, err := mqttx.Dial(ctx, mqttx.Options{ConnectParams: p})
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			var wg sync.WaitGroup
			errs := make(chan error, 8)
			for w := range 8 {
				wg.Go(func() {
					for range 50 {
						m := mqttx.PublishMsg{Topic: fmt.Sprintf("whole/%d", w), Payload: []byte(strings.Repeat("x", 64)), QoS: 1}
						if err := c.Publish(ctx, m); err != nil {
							errs <- err
							return
						}
					}
				})
			}
			wg.Wait()
			select {
			case err := <-errs:
				t.Fatalf("并发发布把报文写坏了: %v (%v)", err, c.Err())
			default:
			}
		})
	}
}

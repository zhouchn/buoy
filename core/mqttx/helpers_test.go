package mqttx_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/mqttx"
	"github.com/morn/buoy/core/mqttx/testbroker"
)

var listenerOf = map[string]testbroker.Listener{
	config.TransportMQTT:  testbroker.TCP,
	config.TransportMQTTS: testbroker.TLS,
	config.TransportWS:    testbroker.WS,
	config.TransportWSS:   testbroker.WSS,
}

// roundTrip dials a broker over transport, subscribes, publishes one message
// and waits for it to come back.
func roundTrip(t *testing.T, protocol, transport string) {
	t.Helper()
	host, port, certs := testbroker.StartOn(t, listenerOf[transport])
	p := config.ConnectParams{Transport: transport, Host: host, Port: port, Protocol: protocol,
		ClientID: mqttx.NewClientID("rt")}
	if certs != nil {
		p.TLS = &config.TLSParams{CAFile: certs.CAFile}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, err := mqttx.Dial(ctx, mqttx.Options{ConnectParams: p})
	if err != nil {
		t.Fatalf("%s/%s: Dial: %v", protocol, transport, err)
	}
	defer c.Close()
	if _, err := c.Subscribe(ctx, "rt/x", 1); err != nil {
		t.Fatalf("%s/%s: Subscribe: %v", protocol, transport, err)
	}
	if err := c.Publish(ctx, mqttx.PublishMsg{Topic: "rt/x", Payload: []byte("hi"), QoS: 1}); err != nil {
		t.Fatalf("%s/%s: Publish: %v", protocol, transport, err)
	}
	select {
	case m := <-c.Incoming():
		if string(m.Raw) != "hi" {
			t.Errorf("%s/%s: 收到 %q", protocol, transport, m.Raw)
		}
	case <-ctx.Done():
		t.Fatalf("%s/%s: 没收到消息", protocol, transport)
	}
}

// dialMutualTLS checks a broker that requires a client certificate refuses a
// client without one and accepts one with it.
func dialMutualTLS(t *testing.T, protocol string) {
	t.Helper()
	host, port, certs := testbroker.StartOn(t, testbroker.TLS, testbroker.RequireClientCert())
	p := config.ConnectParams{Transport: config.TransportMQTTS, Host: host, Port: port, Protocol: protocol,
		ClientID: mqttx.NewClientID("mtls"), TLS: &config.TLSParams{CAFile: certs.CAFile}}
	ctx := context.Background()
	if c, err := mqttx.Dial(ctx, mqttx.Options{ConnectParams: p, ConnectTimeout: 2 * time.Second}); err == nil {
		c.Close()
		t.Errorf("%s: 不给客户端证书应当连不上", protocol)
	}
	p.TLS.CertFile, p.TLS.KeyFile = certs.ClientCertFile, certs.ClientKeyFile
	c, err := mqttx.Dial(ctx, mqttx.Options{ConnectParams: p})
	if err != nil {
		t.Fatalf("%s: 给了客户端证书仍连不上: %v", protocol, err)
	}
	c.Close()
}

func dialMissingCA(t *testing.T, protocol string) {
	t.Helper()
	p := config.ConnectParams{Transport: config.TransportMQTTS, Host: "127.0.0.1", Port: 1, Protocol: protocol,
		TLS: &config.TLSParams{CAFile: "/no/such.pem"}}
	_, err := mqttx.Dial(context.Background(), mqttx.Options{ConnectParams: p})
	if err == nil || !strings.Contains(err.Error(), "caFile") || !strings.Contains(err.Error(), "/no/such.pem") {
		t.Errorf("%s: 想要点名 caFile 与路径的错误，得到 %v", protocol, err)
	}
}

// dialRecorded dials a recording broker with p (host/port filled in) and
// returns the CONNECT it received.
func dialRecorded(t *testing.T, p config.ConnectParams) *testbroker.Connects {
	t.Helper()
	rec := &testbroker.Connects{}
	host, port, _ := testbroker.StartOn(t, testbroker.TCP, testbroker.RecordConnects(rec))
	p.Host, p.Port = host, port
	if p.ClientID == "" {
		p.ClientID = mqttx.NewClientID("rec")
	}
	c, err := mqttx.Dial(context.Background(), mqttx.Options{ConnectParams: p})
	if err != nil {
		t.Fatalf("Dial: %v", err)
	}
	c.Close()
	return rec
}

// incomingQoSRetain publishes a retained QoS 1 message, then subscribes
// with QoS 1 from a second client and checks the message it gets carries
// both.
func incomingQoSRetain(t *testing.T, protocol string) {
	t.Helper()
	host, port := testbroker.Start(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	dial := func(prefix string) mqttx.Client {
		c, err := mqttx.Dial(ctx, mqttx.Options{ConnectParams: config.ConnectParams{
			Transport: config.TransportMQTT, Host: host, Port: port, Protocol: protocol,
			ClientID: mqttx.NewClientID(prefix)}})
		if err != nil {
			t.Fatalf("%s: Dial: %v", protocol, err)
		}
		t.Cleanup(func() { c.Close() })
		return c
	}
	pub := dial("pub")
	if err := pub.Publish(ctx, mqttx.PublishMsg{Topic: "t/r", Payload: []byte("x"), QoS: 1, Retain: true}); err != nil {
		t.Fatalf("%s: Publish: %v", protocol, err)
	}
	sub := dial("sub")
	if _, err := sub.Subscribe(ctx, "t/r", 1); err != nil {
		t.Fatalf("%s: Subscribe: %v", protocol, err)
	}
	select {
	case m := <-sub.Incoming():
		if m.Topic != "t/r" || !m.Retain || m.QoS != 1 {
			t.Errorf("%s: 收到 topic %q retain %v qos %d，想要 t/r true 1", protocol, m.Topic, m.Retain, m.QoS)
		}
	case <-ctx.Done():
		t.Fatalf("%s: 没收到保留消息", protocol)
	}
}

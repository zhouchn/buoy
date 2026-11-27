package mqttx_test

import (
	"context"
	"testing"
	"time"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/mqttx"
	"github.com/morn/buoy/core/mqttx/testbroker"
)

func TestV5Transports(t *testing.T) {
	for _, tr := range []string{config.TransportMQTT, config.TransportMQTTS, config.TransportWS, config.TransportWSS} {
		roundTrip(t, "5", tr)
	}
}

func TestV5MutualTLS(t *testing.T)               { dialMutualTLS(t, "5") }
func TestV5MissingCAFileNamesField(t *testing.T) { dialMissingCA(t, "5") }

func TestV5ConnectProperties(t *testing.T) {
	f := false
	pk := dialRecorded(t, config.ConnectParams{Protocol: "5",
		Session: &config.SessionParams{KeepAliveSec: 45, Clean: &f, ExpirySec: 120, ReceiveMax: 10,
			MaxPacketSize: 4096, TopicAliasMax: 5, RequestResponseInfo: true, RequestProblemInfo: &f},
		V5: &config.V5Params{UserProperties: []config.KV{{Key: "a", Value: "1"}, {Key: "a", Value: "2"}}},
	}).Last()
	c, p := pk.Connect, pk.Properties
	if c.Keepalive != 45 || c.Clean {
		t.Errorf("keepalive %d clean %v", c.Keepalive, c.Clean)
	}
	if p.SessionExpiryInterval != 120 || p.ReceiveMaximum != 10 || p.MaximumPacketSize != 4096 || p.TopicAliasMaximum != 5 {
		t.Errorf("会话属性 = expiry %d receiveMax %d maxPacket %d aliasMax %d",
			p.SessionExpiryInterval, p.ReceiveMaximum, p.MaximumPacketSize, p.TopicAliasMaximum)
	}
	if p.RequestResponseInfo != 1 || !p.RequestProblemInfoFlag || p.RequestProblemInfo != 0 {
		t.Errorf("requestResponseInfo %d requestProblemInfo %d(flag %v)", p.RequestResponseInfo, p.RequestProblemInfo, p.RequestProblemInfoFlag)
	}
	if len(p.User) != 2 || p.User[0].Key != "a" || p.User[0].Val != "1" || p.User[1].Val != "2" {
		t.Errorf("user properties = %+v", p.User)
	}
}

func TestV5WillProperties(t *testing.T) {
	c := dialRecorded(t, config.ConnectParams{Protocol: "5",
		Will: &config.WillParams{Topic: "w", Payload: "bye", QoS: 1, Retain: true, DelaySec: 5, ExpirySec: 60,
			ContentType: "application/json", ResponseTopic: "r", CorrelationData: "c", PayloadUTF8: true},
	}).Last().Connect
	w := c.WillProperties
	if !c.WillFlag || c.WillTopic != "w" || string(c.WillPayload) != "bye" || c.WillQos != 1 || !c.WillRetain {
		t.Errorf("遗嘱 = %v %q %q qos %d retain %v", c.WillFlag, c.WillTopic, c.WillPayload, c.WillQos, c.WillRetain)
	}
	if w.WillDelayInterval != 5 || w.MessageExpiryInterval != 60 || w.ContentType != "application/json" ||
		w.ResponseTopic != "r" || string(w.CorrelationData) != "c" || !w.PayloadFormatFlag || w.PayloadFormat != 1 {
		t.Errorf("遗嘱属性 = %+v", w)
	}
}

func TestV5Defaults(t *testing.T) {
	pk := dialRecorded(t, config.ConnectParams{Protocol: "5"}).Last()
	if pk.Connect.Keepalive != 30 || !pk.Connect.Clean || pk.Properties.SessionExpiryIntervalFlag || pk.Connect.WillFlag {
		t.Errorf("默认 CONNECT = keepalive %d clean %v expiryFlag %v will %v",
			pk.Connect.Keepalive, pk.Connect.Clean, pk.Properties.SessionExpiryIntervalFlag, pk.Connect.WillFlag)
	}
}

// TestV5WillFixKeepsCredentials: 重编 CONNECT 时用户名、密码不能丢——带遗嘱属性
// 连一个要认证的 broker 照样连得上。
func TestV5WillFixKeepsCredentials(t *testing.T) {
	host, port := testbroker.StartWithAuth(t, "u", "pw", nil)
	p := config.ConnectParams{Host: host, Port: port, Protocol: "5", ClientID: mqttx.NewClientID("wf"), Username: "u",
		Will: &config.WillParams{Topic: "w", Payload: "x", ContentType: "text/plain"}}
	c, err := mqttx.Dial(context.Background(), mqttx.Options{ConnectParams: p, Password: "pw"})
	if err != nil {
		t.Fatalf("带遗嘱属性与账号连不上: %v", err)
	}
	c.Close()
}

// 声明了 topicAliasMax，broker 就可能用别名代替主题发下来：收到的每条都要
// 还原出主题，否则等待步骤对不上主题、整格超时（review #4）。
func TestV5InboundTopicAliasesResolved(t *testing.T) {
	host, port, _ := testbroker.StartOn(t, testbroker.TCP)
	ctx := context.Background()
	sub, err := mqttx.Dial(ctx, mqttx.Options{ConnectParams: config.ConnectParams{Host: host, Port: port, Protocol: "5",
		ClientID: mqttx.NewClientID("alias-sub"), Session: &config.SessionParams{TopicAliasMax: 5}}})
	if err != nil {
		t.Fatal(err)
	}
	defer sub.Close()
	if _, err := sub.Subscribe(ctx, "alias/t", 0); err != nil {
		t.Fatal(err)
	}
	pub, err := mqttx.Dial(ctx, mqttx.Options{ConnectParams: config.ConnectParams{Host: host, Port: port, Protocol: "5",
		ClientID: mqttx.NewClientID("alias-pub")}})
	if err != nil {
		t.Fatal(err)
	}
	defer pub.Close()
	for i := 0; i < 3; i++ {
		if err := pub.Publish(ctx, mqttx.PublishMsg{Topic: "alias/t", Payload: []byte("x"), QoS: 0}); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 3; i++ {
		select {
		case m := <-sub.Incoming():
			if m.Topic != "alias/t" {
				t.Errorf("第 %d 条的主题 = %q", i+1, m.Topic)
			}
		case <-time.After(3 * time.Second):
			t.Fatalf("只收到 %d 条", i)
		}
	}
}
func TestV5IncomingCarriesQoSAndRetain(t *testing.T) { incomingQoSRetain(t, "5") }

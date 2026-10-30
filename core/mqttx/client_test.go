package mqttx_test

import (
	"context"
	"errors"
	"io"
	"log"
	"os"
	"testing"
	"time"

	pahov3 "github.com/eclipse/paho.mqtt.golang"

	"github.com/morn/buoy/core/mqttx"
	"github.com/morn/buoy/core/mqttx/testbroker"
)

func TestMain(m *testing.M) {
	// 静默 paho v3 库的全局日志，避免测试输出噪声
	pahov3.ERROR = log.New(io.Discard, "", 0)
	pahov3.CRITICAL = log.New(io.Discard, "", 0)
	pahov3.WARN = log.New(io.Discard, "", 0)
	pahov3.DEBUG = log.New(io.Discard, "", 0)

	os.Exit(m.Run())
}

func TestPublishSubscribeV5(t *testing.T) {
	host, port := testbroker.Start(t)
	ctx := context.Background()

	c, err := mqttx.Dial(ctx, mqttx.Options{
		Host: host, Port: port, Protocol: "5",
		ClientID: mqttx.NewClientID("test-v5"),
	})
	if err != nil {
		t.Fatalf("Dial 失败: %v", err)
	}
	defer c.Close()

	const topic = "test/v5/pubsub"
	if err := c.Subscribe(ctx, topic, 1); err != nil {
		t.Fatalf("Subscribe 失败: %v", err)
	}

	payload := []byte("hello-v5")
	if err := c.Publish(ctx, mqttx.PublishMsg{Topic: topic, Payload: payload, QoS: 1}); err != nil {
		t.Fatalf("Publish 失败: %v", err)
	}

	select {
	case msg := <-c.Incoming():
		if msg.Topic != topic {
			t.Errorf("topic: got %q, want %q", msg.Topic, topic)
		}
		if string(msg.Raw) != string(payload) {
			t.Errorf("payload: got %q, want %q", msg.Raw, payload)
		}
		if msg.At.IsZero() {
			t.Error("At 不应为零值")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("超时: 未收到消息")
	}
}

func TestPublishSubscribeV311(t *testing.T) {
	host, port := testbroker.Start(t)
	ctx := context.Background()

	c, err := mqttx.Dial(ctx, mqttx.Options{
		Host: host, Port: port, Protocol: "3.1.1",
		ClientID: mqttx.NewClientID("test-v311"),
	})
	if err != nil {
		t.Fatalf("Dial 失败: %v", err)
	}
	defer c.Close()

	const topic = "test/v311/pubsub"
	if err := c.Subscribe(ctx, topic, 1); err != nil {
		t.Fatalf("Subscribe 失败: %v", err)
	}

	payload := []byte("hello-v311")
	if err := c.Publish(ctx, mqttx.PublishMsg{Topic: topic, Payload: payload, QoS: 1}); err != nil {
		t.Fatalf("Publish 失败: %v", err)
	}

	select {
	case msg := <-c.Incoming():
		if msg.Topic != topic {
			t.Errorf("topic: got %q, want %q", msg.Topic, topic)
		}
		if string(msg.Raw) != string(payload) {
			t.Errorf("payload: got %q, want %q", msg.Raw, payload)
		}
		if msg.At.IsZero() {
			t.Error("At 不应为零值")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("超时: 未收到消息")
	}
}

func TestCorrelationDataRoundTripsV5(t *testing.T) {
	host, port := testbroker.Start(t)
	ctx := context.Background()

	c, err := mqttx.Dial(ctx, mqttx.Options{
		Host: host, Port: port, Protocol: "5",
		ClientID: mqttx.NewClientID("test-corr"),
	})
	if err != nil {
		t.Fatalf("Dial 失败: %v", err)
	}
	defer c.Close()

	const topic = "test/v5/corr"
	if err := c.Subscribe(ctx, topic, 1); err != nil {
		t.Fatalf("Subscribe 失败: %v", err)
	}

	corrData := []byte("request-12345")
	if err := c.Publish(ctx, mqttx.PublishMsg{
		Topic:           topic,
		Payload:         []byte("body"),
		QoS:             1,
		CorrelationData: corrData,
	}); err != nil {
		t.Fatalf("Publish 失败: %v", err)
	}

	select {
	case msg := <-c.Incoming():
		if string(msg.CorrelationData) != string(corrData) {
			t.Errorf("CorrelationData: got %q, want %q", msg.CorrelationData, corrData)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("超时: 未收到消息")
	}
}

func TestWildcardSubscribe(t *testing.T) {
	host, port := testbroker.Start(t)
	ctx := context.Background()

	c, err := mqttx.Dial(ctx, mqttx.Options{
		Host: host, Port: port, Protocol: "5",
		ClientID: mqttx.NewClientID("test-wild"),
	})
	if err != nil {
		t.Fatalf("Dial 失败: %v", err)
	}
	defer c.Close()

	if err := c.Subscribe(ctx, "a/+/c", 1); err != nil {
		t.Fatalf("Subscribe 失败: %v", err)
	}

	if err := c.Publish(ctx, mqttx.PublishMsg{
		Topic: "a/b/c", Payload: []byte("wild"), QoS: 1,
	}); err != nil {
		t.Fatalf("Publish 失败: %v", err)
	}

	select {
	case msg := <-c.Incoming():
		if msg.Topic != "a/b/c" {
			t.Errorf("topic: got %q, want %q", msg.Topic, "a/b/c")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("超时: 未收到消息")
	}
}

func TestDialWrongCredentialsFails(t *testing.T) {
	for _, proto := range []string{"5", "3.1.1"} {
		t.Run(proto, func(t *testing.T) {
			host, port := testbroker.StartWithAuth(t, "good-user", "good-pass", nil)
			ctx := context.Background()

			_, err := mqttx.Dial(ctx, mqttx.Options{
				Host: host, Port: port, Protocol: proto,
				ClientID: mqttx.NewClientID("test-badcred"),
				Username: "wrong-user",
				Password: "wrong-pass",
			})
			if err == nil {
				t.Fatal("错误凭证应该连接失败，但 Dial 返回了 nil")
			}
		})
	}
}

func TestNewClientIDsAreUnique(t *testing.T) {
	seen := make(map[string]bool)
	for i := 0; i < 1000; i++ {
		id := mqttx.NewClientID("test")
		if seen[id] {
			t.Fatalf("第 %d 次生成到重复 ID: %s", i, id)
		}
		seen[id] = true
	}

	// 验证格式: prefix + "-" + 8 位十六进制
	id := mqttx.NewClientID("myprefix")
	if len(id) != len("myprefix")+1+8 {
		t.Errorf("ID 长度不符: got %d (%q), want %d", len(id), id, len("myprefix")+1+8)
	}
}

func TestSubscribeDeniedIsSubscribeError(t *testing.T) {
	for _, proto := range []string{"5", "3.1.1"} {
		t.Run(proto, func(t *testing.T) {
			const deniedTopic = "denied/topic"
			host, port := testbroker.StartWithAuth(t, "user", "pass", []string{deniedTopic})
			ctx := context.Background()

			c, err := mqttx.Dial(ctx, mqttx.Options{
				Host: host, Port: port, Protocol: proto,
				ClientID: mqttx.NewClientID("test-deny"),
				Username: "user",
				Password: "pass",
			})
			if err != nil {
				t.Fatalf("Dial 失败: %v", err)
			}
			defer c.Close()

			err = c.Subscribe(ctx, deniedTopic, 1)
			if err == nil {
				t.Fatal("订阅被拒 topic 应返回错误，但 Subscribe 返回了 nil")
			}

			var subErr *mqttx.SubscribeError
			if !errors.As(err, &subErr) {
				t.Fatalf("期望 *mqttx.SubscribeError，实际: %T: %v", err, err)
			}
			if subErr.Topic != deniedTopic {
				t.Errorf("SubscribeError.Topic: got %q, want %q", subErr.Topic, deniedTopic)
			}
		})
	}
}

func TestV311RejectsCorrelationData(t *testing.T) {
	host, port := testbroker.Start(t)
	ctx := context.Background()

	c, err := mqttx.Dial(ctx, mqttx.Options{
		Host: host, Port: port, Protocol: "3.1.1",
		ClientID: mqttx.NewClientID("test-v311-noprops"),
	})
	if err != nil {
		t.Fatalf("Dial 失败: %v", err)
	}
	defer c.Close()

	// CorrelationData
	err = c.Publish(ctx, mqttx.PublishMsg{
		Topic: "test/topic", Payload: []byte("body"),
		CorrelationData: []byte("corr-123"),
	})
	if err == nil {
		t.Fatal("MQTT 3.1.1 应拒绝带 CorrelationData 的发布，但返回了 nil")
	}

	// ResponseTopic
	err = c.Publish(ctx, mqttx.PublishMsg{
		Topic: "test/topic", Payload: []byte("body"),
		ResponseTopic: "reply/to",
	})
	if err == nil {
		t.Fatal("MQTT 3.1.1 应拒绝带 ResponseTopic 的发布，但返回了 nil")
	}
}

// TestDropOldestWhenIncomingFull 在 incoming_test.go（package mqttx）中，
// 直接测试 incomingChan.push 的 drop-oldest 逻辑，避免网络时序依赖。

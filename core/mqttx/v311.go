package mqttx

import (
	"context"
	"crypto/tls"
	"fmt"
	"sync"
	"time"

	pahov3 "github.com/eclipse/paho.mqtt.golang"

	"github.com/morn/buoy/core/message"
)

type clientV311 struct {
	client pahov3.Client
	ch     chan *message.Message
	once   sync.Once
}

func dialV311(ctx context.Context, o Options) (Client, error) {
	ch := make(chan *message.Message, incomingCap)

	opts := pahov3.NewClientOptions()

	scheme := "tcp"
	if o.TLS {
		scheme = "tls"
		opts.SetTLSConfig(&tls.Config{MinVersion: tls.VersionTLS12})
	}
	opts.AddBroker(fmt.Sprintf("%s://%s:%d", scheme, o.Host, o.Port))
	opts.SetClientID(o.ClientID)
	opts.SetCleanSession(true)
	opts.SetAutoReconnect(false)
	opts.SetConnectRetry(false)
	opts.SetConnectTimeout(10 * time.Second)
	opts.SetKeepAlive(30 * time.Second)

	if o.Username != "" {
		opts.SetUsername(o.Username)
	}
	if o.Password != "" {
		opts.SetPassword(o.Password)
	}

	opts.SetDefaultPublishHandler(func(_ pahov3.Client, m pahov3.Message) {
		msg := &message.Message{
			Topic: m.Topic(),
			Raw:   m.Payload(),
			At:    time.Now(),
		}
		pushIncoming(ch, msg)
	})

	c := pahov3.NewClient(opts)

	token := c.Connect()
	done := make(chan struct{})
	go func() {
		token.Wait()
		close(done)
	}()

	select {
	case <-done:
		if err := token.Error(); err != nil {
			return nil, fmt.Errorf("%s", msgConnectFailed(o.Host, o.Port, err))
		}
	case <-ctx.Done():
		return nil, fmt.Errorf("%s", msgConnectFailed(o.Host, o.Port, ctx.Err()))
	}

	return &clientV311{client: c, ch: ch}, nil
}

func (c *clientV311) Subscribe(ctx context.Context, topic string, qos byte) error {
	token := c.client.Subscribe(topic, qos, nil)

	if err := waitToken(ctx, token); err != nil {
		return fmt.Errorf("%s", msgSubscribeFailed(topic, err))
	}

	// 检查 SUBACK 返回的 QoS：0x80 表示订阅被拒
	if st, ok := token.(*pahov3.SubscribeToken); ok {
		if r := st.Result(); r != nil {
			if granted, exists := r[topic]; exists && granted == 0x80 {
				return &SubscribeError{
					Topic:  topic,
					Reason: "broker 拒绝订阅",
				}
			}
		}
	}
	return nil
}

func (c *clientV311) Publish(ctx context.Context, m PublishMsg) error {
	token := c.client.Publish(m.Topic, m.QoS, m.Retain, m.Payload)
	if err := waitToken(ctx, token); err != nil {
		return fmt.Errorf("%s", msgPublishFailed(m.Topic, err))
	}
	return nil
}

func (c *clientV311) Incoming() <-chan *message.Message {
	return c.ch
}

func (c *clientV311) Close() error {
	c.once.Do(func() {
		if c.client != nil && c.client.IsConnected() {
			c.client.Disconnect(250)
		}
	})
	return nil
}

// waitToken 等待 v3 Token 完成，同时尊重 ctx 取消。
func waitToken(ctx context.Context, t pahov3.Token) error {
	select {
	case <-t.Done():
		return t.Error()
	case <-ctx.Done():
		return ctx.Err()
	}
}

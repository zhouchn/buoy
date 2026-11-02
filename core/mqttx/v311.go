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
	inc    *incomingChan
	host   string
	port   int
	once   sync.Once
}

func dialV311(ctx context.Context, o Options) (Client, error) {
	// 和 v5 用同一个期限。
	ctx, cancel := context.WithTimeout(ctx, o.connectTimeout())
	defer cancel()

	inc := newIncoming()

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
	opts.SetConnectTimeout(o.connectTimeout())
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
		inc.push(msg)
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
			return nil, fmt.Errorf("%s: %w", msgConnectFailed(o.Host, o.Port), err)
		}
	case <-ctx.Done():
		// ctx 取消但 paho 连接可能随后成功，必须断开以释放资源。
		go func() {
			<-done
			if token.Error() == nil {
				c.Disconnect(0)
			}
		}()
		return nil, fmt.Errorf("%s: %w", msgConnectFailed(o.Host, o.Port), ctx.Err())
	}

	return &clientV311{client: c, inc: inc, host: o.Host, port: o.Port}, nil
}

func (c *clientV311) Subscribe(ctx context.Context, topic string, qos byte) error {
	token := c.client.Subscribe(topic, qos, nil)

	if err := waitToken(ctx, token); err != nil {
		return fmt.Errorf("%s: %w", msgSubscribeFailed(c.host, c.port, topic), err)
	}

	// 检查 SUBACK 返回的 QoS：0x80 表示订阅被拒
	if st, ok := token.(*pahov3.SubscribeToken); ok {
		if r := st.Result(); r != nil {
			if granted, exists := r[topic]; exists && granted == 0x80 {
				return &SubscribeError{
					Host:   c.host,
					Port:   c.port,
					Topic:  topic,
					Reason: "broker 拒绝订阅",
				}
			}
		}
	}
	return nil
}

func (c *clientV311) Publish(ctx context.Context, m PublishMsg) error {
	// MQTT 3.1.1 不支持 ResponseTopic 和 CorrelationData。
	// 静默丢弃会导致跨协议用例产生"绿色的假象"，必须显式报错。
	if m.ResponseTopic != "" || m.CorrelationData != nil {
		return fmt.Errorf("%s", msgV311NoProperties(c.host, c.port, m.Topic))
	}

	token := c.client.Publish(m.Topic, m.QoS, m.Retain, m.Payload)
	if err := waitToken(ctx, token); err != nil {
		return fmt.Errorf("%s: %w", msgPublishFailed(c.host, c.port, m.Topic), err)
	}
	return nil
}

func (c *clientV311) Incoming() <-chan *message.Message {
	return c.inc.C()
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

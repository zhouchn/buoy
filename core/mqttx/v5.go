package mqttx

import (
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"sync"
	"time"

	"github.com/eclipse/paho.golang/paho"

	"github.com/morn/buoy/core/message"
)

type clientV5 struct {
	client *paho.Client
	conn   net.Conn
	inc    *incomingChan
	host   string
	port   int
	once   sync.Once
}

func dialV5(ctx context.Context, o Options) (Client, error) {
	// 拨号和 MQTT 握手都在这个期限内完成；没有它，一个端口通但不回 CONNACK
	// 的 broker 会把调用方挂到操作系统的 TCP 超时（约两分钟），而同一批里的
	// 3.1.1 目标 10 秒就报出来了。
	ctx, cancel := context.WithTimeout(ctx, o.connectTimeout())
	defer cancel()

	addr := fmt.Sprintf("%s:%d", o.Host, o.Port)

	var conn net.Conn
	var err error
	if o.TLS {
		conn, err = (&tls.Dialer{Config: &tls.Config{MinVersion: tls.VersionTLS12}}).DialContext(ctx, "tcp", addr)
	} else {
		var d net.Dialer
		conn, err = d.DialContext(ctx, "tcp", addr)
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", msgDialFailed(o.Host, o.Port), err)
	}

	inc := newIncoming()

	cfg := paho.ClientConfig{
		Conn:     conn,
		ClientID: o.ClientID,
		OnPublishReceived: []func(paho.PublishReceived) (bool, error){
			func(pr paho.PublishReceived) (bool, error) {
				msg := &message.Message{
					Topic: pr.Packet.Topic,
					Raw:   pr.Packet.Payload,
					At:    time.Now(),
				}
				if pr.Packet.Properties != nil {
					msg.CorrelationData = pr.Packet.Properties.CorrelationData
					// Build properties map from user properties and standard properties
					// that callers may need (ResponseTopic for correlation responders).
					var props map[string]string
					if len(pr.Packet.Properties.User) > 0 {
						props = make(map[string]string, len(pr.Packet.Properties.User)+1)
						for _, up := range pr.Packet.Properties.User {
							props[up.Key] = up.Value
						}
					}
					if pr.Packet.Properties.ResponseTopic != "" {
						if props == nil {
							props = make(map[string]string, 1)
						}
						props["ResponseTopic"] = pr.Packet.Properties.ResponseTopic
					}
					msg.Properties = props
				}
				inc.push(msg)
				return true, nil
			},
		},
	}

	c := paho.NewClient(cfg)

	cp := &paho.Connect{
		CleanStart: true,
		ClientID:   o.ClientID,
		KeepAlive:  30,
	}
	if o.Username != "" {
		cp.Username = o.Username
		cp.UsernameFlag = true
	}
	if o.Password != "" {
		cp.Password = []byte(o.Password)
		cp.PasswordFlag = true
	}

	ca, err := c.Connect(ctx, cp)
	if err != nil {
		conn.Close()
		return nil, fmt.Errorf("%s: %w", msgConnectFailed(o.Host, o.Port), err)
	}
	if ca.ReasonCode != 0 {
		conn.Close()
		return nil, fmt.Errorf("%s", msgConnectReasonCode(o.Host, o.Port, ca.ReasonCode))
	}

	return &clientV5{client: c, conn: conn, inc: inc, host: o.Host, port: o.Port}, nil
}

func (c *clientV5) Subscribe(ctx context.Context, topic string, qos byte) error {
	sa, err := c.client.Subscribe(ctx, &paho.Subscribe{
		Subscriptions: []paho.SubscribeOptions{
			{Topic: topic, QoS: qos},
		},
	})

	// 先无条件检查 Suback reason codes，不依赖 err 是否为 nil。
	// 这样即使未来 paho 库改成「拒绝时 err=nil」也不会漏掉拒绝。
	if sa != nil && len(sa.Reasons) > 0 && sa.Reasons[0] >= 0x80 {
		return &SubscribeError{
			Host:   c.host,
			Port:   c.port,
			Topic:  topic,
			Reason: msgSubackReason(sa.Reasons[0]),
		}
	}
	if err != nil {
		return fmt.Errorf("%s: %w", msgSubscribeFailed(c.host, c.port, topic), err)
	}
	return nil
}

func (c *clientV5) Publish(ctx context.Context, m PublishMsg) error {
	pub := &paho.Publish{
		Topic:   m.Topic,
		QoS:     m.QoS,
		Retain:  m.Retain,
		Payload: m.Payload,
	}
	if m.ResponseTopic != "" || m.CorrelationData != nil {
		pub.Properties = &paho.PublishProperties{
			ResponseTopic:   m.ResponseTopic,
			CorrelationData: m.CorrelationData,
		}
	}
	_, err := c.client.Publish(ctx, pub)
	if err != nil {
		return fmt.Errorf("%s: %w", msgPublishFailed(c.host, c.port, m.Topic), err)
	}
	return nil
}

func (c *clientV5) Incoming() <-chan *message.Message {
	return c.inc.C()
}

func (c *clientV5) Close() error {
	c.once.Do(func() {
		if c.client != nil {
			// Disconnect 内部已关闭 conn，不再重复 Close。
			_ = c.client.Disconnect(&paho.Disconnect{ReasonCode: 0})
		}
	})
	return nil
}

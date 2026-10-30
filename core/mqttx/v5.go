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
	ch     chan *message.Message
	once   sync.Once
}

func dialV5(ctx context.Context, o Options) (Client, error) {
	addr := fmt.Sprintf("%s:%d", o.Host, o.Port)

	var conn net.Conn
	var err error
	if o.TLS {
		conn, err = tls.Dial("tcp", addr, &tls.Config{MinVersion: tls.VersionTLS12})
	} else {
		var d net.Dialer
		conn, err = d.DialContext(ctx, "tcp", addr)
	}
	if err != nil {
		return nil, fmt.Errorf("%s", msgDialFailed(o.Host, o.Port, err))
	}

	ch := make(chan *message.Message, incomingCap)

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
					if len(pr.Packet.Properties.User) > 0 {
						props := make(map[string]string, len(pr.Packet.Properties.User))
						for _, up := range pr.Packet.Properties.User {
							props[up.Key] = up.Value
						}
						msg.Properties = props
					}
				}
				pushIncoming(ch, msg)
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
		return nil, fmt.Errorf("%s", msgConnectFailed(o.Host, o.Port, err))
	}
	if ca.ReasonCode != 0 {
		conn.Close()
		return nil, fmt.Errorf("%s", msgConnectFailed(o.Host, o.Port,
			fmt.Errorf("reason code %d", ca.ReasonCode)))
	}

	return &clientV5{client: c, conn: conn, ch: ch}, nil
}

func (c *clientV5) Subscribe(ctx context.Context, topic string, qos byte) error {
	sa, err := c.client.Subscribe(ctx, &paho.Subscribe{
		Subscriptions: []paho.SubscribeOptions{
			{Topic: topic, QoS: qos},
		},
	})
	if err != nil {
		// paho v5 在 SUBACK reason >= 0x80 时同时返回 Suback 和 error。
		// 检查 Suback 以判断是否为订阅被拒。
		if sa != nil && len(sa.Reasons) > 0 && sa.Reasons[0] >= 0x80 {
			return &SubscribeError{
				Topic:  topic,
				Reason: fmt.Sprintf("reason code 0x%02X", sa.Reasons[0]),
			}
		}
		return fmt.Errorf("%s", msgSubscribeFailed(topic, err))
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
		return fmt.Errorf("%s", msgPublishFailed(m.Topic, err))
	}
	return nil
}

func (c *clientV5) Incoming() <-chan *message.Message {
	return c.ch
}

func (c *clientV5) Close() error {
	var closeErr error
	c.once.Do(func() {
		if c.client != nil {
			_ = c.client.Disconnect(&paho.Disconnect{ReasonCode: 0})
		}
		if c.conn != nil {
			closeErr = c.conn.Close()
		}
	})
	return closeErr
}

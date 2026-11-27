package mqttx

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"sync"
	"time"

	pahov3 "github.com/eclipse/paho.mqtt.golang"

	"github.com/morn/buoy/core/message"
)

type clientV311 struct {
	*lifecycle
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
	lc := newLifecycle()

	opts := pahov3.NewClientOptions()
	opts.SetConnectionLostHandler(func(_ pahov3.Client, err error) {
		lc.end(errors.New(msgConnectionLost(o.Host, o.Port, err)))
	})

	// 证书读不出来在这里就报，不等 paho 拨号时才吞成一句网络错误。
	if o.Secure() {
		if _, err := tlsConfig(o.ConnectParams); err != nil {
			return nil, err
		}
	}
	// 拨号交给 dialBroker（与 v5 同一条路径，不读代理环境变量）；这个地址只
	// 是 paho 要的一个名字，scheme 用 tcp 让它不另做 TLS / WS 的事。
	opts.AddBroker("tcp://" + net.JoinHostPort(o.Host, strconv.Itoa(o.Port)))
	opts.SetCustomOpenConnectionFn(func(*url.URL, pahov3.ClientOptions) (net.Conn, error) {
		return dialBroker(ctx, o.ConnectParams)
	})
	opts.SetClientID(o.ClientID)
	opts.SetCleanSession(o.CleanStart())
	opts.SetAutoReconnect(false)
	opts.SetConnectRetry(false)
	opts.SetConnectTimeout(o.connectTimeout())
	opts.SetKeepAlive(time.Duration(o.KeepAlive()) * time.Second)
	if w := o.Will; w != nil {
		opts.SetWill(w.Topic, w.Payload, w.QoS, w.Retain)
	}

	if o.Username != "" {
		opts.SetUsername(o.Username)
	}
	if o.Password != "" {
		opts.SetPassword(o.Password)
	}

	opts.SetDefaultPublishHandler(func(_ pahov3.Client, m pahov3.Message) {
		msg := &message.Message{
			Topic:  m.Topic(),
			Raw:    m.Payload(),
			At:     time.Now(),
			QoS:    m.Qos(),
			Retain: m.Retained(),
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
			if r := refusalV311(o.Host, o.Port, err); r != nil {
				return nil, r
			}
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

	return &clientV311{lifecycle: lc, client: c, inc: inc, host: o.Host, port: o.Port}, nil
}

func (c *clientV311) Subscribe(ctx context.Context, topic string, qos byte) (byte, error) {
	token := c.client.Subscribe(topic, qos, nil)

	if err := waitToken(ctx, token); err != nil {
		return 0, fmt.Errorf("%s: %w", msgSubscribeFailed(c.host, c.port, topic), err)
	}

	// 检查 SUBACK 返回的 QoS：0x80 表示订阅被拒
	if st, ok := token.(*pahov3.SubscribeToken); ok {
		if r := st.Result(); r != nil {
			if granted, exists := r[topic]; exists && granted == 0x80 {
				return 0, &SubscribeError{
					Host:   c.host,
					Port:   c.port,
					Topic:  topic,
					Reason: "broker 拒绝订阅",
				}
			} else if exists {
				return granted, nil
			}
		}
	}
	return qos, nil
}

func (c *clientV311) Unsubscribe(ctx context.Context, topic string) error {
	if err := waitToken(ctx, c.client.Unsubscribe(topic)); err != nil {
		return fmt.Errorf("%s: %w", msgUnsubscribeFailed(c.host, c.port, topic), err)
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

func (c *clientV311) Dropped() uint64 { return c.inc.dropped.Load() }

func (c *clientV311) Close() error {
	c.once.Do(func() {
		c.closing.Store(true)
		if c.client != nil && c.client.IsConnected() {
			c.client.Disconnect(250) // 发 DISCONNECT：broker 不发遗嘱
		}
		c.end(nil)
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

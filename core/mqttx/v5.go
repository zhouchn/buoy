package mqttx

import (
	"context"
	"errors"
	"fmt"
	"net"
	"sync"
	"time"

	"github.com/eclipse/paho.golang/packets"
	"github.com/eclipse/paho.golang/paho"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/message"
)

type clientV5 struct {
	*lifecycle
	client *paho.Client
	conn   net.Conn
	inc    *incomingChan
	host   string
	port   int
	once   sync.Once
}

// packetConn keeps packets written at the same time apart. paho 把一个报文拆成
// 几次 Write，只在连接是 sync.Locker 时才整包上锁；连上后它立刻另起 goroutine
// 发心跳，不锁就会插进订阅报文中间。裸 TCP 不用套：几段由一次 writev 写完，
// 本来就是整包，套上反而拆成几个小包。
type packetConn struct {
	net.Conn
	sync.Mutex
}

func dialV5(ctx context.Context, o Options) (Client, error) {
	// 拨号和 MQTT 握手都在这个期限内完成；没有它，一个端口通但不回 CONNACK
	// 的 broker 会把调用方挂到操作系统的 TCP 超时（约两分钟），而同一批里的
	// 3.1.1 环境 10 秒就报出来了。
	ctx, cancel := context.WithTimeout(ctx, o.connectTimeout())
	defer cancel()

	conn, err := dialBroker(ctx, o.ConnectParams)
	if err != nil {
		return nil, err
	}

	if w := o.Will; w != nil && needsWillFix(*w) {
		conn = newWillFixConn(conn, willPacketProperties(*w))
	}
	if _, tcp := conn.(*net.TCPConn); !tcp {
		conn = &packetConn{Conn: conn}
	}

	inc := newIncoming()
	lc := newLifecycle()
	// aliases maps the topic aliases the broker assigns to their topics.
	// 声明了 topicAliasMax，broker 就会在第二条起只发别名、主题留空；paho 只管
	// 发出去的别名，收进来的要自己还原，否则等待步骤对不上主题。
	aliases := map[uint16]string{}
	var aliasMu sync.Mutex
	resolve := func(topic string, props *paho.PublishProperties) string {
		if props == nil || props.TopicAlias == nil {
			return topic
		}
		aliasMu.Lock()
		defer aliasMu.Unlock()
		if topic != "" {
			aliases[*props.TopicAlias] = topic
			return topic
		}
		return aliases[*props.TopicAlias]
	}

	cfg := paho.ClientConfig{
		Conn:     conn,
		ClientID: o.ClientID,
		// paho 先关连接、再在另一个 goroutine 里报原因：原因在这里记下并关
		// Done。paho 自己的 Done 只作兜底（见下）。
		OnClientError: func(err error) { lc.end(errors.New(msgConnectionLost(o.Host, o.Port, err))) },
		OnServerDisconnect: func(d *paho.Disconnect) {
			r := &Refusal{Host: o.Host, Port: o.Port, Code: d.ReasonCode}
			if d.Properties != nil {
				r.Reason = d.Properties.ReasonString
			}
			lc.end(r)
		},
		OnPublishReceived: []func(paho.PublishReceived) (bool, error){
			func(pr paho.PublishReceived) (bool, error) {
				msg := &message.Message{
					Topic:  resolve(pr.Packet.Topic, pr.Packet.Properties),
					Raw:    pr.Packet.Payload,
					At:     time.Now(),
					QoS:    pr.Packet.QoS,
					Retain: pr.Packet.Retain,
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
		CleanStart: o.CleanStart(),
		ClientID:   o.ClientID,
		KeepAlive:  uint16(o.KeepAlive()),
		Properties: connectProperties(o.ConnectParams),
	}
	if w := o.Will; w != nil {
		cp.WillMessage = &paho.WillMessage{Topic: w.Topic, Payload: []byte(w.Payload), QoS: w.QoS, Retain: w.Retain}
		cp.WillProperties = willProperties(*w)
	}
	if o.Username != "" {
		cp.Username = o.Username
		cp.UsernameFlag = true
	}
	if o.Password != "" {
		cp.Password = []byte(o.Password)
		cp.PasswordFlag = true
	}

	// broker 拒绝时 paho 同时给出 CONNACK 和一个只带 ReasonString 的错误：
	// 先看 CONNACK，原因码才在那里。
	ca, err := c.Connect(ctx, cp)
	if ca != nil && ca.ReasonCode >= 0x80 {
		conn.Close()
		r := &Refusal{Host: o.Host, Port: o.Port, Code: ca.ReasonCode, Connack: true}
		if ca.Properties != nil {
			r.Reason = ca.Properties.ReasonString
		}
		return nil, r
	}
	if err != nil {
		conn.Close()
		return nil, fmt.Errorf("%s: %w", msgConnectFailed(o.Host, o.Port), err)
	}

	// paho 的 Done 关了却一直没有回调报原因（不该发生）：稍等后按「连接断开」
	// 收尾，不让 Done 永远不关。
	go func() {
		<-c.Done()
		select {
		case <-lc.done:
		case <-time.After(time.Second):
			lc.end(errors.New(msgConnectionLost(o.Host, o.Port, errors.New("连接已关闭"))))
		}
	}()
	return &clientV5{lifecycle: lc, client: c, conn: conn, inc: inc, host: o.Host, port: o.Port}, nil
}

func (c *clientV5) Subscribe(ctx context.Context, topic string, qos byte) (byte, error) {
	sa, err := c.client.Subscribe(ctx, &paho.Subscribe{
		Subscriptions: []paho.SubscribeOptions{
			{Topic: topic, QoS: qos},
		},
	})

	// 先无条件检查 Suback reason codes，不依赖 err 是否为 nil。
	// 这样即使未来 paho 库改成「拒绝时 err=nil」也不会漏掉拒绝。
	if sa != nil && len(sa.Reasons) > 0 && sa.Reasons[0] >= 0x80 {
		return 0, &SubscribeError{
			Host:   c.host,
			Port:   c.port,
			Topic:  topic,
			Reason: msgSubackReason(sa.Reasons[0]),
		}
	}
	if err != nil {
		return 0, fmt.Errorf("%s: %w", msgSubscribeFailed(c.host, c.port, topic), err)
	}
	if sa == nil || len(sa.Reasons) == 0 {
		return qos, nil
	}
	return sa.Reasons[0], nil // < 0x80 即授予的 QoS
}

func (c *clientV5) Unsubscribe(ctx context.Context, topic string) error {
	if _, err := c.client.Unsubscribe(ctx, &paho.Unsubscribe{Topics: []string{topic}}); err != nil {
		return fmt.Errorf("%s: %w", msgUnsubscribeFailed(c.host, c.port, topic), err)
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

func (c *clientV5) Dropped() uint64 { return c.inc.dropped.Load() }

// closeWriteTimeout 是 Close 写 DISCONNECT 的期限。
const closeWriteTimeout = time.Second

func (c *clientV5) Close() error {
	c.once.Do(func() {
		c.closing.Store(true)
		// 半死的连接（对端不再读、发送缓冲满）上写 DISCONNECT 会一直卡住：
		// 给写一个期限，到点就放弃，照样断开（review M7）。
		_ = c.conn.SetWriteDeadline(time.Now().Add(closeWriteTimeout))
		if c.client != nil {
			// Disconnect 内部已关闭 conn，不再重复 Close。reason 0 = 正常断开，
			// broker 不发遗嘱。
			_ = c.client.Disconnect(&paho.Disconnect{ReasonCode: 0})
		}
		c.end(nil)
	})
	return nil
}

// connectProperties are the MQTT 5 CONNECT properties p asks for. 没设的字段不发，
// 由 broker 取协议默认值。
func connectProperties(p config.ConnectParams) *paho.ConnectProperties {
	// RequestProblemInfo 在 paho 里是 bool，false 会被显式发成 0；协议默认是 1，
	// 所以没配时要给 true。
	cp := &paho.ConnectProperties{RequestProblemInfo: true}
	if s := p.Session; s != nil {
		if s.ExpirySec > 0 {
			cp.SessionExpiryInterval = paho.Uint32(uint32(s.ExpirySec))
		}
		if s.ReceiveMax > 0 {
			v := uint16(s.ReceiveMax)
			cp.ReceiveMaximum = &v
		}
		if s.MaxPacketSize > 0 {
			cp.MaximumPacketSize = paho.Uint32(uint32(s.MaxPacketSize))
		}
		if s.TopicAliasMax > 0 {
			v := uint16(s.TopicAliasMax)
			cp.TopicAliasMaximum = &v
		}
		cp.RequestResponseInfo = s.RequestResponseInfo
		if s.RequestProblemInfo != nil {
			cp.RequestProblemInfo = *s.RequestProblemInfo
		}
	}
	if p.V5 != nil {
		for _, kv := range p.V5.UserProperties {
			cp.User = append(cp.User, paho.UserProperty{Key: kv.Key, Value: kv.Value})
		}
	}
	return cp
}

// willProperties are the MQTT 5 properties of the will.
func willProperties(w config.WillParams) *paho.WillProperties {
	wp := &paho.WillProperties{ContentType: w.ContentType, ResponseTopic: w.ResponseTopic}
	if w.DelaySec > 0 {
		wp.WillDelayInterval = paho.Uint32(uint32(w.DelaySec))
	}
	if w.ExpirySec > 0 {
		wp.MessageExpiry = paho.Uint32(uint32(w.ExpirySec))
	}
	if w.CorrelationData != "" {
		wp.CorrelationData = []byte(w.CorrelationData)
	}
	if w.PayloadUTF8 {
		one := byte(1)
		wp.PayloadFormat = &one
	}
	return wp
}

// needsWillFix reports whether w has will properties paho would drop (see
// willFixConn).
func needsWillFix(w config.WillParams) bool {
	return w.ExpirySec > 0 || w.ContentType != "" || w.ResponseTopic != "" || w.CorrelationData != "" || w.PayloadUTF8
}

// willPacketProperties are w's will properties as willFixConn encodes them.
func willPacketProperties(w config.WillParams) *packets.Properties {
	wp := willProperties(w)
	return &packets.Properties{
		WillDelayInterval: wp.WillDelayInterval,
		PayloadFormat:     wp.PayloadFormat,
		MessageExpiry:     wp.MessageExpiry,
		ContentType:       wp.ContentType,
		ResponseTopic:     wp.ResponseTopic,
		CorrelationData:   wp.CorrelationData,
	}
}

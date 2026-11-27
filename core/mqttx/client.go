// Package mqttx provides a unified MQTT client abstraction for both MQTT 5 and 3.1.1.
package mqttx

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/message"
)

// ---------------------------------------------------------------------------
// User-facing message templates (centralized for future i18n)
// ---------------------------------------------------------------------------

func msgUnsupportedProtocol(p string) string {
	return fmt.Sprintf("不支持的 MQTT 协议版本 %q，仅支持 \"5\" 和 \"3.1.1\"", p)
}
func msgDialFailed(host string, port int) string {
	return fmt.Sprintf("连接 %s:%d 失败", host, port)
}
func msgConnectFailed(host string, port int) string {
	return fmt.Sprintf("MQTT 握手 %s:%d 失败", host, port)
}

// msgConnackReason 把 CONNACK reason code 翻译成中文。
func msgConnackReason(code byte) string {
	switch code {
	case 0x01:
		return "协议版本不支持"
	case 0x02:
		return "客户端标识符被拒绝"
	case 0x03:
		return "服务不可用"
	case 0x04:
		return "用户名或密码错误"
	case 0x05:
		return "未授权"
	case 0x80:
		return "未指定错误"
	case 0x81:
		return "报文格式错误"
	case 0x82:
		return "协议错误"
	case 0x83:
		return "实现特定错误"
	case 0x84:
		return "协议版本不支持"
	case 0x85:
		return "客户端标识符无效"
	case 0x86:
		return "用户名或密码错误"
	case 0x87:
		return "未授权"
	case 0x88:
		return "服务不可用"
	case 0x89:
		return "服务繁忙"
	case 0x8A:
		return "已被禁止"
	case 0x8C:
		return "认证方式不支持"
	case 0x90:
		return "主题名无效"
	case 0x95:
		return "报文过大"
	case 0x97:
		return "配额超限"
	case 0x99:
		return "载荷格式无效"
	case 0x9A:
		return "不支持保留消息"
	case 0x9B:
		return "不支持该 QoS"
	case 0x9C:
		return "请改用其他服务器"
	case 0x9D:
		return "服务器已迁移"
	case 0x9F:
		return "超出连接速率限制"
	default:
		return fmt.Sprintf("错误码 %d", code)
	}
}
func msgSubscribeDenied(host string, port int, topic, reason string) string {
	return fmt.Sprintf("%s:%d 订阅 %s 被拒绝: %s", host, port, topic, reason)
}
func msgSubscribeFailed(host string, port int, topic string) string {
	return fmt.Sprintf("%s:%d 订阅 %s 失败", host, port, topic)
}
func msgPublishFailed(host string, port int, topic string) string {
	return fmt.Sprintf("%s:%d 发布到 %s 失败", host, port, topic)
}
func msgConnectionLost(host string, port int, cause error) string {
	return fmt.Sprintf("与 %s:%d 的连接断开: %v", host, port, cause)
}
func msgServerDisconnect(host string, port int, reason string) string {
	return fmt.Sprintf("%s:%d 断开了连接: %s", host, port, reason)
}

// msgDisconnectReason 把 MQTT 5 服务端 DISCONNECT 的 reason code 译成中文。
func msgDisconnectReason(code byte) string {
	switch code {
	case 0x00:
		return "正常断开"
	case 0x80:
		return "未指定错误"
	case 0x81:
		return "报文格式错误"
	case 0x82:
		return "协议错误"
	case 0x83:
		return "实现特定错误"
	case 0x87:
		return "未授权"
	case 0x89:
		return "服务繁忙"
	case 0x8B:
		return "服务正在关闭"
	case 0x8D:
		return "保活超时"
	case 0x8E:
		return "会话被另一个连接接管"
	case 0x8F:
		return "主题过滤器无效"
	case 0x90:
		return "主题名无效"
	case 0x93:
		return "超出接收上限"
	case 0x94:
		return "主题别名无效"
	case 0x95:
		return "报文过大"
	case 0x96:
		return "消息速率过高"
	case 0x97:
		return "配额超限"
	case 0x98:
		return "管理操作"
	case 0x99:
		return "载荷格式无效"
	case 0x9A:
		return "不支持保留消息"
	case 0x9B:
		return "不支持该 QoS"
	case 0x9C:
		return "请改用其他服务器"
	case 0x9D:
		return "服务器已迁移"
	case 0x9E:
		return "不支持共享订阅"
	case 0x9F:
		return "超出连接速率限制"
	case 0xA0:
		return "超出最长连接时间"
	case 0xA1:
		return "不支持订阅标识符"
	case 0xA2:
		return "不支持通配符订阅"
	default:
		return fmt.Sprintf("reason code 0x%02X", code)
	}
}
func msgUnsubscribeFailed(host string, port int, topic string) string {
	return fmt.Sprintf("%s:%d 退订 %s 失败", host, port, topic)
}
func msgV311NoProperties(host string, port int, topic string) string {
	return fmt.Sprintf("%s:%d 发布到 %s 失败: 消息包含 ResponseTopic 或 CorrelationData，"+
		"但 MQTT 3.1.1 不支持这些字段，该步骤需要 MQTT 5 环境", host, port, topic)
}

// msgSubackReason 把 MQTT 5 SUBACK reason code 翻译成人能读懂的中文。
func msgSubackReason(code byte) string {
	switch code {
	case 0x80:
		return "未指定错误"
	case 0x83:
		return "实现特定错误"
	case 0x87:
		return "无权限"
	case 0x8F:
		return "主题过滤器无效"
	case 0x91:
		return "报文标识符已被使用"
	case 0x97:
		return "配额超限"
	case 0x9E:
		return "不支持共享订阅"
	case 0xA1:
		return "不支持订阅标识符"
	case 0xA2:
		return "不支持通配符订阅"
	default:
		return fmt.Sprintf("reason code 0x%02X", code)
	}
}

// DefaultConnectTimeout 是未显式配置时的连接超时。
const DefaultConnectTimeout = 10 * time.Second

// Options 配置一个 MQTT 连接。连接参数就是 config.ConnectParams 本身——不在
// 这里另列一份字段（统一连接参数结构 spec 的反目标）。内嵌的字段必须已经是
// 具体值：模板由引擎渲染，CredentialRef 由引擎解析，这里一概不看。
type Options struct {
	config.ConnectParams
	Password string
	// ConnectTimeout 是建立连接（含 TCP、TLS 与 MQTT 握手）的期限。
	// 零值表示 DefaultConnectTimeout。两种协议必须用同一个期限，否则
	// 并排比较时延这件事本身就是错的。
	ConnectTimeout time.Duration
}

// connectTimeout 返回生效的连接超时。
func (o Options) connectTimeout() time.Duration {
	if o.ConnectTimeout <= 0 {
		return DefaultConnectTimeout
	}
	return o.ConnectTimeout
}

// PublishMsg 是一条待发布的消息。
type PublishMsg struct {
	Topic           string
	Payload         []byte
	QoS             byte
	Retain          bool
	ResponseTopic   string
	CorrelationData []byte
}

// Client 是 MQTT 客户端的统一接口。
type Client interface {
	// Subscribe 订阅 topic，返回 broker 授予的 QoS（可能低于所求）。被拒时
	// 返回 *SubscribeError。
	Subscribe(ctx context.Context, topic string, qos byte) (granted byte, err error)
	Unsubscribe(ctx context.Context, topic string) error
	Publish(ctx context.Context, m PublishMsg) error

	// Incoming 返回接收消息的只读通道。
	// 该通道不会被 Close 关闭；调用方应通过 ctx 或自身逻辑终止读取，
	// 不要用 for m := range c.Incoming()，否则会永久阻塞。
	Incoming() <-chan *message.Message
	// Dropped 是 Incoming 通道满而丢掉的最旧消息数，单调递增。
	Dropped() uint64

	// Done 在连接断开后关闭：对端断开、网络错误、keepalive 超时、Close。
	// 只关一次。
	Done() <-chan struct{}
	// Err 是断开的原因。Done 关闭前、以及 Close 主动关闭的，都是 nil。
	Err() error

	// Close 正常下线：已连上的先发 DISCONNECT（不触发遗嘱）再断开。幂等。
	Close() error
}

// SubscribeError 表示订阅被 broker 拒绝。
// 上层可用 errors.As 识别此错误，将其与业务超时区分开来。
type SubscribeError struct {
	Host   string
	Port   int
	Topic  string
	Reason string // 纯原因（如 "无权限"），不含主机和 topic 前缀
}

func (e *SubscribeError) Error() string {
	return msgSubscribeDenied(e.Host, e.Port, e.Topic, e.Reason)
}

// Dial 建立 MQTT 连接并返回已连接的 Client。
func Dial(ctx context.Context, o Options) (Client, error) {
	switch o.Protocol {
	case "5":
		return dialV5(ctx, o)
	case "3.1.1":
		return dialV311(ctx, o)
	default:
		return nil, fmt.Errorf("%s", msgUnsupportedProtocol(o.Protocol))
	}
}

// NewClientID 生成带前缀的唯一客户端 ID（prefix + "-" + 8 位随机十六进制）。
func NewClientID(prefix string) string {
	b := make([]byte, 4)
	if _, err := rand.Read(b); err != nil {
		panic("crypto/rand 不可用: " + err.Error())
	}
	return prefix + "-" + hex.EncodeToString(b)
}

// lifecycle is how a connection ends: Done closes once, with the reason the
// first ending reported. 两个协议版本共用它，断开的含义才一样。
type lifecycle struct {
	once    sync.Once
	done    chan struct{}
	closing atomic.Bool // Close 已开始：之后报上来的错误是关闭本身引起的
	mu      sync.Mutex
	err     error
}

func newLifecycle() *lifecycle { return &lifecycle{done: make(chan struct{})} }

// end closes Done with err as the reason, unless Close is under way (then
// the reason is nil) or the connection already ended.
func (l *lifecycle) end(err error) {
	l.once.Do(func() {
		if !l.closing.Load() {
			l.mu.Lock()
			l.err = err
			l.mu.Unlock()
		}
		close(l.done)
	})
}

func (l *lifecycle) Done() <-chan struct{} { return l.done }

func (l *lifecycle) Err() error {
	select {
	case <-l.done:
	default:
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.err
}

const incomingCap = 256

// incomingChan 是带互斥锁的消息通道，保证 drop-oldest 逻辑在并发下正确。
// 当前每个 client 只有一个生产者 goroutine，但 mutex 使其在未来
// 增加生产者时也不会出错。
type incomingChan struct {
	mu      sync.Mutex
	ch      chan *message.Message
	dropped atomic.Uint64
}

func newIncoming() *incomingChan {
	return &incomingChan{ch: make(chan *message.Message, incomingCap)}
}

// push 向通道推送消息。通道满时丢弃最旧的消息，绝不阻塞。
func (ic *incomingChan) push(msg *message.Message) {
	ic.mu.Lock()
	defer ic.mu.Unlock()

	select {
	case ic.ch <- msg:
		return
	default:
	}
	// 通道满，丢弃最旧
	select {
	case <-ic.ch:
		ic.dropped.Add(1)
	default:
	}
	select {
	case ic.ch <- msg:
	default:
		ic.dropped.Add(1)
	}
}

// C 返回只读通道。
func (ic *incomingChan) C() <-chan *message.Message {
	return ic.ch
}

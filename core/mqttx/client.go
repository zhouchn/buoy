// Package mqttx provides a unified MQTT client abstraction for both MQTT 5 and 3.1.1.
package mqttx

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log"

	"github.com/morn/buoy/core/message"
)

// ---------------------------------------------------------------------------
// User-facing message templates (centralized for future i18n)
// ---------------------------------------------------------------------------

func msgUnsupportedProtocol(p string) string {
	return fmt.Sprintf("不支持的 MQTT 协议版本 %q，仅支持 \"5\" 和 \"3.1.1\"", p)
}
func msgDialFailed(host string, port int, err error) string {
	return fmt.Sprintf("连接 %s:%d 失败: %v", host, port, err)
}
func msgConnectFailed(host string, port int, err error) string {
	return fmt.Sprintf("MQTT 握手 %s:%d 失败: %v", host, port, err)
}
func msgSubscribeDenied(topic, reason string) string {
	return fmt.Sprintf("订阅 %s 被拒绝: %s", topic, reason)
}
func msgSubscribeFailed(topic string, err error) string {
	return fmt.Sprintf("订阅 %s 失败: %v", topic, err)
}
func msgPublishFailed(topic string, err error) string {
	return fmt.Sprintf("发布到 %s 失败: %v", topic, err)
}
func msgIncomingFull() string {
	return "消息通道已满，丢弃了最旧的消息"
}

// Options 配置一个 MQTT 连接。
type Options struct {
	Host     string
	Port     int
	TLS      bool
	Protocol string // "3.1.1" | "5"
	ClientID string
	Username string
	Password string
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
	Subscribe(ctx context.Context, topic string, qos byte) error
	Publish(ctx context.Context, m PublishMsg) error
	Incoming() <-chan *message.Message
	Close() error
}

// SubscribeError 表示订阅被 broker 拒绝。
// 上层可用 errors.As 识别此错误，将其与业务超时区分开来。
type SubscribeError struct {
	Topic  string
	Reason string
}

func (e *SubscribeError) Error() string {
	return msgSubscribeDenied(e.Topic, e.Reason)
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

const incomingCap = 256

// pushIncoming 向消息通道推送消息。通道满时丢弃最旧的消息，绝不阻塞。
func pushIncoming(ch chan *message.Message, msg *message.Message) {
	select {
	case ch <- msg:
		return
	default:
	}
	// 通道满，丢弃最旧
	select {
	case <-ch:
	default:
	}
	select {
	case ch <- msg:
	default:
	}
	log.Print(msgIncomingFull())
}

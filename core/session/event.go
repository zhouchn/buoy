// Package session 是一条长期在线的 MQTT 会话：跨越多次连接（断线重连、补订）
// 的整段生命周期，以及给界面看的消息记录。
//
// 它和 mqttx.Client 的分工：Client 是一次连接，断了就是断了——引擎靠这一点
// 让两个协议版本并排比较；Session 管的是连接之上的那一层。
package session

import (
	"time"

	"github.com/morn/buoy/core/message"
)

// EventKind 是会话报上来的事件种类。
type EventKind int

const (
	EvConnecting    EventKind = iota // Attempt：第几次拨号（首次为 0）
	EvConnected                      // 连上了
	EvConnectFailed                  // Err；RetryAt 非零表示会在那时重试
	EvDropped                        // Err：异常断开。用户断开不发它
	EvSubAck                         // Topic、Granted；被拒或失败时 Err
	EvUnsubAck                       // Topic、Err
	EvPubAck                         // Seq、Err
	EvReceived                       // Msg
	EvOverflow                       // N：本次新增的丢弃数
	EvExited                         // 会话的 goroutine 已退出
)

// Event 是会话报给持有者的一件事。字段按 Kind 取用，其余为零值。
type Event struct {
	S       *Session
	Kind    EventKind
	Attempt int
	Err     error
	RetryAt time.Time
	Topic   string
	Granted byte
	Seq     uint64
	Msg     *message.Message
	N       uint64
}

// Sub 是一条订阅。
type Sub struct {
	Topic string
	QoS   byte
}

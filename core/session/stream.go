package session

import (
	"bytes"
	"errors"
	"time"

	"github.com/morn/buoy/core/codec"
	"github.com/morn/buoy/core/message"
	"github.com/morn/buoy/core/mqttx"
	"github.com/morn/buoy/core/topic"
)

// DefaultLimit 是一条连接保留的消息条数。
const DefaultLimit = 5000

// Dir 是消息的方向。
type Dir int

const (
	Sent Dir = iota
	Received
)

// PubState 是一条发出的消息的结果。
type PubState int

const (
	PubPending PubState = iota // 发送中
	PubDone                    // QoS 0 已发出 / QoS ≥ 1 已确认
	PubFailed
)

// SubState 是一条订阅的结果。
type SubState int

const (
	SubPending SubState = iota
	SubGranted
	SubDenied
	// SubPaused 是用户暂停的：行留着（主题、QoS、条数），但没向 broker 订。
	// 它是用户的意图，不是 broker 的结果——迟到的 SubAck 不改它。
	SubPaused
)

// Record 是消息流里的一条。
type Record struct {
	Seq             uint64 // 从 1 起单调递增；丢最旧的不会让它挪位
	At              time.Time
	Dir             Dir
	Topic           string
	Raw             []byte
	QoS             byte
	Retain          bool
	Props           map[string]string
	CorrelationData []byte
	Pub             PubState // 只对 Sent 有意义
	PubErr          string
	View            message.Rendered // 列表那一行，收进来时算好，解码器换了才重算；全文见 Full
}

// SubRow 是订阅表里的一行，给界面显示。
type SubRow struct {
	Topic   string
	QoS     byte // 要的
	State   SubState
	Granted byte   // State == SubGranted 时 broker 给的
	Reason  string // State == SubDenied 时的原因
}

// Stream 是一条连接的消息记录与订阅显示表。
//
// 普通数据结构，不加锁：只在一个线程上用（desktop 在界面线程上用，事件由
// Apply 折进来）。
type Stream struct {
	limit   int
	recs    []Record
	next    uint64
	dropped uint64
	subs    []SubRow
	decoder func(topic string) codec.Codec
}

// NewStream 是一份空记录，最多保留 limit 条。
func NewStream(limit int) *Stream { return &Stream{limit: limit, next: 1} }

// SetDecoder 换按主题选解码器的函数（nil = 自动），并重算已有记录的显示。
func (st *Stream) SetDecoder(d func(topic string) codec.Codec) {
	st.decoder = d
	st.Redecode()
}

// Redecode 按当前解码器重算全部记录的显示。
func (st *Stream) Redecode() {
	for i := range st.recs {
		st.recs[i].View = st.render(st.recs[i].Topic, st.recs[i].Raw)
	}
}

func (st *Stream) codecFor(topic string) codec.Codec {
	if st.decoder != nil {
		return st.decoder(topic)
	}
	return nil
}

func (st *Stream) render(topic string, raw []byte) message.Rendered {
	return message.Render(raw, st.codecFor(topic))
}

// Full 是 seq 那条的详情全文，用当前的解码器现算：它可能很大，只在选中时
// 需要，不随每条消息存着。没有这一条返回 ""。
func (st *Stream) Full(seq uint64) string {
	r, ok := st.Get(seq)
	if !ok {
		return ""
	}
	return message.Full(r.Raw, st.codecFor(r.Topic))
}

func (st *Stream) add(r Record) uint64 {
	r.Seq = st.next
	st.next++
	r.View = st.render(r.Topic, r.Raw)
	st.recs = append(st.recs, r)
	if over := len(st.recs) - st.limit; over > 0 {
		st.recs = st.recs[over:]
		st.dropped += uint64(over)
	}
	return r.Seq
}

// AddSent 记一条刚点的发布（发送中），返回它的 seq。
func (st *Stream) AddSent(m mqttx.PublishMsg, at time.Time) uint64 {
	return st.add(Record{At: at, Dir: Sent, Topic: m.Topic, Raw: m.Payload, QoS: m.QoS,
		Retain: m.Retain, CorrelationData: m.CorrelationData, Pub: PubPending})
}

// Apply 折入一件事：收到、发布结果、订阅结果、退订结果、溢出。其余忽略
// （连接状态由持有者自己管）。
func (st *Stream) Apply(ev Event) {
	switch ev.Kind {
	case EvReceived:
		m := ev.Msg
		st.add(Record{At: m.At, Dir: Received, Topic: m.Topic, Raw: m.Raw, QoS: m.QoS,
			Retain: m.Retain, Props: m.Properties, CorrelationData: m.CorrelationData})
	case EvPubAck:
		if i := st.index(ev.Seq); i >= 0 {
			if ev.Err != nil {
				st.recs[i].Pub, st.recs[i].PubErr = PubFailed, ev.Err.Error()
			} else {
				st.recs[i].Pub = PubDone
			}
		}
	case EvSubAck:
		for i := range st.subs {
			if st.subs[i].Topic != ev.Topic || st.subs[i].State == SubPaused {
				continue
			}
			if ev.Err != nil {
				st.subs[i].State, st.subs[i].Reason = SubDenied, ev.Err.Error()
				var se *mqttx.SubscribeError
				if errors.As(ev.Err, &se) {
					st.subs[i].Reason = se.Reason
				}
			} else {
				st.subs[i].State, st.subs[i].Granted, st.subs[i].Reason = SubGranted, ev.Granted, ""
			}
		}
	case EvOverflow:
		st.dropped += ev.N
	}
}

// AddSub 加一条订阅（订阅中）。已有同一主题的返回 false。
func (st *Stream) AddSub(topic string, qos byte) bool {
	for _, s := range st.subs {
		if s.Topic == topic {
			return false
		}
	}
	st.subs = append(st.subs, SubRow{Topic: topic, QoS: qos})
	return true
}

// PauseSub 暂停 topic 那条订阅：行留着，状态记成 SubPaused。没有这条
// 或已暂停的返回 false。退订由调用方对会话发。
func (st *Stream) PauseSub(topic string) bool {
	for i := range st.subs {
		if st.subs[i].Topic == topic && st.subs[i].State != SubPaused {
			st.subs[i].State, st.subs[i].Granted, st.subs[i].Reason = SubPaused, 0, ""
			return true
		}
	}
	return false
}

// ResumeSub 恢复一条暂停的订阅：回到订阅中，等 SubAck。不是暂停着的返回
// false。订阅由调用方对会话发。
func (st *Stream) ResumeSub(topic string) bool {
	for i := range st.subs {
		if st.subs[i].Topic == topic && st.subs[i].State == SubPaused {
			st.subs[i].State = SubPending
			return true
		}
	}
	return false
}

// SetSubQoS 改一条订阅要的 QoS。订着的回到订阅中、等新的 SubAck（MQTT 对
// 同一主题再 SUBSCRIBE 一次就是替换）；暂停的只改记录，恢复时按新的订。
// 没有这条或 QoS 没变返回 false。订阅由调用方对会话发。
func (st *Stream) SetSubQoS(topic string, qos byte) bool {
	for i := range st.subs {
		s := &st.subs[i]
		if s.Topic != topic || s.QoS == qos {
			continue
		}
		s.QoS = qos
		if s.State != SubPaused {
			s.State, s.Granted, s.Reason = SubPending, 0, ""
		}
		return true
	}
	return false
}

// RemoveSub 去掉一条订阅。
func (st *Stream) RemoveSub(topic string) {
	out := st.subs[:0]
	for _, s := range st.subs {
		if s.Topic != topic {
			out = append(out, s)
		}
	}
	st.subs = out
}

// Records 是保留着的记录，旧 → 新。调用方不得改它。
func (st *Stream) Records() []Record { return st.recs }

// Subs 是订阅表。调用方不得改它。
func (st *Stream) Subs() []SubRow { return st.subs }

// Dropped 是没能留下的条数：超上限丢掉的加上会话报的溢出。
func (st *Stream) Dropped() uint64 { return st.dropped }

func (st *Stream) index(seq uint64) int {
	if len(st.recs) == 0 || seq < st.recs[0].Seq {
		return -1
	}
	i := int(seq - st.recs[0].Seq)
	if i >= len(st.recs) {
		return -1
	}
	return i
}

// Get 按 seq 取一条；已丢掉或没有的返回 false。
func (st *Stream) Get(seq uint64) (Record, bool) {
	if i := st.index(seq); i >= 0 {
		return st.recs[i], true
	}
	return Record{}, false
}

// PendingPubs 是还在发送中的发布的 seq。
func (st *Stream) PendingPubs() []uint64 {
	var out []uint64
	for _, r := range st.recs {
		if r.Dir == Sent && r.Pub == PubPending {
			out = append(out, r.Seq)
		}
	}
	return out
}

// SubCount 是收到的消息里主题匹配 filter 的条数。
func (st *Stream) SubCount(filter string) int {
	n := 0
	for _, r := range st.recs {
		if r.Dir == Received && topic.Match(filter, r.Topic) {
			n++
		}
	}
	return n
}

// ReplyTo 是 seq 那条发出的消息的回包（默认配对，用户可以改选）：
//
//  1. 它带了关联数据：之后第一条关联数据逐字节相同的「收」。
//  2. 否则：之后第一条「收」，跳过主题与内容都和它逐字节相同的——那是自己
//     的回显。同主题、内容不同的照样配上：请求与回包走同一个主题的设备，
//     回包不能被当成回显。
func (st *Stream) ReplyTo(seq uint64) (uint64, bool) {
	i := st.index(seq)
	if i < 0 || st.recs[i].Dir != Sent {
		return 0, false
	}
	sent := st.recs[i]
	for _, r := range st.recs[i+1:] {
		if r.Dir != Received {
			continue
		}
		if len(sent.CorrelationData) > 0 {
			if bytes.Equal(r.CorrelationData, sent.CorrelationData) {
				return r.Seq, true
			}
			continue
		}
		if r.Topic == sent.Topic && bytes.Equal(r.Raw, sent.Raw) {
			continue
		}
		return r.Seq, true
	}
	return 0, false
}

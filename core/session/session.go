package session

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/morn/buoy/core/message"
	"github.com/morn/buoy/core/mqttx"
)

func msgDisconnected() string { return "已断开" }
func msgNotConnected() string { return "未连接" }

// OpTimeout 是单个订阅 / 退订 / 发布的期限，和连接超时同量级。
const OpTimeout = 10 * time.Second

// Options 是一条会话的连接参数与行为。
type Options struct {
	// Options 是连接参数：用户名、密码、ClientID 都已是具体值。
	mqttx.Options
	// AutoReconnect：异常断开后按 Backoff 重连并补订。
	AutoReconnect bool
	// Subs 是连上时一并订上的。
	Subs []Sub
	// Backoff 是第 attempt 次重连前等多久；nil 用 DefaultBackoff。
	Backoff func(attempt int) time.Duration
}

// Session 是一条长期在线的会话：一个专属 goroutine 独占它的 mqttx.Client，
// 方法只是往命令队列里放一件事，从不阻塞，可以在界面线程上调。
type Session struct {
	pool   *Pool
	o      Options
	ctx    context.Context
	cancel context.CancelFunc

	mu   sync.Mutex
	cmds []command
	wake chan struct{} // 容量 1：有新命令

	// 以下只在会话 goroutine 里用。
	subs     []Sub  // 会话自己的订阅表：重连时按它补订
	overflow uint64 // 还没报出去的丢弃数
}

type cmdKind int

const (
	cmdSubscribe cmdKind = iota
	cmdUnsubscribe
	cmdPublish
)

type command struct {
	kind  cmdKind
	topic string
	qos   byte
	seq   uint64
	msg   mqttx.PublishMsg
}

// Subscribe 订阅 topic；结果是 EvSubAck。没连着时连上再订。
func (s *Session) Subscribe(topic string, qos byte) {
	s.push(command{kind: cmdSubscribe, topic: topic, qos: qos})
}

// Unsubscribe 退订 topic；结果是 EvUnsubAck。
func (s *Session) Unsubscribe(topic string) { s.push(command{kind: cmdUnsubscribe, topic: topic}) }

// Publish 发布 m；结果是带同一 seq 的 EvPubAck。
func (s *Session) Publish(seq uint64, m mqttx.PublishMsg) {
	s.push(command{kind: cmdPublish, seq: seq, msg: m})
}

// Disconnect 结束会话：连着的正常下线（发 DISCONNECT），拨号中的取消，在途
// 操作以「已断开」失败；最后发 EvExited。取消连接与断开都是它。
func (s *Session) Disconnect() { s.cancel() }

func (s *Session) push(c command) {
	s.mu.Lock()
	s.cmds = append(s.cmds, c)
	s.mu.Unlock()
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func (s *Session) take() []command {
	s.mu.Lock()
	defer s.mu.Unlock()
	c := s.cmds
	s.cmds = nil
	return c
}

// emit sends a control event: it is not dropped, but it does not hold a
// shut-down Pool either.
func (s *Session) emit(ev Event) {
	ev.S = s
	p := s.pool
	if s.overflow > 0 && ev.Kind != EvOverflow {
		n := s.overflow
		s.overflow = 0
		s.emit(Event{Kind: EvOverflow, N: n})
	}
	select {
	case p.events <- ev:
	case <-p.shut:
		select {
		case p.events <- ev:
		default:
			return
		}
	}
	if p.notify != nil {
		p.notify()
	}
}

// received sends a message without ever blocking: when the channel is full
// it is counted and reported later as EvOverflow.
func (s *Session) received(m *message.Message) {
	p := s.pool
	if s.overflow > 0 {
		select {
		case p.events <- Event{S: s, Kind: EvOverflow, N: s.overflow}:
			s.overflow = 0
		default:
			s.overflow++
			return
		}
	}
	select {
	case p.events <- Event{S: s, Kind: EvReceived, Msg: m}:
		if p.notify != nil {
			p.notify()
		}
	default:
		s.overflow++
	}
}

func (s *Session) run() {
	defer s.pool.wg.Done()
	defer s.pool.forget(s)
	defer func() {
		// 没来得及发出去的发布也要有结果，不能永远「发送中」。
		for _, c := range s.take() {
			if c.kind == cmdPublish {
				s.emit(Event{Kind: EvPubAck, Seq: c.seq, Err: errors.New(msgDisconnected())})
			}
		}
		s.emit(Event{Kind: EvExited})
	}()
	s.subs = append([]Sub(nil), s.o.Subs...)

	// attempt 是第几次重连；0 是第一次连接。第一次就没连上不重连：参数多半
	// 是错的，反复撞没有意义。重连时 broker 明确拒绝（mqttx.Permanent：密码
	// 改了、权限收了、会话被别人接管……）也停：参数不改，连多少次都一样，
	// 还可能把这台机器撞进 broker 的黑名单。网络类的失败照旧一直重试。
	attempt := 0
	for {
		s.emit(Event{Kind: EvConnecting, Attempt: attempt})
		c, err := mqttx.Dial(s.ctx, s.o.Options)
		if err != nil {
			if s.ctx.Err() != nil {
				return
			}
			if attempt == 0 || mqttx.Permanent(err) {
				s.emit(Event{Kind: EvConnectFailed, Err: err})
				return
			}
			wait := s.backoff(attempt + 1)
			s.emit(Event{Kind: EvConnectFailed, Err: err, RetryAt: time.Now().Add(wait)})
			if !s.sleep(wait) {
				return
			}
			attempt++
			continue
		}
		s.emit(Event{Kind: EvConnected})
		lost := s.serve(c)
		if lost == nil {
			return // 用户断开或 Pool 关闭
		}
		s.emit(Event{Kind: EvDropped, Err: lost})
		if !s.o.AutoReconnect || mqttx.Permanent(lost) {
			return
		}
		// 断线那一刻点的发布还排在队里：现在就告诉它没发出去，不留到重连后
		// 补发几分钟前的一条消息（review I5）。
		s.failPublishes()
		attempt = 1
		if !s.sleep(s.backoff(attempt)) {
			return
		}
	}
}

// DefaultBackoff 是第 attempt 次重连前等多久：1s、2s、4s、8s、16s，之后
// 每 30s 一次，不设次数上限——断网半小时，网回来了连接也该自己回来。broker
// 明确拒绝时不在这里限，而是根本不再重连（见 run）。
func DefaultBackoff(attempt int) time.Duration {
	if attempt >= 6 {
		return 30 * time.Second
	}
	return time.Second << (attempt - 1)
}

func (s *Session) backoff(attempt int) time.Duration {
	if s.o.Backoff != nil {
		return s.o.Backoff(attempt)
	}
	return DefaultBackoff(attempt)
}

// sleep waits d unless the session ends first (then false). 等的时候进来
// 的发布马上以「未连接」失败（订阅、退订留着，连上后照做）。
func (s *Session) sleep(d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	for {
		select {
		case <-t.C:
			return true
		case <-s.wake:
			s.failPublishes()
		case <-s.ctx.Done():
			return false
		}
	}
}

// failPublishes reports every queued publish as not sent; other commands
// stay queued.
func (s *Session) failPublishes() {
	var keep []command
	for _, c := range s.take() {
		if c.kind == cmdPublish {
			s.emit(Event{Kind: EvPubAck, Seq: c.seq, Err: errors.New(msgNotConnected())})
			continue
		}
		keep = append(keep, c)
	}
	if len(keep) > 0 {
		s.mu.Lock()
		s.cmds = append(keep, s.cmds...)
		s.mu.Unlock()
	}
}

// opResult is what an operation's goroutine hands back.
type opResult struct{ ev Event }

// serve runs one connection until it is lost (returns why) or the session
// ends (returns nil, after closing the connection).
func (s *Session) serve(c mqttx.Client) error {
	// seen 是这条连接已经计过的 Dropped。每次重连都是新的 Client、从 0 数起，
	// 所以它只属于这一次 serve（review I2）。
	var seen uint64
	opCtx, opCancel := context.WithCancel(s.ctx)
	defer opCancel()
	// 操作一个接一个发出：broker 收到的顺序就是点的顺序（连点两次发布、
	// 退订后马上再订，顺序乱了结果就错，review I1）。等 ACK 在子 goroutine
	// 里，主循环照样收消息、看断线；排在后面的等前一个有了结果再发。
	results := make(chan opResult)
	var queue []command
	busy := false
	launch := func(c0 command) {
		busy = true
		go func() {
			ctx, cancel := context.WithTimeout(opCtx, OpTimeout)
			defer cancel()
			results <- opResult{s.do(ctx, c, c0)}
		}()
	}
	start := func(c0 command) {
		if busy {
			queue = append(queue, c0)
			return
		}
		launch(c0)
	}
	for _, sub := range s.subs {
		start(command{kind: cmdSubscribe, topic: sub.Topic, qos: sub.QoS})
	}
	// 连上之前排进来的命令（重连等待时留下的订阅、退订）也要照做。
	select {
	case s.wake <- struct{}{}:
	default:
	}
	// finish waits for the operation in flight, which returns promptly once
	// opCtx is canceled, and reports it and the ones still queued with why
	// as the error.
	finish := func(why error) {
		opCancel()
		var evs []Event
		if busy {
			evs = append(evs, (<-results).ev)
			busy = false
		}
		for _, c0 := range queue {
			evs = append(evs, s.unsent(c0))
		}
		queue = nil
		for _, ev := range evs {
			ev.Err, ev.Granted = why, 0
			s.emit(ev)
		}
	}
	for {
		s.noteDropped(c, &seen)
		select {
		case <-s.wake:
			for _, c0 := range s.take() {
				switch c0.kind {
				case cmdSubscribe:
					s.subs = append(removeSub(s.subs, c0.topic), Sub{Topic: c0.topic, QoS: c0.qos})
				case cmdUnsubscribe:
					s.subs = removeSub(s.subs, c0.topic)
				}
				start(c0)
			}
		case m := <-c.Incoming():
			s.received(m)
		case r := <-results:
			busy = false
			s.emit(r.ev)
			if len(queue) > 0 {
				next := queue[0]
				queue = queue[1:]
				launch(next)
			}
		case <-c.Done():
			finish(c.Err())
			return c.Err()
		case <-s.ctx.Done():
			// 先取消在途操作，再正常下线：不为等一个 ACK 拖住关闭。
			finish(errors.New(msgDisconnected()))
			c.Close()
			return nil
		}
	}
}

// unsent is the result of c0 that never went out.
func (s *Session) unsent(c0 command) Event {
	switch c0.kind {
	case cmdSubscribe:
		return Event{S: s, Kind: EvSubAck, Topic: c0.topic}
	case cmdUnsubscribe:
		return Event{S: s, Kind: EvUnsubAck, Topic: c0.topic}
	default:
		return Event{S: s, Kind: EvPubAck, Seq: c0.seq}
	}
}

// do runs one operation on c and says how it went.
func (s *Session) do(ctx context.Context, c mqttx.Client, c0 command) Event {
	switch c0.kind {
	case cmdSubscribe:
		g, err := c.Subscribe(ctx, c0.topic, c0.qos)
		return Event{S: s, Kind: EvSubAck, Topic: c0.topic, Granted: g, Err: err}
	case cmdUnsubscribe:
		return Event{S: s, Kind: EvUnsubAck, Topic: c0.topic, Err: c.Unsubscribe(ctx, c0.topic)}
	default:
		return Event{S: s, Kind: EvPubAck, Seq: c0.seq, Err: c.Publish(ctx, c0.msg)}
	}
}

// noteDropped carries the client's own overflow into the session's count.
func (s *Session) noteDropped(c mqttx.Client, seen *uint64) {
	if d := c.Dropped(); d > *seen {
		s.overflow += d - *seen
		*seen = d
	}
}

func removeSub(subs []Sub, topic string) []Sub {
	out := subs[:0:0]
	for _, x := range subs {
		if x.Topic != topic {
			out = append(out, x)
		}
	}
	return out
}

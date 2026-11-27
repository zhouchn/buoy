package session

import (
	"context"
	"sync"
	"time"
)

// eventBuffer 是 Pool 事件通道的缓冲。界面每帧都会取空它，正常远不会满。
const eventBuffer = 1024

// Pool 持有全部会话：一个父 ctx、一个 WaitGroup、一个共用的事件通道。
// 关掉 Pool（Shutdown）就关掉了它的每一条会话。
type Pool struct {
	ctx    context.Context
	cancel context.CancelFunc
	events chan Event
	notify func()
	wg     sync.WaitGroup
	// shut 在 Shutdown 时关闭：之后发事件不再阻塞，读不读随调用方。
	shut chan struct{}

	mu       sync.Mutex
	closed   bool
	sessions map[*Session]struct{}
}

// NewPool 是一个空的 Pool。notify（可为 nil）在每发出一个事件后调用，可能
// 来自任意 goroutine：desktop 传窗口的 Invalidate。
func NewPool(notify func()) *Pool {
	ctx, cancel := context.WithCancel(context.Background())
	return &Pool{ctx: ctx, cancel: cancel, events: make(chan Event, eventBuffer),
		notify: notify, shut: make(chan struct{}), sessions: map[*Session]struct{}{}}
}

// Events 是全部会话的事件。每个 Event 带它的 *Session，调用方按指针认。
func (p *Pool) Events() <-chan Event { return p.events }

// Start 开一条会话并开始连接，立即返回。Shutdown 之后 Start 的会话直接退出
// （只发 EvExited）。
func (p *Pool) Start(o Options) *Session {
	ctx, cancel := context.WithCancel(p.ctx)
	s := &Session{pool: p, o: o, ctx: ctx, cancel: cancel, wake: make(chan struct{}, 1)}
	p.mu.Lock()
	closed := p.closed
	if !closed {
		p.sessions[s] = struct{}{}
		p.wg.Add(1)
	}
	p.mu.Unlock()
	if closed {
		cancel()
		s.emit(Event{Kind: EvExited})
		return s
	}
	go s.run()
	return s
}

func (p *Pool) forget(s *Session) {
	p.mu.Lock()
	delete(p.sessions, s)
	p.mu.Unlock()
}

// Shutdown 断开全部会话（已连上的正常下线），最多等 timeout。全部退出返回
// true；超时返回 false，剩下的会话随进程退出由系统回收。
func (p *Pool) Shutdown(timeout time.Duration) bool {
	p.mu.Lock()
	first := !p.closed
	p.closed = true
	p.mu.Unlock()
	p.cancel()
	if first {
		// 退出中的会话还要送最后几件事（发布失败、EvExited）；调用方此时多半
		// 已不读事件，不能让它们堵在满通道上拖住退出。
		close(p.shut)
	}
	done := make(chan struct{})
	go func() {
		p.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(timeout):
	}
	select {
	case <-done:
		return true
	default:
		return false
	}
}

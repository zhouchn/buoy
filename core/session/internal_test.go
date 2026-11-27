package session

import (
	"context"
	"testing"
	"time"

	"github.com/morn/buoy/core/message"
	"github.com/morn/buoy/core/mqttx"
)

// fakeClient is a connection whose overflow and end a test controls.
type fakeClient struct {
	inc     chan *message.Message
	done    chan struct{}
	dropped uint64
}

func newFake(dropped uint64) *fakeClient {
	return &fakeClient{inc: make(chan *message.Message), done: make(chan struct{}), dropped: dropped}
}

func (f *fakeClient) Subscribe(context.Context, string, byte) (byte, error) { return 0, nil }
func (f *fakeClient) Unsubscribe(context.Context, string) error             { return nil }
func (f *fakeClient) Publish(context.Context, mqttx.PublishMsg) error       { return nil }
func (f *fakeClient) Incoming() <-chan *message.Message                     { return f.inc }
func (f *fakeClient) Dropped() uint64                                       { return f.dropped }
func (f *fakeClient) Done() <-chan struct{}                                 { return f.done }
func (f *fakeClient) Err() error                                            { return context.Canceled }
func (f *fakeClient) Close() error                                          { return nil }

// 每次重连都是一个新的 Client，Dropped 从 0 起：新连接上的溢出不能因为
// 旧连接累计得多就被吞掉（review I2）。
func TestDroppedCountsAcrossReconnects(t *testing.T) {
	p := NewPool(nil)
	defer p.Shutdown(time.Second)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s := &Session{pool: p, ctx: ctx, cancel: cancel, wake: make(chan struct{}, 1)}
	for _, d := range []uint64{10, 3} {
		c := newFake(d)
		close(c.done)
		s.serve(c)
	}
	if s.overflow != 13 {
		t.Errorf("两次连接各溢出 10 和 3，记了 %d", s.overflow)
	}
}

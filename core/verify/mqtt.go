package verify

import (
	"bytes"
	"context"
	"fmt"
	"time"

	"github.com/morn/buoy/core/assert"
	"github.com/morn/buoy/core/codec"
	"github.com/morn/buoy/core/message"
	"github.com/morn/buoy/core/topic"
)

func init() {
	Register(&MQTT{})
}

// MQTT claims a response message from an mqttx.Client's incoming stream.
type MQTT struct{}

// Name returns "mqtt".
func (m *MQTT) Name() string { return "mqtt" }

// Verify reads from Client.Incoming() until a message is claimed or the timeout
// expires. In correlation mode it matches on CorrelationData; in subscribe mode
// it decodes the payload and runs Wait.Match assertions — all must pass.
//
// Messages that don't match are silently discarded and the loop continues.
// Decode failures are treated as "not claimable" — the message is skipped.
//
// When ExpectNone is set, Verify waits the full timeout. If a claimable message
// arrives, it is returned (Message != nil) so the upper layer can judge failure.
// If nothing arrives, Message is nil and TimedOut is false.
func (m *MQTT) Verify(ctx context.Context, r Request) (Outcome, error) {
	// 编解码插槽必须两侧都接上：只接请求侧的话，注册一个 protobuf 编解码器
	// 能编请求、却永远解不了响应。没给 Decoder 时按 Wait.Codec（空值即
	// json），先取一次，配错了马上报。
	decoder := r.Decoder
	if decoder == nil {
		c, err := codec.Get(r.Wait.Codec)
		if err != nil {
			return Outcome{}, fmt.Errorf("%s: %w", msgCodecNotFound(r.Wait.Codec), err)
		}
		decoder = func(string) (codec.Codec, error) { return c, nil }
	}

	start := time.Now()
	timer := time.NewTimer(r.Timeout)
	defer timer.Stop()

	incoming := r.Client.Incoming()

	// For ExpectNone we collect the first claimable message but keep
	// waiting until timeout. We don't need more than one.
	var claimed *message.Message
	var skipped int

	for {
		select {
		case <-ctx.Done():
			return Outcome{
				TimedOut:           true,
				Elapsed:            time.Since(start),
				SkippedUndecodable: skipped,
			}, nil

		case <-timer.C:
			elapsed := time.Since(start)
			if r.Wait.ExpectNone {
				return Outcome{
					Message:            claimed,
					Elapsed:            elapsed,
					SkippedUndecodable: skipped,
				}, nil
			}
			return Outcome{
				TimedOut:           true,
				Elapsed:            elapsed,
				SkippedUndecodable: skipped,
			}, nil

		case msg, ok := <-incoming:
			if !ok {
				// Channel closed unexpectedly — treat as timeout.
				return Outcome{
					TimedOut:           true,
					Elapsed:            time.Since(start),
					SkippedUndecodable: skipped,
				}, nil
			}

			// Decode the payload into Body. mqttx delivers Raw only.
			c, err := decoder(msg.Topic)
			if err == nil {
				err = decodeBody(msg, c)
			}
			if err != nil {
				// Decode failure → skip this message, continue waiting.
				// This is intentional: a malformed payload from another
				// test case sharing the same topic tree must not crash
				// this step. The message simply cannot be claimed.
				skipped++
				continue
			}

			if !matches(r, msg) {
				continue
			}

			// Message claimed.
			if r.Wait.ExpectNone {
				if claimed == nil {
					claimed = msg
				}
				continue
			}

			return Outcome{
				Message:            msg,
				Elapsed:            time.Since(start),
				SkippedUndecodable: skipped,
			}, nil
		}
	}
}

// decodeBody decodes msg.Raw into msg.Body using the given codec.
func decodeBody(msg *message.Message, c codec.Codec) error {
	if len(msg.Raw) == 0 {
		return nil
	}
	body, err := c.Decode(msg.Raw)
	if err != nil {
		return err
	}
	msg.Body = body
	return nil
}

// matches checks if msg satisfies the request's claim criteria.
func matches(r Request, msg *message.Message) bool {
	switch r.Wait.Mode {
	case "correlation":
		return bytes.Equal(msg.CorrelationData, r.Correlation)
	case "subscribe":
		// 先比 topic，再跑 match 断言。引擎在连接时就把本用例所有步骤的
		// wait topic 都订阅到同一条连接上，所有消息汇入同一个通道；不比
		// topic 的话，一个没有 match 条件的步骤会认领任意一个 topic 上的
		// 第一条消息——步骤之间互相串台，而且报告会把失败归到错的 topic 上。
		if !topic.Match(r.Wait.Topic, msg.Topic) {
			return false
		}
		return matchAllAssertions(r, msg)
	default:
		return false
	}
}

// matchAllAssertions runs all Wait.Match assertions; all must pass.
func matchAllAssertions(r Request, msg *message.Message) bool {
	for _, a := range r.Wait.Match {
		result, err := assert.Evaluate(a, msg, r.Scope)
		if err != nil {
			return false
		}
		if !result.Passed {
			return false
		}
	}
	return true
}

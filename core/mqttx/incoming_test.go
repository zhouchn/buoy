package mqttx

import (
	"fmt"
	"io"
	"log"
	"os"
	"testing"

	"github.com/morn/buoy/core/message"
)

func TestDropOldestWhenIncomingFull(t *testing.T) {
	// 静默 drop-oldest 告警日志
	log.SetOutput(io.Discard)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })

	inc := newIncoming()

	// 同步推入 257 条，前 256 条填满通道，第 257 条触发 drop-oldest
	const total = incomingCap + 1
	for i := 0; i < total; i++ {
		inc.push(&message.Message{
			Topic: "test",
			Raw:   []byte(fmt.Sprintf("msg-%03d", i)),
		})
	}

	// 从通道读取所有消息
	var received []string
	for {
		select {
		case msg := <-inc.C():
			received = append(received, string(msg.Raw))
		default:
			goto done
		}
	}
done:

	if len(received) != incomingCap {
		t.Fatalf("期望 %d 条消息，实际 %d 条", incomingCap, len(received))
	}

	// msg-000（最旧）应被丢弃
	for _, m := range received {
		if m == "msg-000" {
			t.Error("msg-000 应已被丢弃，但仍在通道中")
			break
		}
	}

	// msg-256（最新）应在通道中
	last := received[len(received)-1]
	if last != fmt.Sprintf("msg-%03d", total-1) {
		t.Errorf("最新消息应为 msg-%03d，实际: %s", total-1, last)
	}
}

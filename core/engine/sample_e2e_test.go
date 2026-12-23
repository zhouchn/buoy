package engine

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/mqttx"
	"github.com/morn/buoy/core/mqttx/testbroker"
	"github.com/morn/buoy/core/suite"

	// Force registration of codecs and verifiers.
	_ "github.com/morn/buoy/core/codec"
	_ "github.com/morn/buoy/core/verify"
)

// ---------------------------------------------------------------------------
// Gap 1 + Gap 2: 把随产品一起发出去的那两份样例跑起来
//
// sample.yaml 以前只被解析和渲染，从没被执行过——C2（步骤之间按 topic 串台）
// 正是在它身上最明显，却活过了整个测试套件。而且它和 environments.yaml 互相矛盾：
// 样例第二步是 correlation 模式，配置里 tgt-a 却是 3.1.1，协议预检会把整条
// 用例挡掉。两份出厂文件互相打架，没有任何测试会发现。
// ---------------------------------------------------------------------------

// startSampleResponder 扮演 sample.yaml 对面的设备/云端：
//
//	cmd/<sn>/report → 在 data/<sn>/status 上原样回一条
//	cmd/<sn>/query  → 在 ResponseTopic 上带着 correlation-data 回 {"status":"online"}
//	cmd/<sn>/noop   → 在 data/<sn>/status 上发一条心跳，error/ 上什么也不发
//
// 最后这条是整个测试的重点：第三步是 subscribe + expectNone 且没有任何
// match 条件，但它等的是 error/<sn>/#。连接时三个 topic 都已经订上同一条
// 连接，一个 topic 盲的验证器会把这条心跳当成「异常消息」认领下来，
// 报出一个归到 error/ 名下的失败。
func startSampleResponder(t *testing.T, host string, port int) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)

	c, err := mqttx.Dial(ctx, mqttx.Options{ConnectParams: config.ConnectParams{Host: host, Port: port, Protocol: "5", ClientID: mqttx.NewClientID("sample-responder")}})
	if err != nil {
		t.Fatalf("样例应答端拨号失败: %v", err)
	}
	t.Cleanup(func() { c.Close() })

	if _, err := c.Subscribe(ctx, "cmd/+/+", 0); err != nil {
		t.Fatalf("样例应答端订阅失败: %v", err)
	}

	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case msg, ok := <-c.Incoming():
				if !ok {
					return
				}
				parts := strings.Split(msg.Topic, "/")
				if len(parts) != 3 {
					continue
				}
				sn, action := parts[1], parts[2]
				switch action {
				case "report":
					_ = c.Publish(ctx, mqttx.PublishMsg{
						Topic:   "data/" + sn + "/status",
						Payload: msg.Raw,
					})
				case "noop":
					// 与本步骤无关、但走同一条连接的正常流量。
					hb, _ := json.Marshal(map[string]any{"action": "heartbeat"})
					_ = c.Publish(ctx, mqttx.PublishMsg{
						Topic:   "data/" + sn + "/status",
						Payload: hb,
					})
				case "query":
					respTopic := ""
					if msg.Properties != nil {
						respTopic = msg.Properties["ResponseTopic"]
					}
					if respTopic == "" {
						continue
					}
					body, _ := json.Marshal(map[string]any{"status": "online"})
					_ = c.Publish(ctx, mqttx.PublishMsg{
						Topic:           respTopic,
						Payload:         body,
						CorrelationData: msg.CorrelationData,
					})
				}
			}
		}
	}()
}

func TestSampleSuiteRunsEndToEnd(t *testing.T) {
	host, port := testbroker.Start(t)
	startSampleResponder(t, host, port)

	s, err := suite.Load("../suite/testdata/sample.yaml")
	if err != nil {
		t.Fatalf("装载样例用例文件失败: %v", err)
	}
	cfg, err := config.LoadDir("../config/testdata/ws")
	if err != nil {
		t.Fatalf("装载样例配置失败: %v", err)
	}
	if len(s.Cases) == 0 || len(cfg.Environments) == 0 {
		t.Fatal("样例文件是空的")
	}

	// Gap 2: 两份出厂文件必须彼此自洽——每一格都跑得了每一条用例。
	for _, c := range s.Cases {
		for _, tgt := range cfg.Environments {
			for _, id := range tgt.Clients {
				cl, _ := cfg.Client(id)
				if err := ProtocolPrecheck(c, tgt, cl.Protocol); err != nil {
					t.Fatalf("样例用例与样例配置互相矛盾: %v", err)
				}
			}
		}
	}

	// 把 broker 指向进程内的那个，其余照配置原样用。
	tgt := cfg.Environments[0]
	cfg.Endpoints[0].Host, cfg.Endpoints[0].Port = host, port
	cfg.Clients[0].Username = "" // 样例客户端的账号是占位的，进程内 broker 不认证

	runner := &Runner{Cfg: cfg}
	result := runCell(runner, context.Background(), tgt, s.Cases[0], map[string]string{"sn": "SN123"})

	if result.Status != Pass {
		t.Fatalf("样例用例应当整条通过，实际 %s（连接错误: %q）", result.Status, result.Connection.Error)
	}
	if len(result.Steps) != 3 {
		t.Fatalf("期望 3 个步骤，实际 %d", len(result.Steps))
	}
	for i, sr := range result.Steps {
		if sr.Status != Pass {
			t.Errorf("步骤 %d (%s): %s — %s", i+1, sr.Name, sr.Status, sr.Error)
		}
	}

	// 每个步骤必须认领自己 topic 上的消息（C2）。
	if got := result.Steps[0].Received; got == nil || got.Topic != "data/SN123/status" {
		t.Errorf("步骤 1 认领的消息: %+v，期望 data/SN123/status", got)
	}
	if got := result.Steps[1].Received; got == nil || got.Topic != "reply/SN123/query" {
		t.Errorf("步骤 2 认领的消息: %+v，期望 reply/SN123/query", got)
	}
	if got := result.Steps[2].Received; got != nil {
		t.Errorf("步骤 3 期望一条消息也不收，实际收到了 topic %q", got.Topic)
	}
}

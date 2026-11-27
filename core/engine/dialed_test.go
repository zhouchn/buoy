package engine

import (
	"context"
	"testing"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/creds"
	"github.com/morn/buoy/core/mqttx/testbroker"
	"github.com/morn/buoy/core/suite"
)

// ---------------------------------------------------------------------------
// ConnResult.Dialed：「这一格真的发起过拨号尝试吗」
//
// 这个事实此前只存在于事件的有无里（引擎只在真拨过号时才发 Connected），
// 于是任何不走实时事件流的消费方——从磁盘重建的历史报告首当其冲——都分辨不出
// 「拨号失败」和「从未拨号」：两者的 Connected 都是 false。泳道必须分得出，
// 一个花了 300ms 连不上的环境和一个根本没拨号的环境画出来的形状不一样。
//
// Dialed 与 Connected 是两件事：
//   - 拨号失败                      → Dialed==true,  Connected==false
//   - 受保护未解锁 / 拨号前就失败    → Dialed==false, Connected==false
// ---------------------------------------------------------------------------

// TestDialFailureIsDialedButNotConnected：连不上的 broker 确实拨过号。
// 它有真实的连接耗时，泳道要按这段耗时画，而不是按整条轴铺满。
func TestDialFailureIsDialedButNotConnected(t *testing.T) {
	cfg := &config.Config{
		DefaultTimeoutMS: 500,
		ConnectTimeoutMS: 500,
		ClientIDPrefix:   "buoy-test",
	}
	target := config.Environment{
		ID:      "tgt-dead",
		Connect: config.ConnectParams{Host: "127.0.0.1", Port: deadPort(t), Protocol: "5"},
	}
	tc := suite.Case{ID: "c1", Steps: []suite.Step{{
		Name: "s1", Wait: suite.Wait{Mode: "subscribe", Topic: "x"},
	}}}

	runner := &Runner{Cfg: cfg, Creds: noopCreds{}}
	result := runner.RunCase(context.Background(), target, tc, nil)

	conn := result.Connection
	if !conn.Dialed {
		t.Errorf("拨号失败的 ConnResult.Dialed = false，期望 true（确实拨过号）: %+v", conn)
	}
	if conn.Connected {
		t.Errorf("连不上的环境 Connected = true: %+v", conn)
	}
	if conn.Elapsed <= 0 {
		t.Errorf("拨号失败的 Elapsed = %v，期望非零（这段耗时真的花掉了）", conn.Elapsed)
	}
	if conn.Status != Error {
		t.Errorf("拨号失败的 Status = %s，期望 %s", conn.Status, Error)
	}
}

// TestBlockedTargetIsNotDialed：受保护未解锁的环境在拨号之前就短路了。
// 这一格没有发生任何网络 I/O，Dialed 必须是 false——哪怕 broker 就在那里听着。
func TestBlockedTargetIsNotDialed(t *testing.T) {
	h, p := testbroker.Start(t)
	cfg := &config.Config{
		Environments:     []config.Environment{makeTarget("tgt-protected", h, p, true)},
		DefaultTimeoutMS: 1000,
		ClientIDPrefix:   "buoy-test",
	}
	tc := suite.Case{ID: "c1", Steps: []suite.Step{{
		Name: "s1", Wait: suite.Wait{Mode: "subscribe", Topic: "x"},
	}}}

	runner := &Runner{Cfg: cfg, Creds: creds.Chain{}}
	rep := runner.Run(context.Background(), &suite.Suite{Cases: []suite.Case{tc}}, RunOptions{})

	if len(rep.Cases) != 1 {
		t.Fatalf("前置条件不成立，期望 1 条结果: %+v", rep.Cases)
	}
	cr := rep.Cases[0]
	if cr.Status != Blocked {
		t.Fatalf("前置条件不成立，期望 %s，实际 %s（%q）", Blocked, cr.Status, cr.Note)
	}
	if cr.Connection.Dialed {
		t.Errorf("受保护未解锁的格子 Dialed = true，但它根本没拨号: %+v", cr.Connection)
	}
}

// TestPreDialFailureIsNotDialed：拨号之前就失败的两条路径。
//
// 两条都用一个真的在听的 broker：如果实现把拨号放到了这些检查之前，Dialed
// 会变成 true，这个测试就会抓住它。
func TestPreDialFailureIsNotDialed(t *testing.T) {
	h, p := testbroker.Start(t)

	t.Run("缺必填参数", func(t *testing.T) {
		cfg := &config.Config{DefaultTimeoutMS: 1000, ClientIDPrefix: "buoy-test"}
		target := config.Environment{
			ID:      "tgt-a",
			Connect: config.ConnectParams{Host: h, Port: p, Protocol: "5"},
		}
		tc := suite.Case{
			ID:     "c1",
			Inputs: []suite.Input{{Name: "sn", Label: "设备号", Required: true}},
			Steps: []suite.Step{{
				Name: "s1", Wait: suite.Wait{Mode: "subscribe", Topic: "x"},
			}},
		}

		runner := &Runner{Cfg: cfg, Creds: noopCreds{}}
		result := runner.RunCase(context.Background(), target, tc, nil)

		if result.Status != Blocked {
			t.Fatalf("前置条件不成立，期望 %s，实际 %s", Blocked, result.Status)
		}
		if result.Connection.Dialed {
			t.Errorf("缺必填参数的格子 Dialed = true，但它在拨号之前就停了: %+v", result.Connection)
		}
	})

	t.Run("协议预检失败", func(t *testing.T) {
		cfg := &config.Config{DefaultTimeoutMS: 1000, ClientIDPrefix: "buoy-test"}
		target := config.Environment{
			ID:      "tgt-311",
			Connect: config.ConnectParams{Host: h, Port: p, Protocol: "3.1.1"},
		}
		tc := suite.Case{ID: "c1", Steps: []suite.Step{{
			Name: "s1", Wait: suite.Wait{Mode: "correlation", Topic: "x"},
		}}}

		runner := &Runner{Cfg: cfg, Creds: noopCreds{}}
		result := runner.RunCase(context.Background(), target, tc, nil)

		if result.Status != Error {
			t.Fatalf("前置条件不成立，期望 %s，实际 %s", Error, result.Status)
		}
		if result.Connection.Dialed {
			t.Errorf("协议预检失败的格子 Dialed = true，但它在拨号之前就停了: %+v", result.Connection)
		}
	})

	t.Run("凭证解析失败", func(t *testing.T) {
		cfg := &config.Config{DefaultTimeoutMS: 1000, ClientIDPrefix: "buoy-test"}
		target := config.Environment{
			ID: "tgt-cred",
			Connect: config.ConnectParams{
				Host: h, Port: p, Protocol: "5", CredentialRef: "没这个凭证",
			},
		}
		tc := suite.Case{ID: "c1", Steps: []suite.Step{{
			Name: "s1", Wait: suite.Wait{Mode: "subscribe", Topic: "x"},
		}}}

		runner := &Runner{Cfg: cfg, Creds: noopCreds{}}
		result := runner.RunCase(context.Background(), target, tc, nil)

		if result.Status != Error {
			t.Fatalf("前置条件不成立，期望 %s，实际 %s", Error, result.Status)
		}
		if result.Connection.Dialed {
			t.Errorf("凭证解析失败的格子 Dialed = true，但它在拨号之前就停了: %+v", result.Connection)
		}
	})
}

// TestConnectedEventCarriesDialed：事件流里的 ConnResult 和报告里的那个值
// 是同一个值，Dialed 也不例外。引擎只在真拨过号时才发 Connected，所以每一条
// Connected 事件带的 ConnResult 都必须是 Dialed==true——两者是同一个判断的
// 两种表达，分叉就意味着实时泳道和历史泳道会画出两种形状。
func TestConnectedEventCarriesDialed(t *testing.T) {
	cfg := &config.Config{
		Environments:     []config.Environment{makeTarget("tgt-dead", "127.0.0.1", 1, false)},
		DefaultTimeoutMS: 500,
		ConnectTimeoutMS: 500,
		ClientIDPrefix:   "buoy-test",
	}
	tc := suite.Case{ID: "c1", Steps: []suite.Step{{
		Name: "s1", Wait: suite.Wait{Mode: "subscribe", Topic: "x"},
	}}}

	var conns []ConnResult
	runner := &Runner{Cfg: cfg, Creds: creds.Chain{}}
	rep := runner.Run(context.Background(), &suite.Suite{Cases: []suite.Case{tc}},
		RunOptions{OnEvent: func(ev Event) {
			if ev.Kind == Connected && ev.Conn != nil {
				conns = append(conns, *ev.Conn)
			}
		}})

	if len(conns) != 1 {
		t.Fatalf("期望 1 条 Connected 事件，实际 %d 条", len(conns))
	}
	if !conns[0].Dialed {
		t.Errorf("Connected 事件带的 ConnResult.Dialed = false: %+v", conns[0])
	}
	if len(rep.Cases) != 1 || !rep.Cases[0].Connection.Dialed {
		t.Errorf("报告里的 Connection.Dialed 与事件不一致: %+v", rep.Cases)
	}
}

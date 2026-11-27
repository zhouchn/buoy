package main

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/morn/buoy/core/message"
	"github.com/morn/buoy/core/mqttx/testbroker"
	"github.com/morn/buoy/core/session"
)

// 一条连接发，另一条订阅着就在消息流里看到；发的那条显示「已确认」。
func TestRealPublishReachesAnotherConnection(t *testing.T) {
	a, tt := connectApp(t, "本地 broker")
	connectNow(t, a, tt)
	subscribeNow(t, a, tt, "d/#")
	backend := a.conn.cur()

	a.chooseConn("预发 欧洲")
	connectNow(t, a, tt)
	a.conn.cur().pubBody = `{"a": 1}`
	publishNow(t, a, tt, "d/1")
	if !tt.HasText(msgAcked()) {
		t.Errorf("QoS 1 发出去没显示已确认; texts %q", tt.Texts())
	}
	waitUntil(t, tt, func() bool { return hasTopic(backend, "d/1") })
	a.chooseConn("本地 broker")
	tt.Frame()
	if !tt.HasText(`{"a":1}`) {
		t.Errorf("收到的 JSON 没压成一行显示; texts %q", tt.Texts())
	}
}

// 点「连接」→ 立刻「取消」→ 立刻再「连接」：旧会话迟到的退出不能把新会话
// 改成已断开。
func TestStaleSessionEventsIgnored(t *testing.T) {
	a, tt := connectApp(t, "预发 欧洲")
	s := a.conn.cur()
	a.connectStart(s, time.Now())
	a.cancelConnect()
	a.connectStart(s, time.Now())
	waitUntil(t, tt, func() bool { return s.phase == connConnected })
	for i := 0; i < 20; i++ {
		tt.Frame()
		time.Sleep(5 * time.Millisecond)
	}
	if s.phase != connConnected {
		t.Errorf("旧会话的事件把状态改成了 %v", s.phase)
	}
	if s.live == nil {
		t.Error("旧会话的退出把新会话的句柄清掉了：之后断不开、发不出")
	}
}

// 订阅被 broker 拒：订阅行写原因。
func TestDeniedSubscriptionShowsReason(t *testing.T) {
	a, tt := connectApp(t, "预发 欧洲")
	host, port := testbroker.StartWithAuth(t, "dev", "pw", []string{"deny"})
	m := a.conn.cur()
	m.form.host, m.form.port = host, strconv.Itoa(port)
	m.pass, m.passKept = "pw", false
	connectNow(t, a, tt)
	if m.phase != connConnected {
		t.Fatalf("没连上: %s", m.failReason)
	}
	subscribeNow(t, a, tt, "deny")
	if !tt.HasText("broker 拒绝订阅") && !tt.HasText("无权限") && !tt.HasText("未授权") {
		t.Errorf("订阅被拒没写原因; texts %q", tt.Texts())
	}
}

// 只有旧凭据别名的连接不拨号，直接说为什么。
func TestCredentialRefRefusedBeforeDial(t *testing.T) {
	a, tt := connectApp(t, "预发 欧洲")
	m := a.conn.cur()
	m.form.cred = "legacy-alias"
	a.connectStart(m, time.Now())
	tt.Frame()
	if m.phase != connFailed || m.live != nil || !strings.Contains(m.failReason, "连接不用 credentialRef") {
		t.Errorf("phase %v live %v reason %q", m.phase, m.live != nil, m.failReason)
	}
}

// 超出保留条数的旧消息被丢掉时，顶栏说丢了几条。
func TestDroppedOlderShown(t *testing.T) {
	a, tt := connectApp(t, "预发 欧洲")
	connectNow(t, a, tt)
	m := a.conn.cur()
	m.stream = session.NewStream(3)
	for i := 0; i < 5; i++ {
		m.stream.Apply(session.Event{Kind: session.EvReceived, Msg: &message.Message{Topic: "x", At: time.Now()}})
	}
	tt.Frame()
	if !tt.HasText(msgDroppedOlder(2)) {
		t.Errorf("没说丢了几条; texts %q", tt.Texts())
	}
}

// 没有数据目录时没有连接：侧栏只有新建，不再摆演示用的种子连接。
func TestEmptyListWithoutDataDir(t *testing.T) {
	a := &app{section: "connect"}
	tt := ui.NewTester(a.view, 1100, 700)
	if len(a.conn.saved) != 0 || tt.HasText("本地 broker") || tt.HasText("预发 欧洲") {
		t.Errorf("没有数据目录却有连接; texts %q", tt.Texts())
	}
	if !tt.HasText("新建连接") {
		t.Errorf("没有新建入口; texts %q", tt.Texts())
	}
	a.conn.rt.pool.Shutdown(time.Second)
}

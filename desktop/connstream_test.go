package main

import (
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/morn/buoy/core/message"
	"github.com/morn/buoy/core/session"
)

func receiveN(s *connSession, tt *ui.Tester, n int) {
	for range n {
		s.stream.Apply(session.Event{Kind: session.EvReceived, Msg: &message.Message{
			Topic: fmt.Sprintf("m/%d", recordCount(s)), Raw: []byte("x"), At: time.Now()}})
		tt.Frame()
	}
	tt.Frame()
}

// 消息流停在最新一条；往上翻着看旧消息时不被新消息拽走。
func TestStreamFollowsNewestUntilScrolledUp(t *testing.T) {
	a, tt := connectApp(t, "本地 broker")
	connectNow(t, a, tt)
	s := a.conn.cur()
	receiveN(s, tt, 100)
	if !tt.HasText("m/99") || tt.HasText("m/0") {
		t.Fatalf("没跟到最新: %q", tt.Texts())
	}
	s.msgList.ScrollTo(20, ui.Start)
	tt.Frame()
	tt.Frame()
	if !tt.HasText("m/20") {
		t.Fatalf("前置条件：应翻到 m/20: %q", tt.Texts())
	}
	receiveN(s, tt, 10)
	if !tt.HasText("m/20") || tt.HasText("m/109") {
		t.Errorf("翻着旧消息却被拽走了: %q", tt.Texts())
	}
}

// 满了以后丢最旧的，正在看的那几条不跟着挪位。
func TestStreamKeepsPlaceWhenOldestDrop(t *testing.T) {
	a, tt := connectApp(t, "本地 broker")
	connectNow(t, a, tt)
	s := a.conn.cur()
	s.stream = session.NewStream(100)
	for i := range 100 {
		s.stream.Apply(session.Event{Kind: session.EvReceived, Msg: &message.Message{
			Topic: fmt.Sprintf("m/%d", i), Raw: []byte("x"), At: time.Now()}})
	}
	tt.Frame()
	s.msgList.ScrollTo(50, ui.Start)
	tt.Frame()
	tt.Frame()
	for range 20 {
		s.stream.Apply(session.Event{Kind: session.EvReceived, Msg: &message.Message{
			Topic: "new", Raw: []byte("x"), At: time.Now()}})
		tt.Frame()
	}
	tt.Frame()
	if !tt.HasText("m/50") {
		t.Errorf("正在看的消息挪走了: %q", tt.Texts())
	}
}

// 已保存的连接改过再连上：顶栏就能存，只换了引用的一下就存好，不断开。
func TestSaveChangesWhileConnected(t *testing.T) {
	a, tt := connectApp(t, "本地 broker")
	s := a.conn.cur()
	a.pickClient(s, "cl-scratch")
	connectNow(t, a, tt)
	live := s.live
	if s.phase != connConnected {
		t.Fatalf("没连上: %s", s.failReason)
	}
	if err := tt.Click("保存修改"); err != nil {
		t.Fatalf("连着时没有保存入口: %q", tt.Texts())
	}
	tt.Frame()
	got := a.conn.saved[0]
	if got.Client != "cl-scratch" || got.Name != "本地 broker" || got.ID != s.id || len(a.conn.saved) != 3 {
		t.Errorf("存下的不对: %+v", got)
	}
	if s.live != live || s.phase != connConnected || s.naming || tt.HasText("保存修改") {
		t.Errorf("phase=%v naming=%v err=%q 按钮还在=%v", s.phase, s.naming, s.namingErr, tt.HasText("保存修改"))
	}
}

// 改过客户端内容的要先问新条目叫什么；连接自己的名字不变，原客户端不动。
func TestSaveChangesWhileConnectedNamesNewParts(t *testing.T) {
	a := wbApp(t, wbCfg())
	s := a.conn.cur()
	tt := connectTyped(t, a, s)
	a.startNaming()
	s.namingDraft = "我的连接"
	a.commitNaming()
	a.disconnect()
	a.typeClient(s)
	typeUser(a, s, "later", "pw")
	connectNow(t, a, tt)
	clients := len(a.lib.Cfg.Clients)
	if err := tt.Click("保存修改"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText(msgWbNewClientName()) || tt.HasText("保存为") || len(a.lib.Cfg.Clients) != clients {
		t.Fatalf("应先问新客户端的名字: %q", tt.Texts())
	}
	if err := tt.Click("保存"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if s.namingErr != "" || len(a.lib.Cfg.Clients) != clients+1 || a.conn.saved[0].Client == "" || a.conn.saved[0].Name != "我的连接" {
		t.Errorf("err=%q saved=%+v", s.namingErr, a.conn.saved[0])
	}
	if s.phase != connConnected || tt.HasText("保存修改") {
		t.Errorf("phase=%v texts=%q", s.phase, tt.Texts())
	}
}

// 断开后改了表单并存好：消息流页不能再拿连着时的旧参数把它盖回去。
func TestNoSaveChangesForOutdatedLiveForm(t *testing.T) {
	a, tt := connectApp(t, "本地 broker")
	s := a.conn.cur()
	connectNow(t, a, tt)
	a.disconnect()
	a.editConn()
	a.pickClient(s, "cl-scratch")
	a.saveConn()
	a.backToStream()
	tt.Frame()
	if a.conn.saved[0].Client != "cl-scratch" || tt.HasText("保存修改") {
		t.Errorf("saved=%+v texts=%q", a.conn.saved[0], tt.Texts())
	}
}

// 断开后改了地址、没连过就回到消息流：存成环境的是连过的那个地址；没连过的
// 改动留在表单上。
func TestSaveAsEnvUsesWhatWasConnected(t *testing.T) {
	a := wbApp(t, wbCfg())
	s := a.conn.cur()
	tt := connectTyped(t, a, s)
	want, err := a.connEndpoint(s.liveForm)
	if err != nil {
		t.Fatal(err)
	}
	a.disconnect()
	a.editConn()
	typeAddr(a, s, "never-dialed.example", "1999")
	a.backToStream()
	tt.Frame()
	if err := tt.Click(msgSaveAsEnv()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if s.saveEnv.name != a.freeEnvName(a.connTitleOf(s.liveForm)) {
		t.Errorf("默认名应按连过的地址: %q", s.saveEnv.name)
	}
	if err := a.commitSaveAsEnv(s); err != nil {
		t.Fatal(err)
	}
	e := a.lib.Cfg.Environments[len(a.lib.Cfg.Environments)-1]
	ep, _ := a.lib.Cfg.Endpoint(e.Endpoint)
	if ep.Host != want.Host || ep.Port != want.Port {
		t.Errorf("存成了没连过的地址 %s:%d", ep.Host, ep.Port)
	}
	if a.epDraft(s.form).host != "never-dialed.example" || s.liveForm.Endpoint != e.Endpoint {
		t.Errorf("表单上的改动丢了或会话没改成引用: form=%+v live=%q", s.form.ep, s.liveForm.Endpoint)
	}
}

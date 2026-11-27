package main

import (
	"context"
	"strconv"
	"testing"
	"time"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/mqttx"
	"github.com/morn/buoy/core/mqttx/testbroker"
)

// watchedBroker is a broker whose clients a test can see, and a client on
// it subscribed to will/#: what arrives there is a will, i.e. a connection
// that went away without saying goodbye.
func watchedBroker(t *testing.T) (host string, port int, k *testbroker.Kicker, wills <-chan struct{}) {
	t.Helper()
	k = &testbroker.Kicker{}
	host, port, _ = testbroker.StartOn(t, testbroker.TCP, testbroker.Kickable(k))
	w, err := mqttx.Dial(context.Background(), mqttx.Options{ConnectParams: config.ConnectParams{
		Transport: config.TransportMQTT, Host: host, Port: port, Protocol: "5", ClientID: mqttx.NewClientID("watch")}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { w.Close() })
	if _, err := w.Subscribe(context.Background(), "will/#", 0); err != nil {
		t.Fatal(err)
	}
	ch := make(chan struct{}, 8)
	go func() {
		for range w.Incoming() {
			ch <- struct{}{}
		}
	}()
	return host, port, k, ch
}

// onBroker points connection s at host:port with a will and its own
// ClientID; it returns the ClientID.
func onBroker(s *connSession, host string, port int) string {
	s.form.host, s.form.port, s.form.transport = host, strconv.Itoa(port), transMQTT
	s.form.clientID = randomClientID()
	s.form.willTopic, s.form.willPayload = "will/"+s.form.clientID, "gone"
	return s.form.clientID
}

// goneGracefully waits until clientID has left the broker, and fails if it
// left a will behind.
func goneGracefully(t *testing.T, k *testbroker.Kicker, wills <-chan struct{}, clientID string) {
	t.Helper()
	for deadline := time.Now().Add(3 * time.Second); k.Connected(clientID); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("%s 3s 内没下线", clientID)
		}
	}
	select {
	case <-wills:
		t.Errorf("%s 不是正常下线：broker 发了遗嘱", clientID)
	case <-time.After(300 * time.Millisecond):
	}
}

func TestDeleteClosesTheSession(t *testing.T) {
	host, port, k, wills := watchedBroker(t)
	a, tt := connectApp(t, "")
	id := onBroker(a.conn.cur(), host, port)
	connectNow(t, a, tt)
	if !k.Connected(id) {
		t.Fatal("前置条件：没连上")
	}
	a.deleteConn(a.conn.cur().id) // 没保存的直接删
	tt.Frame()
	goneGracefully(t, k, wills, id)
}

func TestSwitchingDataDirClosesSavedKeepsDrafts(t *testing.T) {
	host, port, k, wills := watchedBroker(t)
	a, tt := connLibApp(t)
	saved := saveNew(t, a, tt, "保存的", func(cn *connParams) {
		cn.host, cn.port, cn.transport, cn.clientID = host, strconv.Itoa(port), transMQTT, randomClientID()
		cn.willTopic, cn.willPayload = "will/"+cn.clientID, "gone"
	})
	savedID := saved.form.clientID
	connectNow(t, a, tt)

	a.newConn()
	draft := a.conn.cur()
	draftID := onBroker(draft, host, port)
	connectNow(t, a, tt)
	subscribeNow(t, a, tt, "draft/#")

	a.lib = testLibrary(t) // 换一个数据目录
	tt.Frame()
	goneGracefully(t, k, wills, savedID)
	if !k.Connected(draftID) || draft.phase != connConnected {
		t.Fatalf("没保存的草稿跟着换目录被断开了: phase %v", draft.phase)
	}
	a.chooseConn(draft.id)
	publishNow(t, a, tt, "draft/1")
	waitUntil(t, tt, func() bool { return recordCount(draft) == 2 })
}

func TestReloadKeepsConnections(t *testing.T) {
	host, port, k, _ := watchedBroker(t)
	a, tt := connLibApp(t)
	t.Setenv("BUOY_DATA_DIR", a.lib.Dir) // 重新载入读的是同一个目录
	s := saveNew(t, a, tt, "保存的", func(cn *connParams) {
		cn.host, cn.port, cn.transport, cn.clientID = host, strconv.Itoa(port), transMQTT, randomClientID()
	})
	connectNow(t, a, tt)
	a.reload()
	tt.Frame()
	tt.Frame()
	if s.phase != connConnected || s.live == nil || !k.Connected(s.form.clientID) {
		t.Fatalf("重新载入断开了连接: phase %v", s.phase)
	}
	if a.conn.session(s.id) != s {
		t.Fatal("重新载入换掉了这条连接的会话")
	}
}

func TestShutdownClosesAll(t *testing.T) {
	host, port, k, wills := watchedBroker(t)
	a, tt := connectApp(t, "")
	one := onBroker(a.conn.cur(), host, port)
	connectNow(t, a, tt)
	a.newConn()
	two := onBroker(a.conn.cur(), host, port)
	connectNow(t, a, tt)
	if !a.conn.shutdown(2 * time.Second) {
		t.Fatal("shutdown 没等到全部退出")
	}
	goneGracefully(t, k, wills, one)
	goneGracefully(t, k, wills, two)
}

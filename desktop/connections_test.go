package main

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/creds"
	"github.com/morn/buoy/core/mqttx/testbroker"
	"github.com/morn/buoy/core/paramset"
	"github.com/morn/buoy/core/session"
)

// connLibApp is the 连接 page with a data directory open: saved connections
// live in its connections.yaml.
func connLibApp(t *testing.T) (*app, *ui.Tester) {
	t.Helper()
	a := &app{lib: testLibrary(t), section: "connect"}
	a.mock = newMockState()
	a.conn = testConnState(t)
	tt := ui.NewTester(a.view, 1100, 900)
	return a, tt
}

// saveNew fills a new connection's address and saves it under name.
func saveNew(t *testing.T, a *app, tt *ui.Tester, name string, mod func(*connParams)) *connSession {
	t.Helper()
	a.newConn()
	s := a.conn.cur()
	s.form.Name, s.form.host, s.form.port = name, "localhost", "8083"
	s.form.transport = transWS
	if mod != nil {
		mod(&s.form)
	}
	tt.Frame()
	a.saveConn()
	tt.Frame()
	if s.formErr != "" {
		t.Fatalf("保存失败: %s", s.formErr)
	}
	return s
}

func TestSavedConnectionPersists(t *testing.T) {
	a, tt := connLibApp(t)
	if n := len(a.conn.saved); n != 0 {
		t.Fatalf("有数据目录时不该再有演示连接，得到 %d 条", n)
	}
	saveNew(t, a, tt, "本机 ws", nil)
	conns, err := config.LoadConnections(a.lib.Dir)
	if err != nil || len(conns) != 1 || conns[0].Name != "本机 ws" || conns[0].Connect.Transport != config.TransportWS {
		t.Fatalf("connections.yaml = %+v, %v", conns, err)
	}

	b := &app{lib: a.lib, section: "connect"}
	b.mock = newMockState()
	b.conn = testConnState(t)
	tb := ui.NewTester(b.view, 1100, 900)
	if !tb.HasText("本机 ws") {
		t.Errorf("重开后侧栏应有它; texts %q", tb.Texts())
	}
}

func TestConnectionPasswordUsesConnKey(t *testing.T) {
	a, tt := connLibApp(t)
	withKeychain(a)
	s := saveNew(t, a, tt, "带密码", func(cn *connParams) { cn.username = "u" })
	s.pass = "pw1"
	a.saveConn()
	key := paramset.ConnPasswordKey(s.id)
	if got := storedPassword(t, a, key); got != "pw1" {
		t.Fatalf("%s = %q", key, got)
	}
	a.conn.remove(s.id)
	if got := storedPassword(t, a, key); got != "" {
		t.Errorf("删了连接，密码还在: %q", got)
	}
	if conns, _ := config.LoadConnections(a.lib.Dir); len(conns) != 0 {
		t.Errorf("删了连接，文件里还有 %+v", conns)
	}
}

func TestProtectedConnectionPasswordKeychainOnly(t *testing.T) {
	a, tt := connLibApp(t)
	kc := withKeychain(a)
	s := saveNew(t, a, tt, "生产", func(cn *connParams) { cn.username, cn.Protected = "u", true })
	s.pass = "prod-pw"
	a.saveConn()
	key := paramset.ConnPasswordKey(s.id)
	if _, ok := kc[key]; !ok || fileHas(t, a, "prod-pw") {
		t.Errorf("受保护连接的密码应只在钥匙串: keychain %v, 文件里有 = %v", kc, fileHas(t, a, "prod-pw"))
	}
}

func TestProtectedConnectionPublishNeedsUnlock(t *testing.T) {
	a, tt := connectApp(t, "预发 欧洲")
	a.conn.cur().form.Protected = true
	connectNow(t, a, tt)
	s := a.conn.cur()
	before := recordCount(s)
	a.publish(time.Now())
	if recordCount(s) != before {
		t.Fatal("没解锁就发出去了")
	}
	tt.Frame()
	if !tt.HasText(msgUnlockThisRun()) {
		t.Errorf("受保护连接应有「%s」; texts %q", msgUnlockThisRun(), tt.Texts())
	}
	s.unlocked = true
	a.publish(time.Now())
	if recordCount(s) == before {
		t.Error("解锁后应能发")
	}
}

func TestConnectionFromDeletedEnvShowsNoSource(t *testing.T) {
	a, tt := connLibApp(t)
	saveNew(t, a, tt, "来自已删环境", func(cn *connParams) { cn.FromEnv = "gone" })
	saveNew(t, a, tt, "来自 alpha", func(cn *connParams) { cn.FromEnv = "alpha" })
	tt.Frame()
	alpha, _ := a.lib.Cfg.Environment("alpha")
	if !tt.HasText(msgFromEnvLabel(alpha.DisplayName())) {
		t.Errorf("应显示来源环境; texts %q", tt.Texts())
	}
	a.chooseConn(a.conn.saved[0].ID)
	tt.Frame()
	for _, s := range tt.Texts() {
		if s == msgFromEnvLabel("gone") {
			t.Errorf("来源环境已删，不该显示 %q", s)
		}
	}
}

func TestConnectionFormHasNoEnhancedAuth(t *testing.T) {
	a, tt := connectApp(t, "预发 欧洲")
	a.conn.cur().groups.props = true
	tt.Frame()
	for _, gone := range []string{"认证方法", "认证数据"} {
		if tt.HasText(gone) {
			t.Errorf("增强认证已不做，不该有 %q", gone)
		}
	}
}

// 保存的连接要有自己的 ID：重开应用后新建的草稿不能撞上它（review #1）。
func TestSavedConnectionGetsItsOwnID(t *testing.T) {
	a, tt := connLibApp(t)
	withKeychain(a)
	s := saveNew(t, a, tt, "第一条", func(cn *connParams) { cn.username = "u" })
	s.pass = "pw1"
	a.saveConn()
	first := a.conn.saved[0].ID
	if !strings.HasPrefix(first, "c-") {
		t.Fatalf("保存的连接 ID = %q，应由 config.NewConnectionID 给", first)
	}

	b := &app{lib: a.lib, section: "connect", api: a.api}
	b.mock = newMockState()
	b.conn = testConnState(t)
	tb := ui.NewTester(b.view, 1100, 900)
	b.newConn()
	if b.conn.cur().id == first || b.conn.isSaved(b.conn.cur().id) {
		t.Fatalf("新草稿撞上了保存的连接 %q", first)
	}
	saveNew(t, b, tb, "第二条", nil)
	if n := len(b.conn.saved); n != 2 {
		t.Fatalf("应有两条保存的连接，得到 %d", n)
	}
	if got := storedPassword(t, b, paramset.ConnPasswordKey(first)); got != "pw1" {
		t.Errorf("第一条的密码被动了: %q", got)
	}
}

// 改名当场生效，也当场落盘（review #2）。
func TestRenameSavedConnectionPersists(t *testing.T) {
	a, tt := connLibApp(t)
	s := saveNew(t, a, tt, "旧名", nil)
	if err := a.conn.rename(s.id, "新名"); err != "" {
		t.Fatal(err)
	}
	conns, _ := config.LoadConnections(a.lib.Dir)
	if len(conns) != 1 || conns[0].Name != "新名" {
		t.Errorf("改名没写进文件: %+v", conns)
	}
}

// 连接页从 5 切到 3.1.1 保存：内存与文件一致，并说明清掉了几项（review #3）。
func TestConnectionSaveClearsV5AndSaysSo(t *testing.T) {
	a, tt := connLibApp(t)
	s := saveNew(t, a, tt, "v5", func(cn *connParams) { cn.expiry = "60" })
	s.form.protocol = mqttV311
	a.saveConn()
	tt.Frame()
	if s.form.expiry != "" || a.conn.saved[0].expiry != "" {
		t.Errorf("清掉的值还留在内存: form %q saved %q", s.form.expiry, a.conn.saved[0].expiry)
	}
	if !tt.HasText(msgClearedV5(1)) {
		t.Errorf("应说明清掉了 1 项; texts %q", tt.Texts())
	}
	s.form.protocol = mqttV5
	if s.form.expiry != "" {
		t.Error("切回 5，清掉的值又回来了")
	}
}

// 删除写不进文件时：连接和密码都留着，说的是「删除失败」而不是「读不出来」（review #6）。
func TestRemoveKeepsConnectionWhenFileCannotBeWritten(t *testing.T) {
	a, tt := connLibApp(t)
	withKeychain(a)
	s := saveNew(t, a, tt, "留着", func(cn *connParams) { cn.username = "u" })
	s.pass = "pw"
	a.saveConn()
	id := s.id
	if err := os.Chmod(a.lib.Dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(a.lib.Dir, 0o755) })
	a.conn.remove(id)
	if !a.conn.isSaved(id) {
		t.Error("文件没写成，连接却从列表里没了")
	}
	if storedPassword(t, a, paramset.ConnPasswordKey(id)) != "pw" {
		t.Error("文件没写成，密码却删了")
	}
	if a.conn.loadErr != "" || a.conn.saveErr == "" {
		t.Errorf("应报保存失败而不是读取失败: loadErr %q saveErr %q", a.conn.loadErr, a.conn.saveErr)
	}
}

// connections.yaml 读不出来时不让保存：存进内存的连接重启就没了（review #6）。
func TestUnreadableConnectionsFileBlocksSaving(t *testing.T) {
	lib := testLibrary(t)
	if err := os.WriteFile(filepath.Join(lib.Dir, config.ConnectionsFile), []byte("connections: [oops"), 0o644); err != nil {
		t.Fatal(err)
	}
	a := &app{lib: lib, section: "connect"}
	a.mock = newMockState()
	a.conn = testConnState(t)
	tt := ui.NewTester(a.view, 1100, 900)
	s := a.conn.cur()
	s.form.host, s.form.port = "h", "1883"
	a.saveConn()
	tt.Frame()
	if len(a.conn.saved) != 0 || s.formErr == "" {
		t.Errorf("读不出来时不该存: saved %d err %q", len(a.conn.saved), s.formErr)
	}
	a.conn.remove(s.id)
	if a.conn.loadErr == "" {
		t.Error("删一条草稿把「读不出来」的提示也删了")
	}
}

// countingPasswords counts reads: each one can run the keychain command.
type countingPasswords struct {
	gets int
	pw   map[string]string
}

func (c *countingPasswords) Get(k string) (string, error) {
	c.gets++
	if v, ok := c.pw[k]; ok {
		return v, nil
	}
	return "", creds.ErrMiss
}
func (c *countingPasswords) Set(k, v string, _ bool) error { c.pw[k] = v; return nil }
func (c *countingPasswords) Delete(k string) error         { delete(c.pw, k); return nil }

// 画一帧不该问一次钥匙串（review #7）。
func TestConnectionPageDoesNotReadPasswordsEveryFrame(t *testing.T) {
	a, tt := connLibApp(t)
	saveNew(t, a, tt, "无密码", nil)
	cp := &countingPasswords{pw: map[string]string{}}
	a.conn.store.pw = func() connPasswords { return cp }
	a.conn.forgetSecrets()
	for i := 0; i < 5; i++ {
		tt.Frame()
	}
	if cp.gets > 1 {
		t.Errorf("5 帧读了 %d 次密码", cp.gets)
	}
}

// connections.yaml 读不出来时不接 store；修好文件后重新载入要再读一次——
// 原先 loadedDir 记下了同一个目录，就再也不读了。
func TestConnStoreRetriesAfterReload(t *testing.T) {
	a, tt := connLibApp(t)
	path := filepath.Join(a.lib.Dir, config.ConnectionsFile)
	if err := os.WriteFile(path, []byte("connections: [\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	a.conn.loadedDir = "" // 让下一帧按坏文件读
	tt.Frame()
	if a.conn.loadErr == "" {
		t.Fatal("坏文件应有 loadErr")
	}
	ok := "connections:\n  - id: c1\n    name: 修好了\n    connect:\n      host: h\n      port: 1883\n      protocol: \"5\"\n"
	if err := os.WriteFile(path, []byte(ok), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("BUOY_DATA_DIR", a.lib.Dir)
	a.reload()
	tt.Frame()
	if a.conn.loadErr != "" || len(a.conn.saved) != 1 {
		t.Errorf("重新载入后应读到连接: err %q saved %d", a.conn.loadErr, len(a.conn.saved))
	}
}

// 换数据目录时，没保存的草稿会话跟着窗口走，不悄悄丢掉；上一个目录保存的
// 连接不跟过来。
func TestSwitchDirKeepsDrafts(t *testing.T) {
	a, tt := connLibApp(t)
	saveNew(t, a, tt, "A 的连接", nil)
	a.newConn()
	draft := a.conn.cur()
	draft.form.host = "half-typed.local"
	id := draft.id
	tt.Frame()

	a.lib = testLibrary(t) // 另一个目录
	tt.Frame()
	m := &a.conn
	if s := m.session(id); s == nil || s.form.host != "half-typed.local" {
		t.Fatalf("草稿丢了: %+v", s)
	}
	for _, c := range m.saved {
		if c.Name == "A 的连接" {
			t.Error("上一个目录保存的连接跟过来了")
		}
	}
}

// savedOnBroker saves a new connection to an in-process broker, connects
// it and returns its session.
func savedOnBroker(t *testing.T, a *app, tt *ui.Tester) *connSession {
	t.Helper()
	host, port := testbroker.Start(t)
	s := saveNew(t, a, tt, "订阅存档", func(cn *connParams) {
		cn.transport, cn.host, cn.port = transMQTT, host, strconv.Itoa(port)
	})
	connectNow(t, a, tt)
	return s
}

func fileSubs(t *testing.T, a *app) []config.Subscription {
	t.Helper()
	conns, err := config.LoadConnections(a.lib.Dir)
	if err != nil || len(conns) != 1 {
		t.Fatalf("connections.yaml = %+v, %v", conns, err)
	}
	return conns[0].Subscriptions
}

// 订阅随连接保存：订、暂停当场落盘；暂停的真的向 broker 退订了，行和条数
// 还在；重开应用后订阅表回来，连上时只订没暂停的。
func TestSubscriptionsSaveWithConnection(t *testing.T) {
	a, tt := connLibApp(t)
	s := savedOnBroker(t, a, tt)
	subscribeNow(t, a, tt, "a/#")
	subscribeNow(t, a, tt, "b/#")
	if got := fileSubs(t, a); len(got) != 2 || got[0].Topic != "a/#" || got[1].Paused {
		t.Fatalf("订阅没落盘: %+v", got)
	}

	a.toggleSub("b/#")
	tt.Frame()
	if got := fileSubs(t, a); !got[1].Paused || got[0].Paused {
		t.Fatalf("暂停没落盘: %+v", got)
	}
	if st := s.stream.Subs()[1].State; st != session.SubPaused {
		t.Fatalf("暂停后状态 %v", st)
	}
	if !tt.HasText(msgSubPaused()) {
		t.Errorf("暂停的行应写「已暂停」; texts %q", tt.Texts())
	}
	before := recordCount(s)
	publishNow(t, a, tt, "b/x")
	time.Sleep(200 * time.Millisecond)
	tt.Frame()
	if n := recordCount(s) - before; n != 1 {
		t.Errorf("暂停的订阅还在收：多了 %d 条（只该有发出的那条）", n)
	}

	b := &app{lib: a.lib, section: "connect"}
	b.mock = newMockState()
	b.conn = testConnState(t)
	ui.NewTester(b.view, 1100, 900)
	s2 := b.conn.session(s.id)
	if len(s2.wantSubs) != 2 || !s2.wantSubs[1].Paused {
		t.Fatalf("重开后订阅表 = %+v", s2.wantSubs)
	}
	s2.liveForm = s2.form // 按「连接」时才定下来的那份
	o, err := b.conn.sessionOptions(s2)
	if err != nil || len(o.Subs) != 1 || o.Subs[0].Topic != "a/#" {
		t.Errorf("连上时应只订没暂停的: %+v %v", o.Subs, err)
	}
}

// 断开后铃铛和 × 还在：订阅表断开时也能整理，改动照样落盘。
func TestSubscriptionsEditableWhileDisconnected(t *testing.T) {
	a, tt := connLibApp(t)
	s := savedOnBroker(t, a, tt)
	subscribeNow(t, a, tt, "a/#")
	subscribeNow(t, a, tt, "b/#")
	a.disconnect()
	waitUntil(t, tt, func() bool { return s.phase != connConnected })
	if err := tt.Click(msgSubOnHint()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := fileSubs(t, a); !got[0].Paused {
		t.Errorf("断开时暂停没落盘: %+v", got)
	}
	if err := tt.Click("删除订阅 b/#"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := fileSubs(t, a); len(got) != 1 || got[0].Topic != "a/#" {
		t.Errorf("断开时删除没落盘: %+v", got)
	}
}

// 改连接参数再保存不能把存着的订阅冲掉。
func TestEditingConnectionKeepsSubscriptions(t *testing.T) {
	a, tt := connLibApp(t)
	s := savedOnBroker(t, a, tt)
	subscribeNow(t, a, tt, "a/#")
	s.form.username = "someone"
	a.saveConn()
	if s.formErr != "" {
		t.Fatal(s.formErr)
	}
	if got := fileSubs(t, a); len(got) != 1 {
		t.Errorf("保存参数冲掉了订阅: %+v", got)
	}
}

// 没保存的连接上订的，在「保存连接」时随连接一起存下来。
func TestFirstSaveTakesTheSessionsSubscriptions(t *testing.T) {
	a, tt := connLibApp(t)
	host, port := testbroker.Start(t)
	a.newConn()
	s := a.conn.cur()
	s.form.host, s.form.port = host, strconv.Itoa(port)
	connectNow(t, a, tt)
	subscribeNow(t, a, tt, "a/#")
	s.namingDraft = "后来才存"
	a.commitNaming()
	if s.namingErr != "" {
		t.Fatal(s.namingErr)
	}
	if got := fileSubs(t, a); len(got) != 1 || got[0].Topic != "a/#" {
		t.Errorf("首次保存没带上订阅: %+v", got)
	}
}

// 写不进文件：会话里的暂停照样生效，顶栏说一声，文件里还是原来那份。
func TestSubscriptionSaveFailureIsSaid(t *testing.T) {
	a, tt := connLibApp(t)
	s := savedOnBroker(t, a, tt)
	subscribeNow(t, a, tt, "a/#")
	if err := os.Chmod(a.lib.Dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(a.lib.Dir, 0o755) })
	a.toggleSub("a/#")
	tt.Frame()
	if s.stream.Subs()[0].State != session.SubPaused {
		t.Error("写盘失败不该挡住会话里的暂停")
	}
	if !strings.HasPrefix(s.note, msgSubsNotSavedPrefix) || !tt.HasText(msgSubsNotSavedPrefix) {
		t.Errorf("应在顶栏说没存进去: note %q", s.note)
	}
	os.Chmod(a.lib.Dir, 0o755)
	if got := fileSubs(t, a); got[0].Paused {
		t.Errorf("没写成，文件却变了: %+v", got)
	}
}

// 输入行平时收在 + 里，表是空的才摊开；回车订上并收起，Esc 收起。
func TestAddSubscriptionLineFoldsIntoPlus(t *testing.T) {
	a, tt := connLibApp(t)
	s := savedOnBroker(t, a, tt)
	if _, ok := tt.Find("订阅主题"); !ok {
		t.Fatal("没有订阅时输入行应直接摊开")
	}
	subscribeNow(t, a, tt, "a/#")
	tt.Frame()
	if _, ok := tt.Find("订阅主题"); ok {
		t.Fatal("有订阅后输入行应收进 +")
	}
	if err := tt.Click(msgAddSub()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if _, ok := tt.Find("订阅主题"); !ok {
		t.Fatal("点 + 没摊开输入行")
	}
	s.newSub = "b/#"
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	waitUntil(t, tt, func() bool { return len(s.stream.Subs()) == 2 })
	if s.addingSub {
		t.Error("回车订上后输入行应收起")
	}
	if got := fileSubs(t, a); len(got) != 2 {
		t.Errorf("新订阅没落盘: %+v", got)
	}
	a.conn.cur().addingSub = true
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if s.addingSub {
		t.Error("Esc 没收起输入行")
	}
}

// 不合法的过滤器不收：存进去连接文件就读不回来了。
func TestBadFilterIsNotSubscribed(t *testing.T) {
	a, tt := connLibApp(t)
	s := savedOnBroker(t, a, tt)
	s.newSub = "a/#/b"
	if a.subscribe() {
		t.Fatal("不合法的过滤器被订上了")
	}
	tt.Frame()
	if !tt.HasText(msgBadFilter()) || len(s.stream.Subs()) != 0 {
		t.Errorf("应说明为什么不收; subs %+v", s.stream.Subs())
	}
}

// 改 QoS：订着的按新 QoS 重订并落盘；暂停的只改存档，仍暂停。
func TestChangeSubscriptionQoS(t *testing.T) {
	a, tt := connLibApp(t)
	s := savedOnBroker(t, a, tt)
	s.newSubQoS = 0
	subscribeNow(t, a, tt, "a/#")
	a.setSubQoS("a/#", 2)
	waitUntil(t, tt, func() bool { return s.stream.Subs()[0].State == session.SubGranted })
	if r := s.stream.Subs()[0]; r.QoS != 2 || r.Granted != 2 {
		t.Errorf("没按新 QoS 重订: %+v", r)
	}
	if got := fileSubs(t, a); got[0].QoS != 2 {
		t.Errorf("新 QoS 没落盘: %+v", got)
	}
	a.toggleSub("a/#")
	a.setSubQoS("a/#", 1)
	if r := s.stream.Subs()[0]; r.State != session.SubPaused || r.QoS != 1 {
		t.Errorf("暂停的改 QoS 后 = %+v", r)
	}
	if got := fileSubs(t, a); got[0].QoS != 1 || !got[0].Paused {
		t.Errorf("暂停的新 QoS 没落盘: %+v", got)
	}
}

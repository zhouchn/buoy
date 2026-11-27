package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/creds"
	"github.com/morn/buoy/core/paramset"
)

// connLibApp is the 连接 page with a data directory open: saved connections
// live in its connections.yaml.
func connLibApp(t *testing.T) (*app, *ui.Tester) {
	t.Helper()
	a := &app{lib: testLibrary(t), section: "connect"}
	a.mock = newMockState()
	tt := ui.NewTester(a.view, 1100, 900)
	return a, tt
}

// saveNew fills a new connection's address and saves it under name.
func saveNew(t *testing.T, a *app, tt *ui.Tester, name string, mod func(*mockConn)) *connSession {
	t.Helper()
	a.mockNewConn()
	s := a.mock.conn.cur()
	s.form.Name, s.form.host, s.form.port = name, "localhost", "8083"
	s.form.transport = transWS
	if mod != nil {
		mod(&s.form)
	}
	tt.Frame()
	a.mockSaveConn()
	tt.Frame()
	if s.formErr != "" {
		t.Fatalf("保存失败: %s", s.formErr)
	}
	return s
}

func TestSavedConnectionPersists(t *testing.T) {
	a, tt := connLibApp(t)
	if n := len(a.mock.conn.saved); n != 0 {
		t.Fatalf("有数据目录时不该再有演示连接，得到 %d 条", n)
	}
	saveNew(t, a, tt, "本机 ws", nil)
	conns, err := config.LoadConnections(a.lib.Dir)
	if err != nil || len(conns) != 1 || conns[0].Name != "本机 ws" || conns[0].Connect.Transport != config.TransportWS {
		t.Fatalf("connections.yaml = %+v, %v", conns, err)
	}

	b := &app{lib: a.lib, section: "connect"}
	b.mock = newMockState()
	tb := ui.NewTester(b.view, 1100, 900)
	if !tb.HasText("本机 ws") {
		t.Errorf("重开后侧栏应有它; texts %q", tb.Texts())
	}
}

func TestConnectionPasswordUsesConnKey(t *testing.T) {
	a, tt := connLibApp(t)
	withKeychain(a)
	s := saveNew(t, a, tt, "带密码", func(cn *mockConn) { cn.username = "u" })
	s.pass = "pw1"
	a.mockSaveConn()
	key := paramset.ConnPasswordKey(s.id)
	if got := storedPassword(t, a, key); got != "pw1" {
		t.Fatalf("%s = %q", key, got)
	}
	a.mock.conn.remove(s.id)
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
	s := saveNew(t, a, tt, "生产", func(cn *mockConn) { cn.username, cn.Protected = "u", true })
	s.pass = "prod-pw"
	a.mockSaveConn()
	key := paramset.ConnPasswordKey(s.id)
	if _, ok := kc[key]; !ok || fileHas(t, a, "prod-pw") {
		t.Errorf("受保护连接的密码应只在钥匙串: keychain %v, 文件里有 = %v", kc, fileHas(t, a, "prod-pw"))
	}
}

func TestProtectedConnectionPublishNeedsUnlock(t *testing.T) {
	a, tt := connectApp(t, "预发 欧洲")
	a.mock.conn.cur().form.Protected = true
	connectNow(a, tt)
	s := a.mock.conn.cur()
	before := len(s.msgs)
	a.mockPublish(time.Now())
	if len(s.msgs) != before {
		t.Fatal("没解锁就发出去了")
	}
	tt.Frame()
	if !tt.HasText(msgUnlockThisRun()) {
		t.Errorf("受保护连接应有「%s」; texts %q", msgUnlockThisRun(), tt.Texts())
	}
	s.unlocked = true
	a.mockPublish(time.Now())
	if len(s.msgs) == before {
		t.Error("解锁后应能发")
	}
}

func TestConnectionFromDeletedEnvShowsNoSource(t *testing.T) {
	a, tt := connLibApp(t)
	saveNew(t, a, tt, "来自已删环境", func(cn *mockConn) { cn.FromEnv = "gone" })
	saveNew(t, a, tt, "来自 alpha", func(cn *mockConn) { cn.FromEnv = "alpha" })
	tt.Frame()
	alpha, _ := a.lib.Cfg.Environment("alpha")
	if !tt.HasText(msgFromEnvLabel(alpha.DisplayName())) {
		t.Errorf("应显示来源环境; texts %q", tt.Texts())
	}
	a.mockChooseConn(a.mock.conn.saved[0].ID)
	tt.Frame()
	for _, s := range tt.Texts() {
		if s == msgFromEnvLabel("gone") {
			t.Errorf("来源环境已删，不该显示 %q", s)
		}
	}
}

func TestConnectionFormHasNoEnhancedAuth(t *testing.T) {
	a, tt := connectApp(t, "预发 欧洲")
	a.mock.conn.cur().groups.props = true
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
	s := saveNew(t, a, tt, "第一条", func(cn *mockConn) { cn.username = "u" })
	s.pass = "pw1"
	a.mockSaveConn()
	first := a.mock.conn.saved[0].ID
	if !strings.HasPrefix(first, "c-") {
		t.Fatalf("保存的连接 ID = %q，应由 config.NewConnectionID 给", first)
	}

	b := &app{lib: a.lib, section: "connect", api: a.api}
	b.mock = newMockState()
	tb := ui.NewTester(b.view, 1100, 900)
	b.mockNewConn()
	if b.mock.conn.cur().id == first || b.mock.conn.isSaved(b.mock.conn.cur().id) {
		t.Fatalf("新草稿撞上了保存的连接 %q", first)
	}
	saveNew(t, b, tb, "第二条", nil)
	if n := len(b.mock.conn.saved); n != 2 {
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
	if err := a.mock.conn.rename(s.id, "新名"); err != "" {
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
	s := saveNew(t, a, tt, "v5", func(cn *mockConn) { cn.expiry = "60" })
	s.form.protocol = mqttV311
	a.mockSaveConn()
	tt.Frame()
	if s.form.expiry != "" || a.mock.conn.saved[0].expiry != "" {
		t.Errorf("清掉的值还留在内存: form %q saved %q", s.form.expiry, a.mock.conn.saved[0].expiry)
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
	s := saveNew(t, a, tt, "留着", func(cn *mockConn) { cn.username = "u" })
	s.pass = "pw"
	a.mockSaveConn()
	id := s.id
	if err := os.Chmod(a.lib.Dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(a.lib.Dir, 0o755) })
	a.mock.conn.remove(id)
	if !a.mock.conn.isSaved(id) {
		t.Error("文件没写成，连接却从列表里没了")
	}
	if storedPassword(t, a, paramset.ConnPasswordKey(id)) != "pw" {
		t.Error("文件没写成，密码却删了")
	}
	if a.mock.conn.loadErr != "" || a.mock.conn.saveErr == "" {
		t.Errorf("应报保存失败而不是读取失败: loadErr %q saveErr %q", a.mock.conn.loadErr, a.mock.conn.saveErr)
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
	tt := ui.NewTester(a.view, 1100, 900)
	s := a.mock.conn.cur()
	s.form.host, s.form.port = "h", "1883"
	a.mockSaveConn()
	tt.Frame()
	if len(a.mock.conn.saved) != 0 || s.formErr == "" {
		t.Errorf("读不出来时不该存: saved %d err %q", len(a.mock.conn.saved), s.formErr)
	}
	a.mock.conn.remove(s.id)
	if a.mock.conn.loadErr == "" {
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
	a.mock.conn.store.pw = func() connPasswords { return cp }
	a.mock.conn.forgetSecrets()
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
	a.mock.conn.loadedDir = "" // 让下一帧按坏文件读
	tt.Frame()
	if a.mock.conn.loadErr == "" {
		t.Fatal("坏文件应有 loadErr")
	}
	ok := "connections:\n  - id: c1\n    name: 修好了\n    connect:\n      host: h\n      port: 1883\n      protocol: \"5\"\n"
	if err := os.WriteFile(path, []byte(ok), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("BUOY_DATA_DIR", a.lib.Dir)
	a.reload()
	tt.Frame()
	if a.mock.conn.loadErr != "" || len(a.mock.conn.saved) != 1 {
		t.Errorf("重新载入后应读到连接: err %q saved %d", a.mock.conn.loadErr, len(a.mock.conn.saved))
	}
}

// 换数据目录时，没保存的草稿会话跟着窗口走，不悄悄丢掉；上一个目录保存的
// 连接不跟过来。
func TestSwitchDirKeepsDrafts(t *testing.T) {
	a, tt := connLibApp(t)
	saveNew(t, a, tt, "A 的连接", nil)
	a.mockNewConn()
	draft := a.mock.conn.cur()
	draft.form.host = "half-typed.local"
	id := draft.id
	tt.Frame()

	a.lib = testLibrary(t) // 另一个目录
	tt.Frame()
	m := &a.mock.conn
	if s := m.session(id); s == nil || s.form.host != "half-typed.local" {
		t.Fatalf("草稿丢了: %+v", s)
	}
	for _, c := range m.saved {
		if c.Name == "A 的连接" {
			t.Error("上一个目录保存的连接跟过来了")
		}
	}
}

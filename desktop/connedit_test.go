package main

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/mqttx/testbroker"
	"github.com/morn/buoy/core/session"
)

// typeAddr types host and port over the form's endpoint, as the form does.
func typeAddr(a *app, s *connSession, host, port string) {
	d := a.epDraft(s.form)
	d.host, d.port = host, port
	a.setEpDraft(&s.form, d)
}

// typeUser types user and password over the form's client.
func typeUser(a *app, s *connSession, user, pw string) {
	d := a.clDraft(s.form)
	d.username = user
	a.setClDraft(&s.form, d)
	s.form.cl.pwTyped, s.form.cl.pw = true, pw
}

func mustOptions(t *testing.T, a *app, s *connSession) session.Options {
	t.Helper()
	s.liveForm = s.form
	o, err := a.sessionOptions(s)
	if err != nil {
		t.Fatal(err)
	}
	return o
}

// clickInput clicks the input of the form row labelled label: Click by name
// would hit the label itself.
func clickInput(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	r, ok := tt.Find(label)
	if !ok {
		t.Fatalf("没有「%s」这一行: %q", label, tt.Texts())
	}
	tt.ClickAt(r.X+200, r.Y+r.H/2)
	tt.Frame()
}

func dataFiles(t *testing.T, a *app) string {
	t.Helper()
	var out string
	for _, f := range []string{config.ConfigFile, config.WorkbenchFile} {
		b, _ := os.ReadFile(filepath.Join(a.lib.Dir, f))
		out += f + "\n" + string(b)
	}
	return out
}

// wbPwApp is wbApp on wbCfg with a password on 设备 and data of its own.
func wbPwApp(t *testing.T) *app {
	t.Helper()
	cfg := wbCfg()
	a := wbApp(t, cfg)
	sealed, err := a.lib.Passwords.Seal("old-secret")
	if err != nil {
		t.Fatal(err)
	}
	cfg.Clients[1].Password = sealed
	cfg.Clients[1].Params = map[string]string{"sn": "SN1"}
	cfg.Clients[1].Tags = config.Tags{"biz": "charging"}
	if err := config.Save(a.lib.Dir, cfg); err != nil {
		t.Fatal(err)
	}
	return a
}

// 空数据目录：填地址、账号就能真连上，什么都不写。
func TestAdhocConnectWritesNothing(t *testing.T) {
	host, port := testbroker.StartWithAuth(t, "alice", "pw", nil)
	a := wbApp(t, &config.Config{})
	before := dataFiles(t, a)
	tt := ui.NewTester(a.view, 1100, 900)
	s := a.conn.cur()
	typeAddr(a, s, host, itoa(port))
	a.typeClient(s)
	typeUser(a, s, "alice", "pw")
	tt.Frame()
	if err := tt.Click("连接"); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, tt, func() bool { return s.phase == connConnected || s.phase == connFailed })
	if s.phase != connConnected {
		t.Fatalf("没连上: %s", s.failReason)
	}
	if got := dataFiles(t, a); got != before {
		t.Errorf("只是连接却写了文件: %s", got)
	}

	// 连着时保存：不断开，消息还在，存下的是引用和密文。
	a.startNaming()
	live := s.live
	a.commitNaming()
	if s.namingErr != "" || !a.conn.isSaved(s.id) || s.live != live || s.phase != connConnected || !a.keepsStream(s) {
		t.Fatalf("保存打断了会话: err=%q phase=%v", s.namingErr, s.phase)
	}
	files := dataFiles(t, a)
	if strings.Contains(files, "password: pw") || !strings.Contains(files, "enc:v1:") {
		t.Errorf("密码应加密后保存: %s", files)
	}
	cfg, err := config.LoadDir(a.lib.Dir)
	if err != nil {
		t.Fatal(err)
	}
	ws, _, err := config.LoadWorkbench(a.lib.Dir, cfg)
	if err != nil || len(ws) != 1 || len(cfg.Endpoints) != 1 || len(cfg.Clients) != 1 {
		t.Fatalf("存下的不对: %+v %+v %v", ws, cfg, err)
	}
	if ws[0].Endpoint != cfg.Endpoints[0].ID || ws[0].Client != cfg.Clients[0].ID ||
		!slices.Equal(cfg.Clients[0].Endpoints, []string{cfg.Endpoints[0].ID}) {
		t.Errorf("连接应引用新条目: %+v %+v", ws[0], cfg)
	}
	if cfg.Endpoints[0].Name != host+":"+itoa(port) || cfg.Clients[0].Name != "alice" {
		t.Errorf("默认名: %q %q", cfg.Endpoints[0].Name, cfg.Clients[0].Name)
	}
	if o := mustOptions(t, a, s); o.Password != "pw" || o.ConnectParams.Username != "alice" {
		t.Errorf("保存后再连用的身份不对: %+v", o.ConnectParams)
	}
}

// 覆盖已保存的客户端：连接用最后显示的，原客户端和文件都不变。
func TestOverrideClientLeavesOriginal(t *testing.T) {
	a := wbPwApp(t)
	s := a.conn.cur()
	a.pickClient(s, "dev")
	a.pickEndpoint(s, "ep-us")
	before := dataFiles(t, a)
	orig, _ := a.lib.Cfg.Client("dev")

	d := a.clDraft(s.form)
	d.username = "bob"
	a.setClDraft(&s.form, d)
	if o := mustOptions(t, a, s); o.ConnectParams.Username != "bob" || o.Password != "old-secret" {
		t.Errorf("应是改后的用户名加原密码: %q %q", o.ConnectParams.Username, o.Password)
	}
	s.form.cl.pwTyped, s.form.cl.pw = true, "new"
	if o := mustOptions(t, a, s); o.Password != "new" {
		t.Errorf("应是新密码: %q", o.Password)
	}
	s.form.cl.pw = ""
	if o := mustOptions(t, a, s); o.Password != "" {
		t.Errorf("清空就不带密码: %q", o.Password)
	}
	if now, _ := a.lib.Cfg.Client("dev"); !reflect.DeepEqual(now, orig) || dataFiles(t, a) != before {
		t.Error("原客户端被改了")
	}

	// 保存：多一个客户端，带着原来的参数、标签、密码；原来那个不变。
	s.form.cl.pwTyped, s.form.cl.pw = false, ""
	a.saveConn() // 展开名字面板
	if !s.parts.open || a.conn.isSaved(s.id) {
		t.Fatal("有新条目时应先问名字")
	}
	a.saveConn()
	if s.formErr != "" || !a.conn.isSaved(s.id) {
		t.Fatalf("没存上: %q", s.formErr)
	}
	cfg, err := config.LoadDir(a.lib.Dir)
	if err != nil {
		t.Fatal(err)
	}
	if now, _ := cfg.Client("dev"); !reflect.DeepEqual(now, orig) {
		t.Errorf("原客户端变了: %+v", now)
	}
	if len(cfg.Clients) != 3 || len(cfg.Endpoints) != 2 {
		t.Fatalf("应只多一个客户端: %+v", cfg)
	}
	n := cfg.Clients[2]
	if n.Name != "设备 副本" || n.Username != "bob" || n.Password != orig.Password || n.Params["sn"] != "SN1" ||
		n.Tags["biz"] != "charging" || !slices.Equal(n.Endpoints, []string{"ep-us"}) {
		t.Errorf("新客户端 = %+v", n)
	}
	if s.form.Client != n.ID || a.partsEdited(s.form) {
		t.Errorf("连接应引用新客户端: %+v", s.form)
	}
}

// 改回原值就不算改动；没改过的跟着原条目变。
func TestRevertedEditIsNoEdit(t *testing.T) {
	a := wbApp(t, wbCfg())
	s := a.conn.cur()
	a.pickClient(s, "dev")
	a.pickEndpoint(s, "ep-us")
	clean := s.form
	typeAddr(a, s, "x", "1")
	if !a.partsEdited(s.form) {
		t.Fatal("改了地址应算改动")
	}
	typeAddr(a, s, "us.example", "1883")
	if s.form != clean {
		t.Errorf("改回原值还算改动: %+v", s.form)
	}
	a.lib.Cfg.Endpoints[0].Port = 1999
	if got := a.connAddr(s.form); got != "mqtt://us.example:1999" {
		t.Errorf("没改过的应跟着原接入点: %q", got)
	}
}

// 界面：改动显示「已改动」和「还原」，还原后保存不新建。
func TestFormShowsEditedAndRestores(t *testing.T) {
	a := wbApp(t, wbCfg())
	s := a.conn.cur()
	a.pickClient(s, "us-only")
	tt := wbTester(a)
	tt.Frame()
	if tt.HasText(msgWbEdited()) {
		t.Fatal("没改过却显示已改动")
	}
	clickInput(t, tt, msgEnvUsername())
	tt.Type("bob")
	tt.Frame()
	if d := a.clDraft(s.form); d.username != "bob" || !tt.HasText(msgWbEdited()) {
		t.Fatalf("在表单里打字没成为改动: %q; %q", d.username, tt.Texts())
	}
	if err := tt.Click(msgWbRestore()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.partsEdited(s.form) || tt.HasText(msgWbEdited()) {
		t.Error("还原后还是改动")
	}
	a.saveConn()
	if !a.conn.isSaved(s.id) || len(a.lib.Cfg.Clients) != 2 {
		t.Errorf("还原后保存不该新建: %q", s.formErr)
	}
}

// 密码框：没动是圆点，输入替换原密码，「清除密码」就不带。
func TestPasswordField(t *testing.T) {
	a := wbPwApp(t)
	s := a.conn.cur()
	a.pickClient(s, "dev")
	a.pickEndpoint(s, "ep-us")
	tt := wbTester(a)
	tt.Frame()
	clickInput(t, tt, msgPassword())
	tt.Frame()
	if a.partsEdited(s.form) {
		t.Fatal("只是点进密码框不算改动")
	}
	tt.Type("n3w")
	tt.Frame()
	if o := mustOptions(t, a, s); o.Password != "n3w" {
		t.Errorf("密码 = %q", o.Password)
	}
	a.restoreClient(s)
	tt.Frame()
	if err := tt.Click(msgPasswordClear()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if o := mustOptions(t, a, s); o.Password != "" {
		t.Errorf("清除后密码 = %q", o.Password)
	}
}

// 填写有误：不拨号，标出那一项；已有的会话不受影响。
func TestBadInputDoesNotDial(t *testing.T) {
	a := wbApp(t, wbCfg())
	s := a.conn.cur()
	a.connectStart(s, time.Now())
	if s.live != nil || s.phase != connIdle || s.formErrField != "host" || s.formErr == "" {
		t.Errorf("空地址: phase=%v err=%q field=%q", s.phase, s.formErr, s.formErrField)
	}
	typeAddr(a, s, "h", "99999")
	a.connectStart(s, time.Now())
	if s.live != nil || s.formErrField != "port" {
		t.Errorf("端口不对: field=%q", s.formErrField)
	}
}

// 带证书的客户端配不加密的地址：说出来，不悄悄丢掉证书。
func TestCertClientOnPlainAddressIsRefused(t *testing.T) {
	a := wbApp(t, wbCfg())
	s := a.conn.cur()
	a.typeClient(s)
	d := a.clDraft(s.form)
	d.certFile, d.keyFile = "/c.pem", "/k.pem"
	a.setClDraft(&s.form, d)
	typeAddr(a, s, "h", "1883")
	a.connectStart(s, time.Now())
	if s.live != nil || s.formErr == "" {
		t.Errorf("应拒绝: phase=%v err=%q", s.phase, s.formErr)
	}
}

// 受保护：手填同一主机、从受保护的改出来，都要解锁；换地址后旧的解锁作废。
func TestProtectedCannotBeBypassed(t *testing.T) {
	cfg := wbCfg()
	cfg.Endpoints[0].Protected = true
	a := wbApp(t, cfg)
	s := a.conn.cur()
	typeAddr(a, s, "US.example", "8883")
	if !a.connProtected(s.form) {
		t.Error("手填受保护的主机名应按受保护处理")
	}
	typeAddr(a, s, "other", "8883")
	if a.connProtected(s.form) {
		t.Error("别的主机不该受保护")
	}
	a.pickEndpoint(s, "ep-us")
	typeAddr(a, s, "10.1.2.3", "1883")
	if !a.connProtected(s.form) {
		t.Error("从受保护接入点改出来的仍受保护")
	}
	a.saveConn()
	a.saveConn()
	ep, _ := a.lib.Cfg.Endpoint(s.form.Endpoint)
	if ep.Host != "10.1.2.3" || !ep.Protected || ep.Tags["region"] != "us" || ep.Name != "美国 副本" {
		t.Errorf("存下来的接入点 = %+v; %q", ep, s.formErr)
	}

	s.unlocked = true
	s.liveAddr = a.connAddr(s.form)
	typeAddr(a, s, "127.0.0.1", itoa(closedPort(t)))
	a.connectStart(s, time.Now())
	if s.unlocked {
		t.Error("换了地址，上一个地址的解锁不能带过来")
	}
	a.dropSession(s)
}

// 填的地址已有同样的接入点：引用它，不新建；TLS 不同才新建。
func TestSameAddressIsReused(t *testing.T) {
	cfg := wbCfg()
	cfg.Endpoints[0].Transport, cfg.Endpoints[0].TLS = config.TransportMQTTS, &config.ServerTLS{CAFile: "/ca.pem"}
	a := wbApp(t, cfg)
	s := a.conn.cur()
	typeAddr(a, s, " EU.example ", "1883")
	tt := wbTester(a)
	tt.Frame()
	if !tt.HasText(msgWbSameAddress("欧洲")) {
		t.Errorf("没提示同一个地址: %q", tt.Texts())
	}
	a.saveConn()
	if s.formErr != "" || s.form.Endpoint != "ep-eu" || len(a.lib.Cfg.Endpoints) != 2 {
		t.Errorf("应引用已有的: %+v %q", s.form, s.formErr)
	}

	a.newConn()
	s = a.conn.cur()
	d := a.epDraft(s.form)
	d.transport, d.host, d.port = 1, "us.example", "1883"
	a.setEpDraft(&s.form, d)
	a.saveConn()
	a.saveConn()
	if len(a.lib.Cfg.Endpoints) != 3 {
		t.Errorf("TLS 不同应新建: %q", s.formErr)
	}
}

// 已保存的客户端配手填地址：能连；保存后名单里多了新接入点。
func TestSavedClientOnTypedAddress(t *testing.T) {
	a := wbApp(t, wbCfg())
	s := a.conn.cur()
	typeAddr(a, s, "lab", "1883")
	a.pickClient(s, "us-only")
	if d := a.epDraft(s.form); s.form.Endpoint != "" || d.host != "lab" {
		t.Fatalf("选客户端把手填的地址顶掉了: %+v", s.form)
	}
	if why := a.connMissing(s.form); why != "" {
		t.Errorf("不该受允许名单限制: %s", why)
	}
	a.saveConn()
	tt := wbTester(a)
	tt.Frame()
	if !tt.HasText(msgWbWillAllow("只连美国")) {
		t.Errorf("没说会改允许名单: %q", tt.Texts())
	}
	a.saveConn()
	cl, _ := a.lib.Cfg.Client("us-only")
	if s.formErr != "" || len(cl.Endpoints) != 2 || !cl.Allows(s.form.Endpoint) {
		t.Errorf("名单 = %v; %q", cl.Endpoints, s.formErr)
	}
}

// 来回切：手填的留着；对已保存条目的改动换选后丢掉。
func TestSwitchingKeepsTypedDropsEdits(t *testing.T) {
	a := wbApp(t, wbCfg())
	s := a.conn.cur()
	a.typeClient(s)
	typeUser(a, s, "tmp", "pw")
	typeAddr(a, s, "lab", "1883")
	a.pickClient(s, "dev")
	a.pickEndpoint(s, "ep-us")
	typeUser(a, s, "edited", "x")
	a.typeClient(s)
	a.typeEndpoint(s)
	if d := a.clDraft(s.form); d.username != "tmp" || s.form.cl.pw != "pw" || a.epDraft(s.form).host != "lab" {
		t.Errorf("手填的内容丢了: %+v", s.form)
	}
	a.pickClient(s, "dev")
	if a.clDraft(s.form).username != "alice" {
		t.Error("换选后改动应丢掉")
	}
}

// 工作台文件读不出来：buoy.yaml 也不能多出条目。
func TestUnreadableWorkbenchStoresNoParts(t *testing.T) {
	a := wbApp(t, wbCfg())
	a.lib.WorkbenchErr = os.ErrInvalid
	s := a.conn.cur()
	typeAddr(a, s, "lab", "1883")
	before := dataFiles(t, a)
	a.saveConn()
	a.saveConn()
	if s.formErr == "" || dataFiles(t, a) != before {
		t.Errorf("应整个拒绝: %q", s.formErr)
	}
}

// workbench.yaml 写不了：先看出来，条目不入库；修好后再存，只新建一次。
func TestRetryAfterWorkbenchUnusable(t *testing.T) {
	a := wbApp(t, wbCfg())
	s := a.conn.cur()
	typeAddr(a, s, "lab", "1883")
	block := filepath.Join(a.lib.Dir, config.WorkbenchFile)
	if err := os.MkdirAll(filepath.Join(block, "x"), 0o755); err != nil { // 目录占着文件名
		t.Fatal(err)
	}
	a.saveConn()
	a.saveConn()
	if s.formErr == "" || len(a.lib.Cfg.Endpoints) != 2 {
		t.Fatalf("第一次: err=%q endpoints=%d", s.formErr, len(a.lib.Cfg.Endpoints))
	}
	if err := os.RemoveAll(block); err != nil {
		t.Fatal(err)
	}
	s = a.conn.cur()
	a.saveConn() // 问新接入点的名字
	a.saveConn()
	if s.formErr != "" || len(a.lib.Cfg.Endpoints) != 3 || len(a.conn.saved) != 1 {
		t.Errorf("重试: err=%q endpoints=%d saved=%d", s.formErr, len(a.lib.Cfg.Endpoints), len(a.conn.saved))
	}
}

// 存成环境：接入点、客户端、环境一次写入。
func TestSaveAdhocAsEnv(t *testing.T) {
	a := wbApp(t, wbCfg())
	s := a.conn.cur()
	typeAddr(a, s, "lab", "1883")
	a.typeClient(s)
	typeUser(a, s, "u1", "pw")
	connectedTo(a, s)
	a.startSaveAsEnv(s)
	s.saveEnv.name = "美国开发" // 重名：什么都不写
	before := dataFiles(t, a)
	if err := a.commitSaveAsEnv(s); err == nil || dataFiles(t, a) != before {
		t.Fatal("重名应整个拒绝")
	}
	s.saveEnv.name, s.parts.ep = "实验室", "实验室 broker"
	if err := a.commitSaveAsEnv(s); err != nil {
		t.Fatal(err)
	}
	e := a.lib.Cfg.Environments[2]
	ep, _ := a.lib.Cfg.Endpoint(e.Endpoint)
	if ep.Name != "实验室 broker" || len(e.Clients) != 1 || s.form.Endpoint != ep.ID || s.form.Client != e.Clients[0] {
		t.Errorf("环境 %+v 接入点 %+v 表单 %+v", e, ep, s.form)
	}
}

// 复制：手填的内容带走，Client ID 清空。
func TestCopyAdhocConnection(t *testing.T) {
	a := wbApp(t, wbCfg())
	s := a.conn.cur()
	typeAddr(a, s, "lab", "1883")
	a.typeClient(s)
	typeUser(a, s, "u1", "pw")
	d := a.clDraft(s.form)
	d.clientID = "fixed"
	a.setClDraft(&s.form, d)
	a.copyConn(s.id)
	c := a.conn.cur()
	if c == s || a.epDraft(c.form).host != "lab" || a.clDraft(c.form).username != "u1" || c.form.cl.pw != "pw" || a.clDraft(c.form).clientID != "" {
		t.Errorf("副本 = %+v", c.form)
	}
}

// connectTyped connects s to a real broker typed over what the form has.
func connectTyped(t *testing.T, a *app, s *connSession) *ui.Tester {
	t.Helper()
	host, port := testbroker.Start(t)
	typeAddr(a, s, host, itoa(port))
	tt := ui.NewTester(a.view, 1100, 900)
	connectNow(t, a, tt)
	if s.phase != connConnected {
		t.Fatalf("没连上: %s%s", s.failReason, s.formErr)
	}
	return tt
}

func publishBlocked(a *app, s *connSession) bool {
	before := recordCount(s)
	s.pubTopic, s.pubBody = "x/y", "1"
	a.publish(time.Now())
	return recordCount(s) == before
}

// 从受保护的改出来连上，再保存或删掉来源：没解锁照样不能发；存下的仍受
// 保护，不去复用同一地址上没保护的那个。
func TestSavingOrDeletingKeepsLock(t *testing.T) {
	for _, what := range []string{"save", "delete"} {
		t.Run(what, func(t *testing.T) {
			cfg := wbCfg()
			cfg.Environments = nil
			cfg.Endpoints[0].Protected = true
			cfg.Clients = nil
			a := wbApp(t, cfg)
			s := a.conn.cur()
			a.pickEndpoint(s, "ep-us")
			tt := connectTyped(t, a, s)
			if !publishBlocked(a, s) {
				t.Fatal("前置条件：应锁着")
			}
			if what == "delete" {
				a.deleteEndpoint("ep-us")
			} else {
				d := a.epDraft(s.form)
				n, _ := d.endpoint(config.Endpoint{ID: "ep-open", Name: "同址未保护"})
				a.lib.Cfg.Endpoints = append(a.lib.Cfg.Endpoints, n)
			}
			tt.Frame()
			if !publishBlocked(a, s) {
				t.Error("没解锁就发出去了")
			}
			a.startNaming()
			a.commitNaming()
			ep, _ := a.lib.Cfg.Endpoint(s.form.Endpoint)
			if s.namingErr != "" || !ep.Protected || ep.ID == "ep-open" || !publishBlocked(a, s) {
				t.Errorf("保存后: err=%q ep=%+v", s.namingErr, ep)
			}
		})
	}
}

// 数据载不进来时不知道受不受保护：当受保护的。
func TestUnknownEndpointIsLocked(t *testing.T) {
	a := wbApp(t, wbCfg())
	if !a.connProtected(connParams{Endpoint: "gone"}) {
		t.Error("找不到的接入点应按受保护处理")
	}
}

// 只有用户名：保存前后都能连，都不带密码。
func TestUsernameOnlySurvivesSaving(t *testing.T) {
	a := wbApp(t, wbCfg())
	s := a.conn.cur()
	typeAddr(a, s, "lab", "1883")
	a.typeClient(s)
	typeUser(a, s, "solo", "")
	a.saveConn()
	a.saveConn()
	if o := mustOptions(t, a, s); o.ConnectParams.Username != "solo" || o.Password != "" {
		t.Errorf("%q %q", o.ConnectParams.Username, o.Password)
	}
}

// 原密码来自环境变量：另存的客户端也要带上。
func TestCopyKeepsEnvPassword(t *testing.T) {
	t.Setenv("BUOY_PASSWORD_DEV", "from-env")
	a := wbApp(t, wbCfg())
	s := a.conn.cur()
	a.pickClient(s, "dev")
	a.pickEndpoint(s, "ep-us")
	d := a.clDraft(s.form)
	d.username = "bob"
	a.setClDraft(&s.form, d)
	a.saveConn()
	a.saveConn()
	if o := mustOptions(t, a, s); s.form.Client == "dev" || o.Password != "from-env" {
		t.Errorf("client=%q pw=%q", s.form.Client, o.Password)
	}
}

// 不新建条目、只放宽允许名单时也要先说。
func TestAllowListGrowthIsAskedFirst(t *testing.T) {
	a := wbApp(t, wbCfg())
	s := a.conn.cur()
	a.pickClient(s, "us-only")
	a.typeEndpoint(s)
	typeAddr(a, s, "eu.example", "1883")
	a.saveConn()
	if cl, _ := a.lib.Cfg.Client("us-only"); cl.Allows("ep-eu") || !s.parts.open {
		t.Fatal("没说就改了允许名单")
	}
	a.saveConn()
	if cl, _ := a.lib.Cfg.Client("us-only"); !cl.Allows("ep-eu") || s.form.Endpoint != "ep-eu" {
		t.Errorf("确认后应加进名单: %q", s.formErr)
	}
}

// 从消息流保存的是连着的那份；表单里还没连过的改动留着。存完也不冒出
// 「参数改过了」。
func TestSavingLiveKeepsFormEdits(t *testing.T) {
	a := wbApp(t, wbCfg())
	s := a.conn.cur()
	connectTyped(t, a, s)
	a.disconnect()
	a.typeClient(s)
	typeUser(a, s, "later", "pw")
	a.startNaming()
	a.commitNaming()
	if s.namingErr != "" || a.clDraft(s.form).username != "later" || s.form.cl.pw != "pw" || a.conn.saved[0].Client != "" {
		t.Errorf("err=%q form=%+v", s.namingErr, s.form)
	}
	s.form.cl = clEdit{} // 手填的都删掉
	if s.form != s.liveForm {
		t.Errorf("没改动却对不上:\n%+v\n%+v", s.form, s.liveForm)
	}
}

// 来源在客户端页删掉：表单上的内容（含密码）变成手填的，还能连。
func TestDeletedSourceLeavesContent(t *testing.T) {
	a := wbPwApp(t)
	cfg := a.lib.Cfg.Clone()
	cfg.Environments = nil
	a.lib.Cfg = cfg
	s := a.conn.cur()
	a.pickClient(s, "dev")
	a.pickEndpoint(s, "ep-us")
	d := a.clDraft(s.form)
	d.username = "bob"
	a.setClDraft(&s.form, d)
	a.deleteClient("dev")
	if _, ok := a.lib.Cfg.Client("dev"); ok {
		t.Fatal("前置条件：没删掉")
	}
	if why := a.connMissing(s.form); why != "" {
		t.Fatal(why)
	}
	if o := mustOptions(t, a, s); o.ConnectParams.Username != "bob" || o.Password != "old-secret" {
		t.Errorf("%q %q", o.ConnectParams.Username, o.Password)
	}
}

// 填了密码没填用户名：说出来，不悄悄丢掉密码。
func TestPasswordNeedsUsername(t *testing.T) {
	a := wbApp(t, wbCfg())
	s := a.conn.cur()
	typeAddr(a, s, "lab", "1883")
	a.typeClient(s)
	typeUser(a, s, "", "pw")
	a.connectStart(s, time.Now())
	if s.live != nil || s.formErrField != "username" {
		t.Errorf("phase=%v err=%q", s.phase, s.formErr)
	}
}

// 原来没密码的客户端：打了又删干净，不算改动。
func TestEmptiedPasswordIsNoEdit(t *testing.T) {
	a := wbApp(t, wbCfg())
	s := a.conn.cur()
	a.pickClient(s, "dev")
	a.pickEndpoint(s, "ep-us")
	tt := wbTester(a)
	tt.Frame()
	clickInput(t, tt, msgPassword())
	tt.Type("x")
	tt.Frame()
	if !a.partsEdited(s.form) {
		t.Fatal("前置条件：打了字应算改动")
	}
	tt.Key(0, ui.KeyBackspace)
	tt.Frame()
	if a.partsEdited(s.form) {
		t.Error("删干净了还算改动")
	}
}

// 组没打开时，按钮得说出里面设过东西；什么都没设就不说。
func TestGroupLabelSaysWhatIsSet(t *testing.T) {
	a := wbPwApp(t)
	s := a.conn.cur()
	a.typeClient(s)
	typed := a.clDraft(s.form)
	a.pickClient(s, "dev")
	d := a.clDraft(s.form)
	for g := groupTLS; g <= groupProps; g++ {
		if g.set(typed) || g.set(d) {
			t.Errorf("%s 没设过却说设了", g.name())
		}
	}
	d.willTopic, d.keepAlive, d.keyFile, d.userProps = "lwt", "30", "/k.pem", "a=b"
	for g := groupTLS; g <= groupProps; g++ {
		if got, want := g.label(d), msgGroupSet(g.name()); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

// 出错的字段在没打开的组里时，那一组得打开，否则看不见红框。
func TestRevealOpensTheGroup(t *testing.T) {
	g := groupSession
	g.reveal("host")
	if g != groupSession {
		t.Error("地址不在这些组里，不该动它")
	}
	g.reveal("will.topic")
	if g != groupWill {
		t.Errorf("打开的是 %v", g.name())
	}
}

// 点一次就看得到输入框，点别的组换过去，再点一次收起；切到 3.1.1 时没有属性组。
func TestAdvancedGroupOpensInOneClick(t *testing.T) {
	a := wbPwApp(t)
	s := a.conn.cur()
	a.pickClient(s, "dev")
	tt := ui.NewTester(a.view, 1000, 1200)
	click := func(name string) {
		t.Helper()
		if err := tt.Click(name); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	click("会话")
	if !tt.HasText("Keep Alive") {
		t.Fatalf("点一次没看到会话的设置: %q", tt.Texts())
	}
	click("属性")
	if tt.HasText("Keep Alive") || !tt.HasText("User Properties") {
		t.Errorf("没换到属性: %q", tt.Texts())
	}
	click("MQTT 3.1.1")
	if tt.HasText("属性") || tt.HasText("User Properties") {
		t.Error("3.1.1 没有属性，却还显示着")
	}
	click("会话")
	click("会话")
	if tt.HasText("Keep Alive") {
		t.Error("再点一次没收起")
	}
}

// 工作台改过再另存的客户端，扮演的还是原来那个角色；全新填写的没有。
func TestWorkbenchCopyKeepsRole(t *testing.T) {
	cfg := wbCfg()
	cfg.Clients[1].Role = "设备"
	a := wbApp(t, cfg)
	s := a.conn.cur()
	a.pickClient(s, "dev")
	a.pickEndpoint(s, "ep-us")
	typeUser(a, s, "bob", "pw")
	a.saveConn()
	a.saveConn()
	if n := a.lib.Cfg.Clients; len(n) != 3 || n[2].Role != "设备" {
		t.Fatalf("另存的客户端应沿用角色: %q %+v", s.formErr, n)
	}

	a = wbApp(t, wbCfg())
	s = a.conn.cur()
	a.pickEndpoint(s, "ep-us")
	a.typeClient(s)
	typeUser(a, s, "u1", "pw")
	a.saveConn()
	a.saveConn()
	if n := a.lib.Cfg.Clients; len(n) != 3 || n[2].Role != "" {
		t.Fatalf("全新的客户端不该有角色: %q %+v", s.formErr, n)
	}
}

// 客户端下拉只有「临时填写」一个不靠已保存条目的选项，排在最前，新连接默认
// 就是它，字段直接摆出来。
func TestClientPickerStartsTyped(t *testing.T) {
	a := wbApp(t, wbCfg())
	tt := wbTester(a)
	tt.Frame()
	if tt.HasText(msgAnonymous()) || !tt.HasText(msgEnvUsername()) {
		t.Fatalf("新连接应直接显示身份字段: %q", tt.Texts())
	}
	shoot(t, tt, "wb-client-typed")
	a.pickClient(a.conn.cur(), "dev")
	tt.Frame()
	if err := tt.Click("设备"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	shoot(t, tt, "wb-client-menu")
	if tt.HasText(msgAnonymous()) {
		t.Error("下拉里不该再有「匿名」")
	}
	typed, first := 0, -1
	texts := tt.Texts()
	for i, x := range texts {
		if x == msgWbTyped() {
			typed = i
		}
		if x == "只连美国" {
			first = i
		}
	}
	if first < 0 || typed > first {
		t.Errorf("「临时填写」应在已保存的客户端之前: %q", texts)
	}
}

// 什么都没填的临时填写就是内置的匿名身份：按 3.1.1 连，保存时不建客户端。
func TestBlankTypedClientIsAnonymous(t *testing.T) {
	a := wbApp(t, wbCfg())
	s := a.conn.cur()
	a.pickEndpoint(s, "ep-us")
	a.typeClient(s)
	if s.form.clientEdited() {
		t.Error("什么都没填却算改动")
	}
	if p := mustOptions(t, a, s).ConnectParams; p.Protocol != "3.1.1" || p.Username != "" {
		t.Errorf("连接参数 = %+v", p)
	}
	clients := len(a.lib.Cfg.Clients)
	a.saveConn()
	if s.formErr != "" || !a.conn.isSaved(s.id) || len(a.lib.Cfg.Clients) != clients || s.form.Client != "" {
		t.Errorf("err=%q 客户端 %d→%d form=%+v", s.formErr, clients, len(a.lib.Cfg.Clients), s.form)
	}
}

// 表单上看到的协议就是连接用的协议。
func TestBlankTypedClientShowsItsProtocol(t *testing.T) {
	a := wbApp(t, wbCfg())
	s := a.conn.cur()
	a.pickEndpoint(s, "ep-us")
	if got, want := envProtocols[a.clDraft(s.form).protocol], mustOptions(t, a, s).ConnectParams.Protocol; got != want {
		t.Errorf("表单显示 %s，实际按 %s 连", got, want)
	}
}

// 只切到 MQTT 5 也是改动：存成客户端；切回来就不算。
func TestProtocolAloneIsAnEdit(t *testing.T) {
	a := wbApp(t, wbCfg())
	s := a.conn.cur()
	a.pickEndpoint(s, "ep-us")
	blank := a.clDraft(s.form)
	d := blank
	d.protocol = slices.Index(envProtocols, "5")
	a.setClDraft(&s.form, d)
	if !s.form.clientEdited() || mustOptions(t, a, s).ConnectParams.Protocol != "5" {
		t.Errorf("切到 MQTT 5 没生效: %+v", s.form)
	}
	a.setClDraft(&s.form, blank)
	if s.form.clientEdited() {
		t.Error("改回原样还算改动")
	}
}

// 删掉一个等于空白的客户端：表单回到空白，不留下要存的客户端。
func TestDeletedBlankClientLeavesBlank(t *testing.T) {
	cfg := wbCfg()
	cfg.Clients = append(cfg.Clients, config.Client{ID: "bare", Name: "空", Protocol: "3.1.1", Endpoints: []string{"ep-us"}})
	a := wbApp(t, cfg)
	s := a.conn.cur()
	a.pickClient(s, "bare")
	a.deleteClient("bare")
	if s.form.Client != "" || s.form.clientEdited() {
		t.Errorf("form = %+v", s.form)
	}
}

// 眼睛能看保存的密码：看不算改动；接着改就是在原密码上改；删空了不会又冒出来。
func TestShowSavedPassword(t *testing.T) {
	a := wbPwApp(t)
	s := a.conn.cur()
	a.pickClient(s, "dev")
	a.pickEndpoint(s, "ep-us")
	tt := wbTester(a)
	tt.Frame()
	shoot(t, tt, "pw-hidden")
	clickEye(t, tt, "显示密码")
	if got := pwText(t, tt); got != "old-secret" {
		t.Fatalf("显示的是 %q", got)
	}
	if a.partsEdited(s.form) {
		t.Error("只是看一眼不算改动")
	}
	shoot(t, tt, "pw-shown")
	clickEye(t, tt, "隐藏密码")
	if a.pwView.shown || a.partsEdited(s.form) {
		t.Error("再点一下应收起来，也不算改动")
	}

	clickEye(t, tt, "显示密码")
	clickInput(t, tt, msgPassword())
	tt.Key(0, ui.KeyEnd)
	tt.Type("2")
	tt.Frame()
	if o := mustOptions(t, a, s); o.Password != "old-secret2" {
		t.Errorf("应在原密码上接着改: %q", o.Password)
	}
	a.restoreClient(s)
	tt.Frame()
	if a.pwView.shown {
		t.Error("还原后应收起来")
	}

	clickEye(t, tt, "显示密码")
	a.pickClient(s, "us-only")
	tt.Frame()
	a.pickClient(s, "dev")
	tt.Frame()
	if a.pwView.shown {
		t.Error("换过客户端应收起来")
	}
}

// 客户端页也能看；删空等于没改，框就空着；没密码的没有眼睛；换页回来是收着的。
func TestShowSavedPasswordInCatalog(t *testing.T) {
	a := wbPwApp(t)
	a.showClient("dev")
	tt := ui.NewTester(a.view, 1200, 1200)
	tt.Frame()
	clickEye(t, tt, "显示密码")
	if got := pwText(t, tt); got != "old-secret" {
		t.Fatalf("显示的是 %q", got)
	}
	if a.catalog.cl.changed() {
		t.Error("只是看一眼不算改动")
	}
	shoot(t, tt, "pw-catalog-shown")
	clickInput(t, tt, msgPassword())
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Key(0, ui.KeyBackspace)
	tt.Frame()
	if got := pwText(t, tt); got != "" || a.catalog.cl.changed() {
		t.Errorf("删空后框里是 %q，changed=%v", got, a.catalog.cl.changed())
	}
	tt.Type("n3w")
	tt.Frame()
	if a.catalog.cl.pw != "n3w" {
		t.Errorf("接着输的是新密码: %q", a.catalog.cl.pw)
	}

	a.section = "connect"
	tt.Frame()
	a.section = "catalog"
	tt.Frame()
	if a.pwView.shown {
		t.Error("换页回来应收着")
	}
	a.openClient("us-only")
	tt.Frame()
	if _, ok := tt.Find("显示密码"); ok {
		t.Error("没密码的客户端不该有眼睛")
	}
}

// clickEye clicks the password field's eye, labeled label.
func clickEye(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	if err := tt.Click(label); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
}

// pwText is what the password field shows, by copying it out.
func pwText(t *testing.T, tt *ui.Tester) string {
	t.Helper()
	clickInput(t, tt, msgPassword())
	tt.SetClipboard("")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Key(ui.Cmd, ui.KeyC)
	tt.Frame()
	return tt.Clipboard()
}

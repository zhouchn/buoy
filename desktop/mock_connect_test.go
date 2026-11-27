package main

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// connectApp is the 连接 page with a seeded connection chosen (their IDs
// are their first names), or with "" a 新连接 made with the + beside 所有连接.
func connectApp(t *testing.T, name string) (*app, *ui.Tester) {
	t.Helper()
	a := &app{section: "connect"}
	a.mock = newMockState()
	if name != "" {
		a.mockChooseConn(name)
	} else {
		a.mockNewConn()
	}
	return a, ui.NewTester(a.view, 1100, 700)
}

// connectNow runs the fake connect to its end without waiting for it.
func connectNow(a *app, tt *ui.Tester) {
	a.mockConnectStart(a.mock.conn.cur(), time.Now().Add(-time.Second))
	tt.Frame()
}

// 未连接时内容区只有表单：订阅、发布、消息流此时都用不了，不摆出来。
func TestConnectIdleShowsOnlyTheForm(t *testing.T) {
	_, tt := connectApp(t, "预发 欧洲")
	if !tt.HasText("地址") || !tt.HasText("连接") {
		t.Fatalf("没有连接表单; texts %q", tt.Texts())
	}
	for _, gone := range []string{"订阅", "消息", "发布", "发送"} {
		if tt.HasText(gone) {
			t.Errorf("未连接时出现了 %q; texts %q", gone, tt.Texts())
		}
	}
}

// 点了连接，看得见在连，也能取消。
func TestConnectingShowsProgressAndCancel(t *testing.T) {
	a, tt := connectApp(t, "预发 欧洲")
	a.mockConnectStart(a.mock.conn.cur(), time.Now())
	tt.Frame()
	if !tt.HasText("连接中…") || !tt.HasText("取消") {
		t.Fatalf("连接中没有提示; texts %q", tt.Texts())
	}
	if err := tt.Click("取消"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.mock.conn.cur().phase != connIdle {
		t.Errorf("取消之后 phase = %v", a.mock.conn.cur().phase)
	}
}

// 连不上，原因就写在按钮下面，表单还在，可以改了再连。
func TestFailedConnectSaysWhy(t *testing.T) {
	a, tt := connectApp(t, "已下线的 broker")
	connectNow(a, tt)
	if a.mock.conn.cur().phase != connFailed {
		t.Fatalf("phase = %v, want failed", a.mock.conn.cur().phase)
	}
	if !tt.HasText("连接失败") || !tt.HasText("old.mqtt.invalid") {
		t.Errorf("没有失败原因; texts %q", tt.Texts())
	}
	if !tt.HasText("地址") {
		t.Errorf("失败之后表单不见了; texts %q", tt.Texts())
	}
}

// 连上以后表单收成一行，工作区出来：订阅、消息、发布。侧栏那一条挂上「已连接」。
func TestConnectedShowsTheWorkspace(t *testing.T) {
	a, tt := connectApp(t, "预发 欧洲")
	connectNow(a, tt)
	if a.mock.conn.cur().phase != connConnected {
		t.Fatalf("phase = %v", a.mock.conn.cur().phase)
	}
	for _, want := range []string{"已连接", "断开", "订阅", "消息", "发布", "发送"} {
		if !tt.HasText(want) {
			t.Errorf("缺少 %q; texts %q", want, tt.Texts())
		}
	}
	if tt.HasText("Client ID") {
		t.Errorf("连上以后表单还摊着; texts %q", tt.Texts())
	}
	if !tt.HasText("已连接") {
		t.Errorf("侧栏没有「已连接」徽标")
	}
}

// 断开后消息流留着、只读；发布不见了，给「重新连接」。重新连接同一条，
// 之前的消息还在。
func TestDroppedKeepsTheMessages(t *testing.T) {
	a, tt := connectApp(t, "预发 欧洲")
	connectNow(a, tt)
	a.mock.conn.cur().pubTopic = "x/y"
	a.mockPublish(time.Now())
	n := len(a.mock.conn.cur().msgs)

	if err := tt.Click("断开"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("已断开") || !tt.HasText("重新连接") {
		t.Fatalf("断开后没有状态; texts %q", tt.Texts())
	}
	if tt.HasText("发送") {
		t.Errorf("断开了还能发布; texts %q", tt.Texts())
	}
	if !tt.HasText("x/y") {
		t.Errorf("断开后消息流被清空了; texts %q", tt.Texts())
	}

	connectNow(a, tt)
	if len(a.mock.conn.cur().msgs) != n {
		t.Errorf("重新连接同一条丢了消息: %d → %d", n, len(a.mock.conn.cur().msgs))
	}
}

// 连另一条：上一条的消息不能冒充这一条的。
func TestConnectingAnotherStartsOver(t *testing.T) {
	a, tt := connectApp(t, "预发 欧洲")
	connectNow(a, tt)
	a.mock.conn.cur().pubTopic = "only/on/eu"
	a.mockPublish(time.Now())

	a.mock.conn.sel = "本地 broker"
	a.mockChooseConn("本地 broker")
	connectNow(a, tt)
	for _, msg := range a.mock.conn.cur().msgs {
		if msg.Topic == "only/on/eu" {
			t.Fatal("上一条连接的消息出现在这一条的流里")
		}
	}
}

// 选中一条订阅，流里只剩它收到的，以及引出它们的发布。
func TestSubscriptionFilterKeepsTheSends(t *testing.T) {
	a, _ := connectApp(t, "预发 欧洲")
	a.mock.conn.cur().msgs = append([]mockMessage(nil), mockMessages...)
	a.mock.conn.cur().subFilter = "devices/+/ota/ack"
	for _, i := range a.mock.conn.cur().shownMessages() {
		msg := a.mock.conn.cur().msgs[i]
		if msg.Dir == "收" && !mockTopicMatch("devices/+/ota/ack", msg.Topic) {
			t.Errorf("过滤之后还有别的订阅收到的 %q", msg.Topic)
		}
	}
	sends := 0
	for _, i := range a.mock.conn.cur().shownMessages() {
		if a.mock.conn.cur().msgs[i].Dir == "发" {
			sends++
		}
	}
	if sends == 0 {
		t.Error("过滤把发出去的消息也藏了：看不到回包是谁引出的")
	}
}

// 发到自己订阅着的主题，broker 会把它送回来：流里一发一收。
func TestPublishToOwnSubscriptionEchoes(t *testing.T) {
	a, tt := connectApp(t, "预发 欧洲")
	connectNow(a, tt)
	before := len(a.mock.conn.cur().msgs)
	a.mock.conn.cur().pubTopic = "devices/SN1/config"
	a.mockPublish(time.Now())
	got := a.mock.conn.cur().msgs[before:]
	if len(got) != 2 || got[0].Dir != "发" || got[1].Dir != "收" {
		t.Errorf("发到订阅着的主题，流里是 %+v", got)
	}
	a.mock.conn.cur().pubTopic = "nobody/listens"
	before = len(a.mock.conn.cur().msgs)
	a.mockPublish(time.Now())
	if len(a.mock.conn.cur().msgs)-before != 1 {
		t.Error("发到没人订阅的主题也收到了回送")
	}
}

// 「存成用例」从一条发布和它之后收到的那条生成；之后没收到就不能存，
// 存的面板占的是详情的位置。
func TestSaveAsCasePairsASendWithItsReply(t *testing.T) {
	a, tt := connectApp(t, "预发 欧洲")
	connectNow(a, tt)
	m := a.mock.conn.cur()
	m.msgSel = 0 // 发 devices/SN123/battery，下一条收 devices/SN123/config
	tt.Frame()
	if err := tt.Click("存成用例"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !m.saving {
		t.Fatal("点了存成用例没有打开面板")
	}
	if !tt.HasText("发布 devices/SN123/battery → 等待 devices/SN123/config") {
		t.Errorf("面板没说清要存的是哪一对; texts %q", tt.Texts())
	}

	m.saving = false
	m.pubTopic = "nobody/listens"
	a.mockPublish(time.Now())
	m.msgSel = len(m.msgs) - 1
	if m.replyTo(m.msgSel) != -1 {
		t.Fatal("前置条件不成立：这条之后不该有回包")
	}
}

func TestMockTopicMatch(t *testing.T) {
	cases := []struct {
		filter, topic string
		want          bool
	}{
		{"a/+/c", "a/b/c", true},
		{"a/+/c", "a/b/d", false},
		{"a/#", "a/b/c", true},
		{"a/b", "a/b/c", false},
		{"a/b/c", "a/b", false},
		{"#", "x", true},
	}
	for _, tc := range cases {
		if got := mockTopicMatch(tc.filter, tc.topic); got != tc.want {
			t.Errorf("mockTopicMatch(%q, %q) = %v", tc.filter, tc.topic, got)
		}
	}
}

// 高级参数默认收着：多数连接只动上面几项。
func TestConnectAdvancedIsFoldedByDefault(t *testing.T) {
	_, tt := connectApp(t, "预发 欧洲")
	for _, want := range []string{"协议版本", "传输", "Client ID", "密码", "会话", "TLS", "遗嘱 · 未设置"} {
		if !tt.HasText(want) {
			t.Errorf("缺少 %q; texts %q", want, tt.Texts())
		}
	}
	if tt.HasText("Keep Alive") {
		t.Errorf("会话组没收着; texts %q", tt.Texts())
	}
}

// 字段按版本换：3.1.1 叫 Clean Session、没有 v5 独有项；5 叫 Clean Start。
func TestConnectFieldsFollowTheVersion(t *testing.T) {
	a, tt := connectApp(t, "预发 欧洲")
	m := a.mock.conn.cur()
	m.groups.session, m.groups.will = true, true

	m.form.protocol = mqttV311
	tt.Frame()
	if !tt.HasText("Clean Session") || !tt.HasText("Keep Alive") {
		t.Errorf("3.1.1 缺会话项; texts %q", tt.Texts())
	}
	for _, v5 := range []string{"Clean Start", "Session Expiry", "Receive Max", "Will Delay", "属性"} {
		if tt.HasText(v5) {
			t.Errorf("3.1.1 出现了 v5 的 %q", v5)
		}
	}

	m.form.protocol = mqttV5
	tt.Frame()
	for _, v5 := range []string{"Clean Start", "Session Expiry", "Receive Max", "Will Delay", "属性"} {
		if !tt.HasText(v5) {
			t.Errorf("5 缺少 %q", v5)
		}
	}
}

// TLS 只在 mqtts / wss 下出现，路径只在 ws / wss 下出现。
func TestConnectFieldsFollowTheTransport(t *testing.T) {
	a, tt := connectApp(t, "本地 broker") // mqtt
	if tt.HasText("TLS") || tt.HasText("路径") {
		t.Errorf("明文 mqtt 出现了 TLS 或路径; texts %q", tt.Texts())
	}
	a.mock.conn.cur().form.transport = transWSS
	tt.Frame()
	if !tt.HasText("TLS") || !tt.HasText("路径") {
		t.Errorf("wss 缺 TLS 或路径; texts %q", tt.Texts())
	}
}

// 切传输时端口跟着换到惯用端口；自己填过的端口不动。
func TestRetargetKeepsAPortTheUserTyped(t *testing.T) {
	cn := newMockConn("", "h", transMQTT, "", "")
	cn.transport = transMQTTS
	cn.retarget(transMQTT)
	if cn.port != "8883" {
		t.Errorf("mqtt → mqtts 端口 = %q, want 8883", cn.port)
	}
	cn.port = "18883"
	old := cn.transport
	cn.transport = transWSS
	cn.retarget(old)
	if cn.port != "18883" {
		t.Errorf("自己填的端口被改成了 %q", cn.port)
	}
	if cn.path != "" || cn.wsPath() != "/mqtt" {
		t.Errorf("wss 的路径留空即默认 /mqtt，得到 path %q wsPath %q", cn.path, cn.wsPath())
	}
}

// 密码默认是圆点，眼睛按钮切明文、再点藏回去。
//
// 测试器读不到输入框里显示的内容，这里只查状态和按钮的切换；圆点本身
// 由工具包的 Password() 负责。
func TestPasswordEyeRevealsIt(t *testing.T) {
	a, tt := connectApp(t, "本地 broker") // 没存密码：眼睛看的是新输的
	if a.mock.conn.cur().showPass || !tt.HasText("显示密码") {
		t.Fatalf("密码默认不是圆点; texts %q", tt.Texts())
	}
	if err := tt.Click("显示密码"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.mock.conn.cur().showPass || !tt.HasText("隐藏密码") {
		t.Errorf("点了眼睛没切成明文; texts %q", tt.Texts())
	}
	if err := tt.Click("隐藏密码"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.mock.conn.cur().showPass {
		t.Error("再点一次没藏回去")
	}
	// 换一条连接，明文不能带过去。
	a.mock.conn.cur().showPass = true
	a.mockChooseConn("已下线的 broker")
	if a.mock.conn.cur().showPass {
		t.Error("换了连接，密码还是明文")
	}
}

// 保存再选回来，高级参数一个不丢。密码跟着这条连接留在内存里（切回来还
// 在），但不进保存的连接：mockConn 没有密码字段，存的就是它。
func TestSavedConnectionKeepsEveryParameter(t *testing.T) {
	a, _ := connectApp(t, "预发 欧洲")
	m := a.mock.conn.cur()
	m.form.keepAlive = "15"
	m.form.willTopic = "devices/x/lwt"
	m.form.expiry = "3600"
	m.pass = "pw"
	a.mockSaveConn()

	a.mockChooseConn("本地 broker")
	a.mockChooseConn("预发 欧洲")
	if m.form.keepAlive != "15" || m.form.willTopic != "devices/x/lwt" || m.form.expiry != "3600" {
		t.Errorf("存了又选回来丢了参数: %+v", m.form)
	}
	if m.pass != "pw" {
		t.Error("切走再切回来，密码没了")
	}
}

// 断开以后能回到表单改参数，改完还能回消息流。没保存的连接在侧栏里没有
// 条目，这是它唯一的回路。
func TestDroppedCanEditTheConnection(t *testing.T) {
	a, tt := connectApp(t, "预发 欧洲")
	connectNow(a, tt)
	a.mockDisconnect()
	tt.Frame()
	if err := tt.Click("编辑连接"); err != nil {
		t.Fatalf("断开后没有「编辑连接」; texts %q", tt.Texts())
	}
	tt.Frame()
	if !tt.HasText("Client ID") || !tt.HasText("返回消息流") {
		t.Fatalf("没回到表单; texts %q", tt.Texts())
	}
	if err := tt.Click("返回消息流"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("重新连接") || tt.HasText("Client ID") {
		t.Errorf("没回到消息流; texts %q", tt.Texts())
	}
}

// 连着的时候不给改：先断开。
func TestConnectedHasNoEdit(t *testing.T) {
	a, tt := connectApp(t, "预发 欧洲")
	connectNow(a, tt)
	if tt.HasText("编辑连接") {
		t.Errorf("连着还能编辑; texts %q", tt.Texts())
	}
}

// 重新连接时页面停在消息流上，状态写在顶栏，不闪回表单。
func TestReconnectStaysOnTheStream(t *testing.T) {
	a, tt := connectApp(t, "预发 欧洲")
	connectNow(a, tt)
	a.mockDisconnect()
	tt.Frame()
	if err := tt.Click("重新连接"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tt.HasText("Client ID") {
		t.Fatalf("重新连接闪回了表单; texts %q", tt.Texts())
	}
	if !tt.HasText("连接中…") || !tt.HasText("devices/SN123/battery") {
		t.Errorf("重新连接时顶栏没有状态或消息不见了; texts %q", tt.Texts())
	}
	// 取消重连回到「已断开」，而不是一张空表单。
	if err := tt.Click("取消"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.mock.conn.cur().phase != connDropped || !tt.HasText("重新连接") {
		t.Errorf("取消重连之后 phase=%v; texts %q", a.mock.conn.cur().phase, tt.Texts())
	}
}

// 重连失败：原因写在顶栏，消息流还在——断开那一刻的消息正是要查的证据。
func TestFailedReconnectKeepsTheStream(t *testing.T) {
	a, tt := connectApp(t, "预发 欧洲")
	connectNow(a, tt)
	a.mockDisconnect()
	a.mock.conn.cur().form.host = "eu-stg.mqtt.invalid" // 让它连不上，地址变了先不管
	a.mock.conn.cur().liveForm.host = "eu-stg.mqtt.invalid"
	connectNow(a, tt)
	if a.mock.conn.cur().phase != connFailed {
		t.Fatalf("phase = %v", a.mock.conn.cur().phase)
	}
	if tt.HasText("Client ID") || !tt.HasText("devices/SN123/battery") || !tt.HasText("连接失败") {
		t.Errorf("重连失败把消息流换成了表单或没说原因; texts %q", tt.Texts())
	}
	if !tt.HasText("编辑连接") || !tt.HasText("重新连接") {
		t.Errorf("重连失败后没有出路; texts %q", tt.Texts())
	}
}

// 只改了地址以外的参数：重连后消息接着记。改了地址：从头开始，旧 broker
// 的消息不能冒充新 broker 的回包。
func TestEditingTheAddressStartsTheStreamOver(t *testing.T) {
	a, tt := connectApp(t, "预发 欧洲")
	connectNow(a, tt)
	m := a.mock.conn.cur()
	m.pubTopic = "kept/after/edit"
	a.mockPublish(time.Now())

	a.mockDisconnect()
	m.editing = true
	m.form.keepAlive = "15"
	tt.Frame()
	if !tt.HasText("地址没改，连接后消息流接着记") {
		t.Errorf("没说清消息流会怎样; texts %q", tt.Texts())
	}
	connectNow(a, tt)
	if !hasTopic(m.msgs, "kept/after/edit") {
		t.Fatal("只改了 Keep Alive，消息流被清空了")
	}

	a.mockDisconnect()
	m.editing = true
	m.form.port = "18883"
	tt.Frame()
	if !tt.HasText("地址改了，连接后消息流从头开始") {
		t.Errorf("改了地址没提醒; texts %q", tt.Texts())
	}
	connectNow(a, tt)
	if hasTopic(m.msgs, "kept/after/edit") {
		t.Error("改了地址，旧 broker 的消息还在流里")
	}
}

// 改了参数又回到消息流、还没连：顶栏的地址行写的是连着的那份，另起一行
// 说明重新连接会用改过的那份。
func TestHeaderShowsTheLiveAddress(t *testing.T) {
	a, tt := connectApp(t, "预发 欧洲")
	connectNow(a, tt)
	a.mockDisconnect()
	a.mock.conn.cur().form.host = "half.typed"
	tt.Frame()
	if !tt.HasText("mqtts://eu-stg.mqtt.example.com:8883 · MQTT 5 · dev") {
		t.Errorf("顶栏的地址不是连着的那份; texts %q", tt.Texts())
	}
	if !tt.HasText("地址改成了 mqtts://half.typed:8883，重新连接后消息流从头开始") {
		t.Errorf("没提醒重新连接会用改过的地址; texts %q", tt.Texts())
	}
	a.mock.conn.cur().form.host = "eu-stg.mqtt.example.com"
	a.mock.conn.cur().form.keepAlive = "15"
	tt.Frame()
	if !tt.HasText("参数改过了，重新连接时生效") {
		t.Errorf("改了非地址参数没提醒; texts %q", tt.Texts())
	}
}

func hasTopic(msgs []mockMessage, topic string) bool {
	for _, msg := range msgs {
		if msg.Topic == topic {
			return true
		}
	}
	return false
}

// 连接页不挂「草图」横幅：表单和消息流两种样子都不挂。
func TestConnectHasNoMockBanner(t *testing.T) {
	a, tt := connectApp(t, "预发 欧洲")
	if tt.HasText(msgMockNotice()) {
		t.Error("表单页还挂着草图横幅")
	}
	connectNow(a, tt)
	if tt.HasText(msgMockNotice()) {
		t.Error("消息流页还挂着草图横幅")
	}
}

// 点标题改名：Enter 提交，侧栏、选中、正连着的那条一起改名。
func TestRenameByClickingTheTitle(t *testing.T) {
	a, tt := connectApp(t, "预发 欧洲")
	m := a.mock.conn.cur()
	if err := tt.Click("重命名连接"); err != nil {
		t.Fatalf("标题不能点; texts %q", tt.Texts())
	}
	tt.Frame()
	if !m.renaming {
		t.Fatal("点了标题没进入改名")
	}
	// 输入框打开后文本归它自己管，直接改 nameDraft 会被它写回去：照真人
	// 那样全选、打字。
	tt.Frame()
	tt.TypeKey(ui.Cmd, ui.KeyA, "")
	tt.Type("欧洲 staging")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if m.renaming || a.mock.conn.title(m.id) != "欧洲 staging" || m.form.Name != "欧洲 staging" {
		t.Fatalf("Enter 没提交: renaming=%v title=%q name=%q", m.renaming, a.mock.conn.title(m.id), m.form.Name)
	}
	if !tt.HasText("欧洲 staging") || tt.HasText("预发 欧洲") {
		t.Errorf("侧栏或标题没跟着改; texts %q", tt.Texts())
	}
}

// 正连着的那条改名：会话跟着走，不会因为名字变了就认不出自己的消息流。
func TestRenamingTheLiveConnectionKeepsItsSession(t *testing.T) {
	a, tt := connectApp(t, "预发 欧洲")
	connectNow(a, tt)
	a.mockDisconnect()
	m := a.mock.conn.cur()
	m.editing = true
	a.mockStartRename()
	m.nameDraft = "欧洲"
	a.mockCommitRename()
	if a.mock.conn.title(m.id) != "欧洲" || !m.hasSession() || a.mock.conn.cur() != m {
		t.Errorf("改名把会话丢了: title=%q hasSession=%v", a.mock.conn.title(m.id), m.hasSession())
	}
}

// 重名不提交：框里写着原因，还停在改名里。
func TestRenameRejectsADuplicate(t *testing.T) {
	a, tt := connectApp(t, "预发 欧洲")
	m := a.mock.conn.cur()
	a.mockStartRename()
	m.nameDraft = "本地 broker"
	a.mockCommitRename()
	tt.Frame()
	if !m.renaming || a.mock.conn.title(m.id) != "预发 欧洲" {
		t.Fatalf("重名也提交了: renaming=%v title=%q", m.renaming, a.mock.conn.title(m.id))
	}
	if !tt.HasText("已有同名连接「本地 broker」") {
		t.Errorf("没说为什么不行; texts %q", tt.Texts())
	}
}

// 新连接先起名再保存：存下来的就是这个名字。和已有的重名时不存，转去改名。
func TestNewConnectionTakesItsNameOnSave(t *testing.T) {
	a, tt := connectApp(t, "")
	m := a.mock.conn.cur()
	if !tt.HasText("新连接") {
		t.Fatalf("新连接的标题不对; texts %q", tt.Texts())
	}
	m.form.host = "broker.local" // 存下来的连接要有地址
	a.mockStartRename()
	m.nameDraft = "本地 broker"
	a.mockCommitRename()
	if m.renaming || m.form.Name != "本地 broker" {
		t.Fatal("没保存的连接改名不该查重：它还不在列表里")
	}
	a.mockSaveConn()
	tt.Frame()
	if !m.renaming || !tt.HasText("已有同名连接「本地 broker」") || len(a.mock.conn.saved) != len(mockConns) {
		t.Fatalf("重名也存了: saved=%d; texts %q", len(a.mock.conn.saved), tt.Texts())
	}
	m.nameDraft = "我的 broker"
	a.mockCommitRename()
	a.mockSaveConn()
	if !a.mock.conn.isSaved(m.id) || a.mock.conn.title(m.id) != "我的 broker" || len(a.mock.conn.saved) != len(mockConns)+1 {
		t.Errorf("存下来的名字不对: title=%q saved=%d", a.mock.conn.title(m.id), len(a.mock.conn.saved))
	}
}

// 改名输入框的左边框要画得出来。它带负外边距好让字和标题原位对齐，表单
// 的滚动区会把伸出去的那截裁掉——裁了以后左边框没了，光标贴在被切的边上。
// 按文字位置查不出来（文字没被裁），所以查像素。
func TestRenameInputIsNotClippedOnTheLeft(t *testing.T) {
	a, _ := connectApp(t, "")
	tt := ui.NewTester(a.view, 1100, 640)
	if err := tt.Click("重命名连接"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	r, ok := tt.Find("连接名")
	if !ok {
		t.Fatal("找不到改名输入框")
	}
	// Find 给的是裁过的矩形：被裁时它的左缘就是裁剪线，那一列是框里的
	// 底色而不是边框。所以比的是最左一列和往里三列：边框在，两者不同。
	img := tt.Image()
	x, y := int(r.X), int(r.Y+r.H/2)
	edge, inside := img.RGBAAt(x, y), img.RGBAAt(x+3, y)
	if edge == inside {
		t.Errorf("输入框最左一列 (x=%d) 和框里同色 %+v：左边框被裁掉了", x, edge)
	}
}

// 没保存的连接连上以后，顶栏给「保存连接」：就地起名（默认是地址），存完
// 会话不断、消息不清，侧栏多出这一项，按钮消失。
func TestSaveFromTheSession(t *testing.T) {
	a, tt := connectApp(t, "")
	a.mock.conn.cur().form.host = "mqtt.example.com"
	connectNow(a, tt)
	m := a.mock.conn.cur()
	n := len(m.msgs)
	if err := tt.Click("保存连接"); err != nil {
		t.Fatalf("顶栏没有「保存连接」; texts %q", tt.Texts())
	}
	tt.Frame()
	if !m.naming || m.namingDraft != "mqtt.example.com" {
		t.Fatalf("没打开起名框或默认名不是地址: naming=%v draft=%q", m.naming, m.namingDraft)
	}
	tt.Frame()
	tt.TypeKey(ui.Cmd, ui.KeyA, "")
	tt.Type("我的 broker")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if m.naming || !a.mock.conn.isSaved(m.id) || a.mock.conn.title(m.id) != "我的 broker" {
		t.Fatalf("没存上: naming=%v title=%q", m.naming, a.mock.conn.title(m.id))
	}
	if m.phase != connConnected || len(m.msgs) != n || !m.showsSession() {
		t.Errorf("存的时候会话断了或消息没了: phase=%v msgs %d→%d", m.phase, n, len(m.msgs))
	}
	if tt.HasText("保存连接") {
		t.Error("存过了按钮还在")
	}
	if !tt.HasText("我的 broker") {
		t.Errorf("侧栏没有新存的这一项; texts %q", tt.Texts())
	}
}

// 起名和已有的重名：不存，原因写在框旁边；取消就收起。
func TestSaveFromTheSessionRejectsADuplicate(t *testing.T) {
	a, tt := connectApp(t, "")
	connectNow(a, tt)
	m := a.mock.conn.cur()
	a.mockStartNaming()
	m.namingDraft = "本地 broker"
	a.mockCommitNaming()
	tt.Frame()
	if !m.naming || len(a.mock.conn.saved) != len(mockConns) {
		t.Fatal("重名也存了")
	}
	if !tt.HasText("已有同名连接「本地 broker」") {
		t.Errorf("没说为什么不行; texts %q", tt.Texts())
	}
	if err := tt.Click("取消"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if m.naming {
		t.Error("取消没收起起名框")
	}
}

// 存的是连着的那份参数，不是表单里改了一半的。
func TestSaveFromTheSessionSavesTheLiveParameters(t *testing.T) {
	a, tt := connectApp(t, "")
	connectNow(a, tt)
	m := a.mock.conn.cur()
	a.mockDisconnect()
	m.form.keepAlive = "5" // 编辑过又返回消息流，还没重连
	a.mockStartNaming()
	m.namingDraft = "x"
	a.mockCommitNaming()
	if got := a.mock.conn.saved[len(a.mock.conn.saved)-1]; got.keepAlive != m.liveForm.keepAlive {
		t.Errorf("存下来的 Keep Alive = %v，want 连着的 %v", got.keepAlive, m.liveForm.keepAlive)
	}
}

// 已保存的连接在消息流页没有「保存连接」；表单页的按钮叫「保存修改」，
// 新连接的叫「保存连接」。
func TestSaveButtonsByConnection(t *testing.T) {
	a, tt := connectApp(t, "预发 欧洲")
	if !tt.HasText("保存修改") || tt.HasText("保存连接") {
		t.Errorf("已保存连接的表单按钮不对; texts %q", tt.Texts())
	}
	connectNow(a, tt)
	if tt.HasText("保存连接") || tt.HasText("保存修改") {
		t.Errorf("已保存的连接在消息流页还有保存按钮; texts %q", tt.Texts())
	}
	_, tt2 := connectApp(t, "")
	if !tt2.HasText("保存连接") {
		t.Errorf("新连接的表单没有「保存连接」; texts %q", tt2.Texts())
	}
}

// --- 多条连接同时在线 -----------------------------------------------------

// 连了一条再连另一条：两条都连着，前一条的消息原样在。
func TestTwoConnectionsLiveAtOnce(t *testing.T) {
	a, tt := connectApp(t, "预发 欧洲")
	connectNow(a, tt)
	eu := a.mock.conn.cur()
	eu.pubTopic = "only/on/eu"
	a.mockPublish(time.Now())
	n := len(eu.msgs)

	a.mockChooseConn("本地 broker")
	connectNow(a, tt)
	local := a.mock.conn.cur()
	if eu.phase != connConnected || local.phase != connConnected {
		t.Fatalf("没有同时在线: eu=%v local=%v", eu.phase, local.phase)
	}
	if len(eu.msgs) != n {
		t.Errorf("连另一条把这一条的消息动了: %d → %d", n, len(eu.msgs))
	}
	if hasTopic(local.msgs, "only/on/eu") {
		t.Error("另一条连接的消息串到了这一条")
	}
	// 切回去看到的就是它自己的会话。
	a.mockChooseConn("预发 欧洲")
	tt.Frame()
	if !tt.HasText("only/on/eu") || !tt.HasText("断开") {
		t.Errorf("切回来不是它的会话; texts %q", tt.Texts())
	}
}

// 没保存的连接连着时切走，侧栏里还点得回来。原来它不在侧栏里，切走就丢了。
func TestUnsavedLiveConnectionStaysReachable(t *testing.T) {
	a, tt := connectApp(t, "")
	connectNow(a, tt)
	draft := a.mock.conn.sel
	if err := tt.Click("预发 欧洲"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("新连接") || !tt.HasText("未保存") {
		t.Fatalf("侧栏里没有那条未保存的连接; texts %q", tt.Texts())
	}
	if err := tt.Click("新连接"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.mock.conn.sel != draft || !tt.HasText("断开") {
		t.Errorf("没回到那条连接的会话: sel=%q; texts %q", a.mock.conn.sel, tt.Texts())
	}
}

// 「所有连接」右边的 +：一条空白的未保存连接，选中它。一个字没动就切走，它自己消失；
// 动过的留着。
func TestNewConnection(t *testing.T) {
	a, tt := connectApp(t, "预发 欧洲")
	before := len(a.mock.conn.ids())
	if err := tt.Click("新建连接"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	m := a.mock.conn
	if len(m.ids()) != before+1 || m.isSaved(m.sel) || m.cur().form.host != "" {
		t.Fatalf("没开出一条空白的新连接: ids=%v sel=%q", m.ids(), m.sel)
	}
	blank := m.sel
	a.mockChooseConn("本地 broker")
	if a.mock.conn.session(blank) != nil {
		t.Error("没动过的新连接切走后还留着")
	}

	a.mockNewConn()
	typed := a.mock.conn.sel
	a.mock.conn.cur().form.host = "dev.local"
	a.mockChooseConn("本地 broker")
	if a.mock.conn.session(typed) == nil {
		t.Error("填过东西的新连接切走就没了")
	}
}

// 侧栏每一项带一颗状态点，点的名字就是状态；从没连过的不带。
func TestSidebarShowsEachConnectionsState(t *testing.T) {
	a, tt := connectApp(t, "预发 欧洲")
	connectNow(a, tt)
	a.mockChooseConn("已下线的 broker")
	connectNow(a, tt) // 连不上
	a.mockChooseConn("本地 broker")
	tt.Frame()
	for _, want := range []string{"已连接", "连接失败"} {
		if _, ok := tt.Find(want); !ok {
			t.Errorf("侧栏缺 %q 的状态点; texts %q", want, tt.Texts())
		}
	}
	for _, gone := range []string{"已断开", "连接中"} {
		if _, ok := tt.Find(gone); ok {
			t.Errorf("侧栏有不该有的状态 %q", gone)
		}
	}
}

// 状态不再挤名字：默认窗口宽度下「已下线的 broker」连接失败时也整个显示。
func TestSidebarNamesAreNotCutByTheState(t *testing.T) {
	a, _ := connectApp(t, "已下线的 broker")
	tt := ui.NewTester(a.view, 960, 640)
	connectNow(a, tt)
	tt.Frame()
	if !tt.HasText("已下线的 broker") {
		t.Fatalf("侧栏里没有这条连接; texts %q", tt.Texts())
	}
	r, _ := tt.Find("连接失败")
	n, _ := tt.Find("已下线的 broker")
	if r.X < n.X+n.W {
		t.Errorf("状态点 (x=%v) 压在名字 (到 x=%v) 上：名字被挤了", r.X, n.X+n.W)
	}
}

// 删除：没保存的直接丢；保存的先问，确认了才删，连着的一并断开。
func TestDeleteConnection(t *testing.T) {
	a, tt := connectApp(t, "预发 欧洲")
	connectNow(a, tt)
	a.mockDeleteConn("预发 欧洲")
	tt.Frame()
	if !a.mock.conn.isSaved("预发 欧洲") {
		t.Fatal("没问就把保存的连接删了")
	}
	if !tt.HasText("删除连接「预发 欧洲」？") || !tt.HasText("删了不能恢复；它正连着，会先断开") {
		t.Fatalf("没有确认; texts %q", tt.Texts())
	}
	if err := tt.Click("删除"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.mock.conn.isSaved("预发 欧洲") || a.mock.conn.session("预发 欧洲") != nil {
		t.Error("确认了还没删")
	}

	a.mockNewConn()
	a.mock.conn.cur().form.host = "x"
	draft := a.mock.conn.sel
	a.mockDeleteConn(draft)
	if a.mock.conn.session(draft) != nil || a.delAsk.open {
		t.Error("没保存的连接删的时候不该问")
	}
}

// 地址相同就是同一个 broker：一条发布，另一条订阅着就收到。地址不同的收不到。
func TestConnectionsOnOneBrokerHearEachOther(t *testing.T) {
	a, tt := connectApp(t, "预发 欧洲")
	connectNow(a, tt)
	device := a.mock.conn.cur()

	// 第二条连同一个 broker，扮后端。
	a.mockNewConn()
	backend := a.mock.conn.cur()
	backend.form = device.form
	backend.form.Name, backend.form.ID = "", backend.id
	connectNow(a, tt)
	backend.subs = []mockSub{{Topic: "devices/+/up", QoS: 1}}

	// 第三条连别的 broker，同样的订阅。
	a.mockChooseConn("本地 broker")
	connectNow(a, tt)
	other := a.mock.conn.cur()
	other.subs = []mockSub{{Topic: "devices/+/up", QoS: 1}}

	a.mockChooseConn("预发 欧洲")
	device.pubTopic = "devices/SN1/up"
	a.mockPublish(time.Now())
	if !hasTopic(backend.msgs, "devices/SN1/up") {
		t.Error("同一个 broker 上订阅着的连接没收到")
	}
	if hasTopic(other.msgs, "devices/SN1/up") {
		t.Error("别的 broker 上的连接也收到了")
	}
	if hasTopic(device.msgs[len(device.msgs)-1:], "devices/SN1/up") && device.msgs[len(device.msgs)-1].Dir != "发" {
		t.Error("自己没订阅，却收到了自己发的")
	}
}

// 切走时改名框收起：回来不该还开着，更不该在失焦时偷偷提交。
func TestLeavingCancelsRename(t *testing.T) {
	a, _ := connectApp(t, "预发 欧洲")
	eu := a.mock.conn.cur()
	a.mockStartRename()
	eu.nameDraft = "半截"
	a.mockChooseConn("本地 broker")
	if eu.renaming || a.mock.conn.title("预发 欧洲") != "预发 欧洲" {
		t.Errorf("切走后改名框还开着或改了名: renaming=%v title=%q", eu.renaming, a.mock.conn.title("预发 欧洲"))
	}
}

// --- 侧栏里的改名与菜单 ---------------------------------------------------

// sideDoubleClick double-clicks the sidebar row showing name.
func sideDoubleClick(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	r, ok := tt.Find(name)
	if !ok {
		t.Fatalf("侧栏里没有 %q; texts %q", name, tt.Texts())
	}
	x, y := r.X+r.W/2, r.Y+r.H/2
	tt.ClickAt(x, y)
	tt.ClickAt(x, y)
	tt.Frame()
}

// 双击侧栏里的连接，名字原地变成输入框；Enter 改名，标题和侧栏一起变。
func TestDoubleClickRenamesInTheSidebar(t *testing.T) {
	a, tt := connectApp(t, "预发 欧洲")
	sideDoubleClick(t, tt, "本地 broker")
	if a.mock.conn.sideRename != "本地 broker" {
		t.Fatalf("双击没进入改名: sideRename=%q", a.mock.conn.sideRename)
	}
	tt.Frame()
	tt.TypeKey(ui.Cmd, ui.KeyA, "")
	tt.Type("本机")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if a.mock.conn.sideRename != "" || a.mock.conn.title("本地 broker") != "本机" {
		t.Fatalf("Enter 没改名: sideRename=%q title=%q", a.mock.conn.sideRename, a.mock.conn.title("本地 broker"))
	}
	if !tt.HasText("本机") || tt.HasText("本地 broker") {
		t.Errorf("侧栏没跟着改; texts %q", tt.Texts())
	}
}

// Esc 放弃；重名不让改，原因写在框下。
func TestSidebarRenameEscAndDuplicate(t *testing.T) {
	a, tt := connectApp(t, "预发 欧洲")
	sideDoubleClick(t, tt, "本地 broker")
	tt.Frame()
	tt.Type("xx")
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.mock.conn.sideRename != "" || a.mock.conn.title("本地 broker") != "本地 broker" {
		t.Fatalf("Esc 没放弃: sideRename=%q title=%q", a.mock.conn.sideRename, a.mock.conn.title("本地 broker"))
	}

	a.mockStartSideRename("本地 broker")
	a.mock.conn.sideDraft = "预发 欧洲"
	a.mockCommitSideRename()
	tt.Frame()
	if a.mock.conn.sideRename != "本地 broker" || !tt.HasText("已有同名连接「预发 欧洲」") {
		t.Errorf("重名也改了或没说原因; texts %q", tt.Texts())
	}
}

// 菜单：连接或断开（按状态二选一）、复制、重命名、删除。右键和「⋯」是同一份。
// 没有「编辑」：单击这一行就是表单，连着时又不给改，放了要么重复要么骗人。
func TestConnectionMenu(t *testing.T) {
	a, tt := connectApp(t, "预发 欧洲")
	connectNow(a, tt)
	// 看着一条没连的：内容区就没有顶栏的「断开」，画出来的「断开」只会是
	// 菜单里的那个。
	a.mockChooseConn("本地 broker")
	tt.Frame()
	// 菜单画在窗口里（PopoverMenu），不是系统菜单：查的是画出来的字。
	if err := tt.RightClick("预发 欧洲"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tt.Menu() != nil {
		t.Errorf("弹出的是系统菜单 %v，应画在窗口里", tt.Menu())
	}
	if got := menuLabels(tt); strings.Join(got, ",") != "断开,复制,重命名,删除" {
		t.Errorf("连着的连接菜单 = %q", got)
	}
	if err := tt.Click("断开"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.mock.conn.session("预发 欧洲").phase != connDropped {
		t.Error("菜单的断开没断开")
	}

	// 断开过的：连回去叫「重新连接」，和顶栏那个按钮同名。
	if err := tt.RightClick("预发 欧洲"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := menuLabels(tt); strings.Join(got, ",") != "重新连接,复制,重命名,删除" {
		t.Errorf("断开的连接菜单 = %q", got)
	}
	if err := tt.Click("重新连接"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if ph := a.mock.conn.session("预发 欧洲").phase; ph != connConnecting {
		t.Errorf("菜单的重新连接没在连: phase %v", ph)
	}
	if a.mock.conn.sel != "本地 broker" {
		t.Errorf("从菜单连别的连接，把看着的换成了 %q", a.mock.conn.sel)
	}

	// 没连过的：连接、复制、重命名、删除。
	if err := tt.RightClick("已下线的 broker"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := menuLabels(tt); strings.Join(got, ",") != "连接,复制,重命名,删除" {
		t.Errorf("没连过的连接菜单 = %q", got)
	}
	if err := tt.Click("重命名"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.mock.conn.sideRename != "已下线的 broker" {
		t.Errorf("菜单的重命名没打开改名: %q", a.mock.conn.sideRename)
	}
}

// menuLabels is the items of the connection menu that shows, in order: the
// texts drawn after the menu's own label, each item once (a row is labeled
// with its text and also draws it).
func menuLabels(tt *ui.Tester) []string {
	items := map[string]bool{"连接": true, "重新连接": true, "断开": true, "复制": true, "重命名": true, "删除": true}
	var out []string
	in := false
	for _, s := range tt.Texts() {
		switch {
		case s == "连接操作":
			in = true
		case in && items[s] && (len(out) == 0 || out[len(out)-1] != s):
			out = append(out, s)
		}
	}
	return out
}

// 复制：一条未保存的副本，参数和密码照搬，ClientID 换新的——同一个 broker
// 上两个一样的 ClientID 会互相踢下线。打开它的表单，不自动连；没动过就切走，
// 和新建的一样不留。
func TestCopyConnection(t *testing.T) {
	a, tt := connectApp(t, "本地 broker")
	m := &a.mock.conn
	src := *m.session("预发 欧洲")
	if err := tt.RightClick("预发 欧洲"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("复制"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	cp := m.cur()
	if m.isSaved(cp.id) || cp.id == "预发 欧洲" {
		t.Fatalf("副本应是一条新的未保存连接，选中的是 %q", cp.id)
	}
	if cp.form.Name != "预发 欧洲 副本" {
		t.Errorf("副本名 %q", cp.form.Name)
	}
	if cp.form.host != src.form.host || cp.form.username != src.form.username || cp.form.transport != src.form.transport {
		t.Errorf("参数没照搬: %+v", cp.form)
	}
	if cp.form.clientID == src.form.clientID || !strings.HasPrefix(cp.form.clientID, "buoy-") {
		t.Errorf("ClientID 没换: %q", cp.form.clientID)
	}
	if cp.pass != "stg-9f3k2-secret" || cp.passKept {
		t.Errorf("密码没带过来: pass=%q kept=%v", cp.pass, cp.passKept)
	}
	if _, ok := m.secrets[cp.id]; ok {
		t.Error("副本还没保存，密码就进了钥匙串")
	}
	if cp.phase != connIdle || cp.showsSession() {
		t.Errorf("副本不该自己连: phase %v", cp.phase)
	}

	// 再复制一次：名字不和上一个副本撞。
	cp.form.host = "changed" // 动过，切走也留着
	a.mockCopyConn("预发 欧洲")
	if n := m.cur().form.Name; n != "预发 欧洲 副本 2" {
		t.Errorf("第二个副本名 %q", n)
	}
	second := m.sel
	a.mockChooseConn("本地 broker")
	if m.session(second) != nil {
		t.Error("没动过的副本切走后还留着")
	}
	if m.session(cp.id) == nil {
		t.Error("改过的副本切走就没了")
	}
}

// 指针划过侧栏的连接时，哪一行都不许变高：悬停时出现的「⋯」原来比一行字
// 高，指到哪行哪行就撑高几像素，下面的行跟着跳。
func TestHoverDoesNotMoveTheConnections(t *testing.T) {
	a, tt := connectApp(t, "预发 欧洲")
	connectNow(a, tt)
	names := []string{"本地 broker", "预发 欧洲", "已下线的 broker"}
	at := func() []float32 {
		var ys []float32
		for _, n := range names {
			r, _ := tt.Find(n)
			ys = append(ys, r.Y)
		}
		return ys
	}
	tt.Move(600, 400)
	tt.Frame()
	before := at()
	for _, n := range names[:3] {
		r, _ := tt.Find(n)
		tt.Move(r.X+r.W/2, r.Y+r.H/2)
		tt.Frame()
		tt.Frame()
		if _, ok := tt.Find("更多操作 " + n); !ok {
			t.Fatalf("悬停「%s」没有「⋯」", n)
		}
		for i, y := range at() {
			if y != before[i] {
				t.Errorf("悬停「%s」时「%s」从 y=%.2f 挪到了 %.2f", n, names[i], before[i], y)
			}
		}
	}
}

// 「⋯」只在悬停时出现，占状态点的位置。
func TestMoreButtonShowsOnHover(t *testing.T) {
	a, tt := connectApp(t, "预发 欧洲")
	connectNow(a, tt)
	if _, ok := tt.Find("更多操作 本地 broker"); ok {
		t.Fatal("没悬停就有「⋯」")
	}
	r, _ := tt.Find("本地 broker")
	tt.Move(r.X+r.W/2, r.Y+r.H/2)
	tt.Frame()
	tt.Frame()
	if _, ok := tt.Find("更多操作 本地 broker"); !ok {
		t.Errorf("悬停了没有「⋯」")
	}
	_ = a
}

// 发送框是一个输入框：正文里按 ⌘↵ 就发，和点「发送」一样；没填主题不发。
func TestComposerSendsOnCmdEnter(t *testing.T) {
	a, tt := connectApp(t, "预发 欧洲")
	connectNow(a, tt)
	s := a.mock.conn.cur()
	n := len(s.msgs)
	if err := tt.Click("消息内容"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyEnter)
	tt.Frame()
	if len(s.msgs) != n+1 || s.msgs[len(s.msgs)-1].Topic != s.pubTopic {
		t.Fatalf("⌘↵ 没发出去: %d → %d", n, len(s.msgs))
	}

	s.pubTopic = "  "
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyEnter)
	tt.Frame()
	if len(s.msgs) != n+1 {
		t.Error("主题是空的也发了")
	}
}

// 点「⋯」开的菜单：整个落在侧栏里（不盖到内容区），指针从按钮移进菜单
// 时不消失，能点到里面的项。
func TestMoreMenuStaysInTheSidebarAndCanBeChosen(t *testing.T) {
	a, tt := connectApp(t, "预发 欧洲")
	connectNow(a, tt)
	a.mockChooseConn("本地 broker") // 内容区没有顶栏的「断开」
	tt.Frame()
	row, _ := tt.Find("预发 欧洲")
	tt.Move(row.X+row.W/2, row.Y+row.H/2)
	tt.Frame()
	tt.Frame()
	if err := tt.Click("更多操作 预发 欧洲"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	menu, ok := tt.Find("连接操作")
	if !ok {
		t.Fatalf("点了「⋯」没有菜单: %q", tt.Texts())
	}
	if side := a.sidebarW(); menu.X < 0 || menu.X+menu.W > side {
		t.Errorf("菜单 x=[%.0f, %.0f] 出了侧栏 [0, %.0f]", menu.X, menu.X+menu.W, side)
	}

	// 指针离开那一行、走进菜单：一步一步挪过去，每一步都画一帧。
	item, ok := tt.Find("断开")
	if !ok {
		t.Fatalf("菜单里没有断开: %q", tt.Texts())
	}
	tx, ty := item.X+item.W/2, item.Y+item.H/2
	for i := 1; i <= 5; i++ {
		f := float32(i) / 5
		tt.Move(row.X+row.W/2+(tx-row.X-row.W/2)*f, row.Y+row.H/2+(ty-row.Y-row.H/2)*f)
		tt.Frame()
		if _, ok := tt.Find("连接操作"); !ok {
			t.Fatalf("指针移向菜单的第 %d 步菜单没了", i)
		}
	}
	tt.ClickAt(tx, ty)
	tt.Frame()
	if a.mock.conn.session("预发 欧洲").phase != connDropped {
		t.Error("点菜单里的断开没断开")
	}
	if _, ok := tt.Find("连接操作"); ok {
		t.Error("选了一项菜单还开着")
	}
}

// 侧栏多宽，「⋯」的菜单都右对齐「⋯」、整个落在侧栏里。侧栏拖到最窄时，
// 菜单左边曾经离窗口左缘不到 4，库就把它整个翻到右边、盖到内容区上——
// 默认宽度下看不出来，所以三种宽度都要查。
func TestMoreMenuFitsAnySidebarWidth(t *testing.T) {
	for _, w := range []float32{minSidebarWidth, defaultSidebarWidth, maxSidebarWidth} {
		a, tt := connectApp(t, "预发 欧洲")
		a.sidebarWidth = w
		tt.Frame()
		row, _ := tt.Find("已下线的 broker")
		tt.Move(row.X+row.W/2, row.Y+row.H/2)
		tt.Frame()
		tt.Frame()
		more, ok := tt.Find("更多操作 已下线的 broker")
		if !ok {
			t.Fatalf("侧栏 %.0f 宽：悬停没有「⋯」", w)
		}
		if err := tt.Click("更多操作 已下线的 broker"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		menu, ok := tt.Find("连接操作")
		if !ok {
			t.Fatalf("侧栏 %.0f 宽：点了「⋯」没有菜单", w)
		}
		if menu.X < 0 || menu.X+menu.W > w {
			t.Errorf("侧栏 %.0f 宽：菜单 [%.0f, %.0f] 出了侧栏", w, menu.X, menu.X+menu.W)
		}
		if r := more.X + more.W; menu.X+menu.W != r {
			t.Errorf("侧栏 %.0f 宽：菜单右边 %.0f 没对齐「⋯」的右边 %.0f", w, menu.X+menu.W, r)
		}
	}
}

// 菜单开着时上下键挪高亮、回车选中；方向键不能漏给侧栏去换选中的连接。
func TestMoreMenuKeys(t *testing.T) {
	a, tt := connectApp(t, "预发 欧洲")
	connectNow(a, tt)
	a.mockChooseConn("本地 broker")
	tt.Frame()
	row, _ := tt.Find("预发 欧洲")
	tt.Move(row.X+row.W/2, row.Y+row.H/2)
	tt.Frame()
	tt.Frame()
	if err := tt.Click("更多操作 预发 欧洲"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	m := &a.mock.conn
	if m.menu.hi != -1 {
		t.Fatalf("刚打开就高亮了第 %d 项", m.menu.hi)
	}
	// 断开、复制、重命名、删除：下键走到最后停住，上键一路回到断开。
	for i, want := range []int{0, 1, 2, 3, 3} {
		tt.Key(0, ui.KeyDown)
		tt.Frame()
		if m.menu.hi != want {
			t.Fatalf("第 %d 次下键后高亮 %d，应为 %d", i+1, m.menu.hi, want)
		}
	}
	for _, want := range []int{2, 1, 0, 0} {
		tt.Key(0, ui.KeyUp)
		tt.Frame()
		if m.menu.hi != want {
			t.Fatalf("上键后高亮 %d，应为 %d", m.menu.hi, want)
		}
	}
	if m.sel != "本地 broker" {
		t.Fatalf("方向键漏给了侧栏，选中变成了 %q", m.sel)
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if m.session("预发 欧洲").phase != connDropped {
		t.Error("回车没选中断开")
	}
	if m.menu.owner != "" {
		t.Error("选了一项菜单还开着")
	}

	// 上键从没有高亮开始，落在最后一项；Esc 关掉。
	tt.Move(row.X+row.W/2, row.Y+row.H/2)
	tt.Frame()
	if err := tt.Click("更多操作 预发 欧洲"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Key(0, ui.KeyUp)
	tt.Frame()
	if m.menu.hi != 3 { // 断开后是重新连接、复制、重命名、删除
		t.Errorf("没有高亮时上键应落在最后一项，得到 %d", m.menu.hi)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if m.menu.owner != "" {
		t.Error("Esc 没关掉菜单")
	}
}

// 进连接页选中第一条保存的连接，侧栏里没有一条谁也没建的「新连接」。
func TestConnectOpensOnTheFirstSavedConnection(t *testing.T) {
	a := &app{section: "connect"}
	a.mock = newMockState()
	tt := ui.NewTester(a.view, 1100, 700)
	m := &a.mock.conn
	if m.sel != mockConns[0].Name {
		t.Errorf("进来选中的是 %q，应为第一条保存的 %q", m.sel, mockConns[0].Name)
	}
	if tt.HasText("新连接") || tt.HasText("未保存") {
		t.Errorf("一进来侧栏就有一条未保存的新连接: %q", tt.Texts())
	}
	if len(m.ids()) != len(mockConns) {
		t.Errorf("侧栏 %d 条连接，应只有保存的 %d 条", len(m.ids()), len(mockConns))
	}

	// 一条保存的都没有：开一张空白表单，页面不空着。
	m.saved = m.saved[:0] // 不是 nil：nil 会被 ensure 当成没初始化、重新播种
	m.sessions = map[string]*connSession{}
	m.sel = ""
	tt.Frame()
	if !tt.HasText("地址") || !tt.HasText("保存连接") {
		t.Errorf("没有保存的连接时没给空白表单: %q", tt.Texts())
	}
}

// 已保存的密码显示成固定的一排点，和它多长无关；明文按钮不给看它。点进框
// 里不输就离开，还是原来那个；输了就替换它，保存后又成一排点。
func TestSavedPasswordShowsAFixedMask(t *testing.T) {
	a, tt := connectApp(t, "预发 欧洲")
	m := &a.mock.conn
	s := m.cur()
	if !s.passKept || s.pass != "" {
		t.Fatalf("保存了密码的连接没用上它: kept=%v pass=%q", s.passKept, s.pass)
	}
	if !tt.HasText("已保存的密码不显示") {
		t.Errorf("保存的密码还能点眼睛看: %q", tt.Texts())
	}
	// 「密码」两个字是表单行的标签；框在眼睛按钮的左边。
	eye, _ := tt.Find("已保存的密码不显示")
	field := ui.Rect{X: eye.X - 200, Y: eye.Y, W: 200, H: eye.H}
	clickField := func() {
		tt.ClickAt(eye.X-40, eye.Y+eye.H/2)
		tt.Frame()
	}
	// 点数固定，和密码长度无关：换一个长得多的密码，框里还是那一排。
	img := func() string {
		var b []byte
		im := tt.Image()
		for x := int(field.X); x < int(field.X+field.W); x++ {
			p := im.RGBAAt(x, int(field.Y+field.H/2))
			b = append(b, p.R, p.G, p.B)
		}
		return string(b)
	}
	before := img()
	m.secrets["预发 欧洲"] = strings.Repeat("x", 40)
	tt.Frame()
	if img() != before {
		t.Error("保存的密码变长了，框里的点也跟着变了")
	}

	// 点进去：点清掉，等着输。什么都不输就离开，还用原来那个。
	clickField()
	if !s.passFocus {
		t.Fatal("点了密码框没拿到焦点")
	}
	if !s.passKept || s.pass != "" {
		t.Fatalf("点进框里就丢了保存的密码: kept=%v", s.passKept)
	}
	if m.formChanged() {
		t.Error("只是点了一下密码框，就算有改动了")
	}
	tt.Click("地址")
	tt.Frame()
	if !s.passKept {
		t.Error("没输就离开，保存的密码没了")
	}

	// 输了就替换：可以保存，保存后又是一排点。
	clickField()
	tt.Type("new-pw")
	tt.Frame()
	if s.passKept || s.pass != "new-pw" {
		t.Fatalf("输入没替换保存的密码: kept=%v pass=%q", s.passKept, s.pass)
	}
	if !m.formChanged() {
		t.Error("换了密码却不能保存")
	}
	a.mockSaveConn()
	tt.Frame()
	if m.secrets["预发 欧洲"] != "new-pw" || !s.passKept || s.pass != "" {
		t.Errorf("保存后: secret=%q kept=%v pass=%q", m.secrets["预发 欧洲"], s.passKept, s.pass)
	}
}

// 指针移到哪一项，那一项在**这一次移动**画出的帧里就亮：原来底色按上一帧
// 记下的高亮画，画完才知道指针在哪，高亮总落后一次移动——指针停下时还亮着
// 上一项，再动一下才跟上。
func TestMoreMenuHighlightFollowsThePointerAtOnce(t *testing.T) {
	a, tt := connectApp(t, "预发 欧洲")
	connectNow(a, tt)
	a.mockChooseConn("本地 broker") // 「断开」只在菜单里：第一项找得到
	tt.Frame()
	row, _ := tt.Find("预发 欧洲")
	tt.Move(row.X+row.W/2, row.Y+row.H/2)
	tt.Frame()
	if err := tt.Click("更多操作 预发 欧洲"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	labels := []string{"断开", "复制", "重命名", "删除"}
	if got := menuLabels(tt); strings.Join(got, ",") != strings.Join(labels, ",") {
		t.Fatalf("菜单 = %q", got)
	}
	menu, _ := tt.Find("连接操作")
	// 每一项的底色取它右边一点（字在左边），在菜单范围里找那一项。
	rows := map[string]ui.Rect{}
	for _, l := range labels {
		r, ok := findIn(tt, l, menu)
		if !ok {
			t.Fatalf("菜单里找不到 %q", l)
		}
		rows[l] = r
	}
	bg := func(l string) [3]uint8 {
		r := rows[l]
		p := tt.Image().RGBAAt(int(r.X+r.W-6), int(r.Y+r.H/2))
		return [3]uint8{p.R, p.G, p.B}
	}
	plain := bg("删除")
	for _, l := range []string{"复制", "重命名", "复制", "断开"} {
		r := rows[l]
		tt.Move(r.X+r.W/2, r.Y+r.H/2) // 只这一次移动，不再补帧
		if bg(l) == plain {
			t.Fatalf("指针移到「%s」，这一帧它没亮", l)
		}
		for _, o := range labels {
			if o != l && bg(o) != plain {
				t.Fatalf("指针在「%s」，「%s」还亮着", l, o)
			}
		}
	}

	// 方向键也一样：按下去的这一帧就亮新的一项。
	for _, l := range []string{"复制", "重命名", "删除"} {
		tt.Key(0, ui.KeyDown) // 只这一次按键，不再补帧
		if bg(l) == plain {
			t.Fatalf("下键到「%s」，这一帧没跟上", l)
		}
	}
}

// findIn is the box of the element showing or labeled s inside r.
func findIn(tt *ui.Tester, s string, r ui.Rect) (ui.Rect, bool) {
	b, ok := tt.Find(s)
	if ok && b.X >= r.X && b.Y >= r.Y && b.X+b.W <= r.X+r.W && b.Y+b.H <= r.Y+r.H {
		return b, true
	}
	return ui.Rect{}, false
}

// 连接页的数字框（端口、Keep Alive 这类）只收数字，和环境页一样。
func TestConnNumberFieldsTakeDigitsOnly(t *testing.T) {
	a, tt := connectApp(t, "")
	f := &a.mock.conn.cur().form
	typeAfter := func(caption, text string) {
		t.Helper()
		r, ok := tt.Find(caption)
		if !ok {
			t.Fatalf("找不到 %q; texts %q", caption, tt.Texts())
		}
		// 输入框紧跟在文字后面（间距 8）。
		tt.ClickAt(r.X+r.W+8+12, r.Y+r.H/2)
		tt.Frame()
		tt.TypeKey(ui.Cmd, ui.KeyA, "")
		tt.Type(text)
		tt.Frame()
	}
	typeAfter("端口", "18x8y3")
	if f.port != "1883" {
		t.Errorf("端口应只留下数字 1883，得到 %q", f.port)
	}
	a.mock.conn.cur().groups.session = true // 展开「会话」那一组
	tt.Frame()
	tt.Advance(time.Second) // 等展开的动画走完
	tt.Frame()
	r, ok := tt.Find("Keep Alive")
	if !ok {
		t.Fatalf("展开会话后应有 Keep Alive; texts %q", tt.Texts())
	}
	tt.ClickAt(r.X+112+8+12, r.Y+r.H/2)
	tt.Frame()
	tt.TypeKey(ui.Cmd, ui.KeyA, "")
	tt.Type("9a0")
	tt.Frame()
	if f.keepAlive != "90" {
		t.Errorf("Keep Alive 应只认数字 90，得到 %q", f.keepAlive)
	}
}

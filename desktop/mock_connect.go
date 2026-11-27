package main

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/mqttx"
	"github.com/morn/buoy/core/paramset"
)

// ---------------------------------------------------------------------------
// mock_connect.go —— 「连接」页的骨架：一个 MQTT 客户端。
//
// 和 mock.go 同一条规矩：数据是假的，交互只改本地状态，不碰 core、不发消息、
// 不落盘。界面定稿后接回真实连接，这个文件随之消失。
//
// 多条连接可以同时在线，侧栏列着全部连接（保存的、没保存的）和各自的状态；
// 点哪条看哪条，切走不会断开任何一条。地址相同的连接共用一个假 broker，
// 一条发布、另一条订阅着就收得到。
//
// 一条连接的页面按它的状态换样子，而不是把所有控件一直摆着：
//
//   - 还没连上过（未连接 / 第一次连接中 / 第一次就连接失败）：内容区只有
//     连接表单。订阅、发布、消息流在这时都用不了，摆着就是一堆灰按钮，外加
//     一串不知道哪来的消息。
//   - 已连接：表单收成顶上一行，其余全给工作区——左边订阅，中间消息流和
//     选中那条的详情，底下发布。连上以后几乎不会再改地址端口，它不该
//     一直占着半边。
//   - 连上过以后（断开、重新连接中、重连失败）：一直停在消息流上，消息原样
//     留着、只读，状态和出路写在顶栏。断开往往就是要排查的那一刻，刚收到的
//     消息正是证据，一断开就清空、或者一重连就切回表单，等于把证据扔了。
//   - 断开后点「编辑连接」才回到表单；改完连接，或点「返回消息流」回来。
//     连着的时候不给改：参数要下次连接才生效，改了也是假象，先断开。
// ---------------------------------------------------------------------------

// connPhase is where the scratch connection is.
type connPhase int

const (
	connIdle       connPhase = iota // 没连
	connConnecting                  // 正在连
	connFailed                      // 连了，没连上
	connConnected                   // 连着
	connDropped                     // 连上过，断了
)

// mockConnectDelay is how long the fake connect takes. Long enough to see
// 连接中…, short enough not to be in the way.
const mockConnectDelay = 700 * time.Millisecond

// mockConn is one connection as the 连接 page holds it: a saved connection
// (config.Connection) with its connect params in the form's shape
// (connDraft) — the same form, and the same structure, an environment uses
// (统一连接参数结构 spec). 选一条连接就是整份拷进表单，存就是整份拷回去，
// 不会有哪个字段漏拷。
//
// 3.1.1 下用不到的 v5 字段照样留着：在 5 和 3.1.1 之间来回切，不该把刚填的
// 值切没了。保存时才清（connDraft.apply）。
//
// 密码不在这里：按 paramset.ConnPasswordKey 存（受保护的只进钥匙串），不跟着
// 连接参数走——参数会显示、会导出，密码不该。
type mockConn struct {
	// ID is what the connection is known by: it does not change when the
	// connection is renamed. 名字只用来显示。
	ID   string
	Name string
	// Protected connections keep their password in the keychain only and
	// ask for an explicit unlock before publishing.
	Protected bool
	// AutoReconnect is this page's behaviour when the connection drops.
	AutoReconnect bool
	// FromEnv is the environment the connection was made from, if any.
	FromEnv string
	connDraft
}

// Protocol versions and transports, as indexes into envProtocols and
// connTransports.
const (
	mqttV311 = iota
	mqttV5
)

var mqttVersions = envProtocols

const (
	transMQTT = iota
	transMQTTS
	transWS
	transWSS
)

var mqttTransports = connTransports

// mqttDefaultPorts are the ports a transport is usually on, by index.
var mqttDefaultPorts = connDefaultPorts

func (cn *mockConn) tls() bool { return cn.transport == transMQTTS || cn.transport == transWSS }
func (cn *mockConn) ws() bool  { return cn.transport == transWS || cn.transport == transWSS }
func (cn *mockConn) v5() bool  { return cn.protocol == mqttV5 }

// wsPath is the path as it goes in the address: only over WebSocket.
func (cn *mockConn) wsPath() string {
	if !cn.ws() {
		return ""
	}
	if cn.path == "" {
		return config.DefaultWSPath
	}
	return cn.path
}

// retarget follows a change of transport from old: the port moves to the new
// transport's usual one, unless the user typed a port of their own —
// 自己填的端口不能因为切了一下 mqtt/mqtts 就被悄悄改掉。
func (cn *mockConn) retarget(old int) {
	if cn.port == "" || cn.port == mqttDefaultPorts[old] {
		cn.port = mqttDefaultPorts[cn.transport]
	}
}

// newMockConn is a new connection with the protocol's usual defaults.
func newMockConn(name, host string, transport int, user, clientID string) mockConn {
	cn := mockConn{Name: name, connDraft: draftOfConnect(config.ConnectParams{Protocol: "5"})}
	cn.transport, cn.host, cn.username, cn.clientID = transport, host, user, clientID
	cn.retarget(transport)
	return cn
}

// connection is cn as it is saved, how many MQTT 5 fields that dropped
// because the protocol is 3.1.1, or what in cn cannot be taken.
func (cn mockConn) connection() (config.Connection, int, error) {
	p, cleared, err := cn.connDraft.apply(formConcrete)
	if err != nil {
		return config.Connection{}, 0, err
	}
	return config.Connection{ID: cn.ID, Name: cn.Name, Protected: cn.Protected,
		AutoReconnect: cn.AutoReconnect, FromEnv: cn.FromEnv, Connect: p}, cleared, nil
}

// mockConnOf is a saved connection as the page holds it.
func mockConnOf(c config.Connection) mockConn {
	return mockConn{ID: c.ID, Name: c.Name, Protected: c.Protected, AutoReconnect: c.AutoReconnect,
		FromEnv: c.FromEnv, connDraft: draftOfConnect(c.Connect)}
}

// mockMessage is one message of the stream.
type mockMessage struct {
	Time    string
	Dir     string // 收 / 发
	Topic   string
	Payload string
	QoS     int
	Retain  bool
}

// mockSub is one subscription.
type mockSub struct {
	Topic string
	QoS   int
}

var mockConns = []mockConn{
	newMockConn("本地 broker", "127.0.0.1", transMQTT, "", "buoy-local"),
	newMockConn("预发 欧洲", "eu-stg.mqtt.example.com", transMQTTS, "dev", "buoy-scratch"),
	// 连不上的那一条：骨架靠它演示「连接失败」长什么样。
	newMockConn("已下线的 broker", "old.mqtt.invalid", transMQTTS, "dev", "buoy-scratch"),
}

var mockSubs = []mockSub{
	{Topic: "devices/+/config", QoS: 1},
	{Topic: "devices/+/ota/ack", QoS: 0},
}

var mockMessages = []mockMessage{
	{Time: "14:02:11.204", Dir: "发", Topic: "devices/SN123/battery", Payload: `{"soc":82,"temp":31}`, QoS: 1},
	{Time: "14:02:11.337", Dir: "收", Topic: "devices/SN123/config", Payload: `{"cmd":"config","ttl":600}`, QoS: 1},
	{Time: "14:02:13.880", Dir: "发", Topic: "devices/SN123/config/get", Payload: `{"ver":2}`, QoS: 1},
	{Time: "14:02:14.002", Dir: "收", Topic: "devices/SN123/config", Payload: `{"ver":2,"ttl":600}`, QoS: 1},
	{Time: "14:02:20.415", Dir: "收", Topic: "devices/SN900/ota/ack", Payload: `{"state":"accepted","bundle":"ota-1.8.bin"}`, QoS: 0},
}

// mockConnState is the whole state of the 连接 page: the saved connections,
// the unsaved ones, and one session per connection.
//
// 多条连接可以同时在线：每条连接的一切——表单、连接状态、订阅、消息流、发布
// 框——都在它自己的 connSession 里，切换连接只是换着看哪一份，不会断开或清空
// 任何一条。用一边扮设备、一边扮后端，同时看两头，是这个客户端的本分。
//
// 连接按 ID 认，不按名字：改名只改名字。原来按名字认，改名、保存时要同步
// sel、live、msgsOf 三处引用，漏一处就认不出自己的会话。
type mockConnState struct {
	saved []mockConn // 保存的连接，带 ID，侧栏上的顺序
	// unsaved is the IDs of the connections not saved yet, in the order they
	// were made: they are in the sidebar too, below the saved ones.
	unsaved  []string
	sessions map[string]*connSession
	sel      string // the connection shown, by ID
	nextNew  int

	// secrets is the saved connections' passwords, by ID, while there is no
	// store: the seeded demo keeps them in memory. 一条保存的连接没有密码就
	// 不在这里。
	secrets map[string]string

	// store is where the saved connections and their passwords are kept once
	// a data directory is open; nil keeps them in memory (the seeded demo).
	store *connStore
	// loadErr is why connections.yaml could not be read. 读不出来就不接
	// store：保存会把文件里原来的连接冲掉。
	loadErr string
	// known is the IDs whose password secret has read from the store.
	known map[string]bool
	// saveErr is why the last change to the saved connections could not be
	// written; they are as they were.
	saveErr string
	// loadedDir is the data directory the connections were read from;
	// reread asks for that directory to be read again (reload after a read
	// failed). 不靠清空 loadedDir 来要求重读：它同时是「上一份是真目录」的
	// 记号，清了就把草稿当成演示数据丢掉（review I1）。
	loadedDir string
	reread    bool

	// menu is the connection menu that shows (「⋯」 or a right click).
	menu rowMenu

	// sideRename is the connection renamed in place in the sidebar (双击或
	// 菜单「重命名」), by ID; sideDraft and sideEdit as the title's.
	// 记在这里不记在会话里：侧栏里的改名不属于哪条连接正被看着。
	sideRename string
	sideDraft  string
	sideEdit   inPlaceEdit
}

// connSession is one connection's whole state.
type connSession struct {
	id string
	// form is the connection being edited; pass is the password typed for
	// it (see passKept).
	form mockConn
	// initForm and initPass are what an unsaved connection started as: one left as it was,
	// never connected, is dropped on leaving it, so that 新建连接 clicked and
	// left does not pile empty rows up in the sidebar.
	initForm mockConn
	initPass string
	pass     string
	showPass bool // 密码明文显示；默认是圆点
	// passKept is set while the connection goes with the password saved
	// for it, not one typed: the field then shows a fixed row of dots
	// (passMask), as many whatever the password, and typing replaces it.
	// passFocus is whether the field had the focus the frame before.
	passKept, passFocus bool

	// which advanced groups are open. 默认全收着：多数连接只动上面几项。
	groups connGroups

	phase      connPhase
	startedAt  time.Time
	failReason string
	// formErr is why the form could not be saved; formErrField the field it
	// is about, outlined red.
	formErr, formErrField string
	// formNote is what the last save did unasked: MQTT 5 fields dropped.
	formNote string
	// prefilled marks a session the matrix filled in (在工作台复现): never a
	// pristine draft to drop on switching away, untouched or not.
	prefilled bool
	// note is a line shown at the top of the session's page: what a
	// reproduced session could not fill in (bridge.go).
	note string
	// saveEnv is the 存成环境 panel (saveenv.go).
	saveEnv saveEnvDraft
	// fillEnv and fillSet are the 从环境填入 row's picks (bridge.go).
	fillEnv, fillSet string
	// liveForm is the parameters it was last connected with: what the
	// session's header shows, and the address a reconnect is compared to.
	// 表单在编辑时会改到一半，顶栏不能跟着显示一个没连过的地址。
	liveForm mockConn
	// editing is the form shown in place of the session: 断开后点了「编辑连接」。
	editing bool

	// renaming is the title turned into an input; nameDraft is what it
	// holds, nameEdit the rest of its state (see inPlaceInput).
	renaming  bool
	nameDraft string
	nameEdit  inPlaceEdit

	// naming is the session's 「保存连接」 open: a name for this unsaved
	// connection, asked for in the header. 和改名分开记：改名在表单的标题上，
	// 这个在消息流的顶栏上。
	naming      bool
	namingDraft string
	namingErr   string

	subs      []mockSub
	subFilter string // the subscription the stream is narrowed to; "" = all
	newSub    string
	newSubQoS int

	msgs    []mockMessage
	msgSel  int // index into msgs; -1 = none
	msgList ui.ListState

	pubTopic, pubBody string
	pubQoS            int
	pubRetain         bool
	// unlocked lets a protected connection publish, for this session only
	// (设计文档 §5.1 执行锁)。
	unlocked bool

	saving   bool // 「存成用例」 panel open
	caseName string
	saveFile string
}

func newConnSession(id string, cn mockConn) *connSession {
	cn.ID = id
	return &connSession{
		id:        id,
		form:      cn,
		initForm:  cn,
		msgSel:    -1,
		pubTopic:  "devices/SN123/battery",
		pubBody:   `{"soc": 82}`,
		pubQoS:    1,
		newSubQoS: 1,
		caseName:  "battery-report",
		saveFile:  "battery.yaml",
	}
}

// newMockConnState is the seeded connections, the first chosen.
//
// 进来选中第一条保存的连接，和用例、参数集、环境几页一样。原来进来是一条
// 预先建好的未保存草稿：那是只有一条连接、页面就是一张表单时的样子；多条
// 连接以后侧栏列出全部连接，这条谁也没要的草稿就成了「新连接」一项，和
// 标题上的「新建连接」摆在一起像重复。要新的点「所有连接」右边的 +；一条保存的
// 都没有时，cur 自己开一条空白的。
func newMockConnState() mockConnState {
	m := mockConnState{sessions: map[string]*connSession{}}
	for _, cn := range mockConns {
		cn.ID = cn.Name // 种子连接拿初始名字当 ID：之后改名，ID 不动
		m.saved = append(m.saved, cn)
	}
	if len(m.saved) > 0 {
		m.sel = m.saved[0].ID
	}
	m.secrets = map[string]string{}
	for id, pw := range mockSecrets {
		m.secrets[id] = pw
	}
	return m
}

// mockSecrets is the seeded connections' passwords, by ID.
var mockSecrets = map[string]string{"预发 欧洲": "stg-9f3k2-secret"}

// --- 连接的集合 -----------------------------------------------------------

func (m *mockConnState) savedIndex(id string) int {
	for i, cn := range m.saved {
		if cn.ID == id {
			return i
		}
	}
	return -1
}

func (m *mockConnState) isSaved(id string) bool { return m.savedIndex(id) >= 0 }

// session is a connection's session, made the first time a saved one is
// looked at; nil for an ID that is no connection.
func (m *mockConnState) session(id string) *connSession {
	if s := m.sessions[id]; s != nil {
		return s
	}
	if i := m.savedIndex(id); i >= 0 {
		s := newConnSession(id, m.saved[i])
		_, s.passKept = m.secret(id)
		m.sessions[id] = s
		return s
	}
	return nil
}

// cur is the session shown. 选中的连接没了（被删了）就开一条新的，页面
// 永远有东西可看。
func (m *mockConnState) cur() *connSession {
	if s := m.session(m.sel); s != nil {
		return s
	}
	m.sel = m.newDraft(newMockConn("", "", transMQTT, "", mockRandomClientID()))
	return m.session(m.sel)
}

// newDraft adds an unsaved connection starting as cn, and returns its ID.
func (m *mockConnState) newDraft(cn mockConn) string {
	m.nextNew++
	// 草稿 ID 只在内存里用，不会落盘：保存时换成 config.NewConnectionID。
	id := fmt.Sprintf("draft-%d", m.nextNew)
	m.unsaved = append(m.unsaved, id)
	m.sessions[id] = newConnSession(id, cn)
	return id
}

// ids is every connection in sidebar order: the saved, then the unsaved.
func (m *mockConnState) ids() []string {
	out := make([]string, 0, len(m.saved)+len(m.unsaved))
	for _, cn := range m.saved {
		out = append(out, cn.ID)
	}
	return append(out, m.unsaved...)
}

// title is what a connection is called: its name, or 新连接 when an unsaved
// one has none yet.
func (m *mockConnState) title(id string) string {
	if s := m.sessions[id]; s != nil && s.form.Name != "" {
		return s.form.Name
	}
	if i := m.savedIndex(id); i >= 0 {
		return m.saved[i].Name
	}
	return "新连接"
}

// pristine reports whether an unsaved connection is as it was made and was
// never connected.
func (m *mockConnState) pristine(id string) bool {
	s := m.sessions[id]
	return s != nil && !m.isSaved(id) && !s.prefilled && s.form == s.initForm && s.pass == s.initPass &&
		s.phase == connIdle && s.msgs == nil
}

// choose shows another connection. 离开的那条：改名、起名框收起（回来时
// 它们不该还开着，更不该在失焦时偷偷提交）；没动过的未保存连接直接丢掉。
func (m *mockConnState) choose(id string) {
	if id == m.sel {
		return
	}
	if s := m.sessions[m.sel]; s != nil {
		s.cancelRename()
		s.cancelNaming()
	}
	if m.pristine(m.sel) {
		m.remove(m.sel)
	}
	m.sel = id
}

// remove drops a connection, saved or not, and its session: 连着的也一起断开。
// 删的正是选中的那条时，改看剩下的最后一条未保存连接，没有就看第一条保存的。
func (m *mockConnState) remove(id string) {
	wasSaved := m.isSaved(id)
	if i := m.savedIndex(id); i >= 0 {
		prev := append([]mockConn(nil), m.saved...)
		m.saved = append(m.saved[:i], m.saved[i+1:]...)
		// 先写文件，写成了再删密码：写不成就整条留着，免得文件里还有它、
		// 密码却没了，下次启动回来一条连不上的连接。
		if err := m.persist(); err != nil {
			m.saved, m.saveErr = prev, msgConnectionDeleteFailed(err)
			return
		}
	}
	for i, u := range m.unsaved {
		if u == id {
			m.unsaved = append(m.unsaved[:i], m.unsaved[i+1:]...)
			break
		}
	}
	delete(m.sessions, id)
	if wasSaved {
		m.dropSecret(id)
		m.saveErr = ""
	}
	if m.sideRename == id {
		m.sideRename, m.sideEdit = "", inPlaceEdit{}
	}
	if m.sel != id {
		return
	}
	m.sel = ""
	switch {
	case len(m.unsaved) > 0:
		m.sel = m.unsaved[len(m.unsaved)-1]
	case len(m.saved) > 0:
		m.sel = m.saved[0].ID
	}
}

// nameTaken reports whether a saved connection other than id has this name.
func (m *mockConnState) nameTaken(name, id string) bool {
	for _, cn := range m.saved {
		if cn.Name == name && cn.ID != id {
			return true
		}
	}
	return false
}

// keep saves cn under ID id: replaces the saved one, or adds it and takes it
// off the unsaved. With a store it is written to connections.yaml; what in
// cn cannot be taken is returned and nothing changes.
//
// cleared is how many MQTT 5 fields were dropped. What is kept — in the
// sidebar and in the form — is cn as saved, not as typed: 清掉的值不能还藏在
// 内存里，切回 5 再存又写回去。
func (m *mockConnState) keep(id string, cn mockConn) (cleared int, _ error) {
	if m.store == nil && m.loadErr != "" {
		return 0, errors.New(m.loadErr) // 读不出来的文件不能拿内存里这份去盖
	}
	conn, cleared, err := cn.connection()
	if err != nil {
		return 0, err
	}
	if !m.isSaved(id) {
		// 第一次保存才拿到真正的 ID。草稿 ID 每次启动都从头编，落了盘就会
		// 被下一次启动的草稿撞上，保存或删除它时连带毁掉那条连接和它的密码。
		id = m.rekey(id, config.NewConnectionID(m.isSaved))
	}
	conn.ID = id
	cn = mockConnOf(conn)
	prev := append([]mockConn(nil), m.saved...)
	if i := m.savedIndex(id); i >= 0 {
		m.saved[i] = cn
	} else {
		m.saved = append(m.saved, cn)
	}
	if err := m.persist(); err != nil {
		m.saved = prev
		return 0, err
	}
	for i, u := range m.unsaved {
		if u == id {
			m.unsaved = append(m.unsaved[:i], m.unsaved[i+1:]...)
			break
		}
	}
	if s := m.sessions[id]; s != nil {
		s.form = cn
		return cleared, m.keepPass(s, cn.Protected)
	}
	return cleared, nil
}

// rekey moves the unsaved connection from to the ID to: its session, its
// place among the unsaved, the selection.
func (m *mockConnState) rekey(from, to string) string {
	if s := m.sessions[from]; s != nil {
		s.id, s.form.ID = to, to
		m.sessions[to] = s
		delete(m.sessions, from)
	}
	for i, u := range m.unsaved {
		if u == from {
			m.unsaved[i] = to
		}
	}
	if m.sel == from {
		m.sel = to
	}
	if m.sideRename == from {
		m.sideRename = to
	}
	return to
}

func msgDuplicateConn(name string) string { return fmt.Sprintf("已有同名连接「%s」", name) }

// connName is the name a connection takes from what was typed for it: the
// address when nothing was.
func connName(typed, host string) string {
	if n := strings.TrimSpace(typed); n != "" {
		return n
	}
	return host
}

// --- 一条连接的状态迁移 ---------------------------------------------------

// hasSession reports whether the connection has a session to show: it was
// connected once and its stream is still there. 从这一刻起，重连、重连失败、
// 断开都在消息流上表达，不再退回表单。
func (s *connSession) hasSession() bool { return s.msgs != nil }

// showsSession reports whether the content area is the session rather than
// the form: not while the user is editing it.
func (s *connSession) showsSession() bool { return s.hasSession() && !s.editing }

// addr is where a connection goes: what decides whether a reconnect carries
// on with the stream, and which connections share a broker. Keep Alive、遗嘱
// 这些变了还是同一个 broker；传输、地址、端口、路径变了就是另一个。
func (cn *mockConn) addr() string {
	return fmt.Sprintf("%s://%s:%s%s", mqttTransports[cn.transport], cn.host, cn.port, cn.wsPath())
}

// keepsStream reports whether connecting the form now carries on with the
// stream already there: the same address.
func (s *connSession) keepsStream() bool {
	return s.msgs != nil && s.liveForm.addr() == s.form.addr()
}

// mockConnectStart starts the fake connect of connection s: the one shown,
// or one in the sidebar from its menu. 别的连接照旧连着：这里不是「换一条
// 连」，是「把这一条也连上」。
func (a *app) mockConnectStart(s *connSession, now time.Time) {
	// 重新连接、地址没变：订阅和消息流接着往下记。地址改了：从头开始——
	// 上一个 broker 的消息摆在这一条的流里只会冒充它的回包。在按下的这一刻
	// 就清，而不是等连上：连接中的那几百毫秒里，旧消息摆在新地址底下同样
	// 是冒充。
	if !s.keepsStream() {
		s.msgs, s.subs = nil, nil
		s.msgSel = -1
		s.subFilter = ""
		s.saving = false
	}
	s.phase = connConnecting
	s.startedAt = now
	s.failReason = ""
	s.liveForm = s.form
	s.editing = false
	s.cancelNaming()
	// 没有定时器就没人在 700ms 后要一帧新的：界面会停在「连接中…」直到
	// 用户动一下鼠标。Invalidate 可以从任意 goroutine 调。
	svc := a.services
	time.AfterFunc(mockConnectDelay+10*time.Millisecond, svc.Invalidate)
}

// mockConnectTick moves every connection's 连接中 on once the fake delay has
// passed — 看不见的那几条也要连上。It runs on the UI thread at the top of
// the page.
func (a *app) mockConnectTick(now time.Time) {
	for _, s := range a.mock.conn.sessions {
		s.tick(now)
	}
}

func (s *connSession) tick(now time.Time) {
	if s.phase != connConnecting || now.Sub(s.startedAt) < mockConnectDelay {
		return
	}
	lf := s.liveForm
	if strings.Contains(lf.host, ".invalid") {
		s.phase = connFailed
		s.failReason = fmt.Sprintf("TLS 握手超时（%gs）：%s:%s 没有响应", mqttx.DefaultConnectTimeout.Seconds(), lf.host, lf.port)
		return
	}
	s.phase = connConnected
	if s.msgs == nil {
		s.subs = append([]mockSub(nil), mockSubs...)
		s.msgs = append([]mockMessage(nil), mockMessages...)
		s.msgSel = -1
	}
}

func (a *app) mockDisconnect() { a.mock.conn.cur().phase = connDropped }

// mockCancelConnect stops a connect: back to 已断开 when it was a reconnect
// with a session to go back to, to the bare form when it was the first.
func (a *app) mockCancelConnect() {
	s := a.mock.conn.cur()
	if s.hasSession() {
		s.phase = connDropped
		return
	}
	s.phase = connIdle
}

// mockEditConn shows the form for the connection, its stream kept.
func (a *app) mockEditConn() { a.mock.conn.cur().editing = true }

// mockBackToStream leaves the form for the session without connecting. 表单
// 里改了的留着，下次连接才用上。
func (a *app) mockBackToStream() { a.mock.conn.cur().editing = false }

// mockChooseConn shows the connection id.
func (a *app) mockChooseConn(id string) { a.mock.conn.choose(id) }

// mockNewConn adds an empty unsaved connection and shows it.
func (a *app) mockNewConn() {
	m := &a.mock.conn
	m.choose(m.newDraft(newMockConn("", "", transMQTT, "", mockRandomClientID())))
}

// mockCopyConn adds an unsaved copy of connection id and shows its form.
//
// 复制的是它此刻的参数（表单里的，保存的连接没打开过就是保存的那份）和
// 密码，只换两样：名字加「副本」，ClientID 重新生成——同一个 broker 上
// ClientID 相同的两个客户端会互相踢下线，原样复制的一连上就把原来那条挤掉。
// 不自动连；密码只跟着这条副本，保存时才进钥匙串。和新建的一样，没动过
// 就切走不留。
func (a *app) mockCopyConn(id string) {
	m := &a.mock.conn
	src := m.session(id)
	if src == nil {
		return
	}
	cn := src.form
	cn.Name = m.copyName(m.title(id))
	cn.clientID = mockRandomClientID()
	pass := src.pass
	if src.passKept {
		pass, _ = m.secret(id)
	}
	cp := m.newDraft(cn)
	s := m.sessions[cp]
	s.pass, s.initPass = pass, pass
	m.choose(cp)
}

// copyName is the name of a copy of a connection called name: 「name 副本」,
// numbered past the names any connection has.
func (m *mockConnState) copyName(name string) string {
	taken := map[string]bool{}
	for _, id := range m.ids() {
		taken[m.title(id)] = true
	}
	base := name + " 副本"
	n := base
	for i := 2; taken[n]; i++ {
		n = fmt.Sprintf("%s %d", base, i)
	}
	return n
}

// mockDeleteConn drops a connection: an unsaved one at once, a saved one
// after a yes. 保存的连接删了就回不来，问一句；没保存的本来就是草稿。
func (a *app) mockDeleteConn(id string) {
	m := &a.mock.conn
	if !m.isSaved(id) {
		m.remove(id)
		return
	}
	detail := msgCannotUndo()
	if s := m.sessions[id]; s != nil && (s.phase == connConnected || s.phase == connConnecting) {
		detail += "；它正连着，会先断开"
	}
	a.askDelete(fmt.Sprintf("删除连接「%s」？", m.title(id)), detail, func() { m.remove(id) })
}

// mockSaveConn saves the form: updates the saved connection shown, or adds
// the unsaved one.
//
// 一条新连接存的名字是标题上起的那个，没起就用地址。名字和已有的连接重了
// 就不存，转去改名、说明原因：侧栏按名字认连接，两条同名的点哪条都分不清。
func (a *app) mockSaveConn() {
	m := &a.mock.conn
	s := m.cur()
	s.formErr, s.formErrField, s.formNote = "", "", ""
	fail := func(cleared int, err error) {
		s.formNote = clearedNote(cleared)
		if err == nil {
			return
		}
		s.formErr = err.Error()
		var fe fieldError
		if errors.As(err, &fe) {
			s.formErrField = fe.field
			s.groups.reveal(fe.field)
		}
	}
	if m.isSaved(s.id) {
		fail(m.keep(s.id, s.form))
		return
	}
	name := connName(s.form.Name, s.form.host)
	if m.nameTaken(name, s.id) {
		s.startRename()
		s.nameDraft = name
		s.nameEdit.err = msgDuplicateConn(name)
		return
	}
	s.form.Name = name
	if s.hasSession() {
		s.liveForm.Name = name
	}
	fail(m.keep(s.id, s.form))
}

// keepPass saves the password typed for s, if one was: what was typed
// replaces the saved one, and nothing typed after clearing it drops it. The
// field shows the saved one again, as dots. A protected connection's goes
// to the keychain only.
func (m *mockConnState) keepPass(s *connSession, protected bool) error {
	if s.passKept {
		return nil
	}
	if s.pass == "" {
		m.dropSecret(s.id)
		return nil
	}
	if err := m.setSecret(s.id, s.pass, protected); err != nil {
		return err
	}
	s.pass, s.passKept = "", true
	return nil
}

// passChanged reports whether the password differs from the one saved.
func (m *mockConnState) passChanged(s *connSession) bool {
	if s.passKept {
		return false
	}
	saved, _ := m.secret(s.id)
	return s.pass != saved
}

// formChanged reports whether the form differs from the saved connection.
func (m *mockConnState) formChanged() bool {
	s := m.cur()
	if i := m.savedIndex(s.id); i >= 0 {
		return m.saved[i] != s.form || m.passChanged(s)
	}
	return true
}

// startRename turns the title into an input holding the name.
func (s *connSession) startRename() {
	s.renaming, s.nameEdit = true, inPlaceEdit{}
	s.nameDraft = s.form.Name
}

// cancelRename puts the title back as it was.
func (s *connSession) cancelRename() {
	s.renaming, s.nameEdit = false, inPlaceEdit{}
}

// mockStartRename opens the title's rename, closing the sidebar's when it
// is on the same connection.
func (a *app) mockStartRename() {
	m := &a.mock.conn
	if m.sideRename == m.sel {
		a.mockCancelSideRename()
	}
	m.cur().startRename()
}
func (a *app) mockCancelRename() { a.mock.conn.cur().cancelRename() }

// rename names connection id what was typed, and returns why it cannot
// when it cannot. 标题上的改名和侧栏里的改名都走这一份，规则不会分叉。
//
// 已保存的连接当场改名，不等「保存修改」：名字就是它在侧栏里的那一项，
// 标题改了侧栏还是旧名，读起来像没改成。留空就是不改（见 inPlaceInput）；
// 和别的保存连接重名不行。没保存的连接只是记下名字，存的时候用（查重留到
// 那时）。
func (m *mockConnState) rename(id, typed string) string {
	s := m.session(id)
	name := strings.TrimSpace(typed)
	if s == nil || name == "" {
		return ""
	}
	i := m.savedIndex(id)
	if i < 0 {
		s.form.Name = name
		return ""
	}
	if m.nameTaken(name, id) {
		return msgDuplicateConn(name)
	}
	old := m.saved[i].Name
	m.saved[i].Name = name
	if err := m.persist(); err != nil {
		m.saved[i].Name = old
		return err.Error()
	}
	s.form.Name = name
	s.liveForm.Name = name
	return ""
}

// mockCommitRename takes the name typed in the title.
func (a *app) mockCommitRename() {
	m := &a.mock.conn
	s := m.cur()
	if err := m.rename(s.id, s.nameDraft); err != "" {
		s.nameEdit.err = err
		return
	}
	s.cancelRename()
}

// mockStartSideRename turns connection id's row in the sidebar into an
// input holding its name. 同一条连接的标题要是正在改名，先收起：一个名字
// 不该同时在两个框里改。
func (a *app) mockStartSideRename(id string) {
	m := &a.mock.conn
	s := m.session(id)
	if s == nil {
		return
	}
	s.cancelRename()
	m.sideRename, m.sideEdit = id, inPlaceEdit{}
	m.sideDraft = s.form.Name
}

func (a *app) mockCancelSideRename() {
	m := &a.mock.conn
	m.sideRename, m.sideEdit = "", inPlaceEdit{}
}

func (a *app) mockCommitSideRename() {
	m := &a.mock.conn
	if err := m.rename(m.sideRename, m.sideDraft); err != "" {
		m.sideEdit.err = err
		return
	}
	a.mockCancelSideRename()
}

// startNaming opens the session's 「保存连接」, the name defaulting to the
// address.
func (s *connSession) startNaming() {
	s.naming, s.namingErr = true, ""
	s.namingDraft = s.liveForm.host
}

func (s *connSession) cancelNaming() { s.naming, s.namingErr = false, "" }

func (a *app) mockStartNaming()  { a.mock.conn.cur().startNaming() }
func (a *app) mockCancelNaming() { a.mock.conn.cur().cancelNaming() }

// mockCommitNaming saves the unsaved connection under the name typed.
//
// 存的是连着的那份参数（liveForm），不是表单：表单可能编辑到一半又「返回
// 消息流」了，那些改动还没连过，不该冒充这条能连上的连接存下来。
// 存完会话不断、消息不清。
func (a *app) mockCommitNaming() {
	m := &a.mock.conn
	s := m.cur()
	name := connName(s.namingDraft, s.liveForm.host)
	if m.nameTaken(name, s.id) {
		s.namingErr = msgDuplicateConn(name)
		return
	}
	live := s.liveForm
	live.Name = name
	if _, err := m.keep(s.id, live); err != nil {
		s.namingErr = err.Error()
		return
	}
	s.liveForm.Name = name
	s.cancelNaming()
}

func (a *app) mockSubscribe() {
	s := a.mock.conn.cur()
	topic := strings.TrimSpace(s.newSub)
	if topic == "" {
		return
	}
	for _, sub := range s.subs {
		if sub.Topic == topic {
			return
		}
	}
	s.subs = append(s.subs, mockSub{Topic: topic, QoS: s.newSubQoS})
	s.newSub = ""
}

func (a *app) mockUnsubscribe(topic string) {
	s := a.mock.conn.cur()
	out := s.subs[:0]
	for _, sub := range s.subs {
		if sub.Topic != topic {
			out = append(out, sub)
		}
	}
	s.subs = out
	if s.subFilter == topic {
		s.subFilter = ""
	}
}

// mockPublish appends the message sent, and — as a broker does — delivers
// it to every connection on the same broker that subscribes to its topic,
// this one included.
//
// 地址相同就当作同一个 broker：一条连接扮设备发上报，另一条扮后端订阅着，
// 后端的消息流里就收得到。这正是要同时连多条的那个用法，骨架里要演示得出来。
func (a *app) mockPublish(now time.Time) {
	from := a.mock.conn.cur()
	topic := strings.TrimSpace(from.pubTopic)
	if topic == "" || (from.form.Protected && !from.unlocked) {
		return // 受保护的连接要先「本轮解锁」才发（执行锁）
	}
	at := now.Format("15:04:05.000")
	msg := mockMessage{Time: at, Dir: "发", Topic: topic, Payload: from.pubBody, QoS: from.pubQoS, Retain: from.pubRetain}
	from.msgs = append(from.msgs, msg)
	broker := from.liveForm.addr()
	got := msg
	got.Dir = "收"
	// 自己先收（它就是刚才的那一条回包），别的连接按侧栏顺序。
	to := []*connSession{from}
	for _, id := range a.mock.conn.ids() {
		if s := a.mock.conn.sessions[id]; s != nil && s != from {
			to = append(to, s)
		}
	}
	for _, s := range to {
		if s.phase != connConnected || s.liveForm.addr() != broker {
			continue
		}
		for _, sub := range s.subs {
			if mockTopicMatch(sub.Topic, topic) {
				s.msgs = append(s.msgs, got)
				break
			}
		}
	}
}

// mockTopicMatch is MQTT's filter match, + for one level and # for the rest.
// 骨架不碰 core，所以这里自带一份；core/verify 里有真的那一份。
func mockTopicMatch(filter, topic string) bool {
	f := strings.Split(filter, "/")
	t := strings.Split(topic, "/")
	for i, p := range f {
		if p == "#" {
			return true
		}
		if i >= len(t) {
			return false
		}
		if p != "+" && p != t[i] {
			return false
		}
	}
	return len(f) == len(t)
}

// shownMessages is the stream as the subscription filter narrows it: the
// indexes into msgs, so that a selection survives changing the filter.
//
// 「发」的消息不属于任何订阅，但它们留在过滤后的流里：只看回包、看不到是
// 哪一条发布引出的它们，消息流就失去了「发了什么、回了什么」的上下文。
func (s *connSession) shownMessages() []int {
	var out []int
	for i, msg := range s.msgs {
		if s.subFilter == "" || msg.Dir == "发" || mockTopicMatch(s.subFilter, msg.Topic) {
			out = append(out, i)
		}
	}
	return out
}

// subCount is how many received messages a subscription caught.
func (s *connSession) subCount(filter string) int {
	n := 0
	for _, msg := range s.msgs {
		if msg.Dir == "收" && mockTopicMatch(filter, msg.Topic) {
			n++
		}
	}
	return n
}

// replyTo is the first message received after msgs[i], or -1. It is what
// 「存成用例」 pairs a sent message with: 发了这一条，等的是接下来收到的那条。
func (s *connSession) replyTo(i int) int {
	for j := i + 1; j < len(s.msgs); j++ {
		if s.msgs[j].Dir == "收" {
			return j
		}
	}
	return -1
}

// --- 视图 -----------------------------------------------------------------

// mockConnect is the 连接 page.
func (a *app) mockConnect(c *ui.Context) {
	a.mock.ensure()
	a.mockConnectTick(time.Now())
	m := a.mock.conn.cur()
	// 不挂「草图」横幅：这一页的样子已经定了，横幅只剩下占一行、把表单往下
	// 推。数据仍是假的，这一点留在文件头的注释里。
	//
	// 根节点按连接 ID 挂 key：几条连接用的是同一套控件，不分开的话光标、
	// 撤销记录、折叠的动画、消息列表的滚动位置会从一条连接串到另一条。
	ui.Column(c.Key("conn-" + m.id)).Fill().MinWidth(0).Gap(10).Children(func() {
		a.saveEnvPanel(c, m)
		if m.showsSession() {
			a.mockSession(c)
			return
		}
		a.mockConnForm(c)
	})
}

// mockConnForm is the page while not connected: the form, and under its
// button what is happening — 连接中…, or why it failed.
//
// 表单分两层：上面一张卡片是每次连接都要看一眼的（版本、传输、地址、身份），
// 下面是按主题收起来的高级参数。只属于 MQTT 5 的字段只在选了 5 时出现，
// TLS 只在 mqtts / wss 时出现，WebSocket 路径只在 ws / wss 时出现——
// 摆一个此刻不起作用的字段，等于让人去猜它为什么没效果。
func (a *app) mockConnForm(c *ui.Context) {
	t := c.Theme()
	m := a.mock.conn.cur()
	busy := m.phase == connConnecting
	failed := m.phase == connFailed
	// 从消息流点「编辑连接」进来的：消息流还在后面等着。
	editing := m.editing && m.hasSession()

	// 高级参数全展开时比窗口高：整张表单放进滚动区，按钮跟在表单后面。
	// 标题不在这里：它在顶栏（pageHeading），不随表单滚走。
	ui.Scroll(c).Fill().Children(func() {
		ui.Column(c).MaxWidth(560).Gap(8).Children(func() {
			for _, e := range []string{a.mock.conn.loadErr, a.mock.conn.saveErr} {
				if e != "" {
					ui.Text(c, e).FontSize(a.t().Text.Meta).TextColor(t.Danger).Wrap()
				}
			}
			if m.note != "" {
				ui.Text(c, m.note).FontSize(a.t().Text.Meta).TextColor(t.Warning).Wrap()
			}
			if !a.mock.conn.isSaved(m.id) && !m.hasSession() {
				a.fillRow(c, m)
			}
			if l := a.fromEnvLabel(m.form.FromEnv); l != "" {
				ui.Text(c, l).FontSize(a.t().Text.Meta).TextColor(t.TextMuted)
			}
			f := &m.form
			a.connectForm(c, "mk", &f.connDraft, &m.groups, formConcrete, busy, m.formErrField)
			a.connRow(c, "密码", func() { a.mockPasswordInput(c, busy) })
			a.connRow(c, "自动重连", func() {
				ui.Checkbox(c.Key("mk-reconnect"), &f.AutoReconnect, "断开后自动重连").Disabled(busy)
			})
			ui.Row(c).Gap(8).AlignItems(ui.Center).Margin(8, 0, 0, 0).Children(func() {
				if busy {
					ui.Spinner(c)
					ui.Text(c, "连接中…").TextColor(t.TextMuted)
					if ui.Button(c.Key("mk-cancel"), "取消").Clicked() {
						a.mockCancelConnect()
					}
					return
				}
				if ui.PrimaryButton(c.Key("mk-connect"), "连接").Clicked() {
					a.mockConnectStart(m, time.Now())
				}
				// 已保存的连接叫「保存修改」，没有改动时点不了；新连接叫
				// 「保存连接」——连不上的 broker 也能先把参数存下来。
				label, unchanged := "保存连接", false
				if a.mock.conn.isSaved(m.id) {
					label, unchanged = "保存修改", !a.mock.conn.formChanged()
				}
				if ui.Button(c.Key("mk-save-conn"), label).Disabled(unchanged).Clicked() {
					a.mockSaveConn()
				}
				a.saveEnvButton(c, m)
				if editing {
					ui.Spacer(c)
					if ui.Button(c.Key("mk-back-stream"), "返回消息流").Clicked() {
						a.mockBackToStream()
					}
				}
			})
			// 改的是一条有消息流的连接：连上之后那些消息还在不在，按下之前
			// 就该知道。
			if editing {
				note := "地址没改，连接后消息流接着记"
				if !m.keepsStream() {
					note = "地址改了，连接后消息流从头开始"
				}
				ui.Text(c, note).FontSize(a.t().Text.Meta).TextColor(t.TextMuted)
			}
			if m.formErr != "" {
				ui.Text(c, m.formErr).FontSize(a.t().Text.Meta).TextColor(t.Danger).Wrap()
			}
			if m.formNote != "" {
				ui.Text(c, m.formNote).FontSize(a.t().Text.Meta).TextColor(t.TextMuted).Wrap()
			}
			if failed {
				ui.Text(c, "连接失败："+m.failReason).FontSize(a.t().Text.Meta).TextColor(t.Danger).Wrap()
			}
		})
	})
}

// titlePadX and titlePadY are the padding of the title's button: the box
// its rename input keeps (inPlaceInput).
const (
	titlePadX float32 = 6
	titlePadY float32 = 2
)

// mockConnTitle is the connection's name, renamed where it stands
// (editableTitle). 不在表单里另加一行「名称」：名字本来就写在这儿，再加一个
// 框就是同一件事出现两次。
func (a *app) mockConnTitle(c *ui.Context) {
	m := a.mock.conn.cur()
	res, start := a.editableTitle(c, "mk-title", a.mock.conn.title(m.id), "重命名连接", "连接名",
		m.renaming, &m.nameDraft, &m.nameEdit)
	switch res {
	case editCancel, editEmpty:
		a.mockCancelRename()
	case editCommit:
		a.mockCommitRename()
	}
	if start {
		a.mockStartRename()
	}
}

// pencilIcon is the title's 「可以改」 glyph.
var pencilIcon = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16" width="16" height="16">
<path d="M10.5 2.5l3 3-8 8H2.5v-3z" fill="none" stroke="currentColor" stroke-width="1.2" stroke-linejoin="round"/>
<line x1="9" y1="4" x2="12" y2="7" stroke="currentColor" stroke-width="1.2"/>
</svg>`))

// mockPasswordInput is the password, shown as dots until the eye inside its
// right end is pressed. 排查「用户名或密码错误」时，第一件事就是看清楚填的
// 到底是什么。
//
// 工具包的输入框没有放图标的位置：眼睛是叠在输入框右端的绝对定位按钮，
// 输入框右边让出同样宽的内边距。不自己画一个「长得像输入框」的外框，
// 是为了保住输入框原生的边框和聚焦描边。
//
// 光让内边距不够：工具包裁输入框的文字裁在边框内侧、不是内边距内侧，
// 内边距只管聚焦时光标别滚进去。没聚焦时长密码照样画进右边那一截、
// 从图标底下透出来。所以按钮自己铺一层和输入框同色的底，把那一截盖住；
// 上下各让 1 不盖边框。
func (a *app) mockPasswordInput(c *ui.Context, busy bool) {
	const eye = 28 // 按钮边长
	t := c.Theme()
	m := a.mock.conn.cur()
	// 已保存的密码显示成固定的一排点，不是一个字一个点：这时什么都没在输，
	// 点的个数只会告诉旁人密码有几位。点进框里，点就清掉、等着输新的；
	// 什么都没输就离开，还是用原来那个。输入时照旧一个字一个点——那是
	// 按键有没有生效的唯一反馈。
	masked := m.passKept && !m.passFocus
	value := &m.pass
	if masked {
		mask := passMask
		value = &mask
	}
	ui.Row(c).Grow(1).MinWidth(0).Children(func() {
		in := ui.TextInput(c.Key("mk-pass"), value).Grow(1).MinWidth(0).
			PaddingEnd(t.Space(1) + eye).Disabled(busy).Label("密码")
		// 保存的密码从不明文显示：眼睛只看这一次新输的。
		if !m.showPass || m.passKept {
			in.Password()
		}
		if m.passKept {
			in.Placeholder("已保存，输入以替换")
		}
		m.passFocus = in.Focused()
		if m.passKept && m.pass != "" {
			m.passKept = false // 开始输了：新密码替换保存的那个
		}
		label, icon := "显示密码", eyeIcon
		if m.showPass && !m.passKept {
			label, icon = "隐藏密码", eyeOffIcon
		}
		if m.passKept {
			label = "已保存的密码不显示"
		}
		b := ui.ButtonBase(c.Key("mk-pass-eye")).Absolute().Right(1).Top(1).Bottom(1).
			Width(eye + t.Space(1) - 1).Radius(t.Radius).Background(t.Surface).Center().
			Label(label).Tooltip(label).Disabled(m.passKept)
		b.Children(func() {
			col := t.TextMuted
			if b.Hovered() && !m.passKept {
				col = t.Text
			}
			ui.Icon(c, icon).Size(16, 16).TextColor(col)
		})
		if b.Clicked() {
			m.showPass = !m.showPass
		}
	})
}

// passMask is what a saved password shows as: the same row of dots, however
// long the password is.
const passMask = "\u2022\u2022\u2022\u2022\u2022\u2022\u2022\u2022"

// connRow is one labelled row of the connection form. 它不用 fieldRow：
// 那边 72 的标签宽装不下 Session Expiry、Topic Alias Max 这些协议原名，而
// 这些名字要按原样写——它们就是 broker 文档和抓包里出现的那个词。
//
// 每行至少一个输入框高：勾选框那几行本来矮一截，夹在输入框行之间行距忽大
// 忽小。
func (a *app) connRow(c *ui.Context, label string, build func()) {
	ui.Row(c).Gap(8).AlignItems(ui.Center).MinHeight(32).Children(func() {
		ui.Text(c, label).Width(112).Shrink(0).FontSize(a.t().Text.Body).TextColor(c.Theme().TextMuted)
		build()
	})
}

// connGroup is the body of an advanced group. 不缩进：标签和上面基本参数的
// 标签对齐同一列，组的范围靠标题和分隔线已经看得出来。
//
// ui.Collapsible 的内容区自带 Space(5.5) 的起始内边距（为了和箭头后的标题
// 对齐），而且没有开口改它；这里用等量的负外边距抵掉。
func (a *app) connGroup(c *ui.Context, build func()) {
	ui.Column(c).Gap(8).Padding(4, 0, 10, 0).MarginStart(-c.Theme().Space(5.5)).Children(build)
}

// mockRandomClientID is buoy- and eight hex digits: brokers kick the older
// of two clients with one ID, 撞了 ID 的两个客户端会互相把对方踢下线。
func mockRandomClientID() string {
	var b [4]byte
	_, _ = rand.Read(b[:])
	return "buoy-" + hex.EncodeToString(b[:])
}

// eyeIcon and eyeOffIcon are the password field's 显示 / 隐藏 glyphs.
var eyeIcon = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16" width="16" height="16">
<path d="M1.5 8s2.4-4.5 6.5-4.5S14.5 8 14.5 8 12.1 12.5 8 12.5 1.5 8 1.5 8z" fill="none" stroke="currentColor" stroke-width="1.2" stroke-linejoin="round"/>
<circle cx="8" cy="8" r="2" fill="none" stroke="currentColor" stroke-width="1.2"/>
</svg>`))

var eyeOffIcon = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16" width="16" height="16">
<path d="M1.5 8s2.4-4.5 6.5-4.5S14.5 8 14.5 8 12.1 12.5 8 12.5 1.5 8 1.5 8z" fill="none" stroke="currentColor" stroke-width="1.2" stroke-linejoin="round"/>
<circle cx="8" cy="8" r="2" fill="none" stroke="currentColor" stroke-width="1.2"/>
<line x1="2.5" y1="13.5" x2="13.5" y2="2.5" stroke="currentColor" stroke-width="1.2"/>
</svg>`))

// mockSession is the page while connected, or after the connection dropped:
// the status line, the subscriptions, the stream with the selected message's
// detail, and — only while connected — the publish box.
func (a *app) mockSession(c *ui.Context) {
	m := a.mock.conn.cur()
	up := m.phase == connConnected
	a.mockSessionHeader(c)
	ui.Row(c).Grow(1).MinHeight(0).MinWidth(0).Gap(12).AlignItems(ui.Stretch).Children(func() {
		a.mockSubsPane(c, up)
		ui.Column(c).Grow(1).MinWidth(0).Gap(8).Children(func() {
			a.mockStream(c)
			// 「存成用例」占的是详情的位置，不是整页下方一条：它说的就是
			// 选中的这一条，放在别处会把消息流挤成一行、压住左边的订阅。
			switch {
			case m.msgSel < 0 || m.msgSel >= len(m.msgs):
			case m.saving:
				a.mockSaveCasePanel(c)
			default:
				a.mockMessageDetail(c, m.msgSel, up)
			}
		})
	})
	if up {
		a.mockPublishBox(c)
	}
}

// mockSessionHeader is the one line the form collapses into, and where the
// session says where it stands: 已连接、连接中、已断开、连接失败——after the
// first connect none of these leave the stream.
func (a *app) mockSessionHeader(c *ui.Context) {
	t := c.Theme()
	m := a.mock.conn.cur()
	a.card(c, ui.Column(c).Gap(4).Padding(8)).Children(func() {
		if m.note != "" {
			ui.Text(c, m.note).FontSize(a.t().Text.Meta).TextColor(t.Warning).Wrap()
		}
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			switch m.phase {
			case connConnected:
				ui.Text(c, "●").TextColor(t.Success)
				ui.Text(c, "已连接").Bold()
			case connConnecting:
				ui.Spinner(c)
				ui.Text(c, "连接中…").Bold()
			case connFailed:
				ui.Text(c, "●").TextColor(t.Danger)
				ui.Text(c, "连接失败").Bold().TextColor(t.Danger)
			default:
				ui.Text(c, "●").TextColor(t.TextMuted)
				ui.Text(c, "已断开").Bold().TextColor(t.TextMuted)
			}
			lf := m.liveForm
			addr := fmt.Sprintf("%s · MQTT %s", lf.addr(), mqttVersions[lf.protocol])
			if lf.username != "" {
				addr += " · " + lf.username
			}
			ui.Text(c, addr).FontSize(a.t().Text.Meta).TextColor(t.TextMuted).SingleLine().Shrink(1).MinWidth(0)
			ui.Spacer(c)
			// 连上之后才知道这条值不值得留：没保存的连接在这里存。已保存的
			// 在这一页没有可改的东西，不给按钮。
			if !a.mock.conn.isSaved(m.id) && !m.naming {
				if ui.Button(c.Key("mk-save-live"), "保存连接").Clicked() {
					a.mockStartNaming()
				}
			}
			a.saveEnvButton(c, m)
			switch m.phase {
			case connConnected:
				if ui.Button(c.Key("mk-disconnect"), "断开").Clicked() {
					a.mockDisconnect()
				}
			case connConnecting:
				if ui.Button(c.Key("mk-cancel"), "取消").Clicked() {
					a.mockCancelConnect()
				}
			default:
				if ui.Button(c.Key("mk-edit-conn"), "编辑连接").Clicked() {
					a.mockEditConn()
				}
				if ui.PrimaryButton(c.Key("mk-reconnect"), "重新连接").Clicked() {
					a.mockConnectStart(m, time.Now())
				}
			}
		})
		if m.naming {
			a.mockNamingRow(c)
		}
		if m.phase == connFailed {
			ui.Text(c, m.failReason).FontSize(a.t().Text.Meta).TextColor(t.Danger).Wrap()
		}
		// 编辑过又「返回消息流」：顶栏写的是连着的那份，重新连接用的是表单
		// 里改过的那份。两者不一样时说一声，否则「重新连接」连去哪儿是个谜。
		if m.phase != connConnected && m.phase != connConnecting && m.form != m.liveForm {
			note := "参数改过了，重新连接时生效"
			if m.form.addr() != m.liveForm.addr() {
				note = "地址改成了 " + m.form.addr() + "，重新连接后消息流从头开始"
			}
			ui.Text(c, note).FontSize(a.t().Text.Meta).TextColor(t.TextMuted).Wrap()
		}
	})
}

// mockNamingRow is the header's second line while saving the live
// connection: its name, 保存, 取消, and why a name cannot be taken.
func (a *app) mockNamingRow(c *ui.Context) {
	t := c.Theme()
	m := a.mock.conn.cur()
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Text(c, "保存为").FontSize(a.t().Text.Meta).TextColor(t.TextMuted)
		in := ui.TextInput(c.Key("mk-naming"), &m.namingDraft).Width(280).
			Placeholder(m.liveForm.host).AutoFocus().Label("连接名")
		if m.namingErr != "" {
			in.Border(1, t.Danger)
		}
		if in.Changed() {
			m.namingErr = ""
		}
		switch {
		case in.Shortcut(0, ui.KeyEscape):
			a.mockCancelNaming()
		case in.Submitted():
			a.mockCommitNaming()
		}
		if ui.PrimaryButton(c.Key("mk-naming-ok"), "保存").Clicked() {
			a.mockCommitNaming()
		}
		if ui.Button(c.Key("mk-naming-cancel"), "取消").Clicked() {
			a.mockCancelNaming()
		}
		if m.namingErr != "" {
			ui.Text(c, m.namingErr).FontSize(a.t().Text.Meta).TextColor(t.Danger)
		}
	})
}

// mockSubsPane is the subscriptions: each with its QoS and how many messages
// it caught. Choosing one narrows the stream to it; choosing it again shows
// everything.
func (a *app) mockSubsPane(c *ui.Context, up bool) {
	t := c.Theme()
	m := a.mock.conn.cur()
	ui.Column(c).Width(220).Shrink(0).Gap(6).Children(func() {
		ui.Text(c, "订阅").FontSize(a.t().Text.Meta).TextColor(t.TextMuted)
		for i, s := range m.subs {
			s := s
			row := ui.Row(c.Key(fmt.Sprintf("mk-sub-%d", i))).Gap(6).Padding(8).Radius(t.Radius).AlignItems(ui.Center)
			if m.subFilter == s.Topic {
				row.Background(mockChosen(t))
			} else {
				row.Background(a.t().Panel)
			}
			row.Children(func() {
				ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
					ui.Text(c, s.Topic).FontSize(a.t().Text.Body).SingleLine()
					ui.Textf(c, "QoS %d · %d 条", s.QoS, m.subCount(s.Topic)).
						FontSize(a.t().Text.Meta).TextColor(t.TextMuted)
				})
				if up {
					x := ui.ButtonBase(c.Key(fmt.Sprintf("mk-unsub-%d", i))).Size(20, 20).Radius(t.Radius).
						Label("取消订阅 " + s.Topic).Tooltip("取消订阅")
					x.Children(func() { ui.Text(c, "×").TextColor(t.TextMuted) })
					if x.Clicked() {
						a.mockUnsubscribe(s.Topic)
					}
				}
			})
			if row.Clicked() {
				if m.subFilter == s.Topic {
					m.subFilter = ""
				} else {
					m.subFilter = s.Topic
				}
			}
		}
		if len(m.subs) == 0 {
			ui.Text(c, "还没有订阅").FontSize(a.t().Text.Meta).TextColor(t.TextMuted)
		}
		if up {
			ui.TextInput(c.Key("mk-newsub"), &m.newSub).FillWidth().Placeholder("devices/+/status")
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				a.mockQoSPicker(c, "mk-newsub-qos", &m.newSubQoS)
				if ui.Button(c.Key("mk-sub-go"), "订阅").Disabled(strings.TrimSpace(m.newSub) == "").Clicked() {
					a.mockSubscribe()
				}
			})
		}
	})
}

// mockChosen is the face of a chosen row: the text color, thin, as the
// sidebar's chosen item. Selection 带着强调色，大块铺在一行上读起来像报错。
func mockChosen(t *ui.Theme) ui.Color { return t.Text.Alpha(0.10) }

// mockQoSPicker is a compact QoS 0 / 1 / 2 menu.
func (a *app) mockQoSPicker(c *ui.Context, key string, qos *int) {
	ui.PopoverMenuButton(c.Key(key), fmt.Sprintf("QoS %d", *qos), func(menu *ui.Menu) {
		for q := 0; q <= 2; q++ {
			if menu.Item(fmt.Sprintf("QoS %d", q)).Checked(*qos == q).Chosen() {
				*qos = q
			}
		}
	})
}

// mockStream is the messages, oldest first, sent and received together: the
// order is the context — 发了什么、回了什么.
func (a *app) mockStream(c *ui.Context) {
	t := c.Theme()
	m := a.mock.conn.cur()
	shown := m.shownMessages()
	ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
		ui.Text(c, "消息").FontSize(a.t().Text.Meta).TextColor(t.TextMuted)
		if m.subFilter != "" {
			ui.Textf(c, "· 只看 %s", m.subFilter).FontSize(a.t().Text.Meta).TextColor(t.TextMuted)
		}
	})
	if len(shown) == 0 {
		ui.Column(c).Grow(1).Center().Children(func() {
			ui.Text(c, "还没有消息").TextColor(t.TextMuted)
		})
		return
	}
	ui.List(c, &m.msgList, len(shown), func(row int) {
		i := shown[row]
		msg := m.msgs[i]
		r := ui.Row(c).Gap(8).PaddingX(8).PaddingY(6).Radius(t.Radius).AlignItems(ui.Center)
		if m.msgSel == i {
			r.Background(mockChosen(t))
		}
		r.Children(func() {
			ui.Text(c, msg.Time).FontSize(a.t().Text.Meta).TextColor(t.TextMuted).SingleLine().Shrink(0)
			dir := ui.Text(c, msg.Dir).FontSize(a.t().Text.Meta).Bold().Shrink(0)
			if msg.Dir == "发" {
				dir.TextColor(t.Accent)
			} else {
				dir.TextColor(t.Success)
			}
			ui.Text(c, msg.Topic).FontSize(a.t().Text.Body).SingleLine().Shrink(0)
			ui.Text(c, msg.Payload).FontSize(a.t().Text.Meta).Font("monospace").TextColor(t.TextMuted).
				SingleLine().Shrink(1).MinWidth(0)
		})
		if r.Clicked() {
			if m.msgSel == i {
				m.msgSel = -1
			} else {
				m.msgSel = i
			}
			m.saving = false
		}
	}).Grow(1).MinHeight(0)
}

// mockMessageDetail is the whole of one message: its attributes, and the
// payload formatted. A sent message offers 「存成用例」 — it pairs with the
// next message received.
func (a *app) mockMessageDetail(c *ui.Context, i int, up bool) {
	t := c.Theme()
	m := a.mock.conn.cur()
	msg := m.msgs[i]
	a.card(c, ui.Column(c).Gap(6).Padding(10)).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, msg.Dir).Bold()
			ui.Text(c, msg.Topic).Bold().SingleLine().Shrink(1).MinWidth(0)
			meta := fmt.Sprintf("QoS %d · %s", msg.QoS, msg.Time)
			if msg.Retain {
				meta += " · retain"
			}
			ui.Text(c, meta).FontSize(a.t().Text.Meta).TextColor(t.TextMuted).SingleLine()
			ui.Spacer(c)
			if msg.Dir == "发" {
				reply := m.replyTo(i)
				b := ui.Button(c.Key("mk-save-case"), "存成用例").Disabled(reply < 0)
				if reply < 0 {
					b.Tooltip("这条之后还没收到消息：用例的一步是「发布 → 等回包」，缺回包")
				}
				if b.Clicked() {
					m.saving = true
				}
			}
		})
		ui.Text(c, mockPretty(msg.Payload)).Font("monospace").FontSize(a.t().Text.Meta).Selectable()
	})
}

// mockPretty indents a JSON payload; anything else is shown as it is.
func mockPretty(payload string) string {
	var buf bytes.Buffer
	if json.Indent(&buf, []byte(payload), "", "  ") != nil {
		return payload
	}
	return buf.String()
}

// mockPublishBox is pinned at the bottom while connected, like a chat's
// input: publishing never needs scrolling to find the box.
//
// 它是**一个**输入框，不是一排控件：一条消息就是「发到哪 + 发什么 + 怎么发」，
// 原来主题一个框、QoS 一个按钮、retain 一个勾、正文又一个框，四块各有各的
// 边框，读起来像一张表单。现在只有外面一道边框（聚焦时变强调色，和单个输入
// 框一样），里面自上而下：
//
//   - 主题：一行，前面一个淡的「发布到」，是这条消息的抬头；
//   - 正文：等宽、两行起随内容长到八行，占框里的主体；
//   - 底边一条工具行：QoS、retain 做成安静的小块，平时不抢眼，右边是
//     ⌘↵ 的提示和「发送」。和聊天输入框把附件、模型这些放在底边是同一个道理：
//     它们是这条消息的属性，不是另一个表单项。
//
// 里面的输入框都去掉了自己的边框和底色，否则就又回到「框里套框」。
func (a *app) mockPublishBox(c *ui.Context) {
	t := c.Theme()
	m := a.mock.conn.cur()
	locked := m.form.Protected && !m.unlocked
	canSend := strings.TrimSpace(m.pubTopic) != "" && !locked
	send := func() {
		if canSend {
			a.mockPublish(time.Now())
		}
	}
	box := ui.Column(c.Key("mk-composer")).Background(a.t().Panel).Radius(t.Radius+2).Border(1, t.Border)
	if box.FocusWithin() {
		box.BorderColor(t.Accent)
	}
	box.Children(func() {
		ui.Row(c).Gap(6).AlignItems(ui.Center).PaddingX(12).PaddingY(6).Children(func() {
			ui.Text(c, "发布到").FontSize(a.t().Text.Meta).TextColor(t.TextMuted).Shrink(0)
			topic := ui.TextInput(c.Key("mk-pub"), &m.pubTopic).Grow(1).MinWidth(0).Placeholder("主题").
				Label("主题").PaddingX(0).PaddingY(2).Border(0, ui.Color{}).Background(ui.Color{})
			if topic.Submitted() || topic.Shortcut(ui.Cmd, ui.KeyEnter) {
				send()
			}
		})
		ui.Column(c).Height(1).Background(t.Border).Shrink(0).MarginX(12)
		// Lines 而不是 Height：TextArea 自带一个约五行的最小高度，写死的
		// 高度压不住它。两行起、随内容长到八行，和聊天输入框一样。
		body := ui.TextArea(c.Key("mk-body"), &m.pubBody).MinHeight(0).Lines(2, 8).MinWidth(0).
			Font("monospace").Placeholder("消息内容").Label("消息内容").
			PaddingX(12).PaddingY(8).Border(0, ui.Color{}).Background(ui.Color{})
		if body.Shortcut(ui.Cmd, ui.KeyEnter) {
			send()
		}
		ui.Row(c).Gap(6).AlignItems(ui.Center).PaddingX(8).PaddingY(6).Children(func() {
			a.mockQoSChip(c, "mk-pub-qos", &m.pubQoS)
			a.mockFlagChip(c, "mk-pub-retain", &m.pubRetain, "retain")
			ui.Spacer(c)
			if m.form.Protected {
				ui.Checkbox(c.Key("mk-unlock"), &m.unlocked, msgUnlockThisRun()).Tooltip(msgUnlockHint())
			}
			ui.Text(c, "⌘↵ 发送").FontSize(a.t().Text.Meta).TextColor(t.TextMuted).Shrink(0)
			if ui.PrimaryButton(c.Key("mk-pub-go"), "发送").Disabled(!canSend).Clicked() {
				send()
			}
		})
	})
}

// mockChip is the quiet face of a control on the composer's bottom edge: no
// border, a tint while the pointer is on it, the accent while on.
func mockChip(t *ui.Theme, b ui.Element, on bool) ui.Element {
	b = b.PaddingX(8).PaddingY(4).Radius(t.Radius).Gap(4)
	switch {
	case on:
		b.Background(t.Accent.Alpha(0.14)).TextColor(t.Accent)
	case b.Hovered():
		b.Background(t.Text.Alpha(0.08)).TextColor(t.Text)
	default:
		b.TextColor(t.TextMuted)
	}
	return b
}

// mockQoSChip is the QoS menu as a chip of the composer.
func (a *app) mockQoSChip(c *ui.Context, key string, qos *int) {
	t := c.Theme()
	b := mockChip(t, ui.ButtonBase(c.Key(key)), false).Label(fmt.Sprintf("QoS %d", *qos))
	b.Children(func() {
		ui.Textf(c, "QoS %d", *qos).FontSize(a.t().Text.Meta).SingleLine()
		ui.Icon(c, chevronIcon).Size(10, 10)
	})
	b.PopoverMenuButton(func(menu *ui.Menu) {
		for q := 0; q <= 2; q++ {
			if menu.Item(fmt.Sprintf("QoS %d", q)).Checked(*qos == q).Chosen() {
				*qos = q
			}
		}
	})
}

// mockFlagChip is an on/off flag as a chip of the composer: a check box to
// assistive technology, a tinted chip to the eye.
func (a *app) mockFlagChip(c *ui.Context, key string, on *bool, label string) {
	t := c.Theme()
	b := mockChip(t, ui.CheckboxBase(c.Key(key), on), *on).Label(label)
	b.Children(func() { ui.Text(c, label).FontSize(a.t().Text.Meta).SingleLine() })
}

// chevronIcon is the small 「⌄」 of a menu chip.
var chevronIcon = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 10 10" width="10" height="10">
<path d="M2 3.5 L5 6.5 L8 3.5" fill="none" stroke="currentColor" stroke-width="1.3" stroke-linecap="round" stroke-linejoin="round"/>
</svg>`))

// mockSaveCasePanel turns the sent message selected and the reply after it
// into one step of a case: 发布这一条 → 等那一条 → 断言它的内容.
func (a *app) mockSaveCasePanel(c *ui.Context) {
	t := c.Theme()
	m := a.mock.conn.cur()
	if m.msgSel < 0 || m.msgSel >= len(m.msgs) {
		return
	}
	reply := m.replyTo(m.msgSel)
	if reply < 0 {
		return
	}
	sent, got := m.msgs[m.msgSel], m.msgs[reply]
	a.card(c, ui.Column(c).Gap(8).Padding(10)).Children(func() {
		ui.Text(c, "存成用例").FontSize(a.t().Text.Title).Bold()
		ui.Textf(c, "发布 %s → 等待 %s → 断言回包内容", sent.Topic, got.Topic).
			FontSize(a.t().Text.Meta).TextColor(t.TextMuted)
		a.fieldRow(c, "用例名", func() {
			ui.TextInput(c.Key("mk-save-name"), &m.caseName).Grow(1)
		})
		a.fieldRow(c, "存到", func() {
			ui.TextInput(c.Key("mk-save-file"), &m.saveFile).Grow(1)
		})
		ui.Row(c).Gap(8).Children(func() {
			if ui.PrimaryButton(c.Key("mk-save-do"), "保存并打开").Clicked() {
				m.saving = false
				a.section = "cases"
			}
			if ui.Button(c.Key("mk-save-cancel"), "取消").Clicked() {
				m.saving = false
			}
		})
	})
}

// mockConnList is the 连接 页's half of the sidebar: every connection,
// saved or not, each with where it stands, under a title whose + makes a
// new one.
//
// 没保存的连接也在这里：原来侧栏只列保存的，一条连着的未保存连接一旦切走
// 就再也点不回来。「⋯」和右键给连接或断开、复制、重命名、删除（见 mockConnMenu）。
func (a *app) mockConnList(c *ui.Context) {
	a.mock.ensure()
	m := &a.mock.conn
	m.cur() // 选中的连接要是没了，先换成一条在的
	// 和画之前比，不和画完的 m.sel 比：菜单里的「复制」会自己换选中的连接，
	// 拿画完的比就会把它当成侧栏点了别的，又换回去。
	before := m.sel
	sel := before
	added := false
	a.listSidebar(c, &sel, func() {
		// 不叫「连接」：和导航项、连接按钮同名，一屏三个「连接」。
		added = a.listGroup(c, "所有连接", "新建连接", func() {
			for _, id := range m.ids() {
				a.mockConnItem(c, id)
			}
		})
	})
	if added {
		a.mockNewConn()
		return
	}
	if sel != before {
		m.choose(sel)
	}
}

// mockConnItem is one connection in the sidebar: its name, 未保存 when it is
// not saved, a dot for where it stands once it was ever connected, and its
// menu — on 「⋯」 while the pointer is on the row, and on a right click.
// A double click renames it where it stands.
//
// 状态用圆点不用文字徽标：「已连接」「连接失败」一个就占五六十像素，侧栏
// 统共一百八十来宽，名字被挤成「已下线的 br…」。点的颜色和顶栏那颗一样
// （绿 / 琥珀 / 红 / 灰）。
//
// 不挂悬停提示：名字已经不被挤，提示只是一个半秒后冒出来的深色气泡，和
// 浅色的侧栏不搭，还盖住下一行。
//
// 「⋯」只在悬停时出现、占的是状态点的位置：常驻会让每一行都多一个按钮，
// 摆在状态点旁边又会把名字再挤一截。右键菜单还在，但没人会去猜右键。
func (a *app) mockConnItem(c *ui.Context, id string) {
	t := c.Theme()
	m := &a.mock.conn
	if m.sideRename == id {
		a.mockSideRenameRow(c, id)
		return
	}
	s := m.sessions[id]
	status, dot := "", ui.Color{}
	if s != nil {
		switch s.phase {
		case connConnected:
			status, dot = "已连接", t.Success
		case connConnecting:
			status, dot = "连接中", t.Warning
		case connFailed:
			status, dot = "连接失败", t.Danger
		case connDropped:
			status, dot = "已断开", t.TextMuted
		}
	}
	it := ui.SidebarItem(c, id, nil, m.title(id))
	menuOpen := m.menu.owner == id
	hover := it.Hovered() || menuOpen
	it.Children(func() {
		if !m.isSaved(id) {
			ui.Text(c, "未保存").FontSize(a.t().Text.Meta).TextColor(t.TextMuted).Shrink(0)
		}
		if hover {
			more := a.moreButton(c, &m.menu, id, "conn-more-"+id, "更多操作 "+m.title(id))
			a.mockConnMenu(c, id, more)
		} else if status != "" {
			ui.Column(c).Size(8, 8).Radius(4).Shrink(0).Background(dot).Label(status)
		}
	})
	if it.RightClicked() {
		m.menu.open(id)
	}
	if it.DoubleClicked() {
		a.mockStartSideRename(id)
	}
}

// mockConnMenu is a connection's menu while it shows, the same from 「⋯」 and
// a right click.
func (a *app) mockConnMenu(c *ui.Context, id string, anchor ui.Element) {
	m := &a.mock.conn
	if m.menu.owner != id {
		return
	}
	// 连接和断开按状态二选一，放最前：这是对一条连接最常做的事。没有「编辑」：
	// 单击这一行就是表单；连着时不给改，断开后顶栏有「编辑连接」。
	var entries []menuEntry
	s := m.session(id)
	switch {
	case s == nil:
	case s.phase == connConnected || s.phase == connConnecting:
		entries = append(entries, menuEntry{"drop", "断开", false, func() {
			s.phase = connDropped
			if !s.hasSession() {
				s.phase = connIdle // 第一次还没连上就断：回到没连过的样子
			}
		}})
	default:
		// 连上过的叫「重新连接」，和顶栏那个按钮同名。
		label := "连接"
		if s.hasSession() {
			label = "重新连接"
		}
		entries = append(entries, menuEntry{"connect", label, false, func() { a.mockConnectStart(s, time.Now()) }})
	}
	entries = append(entries,
		menuEntry{"copy", "复制", false, func() { a.mockCopyConn(id) }},
		menuEntry{"rename", "重命名", false, func() { a.mockStartSideRename(id) }},
		menuEntry{"delete", "删除", true, func() { a.mockDeleteConn(id) }})
	a.rowMenuPopover(c, &m.menu, id, "conn-menu-", "连接操作", entries, anchor)
}

// mockSideRenameRow is a sidebar row turned into an input: Enter or a click
// elsewhere takes the name, Esc puts the row back, and a name that cannot be
// taken is said under it.
func (a *app) mockSideRenameRow(c *ui.Context, id string) {
	m := &a.mock.conn
	// 输入框就是原来那一行的盒子（sideRowBox）：进入改名时下面的行不跳，
	// 名字也不往右挪。
	switch a.inPlaceInput(c, "side-rename-"+id, m.title(id), &m.sideDraft, sideRowBox(c.Theme()), &m.sideEdit, func(in ui.Element) {
		in.FillWidth().Label("连接名")
	}) {
	case editCancel, editEmpty:
		a.mockCancelSideRename()
	case editCommit:
		a.mockCommitSideRename()
	}
}

// sideRowBox is a sidebar row's box, as ui.SidebarItem lays it out (padding
// Space(2) by Space(1.5), the theme's font): what a row turned into an input
// keeps. 改了侧栏行的样子要跟着改这里，TestInPlaceEditsKeepTheirBox 会先报。
func sideRowBox(t *ui.Theme) editBox { return editBox{padX: t.Space(2), padY: t.Space(1.5)} }

// --- 保存的连接存在哪 -----------------------------------------------------

func msgFromEnvLabel(env string) string { return "来自 " + env }
func msgConnectionDeleteFailed(err error) string {
	return fmt.Sprintf("删除没写进连接文件，连接还在：%v", err)
}
func msgConnectionsLoad(err error) string {
	return fmt.Sprintf("保存的连接读不出来，这一页先不保存，免得把文件里原来的连接冲掉：%v", err)
}

// connPasswords is where connection passwords are kept; creds.Passwords is
// one.
type connPasswords interface {
	Get(key string) (string, error)
	Set(key, password string, keychainOnly bool) error
	Delete(key string) error
}

// connStore is the data directory the saved connections are written to,
// and where their passwords go (paramset.ConnPasswordKey).
type connStore struct {
	dir string
	// pw is asked each time, not kept: the keychain can be attached after
	// the page was first drawn.
	pw func() connPasswords
}

// attachConnStore points the 连接 page at the open data directory: its saved
// connections replace the seeded demo ones. Once per directory.
func (a *app) attachConnStore() {
	m := &a.mock.conn
	if a.lib == nil || a.lib.Dir == "" || (m.loadedDir == a.lib.Dir && !m.reread) {
		return
	}
	conns, err := config.LoadConnections(a.lib.Dir)
	prev := *m
	*m = mockConnState{sessions: map[string]*connSession{}, secrets: map[string]string{}, loadedDir: a.lib.Dir}
	// 从一个目录换到另一个：没保存的草稿是窗口里的东西，跟着走，不悄悄丢掉。
	// 上一个目录保存的连接不跟——它们属于那个目录。第一次接上目录时（prev 是
	// 演示用的种子数据）什么都不带。
	if prev.loadedDir != "" {
		m.nextNew = prev.nextNew
		for _, id := range prev.unsaved {
			if s := prev.sessions[id]; s != nil {
				m.unsaved = append(m.unsaved, id)
				m.sessions[id] = s
			}
		}
		if prev.sessions[prev.sel] != nil && slices.Contains(m.unsaved, prev.sel) {
			defer func() { m.sel = prev.sel }()
		}
	}
	if err != nil {
		m.loadErr = msgConnectionsLoad(err)
		m.cur()
		return
	}
	m.store = &connStore{dir: a.lib.Dir, pw: func() connPasswords { return a.passwords() }}
	for _, c := range conns {
		m.saved = append(m.saved, mockConnOf(c))
	}
	if len(m.saved) > 0 {
		m.sel = m.saved[0].ID
	}
}

// fromEnvLabel is 来自 <环境> for a connection made from environment id, or
// "" when it was not, or that environment is gone.
func (a *app) fromEnvLabel(id string) string {
	if id == "" || a.lib == nil || a.lib.Cfg == nil {
		return ""
	}
	if e, ok := a.lib.Cfg.Environment(id); ok {
		return msgFromEnvLabel(e.DisplayName())
	}
	return ""
}

// persist writes the saved connections to the store, if there is one.
func (m *mockConnState) persist() error {
	if m.store == nil {
		return nil
	}
	conns := make([]config.Connection, 0, len(m.saved))
	for _, cn := range m.saved {
		c, _, err := cn.connection()
		if err != nil {
			return err
		}
		conns = append(conns, c)
	}
	return config.SaveConnections(m.store.dir, conns)
}

// secret is connection id's saved password. With a store it is read once
// and remembered (in secrets, with known): the view asks every frame, and
// reading the keychain runs a command.
func (m *mockConnState) secret(id string) (string, bool) {
	if m.store != nil && !m.known[id] {
		pw, err := m.store.pw().Get(paramset.ConnPasswordKey(id))
		if err == nil {
			m.secrets[id] = pw
		} else {
			delete(m.secrets, id)
		}
		if m.known == nil {
			m.known = map[string]bool{}
		}
		m.known[id] = true
	}
	pw, ok := m.secrets[id]
	return pw, ok
}

func (m *mockConnState) setSecret(id, pw string, keychainOnly bool) error {
	if m.store != nil {
		delete(m.known, id)
		if err := m.store.pw().Set(paramset.ConnPasswordKey(id), pw, keychainOnly); err != nil {
			return err
		}
	}
	m.secrets[id] = pw
	return nil
}

func (m *mockConnState) dropSecret(id string) {
	delete(m.secrets, id)
	if m.store != nil {
		delete(m.known, id)
		_ = m.store.pw().Delete(paramset.ConnPasswordKey(id))
	}
}

// forgetSecrets drops what secret remembered, so the next ask reads again.
func (m *mockConnState) forgetSecrets() {
	m.known = nil
	if m.store != nil {
		m.secrets = map[string]string{}
	}
}

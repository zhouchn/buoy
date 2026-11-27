package main

import (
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
// conn.go —— 「连接」页的状态：一个 MQTT 客户端。视图在 connview.go。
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

// connectDelay is how long the fake connect takes. Long enough to see
// 连接中…, short enough not to be in the way.
const connectDelay = 700 * time.Millisecond

// connParams is one connection as the 连接 page holds it: a saved connection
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
type connParams struct {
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

func (cn *connParams) tls() bool { return cn.transport == transMQTTS || cn.transport == transWSS }
func (cn *connParams) ws() bool  { return cn.transport == transWS || cn.transport == transWSS }
func (cn *connParams) v5() bool  { return cn.protocol == mqttV5 }

// wsPath is the path as it goes in the address: only over WebSocket.
func (cn *connParams) wsPath() string {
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
func (cn *connParams) retarget(old int) {
	if cn.port == "" || cn.port == mqttDefaultPorts[old] {
		cn.port = mqttDefaultPorts[cn.transport]
	}
}

// newConnParams is a new connection with the protocol's usual defaults.
func newConnParams(name, host string, transport int, user, clientID string) connParams {
	cn := connParams{Name: name, connDraft: draftOfConnect(config.ConnectParams{Protocol: "5"})}
	cn.transport, cn.host, cn.username, cn.clientID = transport, host, user, clientID
	cn.retarget(transport)
	return cn
}

// connection is cn as it is saved, how many MQTT 5 fields that dropped
// because the protocol is 3.1.1, or what in cn cannot be taken.
func (cn connParams) connection() (config.Connection, int, error) {
	p, cleared, err := cn.connDraft.apply(formConcrete)
	if err != nil {
		return config.Connection{}, 0, err
	}
	return config.Connection{ID: cn.ID, Name: cn.Name, Protected: cn.Protected,
		AutoReconnect: cn.AutoReconnect, FromEnv: cn.FromEnv, Connect: p}, cleared, nil
}

// connParamsOf is a saved connection as the page holds it.
func connParamsOf(c config.Connection) connParams {
	return connParams{ID: c.ID, Name: c.Name, Protected: c.Protected, AutoReconnect: c.AutoReconnect,
		FromEnv: c.FromEnv, connDraft: draftOfConnect(c.Connect)}
}

// fakeMessage is one message of the stream.
type fakeMessage struct {
	Time    string
	Dir     string // 收 / 发
	Topic   string
	Payload string
	QoS     int
	Retain  bool
}

// fakeSub is one subscription.
type fakeSub struct {
	Topic string
	QoS   int
}

var fakeConns = []connParams{
	newConnParams("本地 broker", "127.0.0.1", transMQTT, "", "buoy-local"),
	newConnParams("预发 欧洲", "eu-stg.mqtt.example.com", transMQTTS, "dev", "buoy-scratch"),
	// 连不上的那一条：骨架靠它演示「连接失败」长什么样。
	newConnParams("已下线的 broker", "old.mqtt.invalid", transMQTTS, "dev", "buoy-scratch"),
}

var fakeSubs = []fakeSub{
	{Topic: "devices/+/config", QoS: 1},
	{Topic: "devices/+/ota/ack", QoS: 0},
}

var fakeMessages = []fakeMessage{
	{Time: "14:02:11.204", Dir: "发", Topic: "devices/SN123/battery", Payload: `{"soc":82,"temp":31}`, QoS: 1},
	{Time: "14:02:11.337", Dir: "收", Topic: "devices/SN123/config", Payload: `{"cmd":"config","ttl":600}`, QoS: 1},
	{Time: "14:02:13.880", Dir: "发", Topic: "devices/SN123/config/get", Payload: `{"ver":2}`, QoS: 1},
	{Time: "14:02:14.002", Dir: "收", Topic: "devices/SN123/config", Payload: `{"ver":2,"ttl":600}`, QoS: 1},
	{Time: "14:02:20.415", Dir: "收", Topic: "devices/SN900/ota/ack", Payload: `{"state":"accepted","bundle":"ota-1.8.bin"}`, QoS: 0},
}

// connState is the whole state of the 连接 page: the saved connections,
// the unsaved ones, and one session per connection.
//
// 多条连接可以同时在线：每条连接的一切——表单、连接状态、订阅、消息流、发布
// 框——都在它自己的 connSession 里，切换连接只是换着看哪一份，不会断开或清空
// 任何一条。用一边扮设备、一边扮后端，同时看两头，是这个客户端的本分。
//
// 连接按 ID 认，不按名字：改名只改名字。原来按名字认，改名、保存时要同步
// sel、live、msgsOf 三处引用，漏一处就认不出自己的会话。
type connState struct {
	saved []connParams // 保存的连接，带 ID，侧栏上的顺序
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
	form connParams
	// initForm and initPass are what an unsaved connection started as: one left as it was,
	// never connected, is dropped on leaving it, so that 新建连接 clicked and
	// left does not pile empty rows up in the sidebar.
	initForm connParams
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
	liveForm connParams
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

	subs      []fakeSub
	subFilter string // the subscription the stream is narrowed to; "" = all
	newSub    string
	newSubQoS int

	msgs    []fakeMessage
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

func newConnSession(id string, cn connParams) *connSession {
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

// newConnState is the seeded connections, the first chosen.
//
// 进来选中第一条保存的连接，和用例、参数集、环境几页一样。原来进来是一条
// 预先建好的未保存草稿：那是只有一条连接、页面就是一张表单时的样子；多条
// 连接以后侧栏列出全部连接，这条谁也没要的草稿就成了「新连接」一项，和
// 标题上的「新建连接」摆在一起像重复。要新的点「所有连接」右边的 +；一条保存的
// 都没有时，cur 自己开一条空白的。
func newConnState() connState {
	m := connState{sessions: map[string]*connSession{}}
	for _, cn := range fakeConns {
		cn.ID = cn.Name // 种子连接拿初始名字当 ID：之后改名，ID 不动
		m.saved = append(m.saved, cn)
	}
	if len(m.saved) > 0 {
		m.sel = m.saved[0].ID
	}
	m.secrets = map[string]string{}
	for id, pw := range fakeSecrets {
		m.secrets[id] = pw
	}
	return m
}

// fakeSecrets is the seeded connections' passwords, by ID.
var fakeSecrets = map[string]string{"预发 欧洲": "stg-9f3k2-secret"}

// --- 连接的集合 -----------------------------------------------------------

// ensure fills in a zero connState. 视图不得依赖构造函数：测试与任何一处
// app{} 直接构造都应当能渲染。
func (m *connState) ensure() {
	if m.sessions == nil {
		*m = newConnState()
	}
}

func (m *connState) savedIndex(id string) int {
	for i, cn := range m.saved {
		if cn.ID == id {
			return i
		}
	}
	return -1
}

func (m *connState) isSaved(id string) bool { return m.savedIndex(id) >= 0 }

// session is a connection's session, made the first time a saved one is
// looked at; nil for an ID that is no connection.
func (m *connState) session(id string) *connSession {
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
func (m *connState) cur() *connSession {
	if s := m.session(m.sel); s != nil {
		return s
	}
	m.sel = m.newDraft(newConnParams("", "", transMQTT, "", randomClientID()))
	return m.session(m.sel)
}

// newDraft adds an unsaved connection starting as cn, and returns its ID.
func (m *connState) newDraft(cn connParams) string {
	m.nextNew++
	// 草稿 ID 只在内存里用，不会落盘：保存时换成 config.NewConnectionID。
	id := fmt.Sprintf("draft-%d", m.nextNew)
	m.unsaved = append(m.unsaved, id)
	m.sessions[id] = newConnSession(id, cn)
	return id
}

// ids is every connection in sidebar order: the saved, then the unsaved.
func (m *connState) ids() []string {
	out := make([]string, 0, len(m.saved)+len(m.unsaved))
	for _, cn := range m.saved {
		out = append(out, cn.ID)
	}
	return append(out, m.unsaved...)
}

// title is what a connection is called: its name, or 新连接 when an unsaved
// one has none yet.
func (m *connState) title(id string) string {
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
func (m *connState) pristine(id string) bool {
	s := m.sessions[id]
	return s != nil && !m.isSaved(id) && !s.prefilled && s.form == s.initForm && s.pass == s.initPass &&
		s.phase == connIdle && s.msgs == nil
}

// choose shows another connection. 离开的那条：改名、起名框收起（回来时
// 它们不该还开着，更不该在失焦时偷偷提交）；没动过的未保存连接直接丢掉。
func (m *connState) choose(id string) {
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
func (m *connState) remove(id string) {
	wasSaved := m.isSaved(id)
	if i := m.savedIndex(id); i >= 0 {
		prev := append([]connParams(nil), m.saved...)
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
func (m *connState) nameTaken(name, id string) bool {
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
func (m *connState) keep(id string, cn connParams) (cleared int, _ error) {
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
	cn = connParamsOf(conn)
	prev := append([]connParams(nil), m.saved...)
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
func (m *connState) rekey(from, to string) string {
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
func (cn *connParams) addr() string {
	return fmt.Sprintf("%s://%s:%s%s", mqttTransports[cn.transport], cn.host, cn.port, cn.wsPath())
}

// keepsStream reports whether connecting the form now carries on with the
// stream already there: the same address.
func (s *connSession) keepsStream() bool {
	return s.msgs != nil && s.liveForm.addr() == s.form.addr()
}

// connectStart starts the fake connect of connection s: the one shown,
// or one in the sidebar from its menu. 别的连接照旧连着：这里不是「换一条
// 连」，是「把这一条也连上」。
func (a *app) connectStart(s *connSession, now time.Time) {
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
	time.AfterFunc(connectDelay+10*time.Millisecond, svc.Invalidate)
}

// connectTick moves every connection's 连接中 on once the fake delay has
// passed — 看不见的那几条也要连上。It runs on the UI thread at the top of
// the page.
func (a *app) connectTick(now time.Time) {
	for _, s := range a.conn.sessions {
		s.tick(now)
	}
}

func (s *connSession) tick(now time.Time) {
	if s.phase != connConnecting || now.Sub(s.startedAt) < connectDelay {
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
		s.subs = append([]fakeSub(nil), fakeSubs...)
		s.msgs = append([]fakeMessage(nil), fakeMessages...)
		s.msgSel = -1
	}
}

func (a *app) disconnect() { a.conn.cur().phase = connDropped }

// cancelConnect stops a connect: back to 已断开 when it was a reconnect
// with a session to go back to, to the bare form when it was the first.
func (a *app) cancelConnect() {
	s := a.conn.cur()
	if s.hasSession() {
		s.phase = connDropped
		return
	}
	s.phase = connIdle
}

// editConn shows the form for the connection, its stream kept.
func (a *app) editConn() { a.conn.cur().editing = true }

// backToStream leaves the form for the session without connecting. 表单
// 里改了的留着，下次连接才用上。
func (a *app) backToStream() { a.conn.cur().editing = false }

// chooseConn shows the connection id.
func (a *app) chooseConn(id string) { a.conn.choose(id) }

// newConn adds an empty unsaved connection and shows it.
func (a *app) newConn() {
	m := &a.conn
	m.choose(m.newDraft(newConnParams("", "", transMQTT, "", randomClientID())))
}

// copyConn adds an unsaved copy of connection id and shows its form.
//
// 复制的是它此刻的参数（表单里的，保存的连接没打开过就是保存的那份）和
// 密码，只换两样：名字加「副本」，ClientID 重新生成——同一个 broker 上
// ClientID 相同的两个客户端会互相踢下线，原样复制的一连上就把原来那条挤掉。
// 不自动连；密码只跟着这条副本，保存时才进钥匙串。和新建的一样，没动过
// 就切走不留。
func (a *app) copyConn(id string) {
	m := &a.conn
	src := m.session(id)
	if src == nil {
		return
	}
	cn := src.form
	cn.Name = m.copyName(m.title(id))
	cn.clientID = randomClientID()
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
func (m *connState) copyName(name string) string {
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

// deleteConn drops a connection: an unsaved one at once, a saved one
// after a yes. 保存的连接删了就回不来，问一句；没保存的本来就是草稿。
func (a *app) deleteConn(id string) {
	m := &a.conn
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

// saveConn saves the form: updates the saved connection shown, or adds
// the unsaved one.
//
// 一条新连接存的名字是标题上起的那个，没起就用地址。名字和已有的连接重了
// 就不存，转去改名、说明原因：侧栏按名字认连接，两条同名的点哪条都分不清。
func (a *app) saveConn() {
	m := &a.conn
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
func (m *connState) keepPass(s *connSession, protected bool) error {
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
func (m *connState) passChanged(s *connSession) bool {
	if s.passKept {
		return false
	}
	saved, _ := m.secret(s.id)
	return s.pass != saved
}

// formChanged reports whether the form differs from the saved connection.
func (m *connState) formChanged() bool {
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

// startRename opens the title's rename, closing the sidebar's when it
// is on the same connection.
func (a *app) startRename() {
	m := &a.conn
	if m.sideRename == m.sel {
		a.cancelSideRename()
	}
	m.cur().startRename()
}
func (a *app) cancelRename() { a.conn.cur().cancelRename() }

// rename names connection id what was typed, and returns why it cannot
// when it cannot. 标题上的改名和侧栏里的改名都走这一份，规则不会分叉。
//
// 已保存的连接当场改名，不等「保存修改」：名字就是它在侧栏里的那一项，
// 标题改了侧栏还是旧名，读起来像没改成。留空就是不改（见 inPlaceInput）；
// 和别的保存连接重名不行。没保存的连接只是记下名字，存的时候用（查重留到
// 那时）。
func (m *connState) rename(id, typed string) string {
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

// commitRename takes the name typed in the title.
func (a *app) commitRename() {
	m := &a.conn
	s := m.cur()
	if err := m.rename(s.id, s.nameDraft); err != "" {
		s.nameEdit.err = err
		return
	}
	s.cancelRename()
}

// startSideRename turns connection id's row in the sidebar into an
// input holding its name. 同一条连接的标题要是正在改名，先收起：一个名字
// 不该同时在两个框里改。
func (a *app) startSideRename(id string) {
	m := &a.conn
	s := m.session(id)
	if s == nil {
		return
	}
	s.cancelRename()
	m.sideRename, m.sideEdit = id, inPlaceEdit{}
	m.sideDraft = s.form.Name
}

func (a *app) cancelSideRename() {
	m := &a.conn
	m.sideRename, m.sideEdit = "", inPlaceEdit{}
}

func (a *app) commitSideRename() {
	m := &a.conn
	if err := m.rename(m.sideRename, m.sideDraft); err != "" {
		m.sideEdit.err = err
		return
	}
	a.cancelSideRename()
}

// startNaming opens the session's 「保存连接」, the name defaulting to the
// address.
func (s *connSession) startNaming() {
	s.naming, s.namingErr = true, ""
	s.namingDraft = s.liveForm.host
}

func (s *connSession) cancelNaming() { s.naming, s.namingErr = false, "" }

func (a *app) startNaming()  { a.conn.cur().startNaming() }
func (a *app) cancelNaming() { a.conn.cur().cancelNaming() }

// commitNaming saves the unsaved connection under the name typed.
//
// 存的是连着的那份参数（liveForm），不是表单：表单可能编辑到一半又「返回
// 消息流」了，那些改动还没连过，不该冒充这条能连上的连接存下来。
// 存完会话不断、消息不清。
func (a *app) commitNaming() {
	m := &a.conn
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

func (a *app) subscribe() {
	s := a.conn.cur()
	topic := strings.TrimSpace(s.newSub)
	if topic == "" {
		return
	}
	for _, sub := range s.subs {
		if sub.Topic == topic {
			return
		}
	}
	s.subs = append(s.subs, fakeSub{Topic: topic, QoS: s.newSubQoS})
	s.newSub = ""
}

func (a *app) unsubscribe(topic string) {
	s := a.conn.cur()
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

// publish appends the message sent, and — as a broker does — delivers
// it to every connection on the same broker that subscribes to its topic,
// this one included.
//
// 地址相同就当作同一个 broker：一条连接扮设备发上报，另一条扮后端订阅着，
// 后端的消息流里就收得到。这正是要同时连多条的那个用法，骨架里要演示得出来。
func (a *app) publish(now time.Time) {
	from := a.conn.cur()
	topic := strings.TrimSpace(from.pubTopic)
	if topic == "" || (from.form.Protected && !from.unlocked) {
		return // 受保护的连接要先「本轮解锁」才发（执行锁）
	}
	at := now.Format("15:04:05.000")
	msg := fakeMessage{Time: at, Dir: "发", Topic: topic, Payload: from.pubBody, QoS: from.pubQoS, Retain: from.pubRetain}
	from.msgs = append(from.msgs, msg)
	broker := from.liveForm.addr()
	got := msg
	got.Dir = "收"
	// 自己先收（它就是刚才的那一条回包），别的连接按侧栏顺序。
	to := []*connSession{from}
	for _, id := range a.conn.ids() {
		if s := a.conn.sessions[id]; s != nil && s != from {
			to = append(to, s)
		}
	}
	for _, s := range to {
		if s.phase != connConnected || s.liveForm.addr() != broker {
			continue
		}
		for _, sub := range s.subs {
			if topicMatch(sub.Topic, topic) {
				s.msgs = append(s.msgs, got)
				break
			}
		}
	}
}

// topicMatch is MQTT's filter match, + for one level and # for the rest.
// 骨架不碰 core，所以这里自带一份；core/verify 里有真的那一份。
func topicMatch(filter, topic string) bool {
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
		if s.subFilter == "" || msg.Dir == "发" || topicMatch(s.subFilter, msg.Topic) {
			out = append(out, i)
		}
	}
	return out
}

// subCount is how many received messages a subscription caught.
func (s *connSession) subCount(filter string) int {
	n := 0
	for _, msg := range s.msgs {
		if msg.Dir == "收" && topicMatch(filter, msg.Topic) {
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
	m := &a.conn
	if a.lib == nil || a.lib.Dir == "" || (m.loadedDir == a.lib.Dir && !m.reread) {
		return
	}
	conns, err := config.LoadConnections(a.lib.Dir)
	prev := *m
	*m = connState{sessions: map[string]*connSession{}, secrets: map[string]string{}, loadedDir: a.lib.Dir}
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
		m.saved = append(m.saved, connParamsOf(c))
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
func (m *connState) persist() error {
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
func (m *connState) secret(id string) (string, bool) {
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

func (m *connState) setSecret(id, pw string, keychainOnly bool) error {
	if m.store != nil {
		delete(m.known, id)
		if err := m.store.pw().Set(paramset.ConnPasswordKey(id), pw, keychainOnly); err != nil {
			return err
		}
	}
	m.secrets[id] = pw
	return nil
}

func (m *connState) dropSecret(id string) {
	delete(m.secrets, id)
	if m.store != nil {
		delete(m.known, id)
		_ = m.store.pw().Delete(paramset.ConnPasswordKey(id))
	}
}

// forgetSecrets drops what secret remembered, so the next ask reads again.
func (m *connState) forgetSecrets() {
	m.known = nil
	if m.store != nil {
		m.secrets = map[string]string{}
	}
}

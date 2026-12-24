package main

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/engine"
	"github.com/morn/buoy/core/fsutil"
	"github.com/morn/buoy/core/mqttx"
	"github.com/morn/buoy/core/session"
	"github.com/morn/buoy/core/topic"
	"github.com/morn/buoy/desktop/widget"
)

func msgPubCanceled() string { return "已断开" }
func msgSubscribing() string { return "订阅中" }
func msgSubPaused() string   { return "已暂停" }
func msgBadPubTopic() string { return "不能往这个主题发布：主题里不能有 + 和 #" }
func msgBadFilter() string {
	return "不是合法的主题：+ 和 # 只能独占一层，# 只能在最后"
}
func msgDupSub() string               { return "已经订阅了这个主题" }
func msgAddSub() string               { return "添加订阅" }
func msgNewSubHint() string           { return "主题，回车订阅" }
func msgGrantedQoS(q byte) string     { return fmt.Sprintf("授予 %d", q) }
func msgSubOnHint() string            { return "在收，点击暂停（保留这条订阅）" }
func msgSubPausedHint() string        { return "已暂停，点击恢复" }
func msgSending() string              { return "发送中" }
func msgSent() string                 { return "已发出" }
func msgAcked() string                { return "已确认" }
func msgPubFailed(why string) string  { return "失败：" + why }
func msgDroppedOlder(n uint64) string { return fmt.Sprintf("已丢弃 %d 条较早的消息", n) }
func msgRetryIn(sec int) string       { return fmt.Sprintf("连接失败，%d s 后重试", sec) }
func msgReconnecting(n int) string    { return fmt.Sprintf("重新连接中（第 %d 次）…", n) }

// ---------------------------------------------------------------------------
// conn.go —— 「连接」页的状态：一个 MQTT 客户端。视图在 connview.go。
//
// 每条连接各有一个 core/session 的会话（一个 goroutine 独占一个
// mqttx.Client）：拨号、收发都在后台，结果经 Pool 的事件通道回来，由
// drainConn 在界面线程折进各条连接。界面线程从不等网络。
//
// 多条连接可以同时在线，侧栏列着全部连接（保存的、没保存的）和各自的状态；
// 点哪条看哪条，切走不会断开任何一条。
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

// connPhase is where a connection stands, as the page shows it.
type connPhase int

const (
	connIdle       connPhase = iota // 没连
	connConnecting                  // 正在连
	connFailed                      // 连了，没连上
	connConnected                   // 连着
	connDropped                     // 连上过，断了
)

// connParams is one connection as the 连接 page holds it: which client to
// connect as and which endpoint to connect to (客户端页定义的), what was
// typed over them (connedit.go), and the 工作台's own state. 保存下来的只有
// 引用（config.WorkbenchConn）：填的内容保存时先变成接入点和客户端。
//
// 它可以用 == 比较：表单「改没改过」就靠这个。
type connParams struct {
	// ID is what the connection is known by: it does not change when the
	// connection is renamed. 名字只用来显示。
	ID   string
	Name string
	// Client is the saved client the form was filled from, Endpoint the
	// saved endpoint; "" is none: typed from scratch, or anonymous.
	Client, Endpoint string
	// ep and cl are what the form shows instead of those, zero while it
	// shows them as they are.
	ep epEdit
	cl clEdit
	// ClientID is the MQTT client ID made on first connect when the client
	// leaves it empty: kept, so that reconnecting resumes the same session
	// and two connections do not take each other's.
	ClientID string
	// AutoReconnect is this page's behaviour when the connection drops.
	AutoReconnect bool
}

// workbenchConn is cn as it is saved, with subs.
func (cn connParams) workbenchConn(subs []config.Subscription) config.WorkbenchConn {
	return config.WorkbenchConn{ID: cn.ID, Name: cn.Name, Client: cn.Client, Endpoint: cn.Endpoint,
		ClientID: cn.ClientID, AutoReconnect: cn.AutoReconnect, Subscriptions: subs}
}

// connParamsOfWorkbench is a saved connection as the page holds it.
func connParamsOfWorkbench(w config.WorkbenchConn) connParams {
	return connParams{ID: w.ID, Name: w.Name, Client: w.Client, Endpoint: w.Endpoint,
		ClientID: w.ClientID, AutoReconnect: w.AutoReconnect}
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
	// rt is the sessions' pool, shared by every copy of this connState.
	rt    *connRuntime
	saved []connParams // 保存的连接，带 ID，侧栏上的顺序
	// savedSubs is each saved connection's subscriptions as saved, by ID.
	// 不放进 connParams：那是表单，靠 == 比较「改没改过」，订阅也不是表单
	// 编辑的东西。会话里的订阅表一变就写回这里并落盘（keepSubs）。
	savedSubs map[string][]config.Subscription
	// unsaved is the IDs of the connections not saved yet, in the order they
	// were made: they are in the sidebar too, below the saved ones.
	unsaved  []string
	sessions map[string]*connSession
	sel      string // the connection shown, by ID
	nextNew  int

	// store is where the saved connections are kept once a data directory
	// is open; nil keeps them in memory (the seeded demo).
	store *connStore
	// loadErr is why workbench.yaml could not be read. 读不出来就不接
	// store：保存会把文件里原来的连接冲掉。
	loadErr string
	// saveErr is why the last change to the saved connections could not be
	// written; they are as they were.
	saveErr string
	// loadedDir is the data directory the connections were read from;
	// reread asks for that directory to be read again (reload after a read
	// failed, or after the file was changed elsewhere). 不靠清空 loadedDir 来要求重读：它同时是「上一份是真目录」的
	// 记号，清了就把草稿当成演示数据丢掉（review I1）。
	loadedDir string
	reread    bool

	// menu is the connection menu that shows (「⋯」 or a right click).
	menu widget.MenuState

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
	// form is the connection's picks; initForm is what an unsaved one
	// started as: one left as it was, never connected, is dropped on leaving
	// it, so that 新建连接 clicked and left does not pile empty rows up in
	// the sidebar.
	form, initForm connParams
	// typedEp and typedCl are what 临时填写 held when a saved entry was
	// picked in its place; group is which folded group is open.
	typedEp epEdit
	typedCl clEdit
	group   connGroup
	// parts is the names for the entries saving makes.
	parts partNames

	phase      connPhase
	startedAt  time.Time
	failReason string
	// formErr is why the form could not be saved; formErrField the field it
	// is about, outlined red.
	formErr, formErrField string
	// prefilled marks a session the matrix filled in (在工作台复现): never a
	// pristine draft to drop on switching away, untouched or not.
	prefilled bool
	// fromEnv is the environment the matrix opened the session from, ""
	// for one made here: it is that environment already, so it is not
	// offered 存成环境. 不存盘：保存的连接只记客户端和接入点。
	fromEnv string
	// note is a line shown at the top of the session's page: what a
	// reproduced session could not fill in (bridge.go).
	note string
	// saveEnv is the 存成环境 panel (saveenv.go).
	saveEnv saveEnvDraft
	// liveForm is the picks it was last connected with, liveAddr the
	// address that made: what the session's header shows, and what a
	// reconnect is compared to. 表单在编辑时会改到一半，顶栏不能跟着显示一个
	// 没连过的地址。
	liveForm connParams
	liveAddr string
	// liveProtected is whether that address was protected on connecting.
	liveProtected bool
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

	// live is the session connecting or connected now; nil when it is not.
	// 每次「连接」都是一个新的 *session.Session：旧的迟到的事件按指针对不上，
	// drainConn 直接丢掉。
	live *session.Session
	// stream is the messages and subscriptions since the first connect to
	// this address: nil until then (hasSession).
	stream *session.Stream
	// wantSubs is the subscription table before there is a stream to hold
	// it: the saved connection's, plus the one 在工作台复现 prefills. 首次连上
	// 时搬进 stream（暂停的照样搬，只是不订）。
	wantSubs []config.Subscription
	// attempt is the reconnect under way (0 = the first connect); retryAt is
	// when the next one starts after a failed one, zero when none waits.
	attempt int
	retryAt time.Time

	subFilter string // the subscription the stream is narrowed to; "" = all
	newSub    string
	newSubQoS int
	// addingSub is the add line unfolded from the subscriptions' +. 表是空的
	// 时它总是摊开，不看这个。
	addingSub bool
	newSubErr string // why the add line's topic was not taken

	msgSel  uint64 // the selected record's seq; 0 = none
	msgList ui.ListState
	// fullText is the detail's text of record fullSeq of stream fullOf: it
	// is worked out once on selecting, not every frame (review I3).
	fullOf   *session.Stream
	fullSeq  uint64
	fullAs   string
	fullText string
	fullErr  string
	// copied is fullText having gone to the clipboard: the detail's copy
	// button shows ✓ until the text changes (another message, 显示为).
	copied bool
	// viewAs is the codec the selected message is shown in, chosen in its
	// detail: "" is by the topic's rule (else auto). 只管这一条，选别的就回到 ""。
	viewAs string

	pubTopic, pubBody string
	pubQoS            int
	pubRetain         bool
	// pubFormat is the codec chosen in the composer for topic pubFormatFor;
	// it lapses when the topic changes, back to the topic's rule (formats.go).
	pubFormat, pubFormatFor string
	// unlocked lets a protected connection publish, for this session only
	// (设计文档 §5.1 执行锁)。
	unlocked bool

	wire *wireCase // the 「存成用例」 panel, nil when closed
}

func newConnSession(id string, cn connParams) *connSession {
	cn.ID = id
	return &connSession{
		id:        id,
		form:      cn,
		initForm:  cn,
		pubQoS:    1,
		newSubQoS: 1,
		msgList:   newMsgList(),
	}
}

// newMsgList is the stream's list, at its newest message: 往上翻就停在那儿，
// 翻回底部又接着跟。
func newMsgList() ui.ListState { return ui.ListState{FollowEnd: true} }

// newConnState is no connections yet: they come from the data directory's
// workbench.yaml (attachConnStore), or the + beside 所有连接.
//
// 进来选中第一条保存的连接（attachConnStore 选），和用例、环境几页一样；
// 一条保存的都没有时，cur 自己开一条空白的。
func newConnState() connState {
	return connState{sessions: map[string]*connSession{}, rt: newConnRuntime()}
}

// connRuntime is what the 连接 page shares with the sessions' goroutines.
// 放在指针后面：connState 按值拷来拷去（reload、换目录），Pool 与原子变量
// 不能被拷。
type connRuntime struct {
	pool *session.Pool
	// invalidate is the window's Invalidate as of the last frame: the
	// sessions call it from their goroutines, so it is never read from
	// a.services directly (界面线程每帧改写它).
	invalidate atomic.Pointer[func()]
}

func newConnRuntime() *connRuntime {
	rt := &connRuntime{}
	rt.pool = session.NewPool(func() {
		if f := rt.invalidate.Load(); f != nil {
			(*f)()
		}
	})
	return rt
}

// --- 连接的集合 -----------------------------------------------------------

// ensure fills in a zero connState. 视图不得依赖构造函数：测试与任何一处
// app{} 直接构造都应当能渲染。
func (m *connState) ensure() {
	if m.sessions == nil {
		*m = newConnState()
	}
	if m.rt == nil {
		m.rt = newConnRuntime()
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
		s.wantSubs = slices.Clone(m.savedSubs[id])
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
	m.sel = m.newDraft(connParams{})
	return m.session(m.sel)
}

// newDraft adds an unsaved connection starting as cn, and returns its ID.
func (m *connState) newDraft(cn connParams) string {
	m.nextNew++
	// 草稿 ID 只在内存里用，不会落盘：保存时换成 config.NewWorkbenchID。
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
	return s != nil && !m.isSaved(id) && !s.prefilled && s.form == s.initForm &&
		s.phase == connIdle && s.stream == nil && s.live == nil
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
	if s := m.sessions[id]; s != nil {
		m.closeSession(s) // 连着的先正常下线：删掉的连接不能还挂在 broker 上
	}
	delete(m.sessions, id)
	if wasSaved {
		delete(m.savedSubs, id)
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
// off the unsaved. With a store it is written to workbench.yaml; what in cn
// cannot be taken is returned and nothing changes.
func (m *connState) keep(id string, cn connParams) error {
	if m.store == nil && m.loadErr != "" {
		return errors.New(m.loadErr) // 读不出来的文件不能拿内存里这份去盖
	}
	if !m.isSaved(id) {
		// 第一次保存才拿到真正的 ID。草稿 ID 每次启动都从头编，落了盘就会
		// 被下一次启动的草稿撞上，保存或删除它时连带毁掉那条连接。
		id = m.rekey(id, config.NewWorkbenchID(m.isSaved))
		// 没保存时订的那些随连接一起存下来（设计：订阅随连接保存）。
		if s := m.sessions[id]; s != nil {
			m.setSavedSubs(id, s.subTable())
		}
	}
	cn.ID = id
	prev := append([]connParams(nil), m.saved...)
	if i := m.savedIndex(id); i >= 0 {
		m.saved[i] = cn
	} else {
		m.saved = append(m.saved, cn)
	}
	if err := m.persist(); err != nil {
		m.saved = prev
		return err
	}
	for i, u := range m.unsaved {
		if u == id {
			m.unsaved = append(m.unsaved[:i], m.unsaved[i+1:]...)
			break
		}
	}
	if s := m.sessions[id]; s != nil {
		s.form = cn
	}
	return nil
}

// rekey moves the unsaved connection from to the ID to: its session, its
// place among the unsaved, the selection.
func (m *connState) rekey(from, to string) string {
	if s := m.sessions[from]; s != nil {
		s.id, s.form.ID, s.liveForm.ID = to, to, to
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
// fallback (客户端 @ 接入点) when nothing was.
func connName(typed, fallback string) string {
	if n := strings.TrimSpace(typed); n != "" {
		return n
	}
	return fallback
}

// --- 一条连接的状态迁移 ---------------------------------------------------

// hasSession reports whether the connection has a session to show: it was
// connected once and its stream is still there. 从这一刻起，重连、重连失败、
// 断开都在消息流上表达，不再退回表单。
func (s *connSession) hasSession() bool { return s.stream != nil }

// showsSession reports whether the content area is the session rather than
// the form: not while the user is editing it.
func (s *connSession) showsSession() bool { return s.hasSession() && !s.editing }

// keepsStream reports whether connecting the form now carries on with the
// stream already there: the same address.
func (a *app) keepsStream(s *connSession) bool {
	return s.stream != nil && s.liveAddr == a.connAddr(s.form)
}

// connectStart connects connection s: the one shown, or one in the sidebar
// from its menu. 别的连接照旧连着：这里不是「换一条连」，是「把这一条也
// 连上」。拨号在会话的 goroutine 里，这里立即返回。
//
// 填写有误就不拨号：原因写在表单上，已有的消息流不动。
func (a *app) connectStart(s *connSession, now time.Time) {
	m := &a.conn
	m.ensure()
	s.formErr, s.formErrField = "", ""
	if _, _, err := a.connTarget(s.form); err != nil {
		s.formFailed(err)
		s.editing = s.hasSession()
		return
	}
	// 重新连接、地址没变：订阅和消息流接着往下记。地址改了：从头开始——
	// 上一个 broker 的消息摆在这一条的流里只会冒充它的回包。在按下的这一刻
	// 就清，而不是等连上：连接中的那段时间里，旧消息摆在新地址底下同样是冒充。
	if !a.keepsStream(s) {
		// 消息从头开始，订阅表不：它是这条连接的，不是上一个地址的。
		s.wantSubs = s.subTable()
		s.stream = nil
		s.msgList = newMsgList()
		s.msgSel = 0
		s.subFilter = ""
		s.wire = nil
		s.unlocked = false // 解锁的是上一个地址
	}
	m.closeSession(s)
	s.failReason, s.attempt, s.retryAt = "", 0, time.Time{}
	s.liveForm, s.liveAddr = s.form, a.connAddr(s.form)
	s.liveProtected = a.connProtected(s.form)
	s.editing = false
	s.cancelNaming()
	o, err := a.sessionOptions(s)
	if err != nil {
		s.phase, s.failReason = connFailed, err.Error()
		return
	}
	s.phase = connConnecting
	s.live = m.rt.pool.Start(o)
}

// sessionOptions is what session.Start needs for s's live picks: the
// connect params engine.Compose puts together from the endpoint and the
// client as the form showed them, the password, and the subscriptions to
// make. A client that leaves the client ID empty gets
// one made on first connect, kept on the connection (and saved with it).
func (a *app) sessionOptions(s *connSession) (session.Options, error) {
	cfg := a.wbCfg()
	cn := s.liveForm
	ep, cl, err := a.connTarget(cn)
	if err != nil {
		return session.Options{}, err
	}
	p := engine.Compose(ep, cl)
	if p.ClientID == "" {
		if s.form.ClientID == "" {
			s.form.ClientID = mqttx.NewClientID(clientIDPrefix(cfg))
			a.conn.keepClientID(s)
		}
		p.ClientID = s.form.ClientID
		s.liveForm.ClientID = s.form.ClientID
	}
	pw, err := a.connPassword(cn, cl)
	if err != nil {
		return session.Options{}, err
	}
	var subs []session.Sub
	for _, r := range s.subTable() {
		if !r.Paused {
			subs = append(subs, session.Sub{Topic: r.Topic, QoS: r.QoS})
		}
	}
	return session.Options{Options: mqttx.Options{ConnectParams: p, Password: pw},
		AutoReconnect: cn.AutoReconnect, Subs: subs}, nil
}

// clientIDPrefix is what a made client ID starts with.
func clientIDPrefix(cfg *config.Config) string {
	if cfg != nil && cfg.ClientIDPrefix != "" {
		return cfg.ClientIDPrefix
	}
	return "buoy"
}

// keepClientID saves the client ID just made for s's connection, when it
// is a saved one: unsaved, it is saved with the rest.
func (m *connState) keepClientID(s *connSession) {
	i := m.savedIndex(s.id)
	if i < 0 {
		return
	}
	m.saved[i].ClientID = s.form.ClientID
	if err := m.persist(); err != nil {
		m.saveErr = err.Error()
	}
}

// closeSession ends s's live session, if any: 连着的正常下线，拨号中的取消。
// 还在发送中的发布就此记成失败——会话随后报的结果按指针对不上，会被丢掉。
func (m *connState) closeSession(s *connSession) {
	if s.live == nil {
		return
	}
	s.live.Disconnect()
	s.live = nil
	s.attempt, s.retryAt = 0, time.Time{}
	if s.stream != nil {
		for _, seq := range s.stream.PendingPubs() {
			s.stream.Apply(session.Event{Kind: session.EvPubAck, Seq: seq, Err: errors.New(msgPubCanceled())})
		}
	}
}

// shutdown ends every session (已连上的正常下线) and waits up to timeout;
// true when all are gone. 退出应用时调。
func (m *connState) shutdown(timeout time.Duration) bool {
	if m.rt == nil {
		return true
	}
	for _, s := range m.sessions {
		s.live = nil
	}
	return m.rt.pool.Shutdown(timeout)
}

// connDrainBudget is the most events drainConn folds in one frame. 洪峰时
// 通道一直不空，读到空为止会把这一帧一直拖住；剩下的下一帧再折。
const connDrainBudget = 500

// drainConn folds what the sessions reported into the 连接 page, on the UI
// thread. An event from a session no connection holds any more (旧的、已断开
// 的) is dropped.
func (a *app) drainConn() {
	m := &a.conn
	if m.rt == nil {
		return
	}
	for range connDrainBudget {
		select {
		case ev := <-m.rt.pool.Events():
			if s := m.sessionOf(ev.S); s != nil {
				before := s.stream
				s.apply(ev)
				// 新开的消息流按主题格式显示（formats.go）。
				if s.stream != nil && s.stream != before {
					a.attachDecoder(s.stream)
				}
			}
		default:
			return
		}
	}
	// 没折完：要一帧新的接着折，不等下一个事件来叫。
	if f := m.rt.invalidate.Load(); f != nil {
		(*f)()
	}
}

func (m *connState) sessionOf(live *session.Session) *connSession {
	for _, s := range m.sessions {
		if s.live == live {
			return s
		}
	}
	return nil
}

// apply moves s on by one event of its live session.
func (s *connSession) apply(ev session.Event) {
	switch ev.Kind {
	case session.EvConnecting:
		s.phase, s.attempt, s.retryAt = connConnecting, ev.Attempt, time.Time{}
	case session.EvConnected:
		s.phase, s.failReason, s.attempt, s.retryAt = connConnected, "", 0, time.Time{}
		if s.stream == nil {
			s.stream = session.NewStream(session.DefaultLimit)
			for _, sub := range s.wantSubs {
				s.stream.AddSub(sub.Topic, sub.QoS)
				if sub.Paused {
					s.stream.PauseSub(sub.Topic)
				}
			}
		}
		s.wantSubs = nil
	case session.EvConnectFailed:
		s.failReason = ev.Err.Error()
		if ev.RetryAt.IsZero() {
			s.phase = connFailed
		} else {
			s.phase, s.retryAt = connConnecting, ev.RetryAt
		}
	case session.EvDropped:
		s.failReason = ev.Err.Error()
		// broker 明确拒绝的断开（会话被接管、权限收回……）会话不会再连。
		if s.liveForm.AutoReconnect && !mqttx.Permanent(ev.Err) {
			s.phase = connConnecting
		} else {
			s.phase = connDropped
		}
	case session.EvExited:
		s.live = nil
		if s.phase == connConnected || s.phase == connConnecting {
			s.phase = connDropped
			if !s.hasSession() {
				s.phase = connIdle
			}
		}
	default:
		if s.stream != nil {
			s.stream.Apply(ev)
		}
	}
}

// disconnect ends the connection shown; its stream stays, read-only.
func (a *app) disconnect() { a.dropSession(a.conn.cur()) }

// cancelConnect stops a connect: back to 已断开 when it was a reconnect
// with a session to go back to, to the bare form when it was the first.
func (a *app) cancelConnect() { a.dropSession(a.conn.cur()) }

// dropSession is 断开 and 取消 of connection s, from its page or its menu.
func (a *app) dropSession(s *connSession) {
	a.conn.closeSession(s)
	s.phase = connDropped
	if !s.hasSession() {
		s.phase = connIdle // 第一次还没连上就断：回到没连过的样子
	}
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
	m.choose(m.newDraft(connParams{}))
}

// copyConn adds an unsaved copy of connection id and shows its form.
//
// 复制的是它此刻的选择，只换两样：名字加「副本」，ClientID 清空、连接时
// 重新生成——同一个 broker 上 ClientID 相同的两个客户端会互相踢下线，原样
// 复制的一连上就把原来那条挤掉。不自动连；没动过就切走不留。
func (a *app) copyConn(id string) {
	m := &a.conn
	src := m.session(id)
	if src == nil {
		return
	}
	cn := src.form
	cn.Name = m.copyName(m.title(id))
	cn.ClientID = ""
	if cn.cl.on { // 手填或改过的 Client ID 同理；没改过的跟着客户端
		d := cn.cl.d
		d.clientID = ""
		a.setClDraft(&cn, d)
	}
	m.choose(m.newDraft(cn))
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
//
// 填的内容先存成接入点和客户端（buildParts），问一次名字；先写 buoy.yaml、
// 再写 workbench.yaml：第二步失败时表单已经改成引用，再存一次不会重复新建。
func (a *app) saveConn() {
	m := &a.conn
	s := m.cur()
	s.formErr, s.formErrField = "", ""
	cfg, refs, err := a.buildParts(s.form, s.parts)
	if err != nil {
		s.formFailed(err)
		return
	}
	if err := a.workbenchUnwritable(); err != nil {
		s.formFailed(err)
		return
	}
	if ep, cl := a.newParts(s.form); (ep || cl || a.willAllow(s.form) != "") && !s.parts.open {
		s.parts = partNames{open: true}
		return
	}
	if !m.isSaved(s.id) {
		name := connName(s.form.Name, refs.workbenchConn(nil).Title(cfg))
		if m.nameTaken(name, s.id) {
			s.startRename()
			s.nameDraft = name
			s.nameEdit.err = msgDuplicateConn(name)
			return
		}
		refs.Name = name
	}
	if err := a.storeParts(s, s.form, cfg, refs); err != nil {
		s.formFailed(err)
		return
	}
	s.form.Name = refs.Name
	if s.hasSession() {
		s.liveForm.Name = refs.Name
	}
	if err := m.keep(s.id, refs); err != nil {
		s.formFailed(err)
	}
}

// formFailed puts err on the form, its field outlined and in view.
func (s *connSession) formFailed(err error) {
	s.formErr = err.Error()
	var fe fieldError
	if errors.As(err, &fe) {
		s.formErrField = fe.field
		s.group.reveal(fe.field)
	}
}

// workbenchUnwritable is why the connections cannot be saved: asked before
// the entries they would refer to are written.
func (a *app) workbenchUnwritable() error {
	if m := &a.conn; m.store == nil && m.loadErr != "" {
		return errors.New(m.loadErr)
	}
	if a.lib != nil && a.lib.WorkbenchErr != nil {
		return errors.New(msgConnectionsLoad(a.lib.WorkbenchErr))
	}
	if s := a.conn.store; s != nil {
		return fsutil.Unchanged(filepath.Join(s.dir, config.WorkbenchFile), s.lib().WorkbenchSource)
	}
	return nil
}

// formChanged reports whether the form differs from the saved connection.
func (m *connState) formChanged() bool {
	s := m.cur()
	if i := m.savedIndex(s.id); i >= 0 {
		return m.saved[i] != s.form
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
		s.liveForm.Name = name // 名字不是连接参数，改了不用重连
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

// startNaming opens the session's 「保存连接」 with the name it was given, if
// any; left empty, the name is 客户端 @ 接入点.
func (s *connSession) startNaming() {
	s.naming, s.namingErr, s.namingDraft = true, "", s.form.Name
	s.parts = partNames{}
}

func (s *connSession) cancelNaming() { s.naming, s.namingErr = false, "" }

func (a *app) startNaming() { a.conn.cur().startNaming() }

// liveUnsaved reports whether s is connected with something its saved
// connection does not have: 保存修改 is then offered beside the stream too.
// 表单在断开后又改过的不算：那时连着的是旧参数，存它会盖掉表单存下的。
func (m *connState) liveUnsaved(s *connSession) bool {
	i := m.savedIndex(s.id)
	return i >= 0 && s.form == s.liveForm && m.saved[i] != s.liveForm
}

// saveLive is the session's 「保存连接」 or 「保存修改」. A saved connection
// has its name: only what new entries are called is asked, if there are any.
func (a *app) saveLive() {
	a.startNaming()
	s := a.conn.cur()
	if !a.conn.isSaved(s.id) {
		return
	}
	if ep, cl := a.newParts(s.liveForm); !ep && !cl && a.willAllow(s.liveForm) == "" {
		a.commitNaming()
	}
}
func (a *app) cancelNaming() { a.conn.cur().cancelNaming() }

// commitNaming saves the connection shown: an unsaved one under the name
// typed, a saved one under the name it has.
//
// 存的是连着的那份参数（liveForm），不是表单：表单可能编辑到一半又「返回
// 消息流」了，那些改动还没连过，不该冒充这条能连上的连接存下来。
// 存完会话不断、消息不清。
func (a *app) commitNaming() {
	m := &a.conn
	s := m.cur()
	fail := func(err error) { s.namingErr = err.Error() }
	cfg, refs, err := a.buildParts(s.liveForm, s.parts)
	if err != nil {
		fail(err)
		return
	}
	name := connName(s.namingDraft, refs.workbenchConn(nil).Title(cfg))
	if i := m.savedIndex(s.id); i >= 0 {
		name = m.saved[i].Name
	}
	if m.nameTaken(name, s.id) {
		s.namingErr = msgDuplicateConn(name)
		return
	}
	if err := a.workbenchUnwritable(); err != nil {
		fail(err)
		return
	}
	if err := a.storeParts(s, s.liveForm, cfg, refs); err != nil {
		fail(err)
		return
	}
	refs.Name = name
	form := s.form // 编辑到一半的改动不存，也不丢：重新连接时还要用
	if err := m.keep(s.id, refs); err != nil {
		fail(err)
		return
	}
	form.ID, form.Name = s.form.ID, name
	s.form = form
	s.liveForm.Name = name
	s.cancelNaming()
}

// subscribe adds the add line's topic to the subscriptions, and reports
// whether it did: an empty or already-there topic is not added.
func (a *app) subscribe() bool {
	m := &a.conn
	s := m.cur()
	name := strings.TrimSpace(s.newSub)
	if name == "" || s.stream == nil {
		return false
	}
	// 订阅要随连接存下来：不合法的过滤器存进去，连接文件就读不回来了。
	if !topic.ValidFilter(name) {
		s.newSubErr = msgBadFilter()
		return false
	}
	if !s.stream.AddSub(name, byte(s.newSubQoS)) {
		s.newSubErr = msgDupSub()
		return false
	}
	s.newSubErr = ""
	if s.live != nil {
		s.live.Subscribe(name, byte(s.newSubQoS))
	}
	s.newSub = ""
	m.keepSubs(s)
	return true
}

// removeSub drops a subscription for good: off the broker, out of the
// table, out of the saved connection. 暂时不要的用 toggleSub。
func (a *app) removeSub(topic string) {
	m := &a.conn
	s := m.cur()
	if s.stream == nil {
		return
	}
	s.stream.RemoveSub(topic)
	if s.live != nil {
		s.live.Unsubscribe(topic)
	}
	if s.subFilter == topic {
		s.subFilter = ""
	}
	m.keepSubs(s)
}

// toggleSub pauses a subscription, or resumes a paused one: the row and
// its count stay, only the broker hears of it. 断开时也能切，连上时按它订。
func (a *app) toggleSub(topic string) {
	m := &a.conn
	s := m.cur()
	if s.stream == nil {
		return
	}
	switch {
	case s.stream.PauseSub(topic):
		if s.live != nil {
			s.live.Unsubscribe(topic)
		}
	case s.stream.ResumeSub(topic):
		for _, r := range s.stream.Subs() {
			if r.Topic == topic && s.live != nil {
				s.live.Subscribe(topic, r.QoS)
			}
		}
	default:
		return
	}
	m.keepSubs(s)
}

// setSubQoS changes the QoS a subscription asks for: a live one is
// subscribed again with it (the broker replaces the old), a paused one
// keeps it for when it resumes. Saved at once, like every change here.
func (a *app) setSubQoS(topic string, qos byte) {
	m := &a.conn
	s := m.cur()
	if s.stream == nil || !s.stream.SetSubQoS(topic, qos) {
		return
	}
	for _, r := range s.stream.Subs() {
		if r.Topic == topic && r.State != session.SubPaused && s.live != nil {
			s.live.Subscribe(topic, qos)
		}
	}
	m.keepSubs(s)
}

// subTable is s's subscriptions as a connection saves them: the stream's
// once there is one, before that wantSubs.
func (s *connSession) subTable() []config.Subscription {
	if s.stream == nil {
		return slices.Clone(s.wantSubs)
	}
	var out []config.Subscription
	for _, r := range s.stream.Subs() {
		out = append(out, config.Subscription{Topic: r.Topic, QoS: r.QoS, Paused: r.State == session.SubPaused})
	}
	return out
}

// setSavedSubs records id's saved subscriptions (nil for none).
func (m *connState) setSavedSubs(id string, subs []config.Subscription) {
	if m.savedSubs == nil {
		m.savedSubs = map[string][]config.Subscription{}
	}
	if len(subs) == 0 {
		delete(m.savedSubs, id)
		return
	}
	m.savedSubs[id] = subs
}

// keepSubs writes s's subscription table into its saved connection, if it
// is one. 写不进去：会话里的改动留着（broker 那边已经生效了），顶栏说一声；
// 存档里还是原来那份。
func (m *connState) keepSubs(s *connSession) {
	if !m.isSaved(s.id) {
		return
	}
	prev := m.savedSubs[s.id]
	m.setSavedSubs(s.id, s.subTable())
	if err := m.persist(); err != nil {
		m.setSavedSubs(s.id, prev)
		s.note = msgSubsNotSaved(err)
		return
	}
	if strings.HasPrefix(s.note, msgSubsNotSavedPrefix) {
		s.note = ""
	}
}

const msgSubsNotSavedPrefix = "订阅没存进连接文件"

func msgSubsNotSaved(err error) string { return fmt.Sprintf("%s：%v", msgSubsNotSavedPrefix, err) }

// publish sends the composer's message on the connection shown: it goes
// into the stream at once as 发送中, and the session's PubAck settles it.
func (a *app) publish(now time.Time) {
	s := a.conn.cur()
	name := strings.TrimSpace(s.pubTopic)
	if !topic.ValidName(name) || a.liveLocked(s) {
		return // 受保护的连接要先「本轮解锁」才发（执行锁）
	}
	if s.live == nil || s.stream == nil || s.phase != connConnected {
		return
	}
	// 按发送框的格式编码（formats.go），和用例发布同一套规则。编不出来的
	// 不发：发送按钮此时是灰的，原因写在框里。
	payload, err := a.encodePub(s)
	if err != nil {
		return
	}
	msg := mqttx.PublishMsg{Topic: name, Payload: payload, QoS: byte(s.pubQoS), Retain: s.pubRetain}
	s.live.Publish(s.stream.AddSent(msg, now), msg)
}

// shownMessages is the stream as the subscription filter narrows it.
//
// 「发」的消息不属于任何订阅，但它们留在过滤后的流里：只看回包、看不到是
// 哪一条发布引出的它们，消息流就失去了「发了什么、回了什么」的上下文。
func (s *connSession) shownMessages() []session.Record {
	if s.stream == nil {
		return nil
	}
	recs := s.stream.Records()
	if s.subFilter == "" {
		return recs
	}
	var out []session.Record
	for _, r := range recs {
		if r.Dir == session.Sent || topic.Match(s.subFilter, r.Topic) {
			out = append(out, r)
		}
	}
	return out
}

// pickMsg selects the record seq in the stream — or, seq being the one
// already selected or 0, clears the selection. Either way 「显示为」 and
// 「存成用例」 belonged to the old selection and are dropped.
func (s *connSession) pickMsg(seq uint64) {
	if s.msgSel == seq {
		seq = 0
	}
	s.msgSel = seq
	s.viewAs = ""
	s.copied = false
	s.wire = nil
}

// selected is the record chosen in the stream, if it is still kept.
func (s *connSession) selected() (session.Record, bool) {
	if s.stream == nil || s.msgSel == 0 {
		return session.Record{}, false
	}
	return s.stream.Get(s.msgSel)
}

// --- 保存的连接存在哪 -----------------------------------------------------

func msgConnectionDeleteFailed(err error) string {
	return fmt.Sprintf("删除没写进工作台文件，连接还在：%v", err)
}
func msgConnectionsLoad(err error) string {
	return fmt.Sprintf("保存的连接读不出来，这一页先不保存，免得把文件里原来的连接冲掉：%v", err)
}
func msgNoLibraryYet() string { return "数据还没载入，暂时不能连接" }
func msgClientGone() string   { return "这个客户端已经不在了" }
func msgClientPasswordProblem(client string, err error) string {
	return "客户端 " + client + " 的密码读不出来，需重新输入：" + err.Error()
}

// connStore is the data directory the saved connections are written to.
type connStore struct {
	dir string
	// lib is asked each time, not kept: a reload makes a new Library, and
	// the references are checked against its config.
	lib func() *Library
}

// attachConnStore points the 连接 page at the open data directory: its saved
// connections replace the seeded demo ones. Once per directory, and again
// when reload asks (reread).
func (a *app) attachConnStore() {
	m := &a.conn
	if a.lib == nil || a.lib.Dir == "" || (m.loadedDir == a.lib.Dir && !m.reread) {
		return
	}
	prev := *m
	// 会话的 Pool 跟着走：没保存的草稿连着就接着连着，它们的事件还要从这个
	// Pool 里来。
	*m = connState{rt: prev.rt, sessions: map[string]*connSession{}, loadedDir: a.lib.Dir}
	defer func() {
		// 没跟过来的（上一个目录保存的连接、第一次接上目录前的一切）正常下线：
		// 它们从侧栏消失了，就不能还连在 broker 上。
		for id, s := range prev.sessions {
			if m.sessions[id] != s {
				prev.closeSession(s)
			}
		}
	}()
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
	if a.lib.WorkbenchErr != nil {
		m.loadErr = msgConnectionsLoad(a.lib.WorkbenchErr)
		m.cur()
		return
	}
	m.store = &connStore{dir: a.lib.Dir, lib: func() *Library { return a.lib }}
	for _, w := range a.lib.Workbench {
		m.saved = append(m.saved, connParamsOfWorkbench(w))
		m.setSavedSubs(w.ID, w.Subscriptions)
	}
	if len(m.saved) > 0 {
		m.sel = m.saved[0].ID
	}
	if prev.loadedDir == a.lib.Dir {
		m.keepSessions(&prev)
	}
}

// keepSessions carries prev's sessions over to the connections read again
// from the same file, for those still in it: 重新载入不断线、不清消息，也不丢
// 表单里没保存的修改。表单没改过的跟着文件走。
func (m *connState) keepSessions(prev *connState) {
	for _, cn := range m.saved {
		s, i := prev.sessions[cn.ID], prev.savedIndex(cn.ID)
		if s == nil || i < 0 {
			continue
		}
		if s.form == prev.saved[i] {
			s.form = cn
			s.liveForm.Name = cn.Name // 名字不是连接参数，改了不用重连
		}
		s.followSubs(prev.savedSubs[cn.ID], m.savedSubs[cn.ID])
		m.sessions[cn.ID] = s
	}
	if m.isSaved(prev.sel) {
		m.sel = prev.sel
	}
}

// followSubs makes the difference between the saved subscriptions old and
// now in s's own table, and on the broker when it is connected.
func (s *connSession) followSubs(old, now []config.Subscription) {
	if s.stream == nil {
		if !slices.Equal(old, now) {
			s.wantSubs = slices.Clone(now)
		}
		return
	}
	for _, sub := range old {
		if slices.Contains(now, sub) {
			continue
		}
		s.stream.RemoveSub(sub.Topic)
		if s.subFilter == sub.Topic {
			s.subFilter = ""
		}
		if s.live != nil {
			s.live.Unsubscribe(sub.Topic)
		}
	}
	for _, sub := range now {
		if slices.Contains(old, sub) || !s.stream.AddSub(sub.Topic, sub.QoS) {
			continue
		}
		if sub.Paused {
			s.stream.PauseSub(sub.Topic)
		} else if s.live != nil {
			s.live.Subscribe(sub.Topic, sub.QoS)
		}
	}
}

// persist writes the saved connections to the store, if there is one, and
// makes them the library's: 客户端页的「被谁用」要看见它们。
func (m *connState) persist() error {
	if m.store == nil {
		return nil
	}
	ws := m.workbench()
	lib := m.store.lib()
	// 重载时 workbench.yaml 读不出来：拿内存里这份去写会把文件里原来的冲掉。
	if lib.WorkbenchErr != nil {
		return errors.New(msgConnectionsLoad(lib.WorkbenchErr))
	}
	source, err := config.SaveWorkbench(m.store.dir, lib.Cfg, ws, lib.WorkbenchSource)
	if err != nil {
		return err
	}
	lib.Workbench, lib.WorkbenchSource = ws, source
	return nil
}

// workbench is the saved connections as saved.
func (m *connState) workbench() []config.WorkbenchConn {
	ws := make([]config.WorkbenchConn, 0, len(m.saved))
	for _, cn := range m.saved {
		ws = append(ws, cn.workbenchConn(m.savedSubs[cn.ID]))
	}
	return ws
}

// selectSaved shows saved connection id.
func (m *connState) selectSaved(id string) {
	m.ensure()
	if m.isSaved(id) {
		m.choose(id)
	}
}

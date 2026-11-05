package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sync"

	"github.com/egoist/mygo"
	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/creds"
	"github.com/morn/buoy/core/engine"
	"github.com/morn/buoy/core/paramset"
	"github.com/morn/buoy/core/report"
	"github.com/morn/buoy/core/suite"
)

// ---------------------------------------------------------------------------
// User-facing message templates (centralized for future i18n)
// ---------------------------------------------------------------------------

func msgNoWorkspace() string {
	return "请先打开一个工作区"
}

func msgCaseNotFound(id string) string {
	return fmt.Sprintf("用例 %q 不存在", id)
}

func msgTargetNotFoundRun(id string) string {
	return fmt.Sprintf("目标 %q 不存在", id)
}

func msgProtectedNotUnlocked() string {
	return "选中的目标包含受保护环境，请先解锁再运行"
}

func msgCredAliasMissing() string {
	return "凭证别名不能为空"
}

func msgCredUserMissing() string {
	return "用户名不能为空"
}

func msgCredPassMissing() string {
	return "密码不能为空"
}

func msgNoCredWriter() string {
	return "当前不支持写入凭证"
}

func msgCredSetFailed(alias string) string {
	return fmt.Sprintf("保存凭证 %q 失败", alias)
}

func msgCheckNoWorkspace() string {
	return "请先打开一个工作区才能执行健康巡检"
}

func msgNoRunYet() string {
	return "还没有执行过运行，无法生成报告"
}

func msgSelectionNotFound() string {
	return "所选位置在运行结果中不存在"
}

func msgPickWorkspaceFailed() string {
	return "打开目录选择器失败"
}

// ---------------------------------------------------------------------------
// View types — all fields carry json tags for mygo generate.
// ---------------------------------------------------------------------------

// TargetView is the frontend-facing snapshot of a single target.
type TargetView struct {
	ID        string            `json:"id"`
	Labels    map[string]string `json:"labels"`
	Protected bool              `json:"protected"`
	CredAlias string            `json:"credAlias"`
	CredReady bool              `json:"credReady"`
}

// InputView is the frontend-facing snapshot of a single case input.
type InputView struct {
	Name        string `json:"name"`
	Label       string `json:"label"`
	Description string `json:"description"`
	Default     string `json:"default"`
	Required    bool   `json:"required"`
}

// CaseView is the frontend-facing snapshot of a single test case.
type CaseView struct {
	ID          string      `json:"id"`
	Name        string      `json:"name"`
	Description string      `json:"description"`
	SuiteName   string      `json:"suiteName"`
	Inputs      []InputView `json:"inputs"`
}

// SuiteView is the frontend-facing snapshot of a single suite.
type SuiteView struct {
	Name      string `json:"name"`
	CaseCount int    `json:"caseCount"`
}

// WorkspaceView is the frontend-facing snapshot returned by API.Open.
type WorkspaceView struct {
	Name     string       `json:"name"`
	Dir      string       `json:"dir"`
	Targets  []TargetView `json:"targets"`
	Suites   []SuiteView  `json:"suites"`
	Cases    []CaseView   `json:"cases"`
	Warnings []string     `json:"warnings"`
}

// ---------------------------------------------------------------------------
// Run progress stream
// ---------------------------------------------------------------------------

// RunEvent streams the engine's own events to the frontend while a run is in
// flight.
//
// 载荷就是 engine.Event 本身，不另建一套「进度摘要」：事件里的
// *StepRun / *CaseRun / *ConnResult 正是最终 RunReport 里的那些值，
// 因此实时泳道和最终报告在构造上不可能给出不同的结论。
var RunEvent = mygo.NewEvent[engine.Event]("run")

// RunDoneEvent carries the final report once a run has ended.
//
// 它同时是前端的对账点：TargetIDs 里拼错的目标一条事件都不会发，却仍然出现在
// 报告里。前端必须以报告为准，而不是假设每个勾选的目标都会长出一条泳道。
var RunDoneEvent = mygo.NewEvent[engine.RunReport]("run_done")

// errWindowGone reports that the page is no longer there to receive events.
// It never reaches a user — the only consumer is the run goroutine, which
// treats it as "stop running, nobody is watching".
var errWindowGone = errors.New("window closed")

// runSink is where one run's progress goes. The production sink writes to the
// window; tests substitute their own to exercise the window-closed path.
type runSink struct {
	event func(engine.Event) error
	done  func(engine.RunReport) error
}

// windowSink sends progress to w. A nil window has nowhere to send, which the
// run goroutine reads as "window gone" and cancels on.
func windowSink(w *mygo.Window) runSink {
	return runSink{
		event: func(ev engine.Event) error {
			if w == nil {
				return errWindowGone
			}
			return RunEvent.Emit(w, ev)
		},
		done: func(rep engine.RunReport) error {
			if w == nil {
				return errWindowGone
			}
			return RunDoneEvent.Emit(w, rep)
		},
	}
}

// API is the binding surface exposed to the frontend via mygo.Bind.
type API struct {
	mu         sync.Mutex
	ws         *Workspace
	recent     []string
	creds      creds.Store
	credWriter creds.Writer

	// sink, cancel and runID are the run-in-progress state, all guarded by mu.
	sink   runSink
	cancel context.CancelFunc
	runID  int64

	// win is the window native dialogs attach to (a sheet on macOS).
	win *mygo.Window

	// lastReport holds the most recent completed RunReport so that
	// FailureReport can render a detail panel for any selection after the run.
	//
	// 它必须跟着 runID 一起翻新：详情面板在运行途中就能打开，一份属于上一轮的
	// 报告在那里被复制走，粘进缺陷单的就是另一次运行的现场。
	lastReport *engine.RunReport
	// lastDivs is report.Attribute(*lastReport), computed once when the
	// report lands rather than on every frame: 详情面板每帧都要问「同一时刻
	// 其他环境怎么样」，而归因要扫完整份报告。
	lastDivs []report.Divergence

	// checkCancel stops the health check in progress; checkID identifies it so
	// a finishing check never clears a newer one's cancel. Both guarded by mu.
	checkCancel context.CancelFunc
	checkID     int64

	// pickDir shows the native directory picker. Tests substitute their own;
	// nil means the real dialog.
	pickDir func() ([]string, error)

	// running tracks the run goroutine. Tests wait on it to prove the
	// goroutine actually exits rather than leaking past the run.
	running sync.WaitGroup
}

// setWindow attaches the window that run progress is emitted to. It is
// unexported on purpose: an exported method would become an IPC binding.
func (a *API) setWindow(w *mygo.Window) {
	a.mu.Lock()
	a.win = w
	a.mu.Unlock()
	a.setSink(windowSink(w))
}

func (a *API) setSink(s runSink) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.sink = s
}

// setWorkspace adopts ws as the open workspace and records dir in the recent
// list. It is the single writer of a.ws: both the native UI (through
// app.openWorkspace) and the IPC entry point (Open) go through it, so that
// "what happens to the run in flight when the workspace changes" is answered
// in exactly one place.
// Task 16 will remove the API/app split entirely.
//
// 换工作区推进代次（runID），和 launch 用的是同一个机制和同一个理由：还在跑
// 的那一轮打的是上一个工作区的目标，它的结论不再属于这个界面。
//
// 只调 Cancel 不够，这是一个真实的泄漏而不是防御：取消不是立刻的，将死的那
// 一轮还要把当前步骤走完才会收尾，期间它仍然通过 isCurrentRun，于是在新工作
// 区已经装好之后才写 setLastReport——详情面板的「复制为 Markdown」交出的就是
// 上一个工作区的报文、时间戳和归因结论。同理，在这里把 lastReport 清成 nil
// 也挡不住它：那一次写发生在清空之后。只有代次推进能让那一轮彻底闭嘴。
//
// 取消本身（API.Cancel）刻意不推进代次：取消过的那一轮仍然要发它的最终报告，
// 界面靠它知道这一轮结束了（见 TestCancelStopsRunInProgress）。换工作区不同
// ——那份报告没有地方可去了。
func (a *API) setWorkspace(ws *Workspace, dir string) {
	a.mu.Lock()
	if a.cancel != nil {
		a.cancel()
		// 代次已经推进，clearRun 不会再认领这个 cancel；留着它只会让
		// 「API 手上还攥着一个 cancel 吗」这个不变量永远为真。
		a.cancel = nil
	}
	a.runID++
	a.lastReport, a.lastDivs = nil, nil
	a.ws = ws
	if ws != nil && dir != "" {
		a.addRecent(dir)
	}
	a.mu.Unlock()
}

// PickWorkspace shows the native directory picker and returns the chosen
// directory, or "" when the user cancelled. It does not open the workspace —
// the frontend calls Open with the returned path, so that picking and opening
// stay separately testable and the recent list has a single writer.
func (a *API) PickWorkspace() (string, error) {
	a.mu.Lock()
	pick := a.pickDir
	win := a.win
	a.mu.Unlock()

	if pick == nil {
		pick = func() ([]string, error) {
			return mygo.Dialog.Open(mygo.OpenDialogOptions{
				Parent:      win,
				Title:       "选择工作区目录",
				Message:     "工作区是包含 targets.yaml 和 suites 目录的文件夹",
				ButtonLabel: "打开",
				Directory:   true,
			})
		}
	}

	paths, err := pick()
	if err != nil {
		return "", fmt.Errorf("%s: %w", msgPickWorkspaceFailed(), err)
	}
	if len(paths) == 0 {
		return "", nil
	}
	return paths[0], nil
}

// Open loads a workspace directory and returns a view for the frontend.
//
// A workspace that fails to load still returns a *complete* view: every slice
// is non-nil and the reason sits in Warnings. 这里返回 nil 切片会让前端在
// `for (const t of null)` 上整棵树卸载——一次坏掉的 targets.yaml 换来一个白窗口，
// 而这恰恰是用户最需要看见错误原因的时刻。
func (a *API) Open(dir string) WorkspaceView {
	ws, warnings, err := OpenWorkspace(dir)
	if err != nil {
		// 失败的打开不能留下一个仍然上膛的旧工作区：界面显示的是新名字，
		// 后续的 Run 却会打到上一个工作区的目标上。dir 不入最近列表——
		// 打不开的目录不是「最近打开的工作区」。
		a.setWorkspace(nil, "")
		return a.buildView(&Workspace{Dir: dir}, []string{err.Error()})
	}

	a.setWorkspace(ws, dir)
	return a.buildView(ws, warnings)
}

// Run validates the run parameters and, if they hold, starts the run in the
// background. It returns as soon as the parameters are accepted; progress
// arrives on RunEvent and the final report on RunDoneEvent.
//
// 一个新的 Run 会取消上一个还在跑的 Run：界面上只有一条时间线，让两次运行
// 的事件交织到同一个 reducer 里只会得到一堆没人能解释的泳道。
func (a *API) Run(caseIDs []string, targetIDs []string, inputs map[string]string, unlock bool) error {
	a.mu.Lock()
	ws := a.ws
	a.mu.Unlock()

	if ws == nil {
		return fmt.Errorf("%s", msgNoWorkspace())
	}

	// Validate case IDs.
	for _, cid := range caseIDs {
		if !ws.HasCase(cid) {
			return fmt.Errorf("%s", msgCaseNotFound(cid))
		}
	}

	// Validate target IDs.
	for _, tid := range targetIDs {
		t, ok := ws.Cfg.Target(tid)
		if !ok {
			return fmt.Errorf("%s", msgTargetNotFoundRun(tid))
		}
		// Check protected targets require unlock.
		if t.Protected && !unlock {
			return fmt.Errorf("%s", msgProtectedNotUnlocked())
		}
	}

	// 必填参数在这里**不**预校验。缺某条用例的必填参数是一格的事：引擎把
	// 那一格判成阻塞灰并带上原因，整轮其余格照常跑完（见 runCase 调用
	// suite.ResolveInputs 后走 blockedRun 的那条路）。在这里挡住整轮，会把
	// 「某个参数集少给一个值」升级成「整轮拒绝启动」——那是比引擎更严格的
	// 闸门，和规格直接冲突。
	cases := make([]suite.Case, 0, len(caseIDs))
	for _, cid := range caseIDs {
		c, _ := ws.FindCase(cid)
		cases = append(cases, c)
	}

	return a.launch(&suite.Suite{Cases: cases}, engine.RunOptions{
		TargetIDs: targetIDs,
		// 这条 IPC 入口只有一张输入表，包成匿名参数集。原生界面走
		// app.startRun，那里喂的是工作区里真正的参数集。
		ParamSets: []paramset.Set{{Values: inputs}},
		Unlock:    unlock,
	}, runSink{})
}

// launch starts a run in the background and returns at once. It is the single
// place that owns the run-in-flight state: the generation counter that lets
// late events from a superseded run be discarded, the cancel func, and the
// WaitGroup that proves the goroutine exited.
//
// sink 为零值表示「用 API 自己的 sink」（IPC 路径，发到窗口）。原生界面传入
// 自己的 sink，把事件直接送进 app 的模型——两条路共用同一套代次与取消机制，
// 否则「上一轮的迟到事件」会在其中一条路上漏过去。
func (a *API) launch(s *suite.Suite, opts engine.RunOptions, sink runSink) error {
	a.mu.Lock()
	ws := a.ws
	if ws == nil {
		a.mu.Unlock()
		return fmt.Errorf("%s", msgNoWorkspace())
	}
	if a.cancel != nil {
		a.cancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.runID++
	id := a.runID
	a.cancel = cancel
	// 上一轮的报告在这一刻作废。详情面板在运行途中就能打开，若把它留着，
	// 「复制报告」会悄悄交出上一次运行的时间戳、报文和归因结论。
	a.lastReport, a.lastDivs = nil, nil
	if sink.event == nil {
		sink = a.sink
	}
	store := a.creds
	// Add 和 runID 的自增必须在同一个临界区里：WaitGroup.Add 与正在进行的
	// Wait 并发是文档明令的误用，会 panic，而绑定层里的 panic 会带走整个应用。
	a.running.Add(1)
	a.mu.Unlock()

	if sink.event == nil {
		// 还没有窗口可发。windowSink(nil) 的每次发射都失败，于是 run 在
		// 第一个事件上就取消自己——没人在看的时候不该占着连接。
		sink = windowSink(nil)
	}

	go a.execute(ctx, cancel, id, sink, &engine.Runner{Cfg: ws.Cfg, Creds: store}, s, opts)
	return nil
}

// Cancel stops the run in progress. Calling it when nothing is running, or
// after the run has already finished, is a no-op.
func (a *API) Cancel() {
	a.mu.Lock()
	c := a.cancel
	a.mu.Unlock()
	if c != nil {
		c()
	}
}

// Check probes connectivity to the given targets (or all targets when
// targetIDs is empty). Protected targets are included — a health check
// connects only and never publishes, so the protection lock does not apply.
// 巡检必须可取消：Check 并发拨号所有目标，连到一个黑洞主机的 TCP connect 加上
// 慢 DNS 可以远超 connectTimeoutMs，而「是不是环境挂了」是最高频的动作。没有
// 取消就意味着界面进得去出不来，用户唯一的出路是杀掉应用。
func (a *API) Check(targetIDs []string) ([]engine.ConnResult, error) {
	a.mu.Lock()
	ws := a.ws
	store := a.creds
	if ws == nil {
		a.mu.Unlock()
		return nil, fmt.Errorf("%s", msgCheckNoWorkspace())
	}
	// 新的一轮巡检取代上一轮，和 Run 同样的规则。
	if a.checkCancel != nil {
		a.checkCancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.checkID++
	id := a.checkID
	a.checkCancel = cancel
	a.mu.Unlock()

	defer func() {
		cancel()
		a.mu.Lock()
		if a.checkID == id {
			a.checkCancel = nil
		}
		a.mu.Unlock()
	}()

	runner := &engine.Runner{Cfg: ws.Cfg, Creds: store}
	results := runner.Check(ctx, targetIDs)
	if results == nil {
		results = []engine.ConnResult{}
	}
	return results, nil
}

// CancelCheck stops the health check in progress. Calling it when nothing is
// being checked is a no-op.
func (a *API) CancelCheck() {
	a.mu.Lock()
	c := a.checkCancel
	a.mu.Unlock()
	if c != nil {
		c()
	}
}

// execute runs the suite and streams progress to sink. It owns cancel and
// always releases it.
func (a *API) execute(
	ctx context.Context,
	cancel context.CancelFunc,
	id int64,
	sink runSink,
	runner *engine.Runner,
	s *suite.Suite,
	opts engine.RunOptions,
) {
	defer a.running.Done()
	defer a.clearRun(id)
	defer cancel()

	// 引擎串行调用 OnEvent 并吞掉其中的 panic，所以这里既不需要加锁，
	// 也不会把自己的 bug 变成「这个目标执行失败」的结论。
	opts.OnEvent = func(ev engine.Event) {
		// 被取代的那一轮不许再说话。取消不是立刻的：旧的 Run 还要把当前步骤
		// 走完才会收尾，期间它和新的一轮共用同一个 sink，而载荷里没有任何
		// 东西能让 reducer 分辨这条事件属于哪一轮。
		if !a.isCurrentRun(id) {
			return
		}
		if sink.event(ev) != nil {
			// 窗口没了。再跑下去只是在为没人看的界面占着连接，
			// 所以取消整个 run——Run 会在当前步骤退出，goroutine 随之结束。
			cancel()
		}
	}

	result := runner.Run(ctx, s, opts)
	// 同理：被取代的那一轮的报告会把新一轮的 running 翻成 false、
	// 把摘要换成一份作废的总数、把所有泳道标成结束，而新一轮还在跑。
	//
	// 判定不在这里做。写成 `if a.isCurrentRun(id) { a.setLastReport(...) }`
	// 时，检查和写入是两次独立取锁，中间还隔着一次扫完整份报告的归因——
	// setWorkspace 落进这个窗口，将死的那一轮照样把报告写进新工作区，
	// 只是窗口从「一个步骤」缩成「一次 Attribute」。setLastReport 现在
	// 在同一个临界区里判代次并提交。
	if !a.setLastReport(id, &result) {
		return
	}
	// done 做不到原子：它要回调出去（发窗口事件 / 写 inbox），不能持锁。
	// 这里不需要它原子——sink 本身是按轮次构造的（原生界面的 done 闭包
	// 捕获的是那一轮自己的 inbox，换工作区后没人再 drain 它），所以晚到的
	// done 没有地方可以造成伤害。真正会被别人读走的状态只有 lastReport，
	// 而它的提交已经和代次判定锁在一起了。
	_ = sink.done(result)
}

// isCurrentRun reports whether run id is still the one the API is tracking.
func (a *API) isCurrentRun(id int64) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.runID == id
}

// clearRun forgets the cancel func of run id, unless a newer run has already
// replaced it.
func (a *API) clearRun(id int64) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.runID == id {
		a.cancel = nil
	}
}

// setLastReport commits rep as the report FailureReport renders from, and
// reports whether it did. A run whose generation has been superseded (a new
// run started, or the workspace changed) commits nothing and gets false.
//
// 代次判定必须和写入在同一个临界区里，这是这个函数存在的全部理由。归因
// （report.Attribute）刻意留在锁外：它要扫完整份报告，持锁跑会把界面线程
// 一起堵住。代价是「决定要写」和「真的写」之间隔着一段可观的时间——正是
// setWorkspace 可能落进去的那段。锁内复查代次把这段时间变得无关紧要。
//
// It is unexported: production code commits in execute; tests call it directly.
func (a *API) setLastReport(id int64, rep *engine.RunReport) bool {
	var divs []report.Divergence
	if rep != nil {
		divs = report.Attribute(*rep)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.runID != id {
		return false
	}
	a.lastReport, a.lastDivs = rep, divs
	return true
}

// divergences returns the completed run's cross-target conclusions, or nil
// when no run has completed. The detail panel reads them to show the
// 「同一时刻其他环境」 line; 它和「复制为 Markdown」交出的那一行来自同一份
// 归因结果，所以面板上写的和粘进缺陷单的不可能是两句话。
func (a *API) divergences() []report.Divergence {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.lastDivs
}

// FailureReport renders a Markdown failure report for the given cell and step.
// stepIndex == -1 denotes a connection-layer failure. Returns an error when no
// run has been completed yet or the selection does not match any result.
//
// paramSetID 是格子键的一部分，不是可选的过滤条件：同一个 (目标, 用例) 在一份
// 报告里会出现 N 次，每个参数集一次。匿名参数集（工作区没有定义参数集）的 ID
// 是空串，和 engine.CaseRun.ParamSetID 同一约定。
func (a *API) FailureReport(targetID string, caseID string, paramSetID string, stepIndex int) (string, error) {
	a.mu.Lock()
	rep, divs := a.lastReport, a.lastDivs
	a.mu.Unlock()

	if rep == nil {
		return "", fmt.Errorf("%s", msgNoRunYet())
	}

	sel := report.Selection{
		TargetID: targetID, CaseID: caseID, ParamSetID: paramSetID, StepIndex: stepIndex,
	}
	md, ok := report.Markdown(*rep, divs, sel)
	if !ok {
		return "", fmt.Errorf("%s", msgSelectionNotFound())
	}
	return md, nil
}

// SetCredential stores a credential in the writable backend.
func (a *API) SetCredential(alias string, username string, password string) error {
	if alias == "" {
		return fmt.Errorf("%s", msgCredAliasMissing())
	}
	if username == "" {
		return fmt.Errorf("%s", msgCredUserMissing())
	}
	if password == "" {
		return fmt.Errorf("%s", msgCredPassMissing())
	}

	a.mu.Lock()
	w := a.credWriter
	a.mu.Unlock()

	if w == nil {
		return fmt.Errorf("%s", msgNoCredWriter())
	}

	if err := w.Set(alias, creds.Credential{Username: username, Password: password}); err != nil {
		return fmt.Errorf("%s", msgCredSetFailed(alias))
	}
	return nil
}

// CheckCredential returns true if the given alias can be resolved.
func (a *API) CheckCredential(alias string) bool {
	a.mu.Lock()
	s := a.creds
	a.mu.Unlock()

	if s == nil || alias == "" {
		return false
	}
	_, err := s.Resolve(alias)
	return err == nil
}

// Recent returns the list of recently opened workspace directories.
func (a *API) Recent() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := make([]string, len(a.recent))
	copy(out, a.recent)
	return out
}

// addRecent adds dir to the front of the recent list, deduplicating.
// Caller must hold a.mu.
func (a *API) addRecent(dir string) {
	filtered := make([]string, 0, len(a.recent)+1)
	filtered = append(filtered, dir)
	for _, d := range a.recent {
		if d != dir {
			filtered = append(filtered, d)
		}
	}
	const maxRecent = 10
	if len(filtered) > maxRecent {
		filtered = filtered[:maxRecent]
	}
	a.recent = filtered
}

func (a *API) buildView(ws *Workspace, warnings []string) WorkspaceView {
	// Cfg 可以为 nil：打开失败的工作区也要走这里，才能保证每个切片都非 nil。
	var cfgTargets []config.Target
	if ws.Cfg != nil {
		cfgTargets = ws.Cfg.Targets
	}

	targets := make([]TargetView, len(cfgTargets))
	for i, t := range cfgTargets {
		credReady := true
		if t.Broker.CredentialRef != "" {
			credReady = a.CheckCredential(t.Broker.CredentialRef)
		}
		targets[i] = TargetView{
			ID:        t.ID,
			Labels:    t.Labels,
			Protected: t.Protected,
			CredAlias: t.Broker.CredentialRef,
			CredReady: credReady,
		}
	}

	suites := make([]SuiteView, len(ws.Suites))
	for i, s := range ws.Suites {
		suites[i] = SuiteView{Name: s.Name, CaseCount: len(s.Cases)}
	}

	var cases []CaseView
	for _, s := range ws.Suites {
		for _, c := range s.Cases {
			inputs := make([]InputView, len(c.Inputs))
			for j, inp := range c.Inputs {
				inputs[j] = InputView{
					Name:        inp.Name,
					Label:       inp.Label,
					Description: inp.Description,
					Default:     inp.Default,
					Required:    inp.Required,
				}
			}
			if inputs == nil {
				inputs = []InputView{}
			}
			cases = append(cases, CaseView{
				ID:          c.ID,
				Name:        c.Name,
				Description: c.Description,
				SuiteName:   s.Name,
				Inputs:      inputs,
			})
		}
	}
	if cases == nil {
		cases = []CaseView{}
	}

	if warnings == nil {
		warnings = []string{}
	}

	return WorkspaceView{
		Name:     filepath.Base(ws.Dir),
		Dir:      ws.Dir,
		Targets:  targets,
		Suites:   suites,
		Cases:    cases,
		Warnings: warnings,
	}
}

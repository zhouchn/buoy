package main

import (
	"context"
	"fmt"
	"path/filepath"
	"sync"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/creds"
	"github.com/morn/buoy/core/engine"
	"github.com/morn/buoy/core/report"
	"github.com/morn/buoy/core/suite"
)

// ---------------------------------------------------------------------------
// User-facing message templates (centralized for future i18n)
// ---------------------------------------------------------------------------

func msgNoLibrary() string {
	return "数据还没有载入"
}

func msgNoRunYet() string {
	return "还没有执行过运行，无法生成报告"
}

func msgSelectionNotFound() string {
	return "所选位置在运行结果中不存在"
}

// runSink is where one run's progress goes: app.startRun's feeds the view's
// model, tests substitute their own. An event that cannot be delivered
// (event returns an error) cancels the run — nobody is watching it.
type runSink struct {
	event func(engine.Event) error
	done  func(engine.RunReport) error
}

// API owns the runs: the one in flight, its cancel, the generation that
// silences a superseded one, and the last report the detail panel renders.
type API struct {
	mu    sync.Mutex
	lib   *Library
	creds creds.Store
	// keychain is the login keychain, where passwords for protected
	// environments are kept (spec §7.12); nil in tests that need none.
	keychain creds.Store

	// cancel and runID are the run-in-progress state, guarded by mu.
	cancel context.CancelFunc
	runID  int64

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

	// running tracks the run goroutine. Tests wait on it to prove the
	// goroutine actually exits rather than leaking past the run.
	running sync.WaitGroup
}

// setLibrary adopts lib as the loaded library. It is the single writer of
// a.lib (app.reload calls it), so that "what happens to the run in flight
// when the data is reloaded" is answered in exactly one place.
//
// 重新载入推进代次（runID），和 launch 用的是同一个机制和同一个理由：还在跑
// 的那一轮打的是旧文件里的环境，它的结论不再属于这个界面。
//
// 只调 Cancel 不够，这是一个真实的泄漏而不是防御：取消不是立刻的，将死的那
// 一轮还要把当前步骤走完才会收尾，期间它仍然通过 isCurrentRun，于是在新数据
// 已经装好之后才写 setLastReport——详情面板的「复制为 Markdown」交出的就是
// 旧数据那一轮的报文、时间戳和归因结论。同理，在这里把 lastReport 清成 nil
// 也挡不住它：那一次写发生在清空之后。只有代次推进能让那一轮彻底闭嘴。
//
// 取消本身（API.Cancel）刻意不推进代次：取消过的那一轮仍然要发它的最终报告，
// 界面靠它知道这一轮结束了（见 TestCancelStopsRunInProgress）。重新载入不同
// ——那份报告没有地方可去了。
func (a *API) setLibrary(lib *Library) {
	a.mu.Lock()
	if a.cancel != nil {
		a.cancel()
		// 代次已经推进，clearRun 不会再认领这个 cancel；留着它只会让
		// 「API 手上还攥着一个 cancel 吗」这个不变量永远为真。
		a.cancel = nil
	}
	a.runID++
	a.lastReport, a.lastDivs = nil, nil
	a.lib = lib
	a.mu.Unlock()
}

// launch starts a run in the background and returns at once. It is the single
// place that owns the run-in-flight state: the generation counter that lets
// late events from a superseded run be discarded, the cancel func, and the
// WaitGroup that proves the goroutine exited.
// Progress goes to sink, which app.startRun builds to feed the view's model.
func (a *API) launch(s *suite.Suite, opts engine.RunOptions, sink runSink) error {
	a.mu.Lock()
	lib := a.lib
	if lib == nil {
		a.mu.Unlock()
		return fmt.Errorf("%s", msgNoLibrary())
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
	store, passwords := a.creds, a.passwordsIn(lib.Dir)
	// Add 和 runID 的自增必须在同一个临界区里：WaitGroup.Add 与正在进行的
	// Wait 并发是文档明令的误用，会 panic，而绑定层里的 panic 会带走整个应用。
	a.running.Add(1)
	a.mu.Unlock()

	go a.execute(ctx, cancel, id, sink, &engine.Runner{Cfg: lib.Cfg, Creds: store, Passwords: passwords}, s, opts)
	return nil
}

// passwordsIn is where the passwords of the library in dir are kept: its
// credentials.yaml and the keychain.
func (a *API) passwordsIn(dir string) creds.Passwords {
	return creds.Passwords{File: filepath.Join(dir, config.CredentialsFile), Keychain: a.keychain}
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
	// 也不会把自己的 bug 变成「这个环境执行失败」的结论。
	opts.OnEvent = func(ev engine.Event) {
		// 被取代的那一轮不许再说话。取消不是立刻的：旧的 Run 还要把当前步骤
		// 走完才会收尾，期间它和新的一轮共用同一个 sink，而载荷里没有任何
		// 东西能让 reducer 分辨这条事件属于哪一轮。
		if !a.isCurrentRun(id) {
			return
		}
		if sink.event(ev) != nil {
			// 没人在看了。再跑下去只是占着连接，所以取消整个 run——
			// 引擎会在当前步骤退出，goroutine 随之结束。
			cancel()
		}
	}

	result := runner.Run(ctx, s, opts)
	// 同理：被取代的那一轮的报告会把新一轮的 running 翻成 false、
	// 把摘要换成一份作废的总数、把所有泳道标成结束，而新一轮还在跑。
	//
	// 判定不在这里做。写成 `if a.isCurrentRun(id) { a.setLastReport(...) }`
	// 时，检查和写入是两次独立取锁，中间还隔着一次扫完整份报告的归因——
	// setLibrary 落进这个窗口，将死的那一轮照样把报告写进新载入的数据，
	// 只是窗口从「一个步骤」缩成「一次 Attribute」。setLastReport 现在
	// 在同一个临界区里判代次并提交。
	if !a.setLastReport(id, &result) {
		return
	}
	// done 做不到原子：它要回调出去（写 inbox），不能持锁。
	// 这里不需要它原子——sink 本身是按轮次构造的（原生界面的 done 闭包
	// 捕获的是那一轮自己的 inbox，重新载入后没人再 drain 它），所以晚到的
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
// run started, or the library was reloaded) commits nothing and gets false.
//
// 代次判定必须和写入在同一个临界区里，这是这个函数存在的全部理由。归因
// （report.Attribute）刻意留在锁外：它要扫完整份报告，持锁跑会把界面线程
// 一起堵住。代价是「决定要写」和「真的写」之间隔着一段可观的时间——正是
// setLibrary 可能落进去的那段。锁内复查代次把这段时间变得无关紧要。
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
// paramSetID 是格子键的一部分，不是可选的过滤条件：同一个 (环境, 用例) 在一份
// 报告里会出现 N 次，每个参数集一次。匿名参数集（没有定义参数集）的 ID
// 是空串，和 engine.CaseRun.ParamSetID 同一约定。
func (a *API) FailureReport(targetID string, caseID string, paramSetID string, stepIndex int) (string, error) {
	a.mu.Lock()
	rep, divs := a.lastReport, a.lastDivs
	a.mu.Unlock()

	if rep == nil {
		return "", fmt.Errorf("%s", msgNoRunYet())
	}

	sel := report.Selection{
		EnvID: targetID, CaseID: caseID, ParamSetID: paramSetID, StepIndex: stepIndex,
	}
	md, ok := report.Markdown(*rep, divs, sel)
	if !ok {
		return "", fmt.Errorf("%s", msgSelectionNotFound())
	}
	return md, nil
}

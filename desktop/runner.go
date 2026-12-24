package main

import (
	"reflect"
	"slices"
	"sync"

	"github.com/egoist/mygo/ui"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/engine"
	"github.com/morn/buoy/core/suite"
	"github.com/morn/buoy/desktop/widget"
)

// ---------------------------------------------------------------------------
// User-facing message templates (centralized for future i18n)
// ---------------------------------------------------------------------------

func msgStartRun() string  { return "跑一轮" }
func msgCancelRun() string { return "取消" }
func msgRunning() string   { return "正在运行…" }

// ---------------------------------------------------------------------------
// The hand-off between the engine's goroutines and the window
// ---------------------------------------------------------------------------

// runInbox is where a run in flight leaves what it has produced until the
// next frame picks it up.
//
// 引擎持锁串行调用 OnEvent，所以事件之间不会打架；但回调跑在后台 goroutine 上，
// 而视图每帧在 UI 线程上读 app 的字段。直接在回调里改 a.cells 就是一个数据竞争
// ——偶发的空 map 写入和撕裂的读，在 GUI 上表现为「矩阵偶尔花掉」这种没人能
// 复现的 bug。所以回调只往这里入队并请求重绘，模型的修改全部发生在 UI 线程的
// drainRun 里。
//
// 回调里不做 I/O、不做重计算：emitter 持着锁调用它，慢操作会直接拖住执行。
// 入队 + Invalidate 是常数时间。
type runInbox struct {
	mu       sync.Mutex
	runs     []engine.CaseRun
	report   *engine.RunReport
	finished bool
}

// accept records one event. It runs on a target's goroutine, so it touches
// nothing outside this struct — not even app.inbox, which the UI thread
// reassigns on every 取消 and every new run.
//
// 只有 CaseFinished 会改矩阵：一格的结论就是它的 CaseRun，和最终 RunReport 里
// 的那一条是同一个值。TargetStarted / StepFinished / Connected 属于泳道和详情
// 面板，在这里被有意丢掉——绝不能顺手拿它们去填格子，那等于在还没有结论的时候
// 先写一个结论。
//
// Connected 不再按格留存：「这一格真的拨过号」现在是 CaseRun.Connection.Dialed
// 上的一个事实，不是「有没有收到过某条事件」的推断。实时泳道和从磁盘重建的
// 历史泳道因此读的是同一个值，不可能画出两种形状。
func (in *runInbox) accept(ev engine.Event) {
	if in == nil {
		return
	}
	if ev.Kind != engine.CaseFinished || ev.Case == nil {
		return
	}
	// Copy the value out: the pointer belongs to the engine's goroutine.
	cr := *ev.Case
	in.mu.Lock()
	in.runs = append(in.runs, cr)
	in.mu.Unlock()
}

// finish records the run's final report.
func (in *runInbox) finish(rep engine.RunReport) {
	in.mu.Lock()
	in.report = &rep
	in.finished = true
	in.mu.Unlock()
}

// take removes and returns everything waiting.
func (in *runInbox) take() (runs []engine.CaseRun, rep *engine.RunReport, finished bool) {
	in.mu.Lock()
	defer in.mu.Unlock()
	runs, rep, finished = in.runs, in.report, in.finished
	in.runs, in.report = nil, nil
	return runs, rep, finished
}

// ---------------------------------------------------------------------------
// Orchestration
// ---------------------------------------------------------------------------

// startRun kicks off a run of the selected plan's cases against its targets,
// once per client of each, and returns at once. Progress arrives through the inbox; the matrix lights up
// cell by cell as the frames that drain it are built.
func (a *app) startRun() {
	if a.lib == nil || a.api == nil || a.running {
		return
	}
	if !a.canRun() {
		return
	}
	p := a.currentPlan()
	cases := a.lib.PlanCases(p)
	targets := a.lib.PlanEnvs(p)

	opts := engine.RunOptions{Unlock: a.unlockedEnvs(targets)}
	// 解锁只管这一轮（spec §7.9「当轮显式解锁」）：交出去就清掉，下次跑一轮
	// 要重新解锁，不会变成一劳永逸的开关。
	a.unlocked = nil
	// 计划没列环境 = 全部，交给引擎的「空 = 全部」；列了就把对上的那些传下去。
	if len(p.Envs) > 0 {
		for _, t := range targets {
			opts.EnvIDs = append(opts.EnvIDs, t.ID)
		}
	}
	if a.testLaunchHook != nil {
		a.testLaunchHook(cases, opts)
	}

	inbox := a.beginRun()
	// services is copied out now: the sink closure runs on the engine's
	// goroutines, where reading a.services would race with the next frame.
	svc := a.services
	err := a.api.launch(&suite.Suite{Cases: cases}, opts, runSink{
		event: func(ev engine.Event) error {
			// inbox，不是 a.inbox：这个闭包跑在引擎的 goroutine 上，而 UI
			// 线程会在取消和下一轮开始时改写 a.inbox。读它就是一个数据竞争，
			// 而且取消之后还会把事件写进新一轮的 inbox——上一轮的格子会冒充
			// 这一轮的结论。代次机制（isCurrentRun）挡的是 sink 层；这里
			// 捕获的 inbox 是同一条规则在模型层的那一半。
			inbox.accept(ev)
			svc.Invalidate()
			return nil
		},
		done: func(rep engine.RunReport) error {
			inbox.finish(rep)
			svc.Invalidate()
			return nil
		},
	})
	if err != nil {
		a.running = false
		a.inbox = nil
		a.warnings = []string{err.Error()}
	}
}

// beginRun clears the previous run's verdicts and arms a fresh inbox.
//
// 上一轮的格子必须在这一刻清空，而不是等新结论逐格盖上去：两轮的环境集合和
// 客户端可能不同，留下的旧格子会在新矩阵里冒充这一轮的结论。
func (a *app) beginRun() *runInbox {
	in := &runInbox{}
	a.inbox = in
	// 这一轮属于按下按钮那一刻的计划，跑完之前矩阵不换形状。
	p := a.currentPlan()
	a.runPlan = &p
	if a.lib != nil {
		a.runCfg = a.lib.Cfg
		a.runScope = a.lib.runHeader(p)
	}
	// 正看着一份存档也回到本次运行：停在存档上看着它一动不动，会以为没点上。
	if a.archive != nil {
		a.leaveRun()
	}
	a.cells = nil
	a.runs = nil
	a.summary = engine.Summary{}
	a.running, a.runDone = true, false
	return in
}

// outdated reports whether cell k of the last run was run with a connection
// or parameters its environment no longer has. 只改名字、标签、角色、
// 受保护不算。
func (a *app) outdated(k cellKey) bool {
	if a.runCfg == nil || a.runCfg == a.lib.Cfg {
		return false
	}
	return !reflect.DeepEqual(cellInputs(a.runCfg, k), cellInputs(a.lib.Cfg, k))
}

// cellInputs is what cell k runs with under cfg, its case aside; nil when
// cfg has no such cell.
func cellInputs(cfg *config.Config, k cellKey) any {
	e, ok := cfg.Environment(k.EnvID)
	if !ok || k.Client != "" && !slices.Contains(e.Clients, k.Client) || k.Client == "" && len(e.Clients) > 0 {
		return nil
	}
	ep := cfg.EnvEndpoint(e)
	ep.Name, ep.Tags, ep.Protected = "", nil, false
	cl, _ := cfg.Client(k.Client)
	cl.Name, cl.Role, cl.Tags, cl.Endpoints = "", "", nil, nil
	return [...]any{ep, cl, e.Params, e.TimeoutMS}
}

// onRunEvent feeds one event to the run in flight. It reads a.inbox, so it is
// for the UI thread only — the engine's callback holds its own inbox pointer.
func (a *app) onRunEvent(ev engine.Event) { a.inbox.accept(ev) }

// drainRun folds whatever the run has produced into the model. It runs on the
// UI thread, at the top of the frame, and is a no-op when nothing is waiting.
func (a *app) drainRun() {
	if a.inbox == nil {
		return
	}
	runs, rep, finished := a.inbox.take()
	// 跑到一半改了环境：之后到的结论说的是改之前的，不上矩阵。
	runs = slices.DeleteFunc(runs, func(cr engine.CaseRun) bool { return a.outdated(runCell(cr)) })
	if len(runs) > 0 {
		a.runs = append(a.runs, runs...)
		if a.cells == nil {
			a.cells = make(map[cellKey]cellState, len(runs))
		}
		for _, cr := range runs {
			a.cells[runCell(cr)] = cellState{Status: cr.Status, Note: cr.Note}
		}
		// 摘要用 engine.Summarize，不在这里另数一遍：桶的定义（尤其是未知
		// 状态计入 Total 却不进任何具名桶）是 engine 的事，复制一份迟早分叉。
		//
		// 这是全量重算，规模前提是十几个环境 × 几十行，一帧一次，远在噪音
		// 以下；而且它发生在 UI 线程的 drain 里，不是引擎持锁的回调里。
		a.summary = engine.Summarize(a.runs)
	}
	if rep != nil {
		// 报告是本轮的全部真相，包括从未发过事件的那些条目（比如拼错的
		// 环境 ID）。摘要以它为准。
		var kept []engine.CaseRun
		for _, cr := range rep.Cases {
			k := runCell(cr)
			if a.outdated(k) {
				continue
			}
			kept = append(kept, cr)
			if _, seen := a.cells[k]; seen {
				continue
			}
			if a.cells == nil {
				a.cells = make(map[cellKey]cellState, len(rep.Cases))
			}
			a.cells[k] = cellState{Status: cr.Status, Note: cr.Note}
		}
		a.summary = rep.Summary
		if len(kept) < len(rep.Cases) {
			a.summary = engine.Summarize(kept)
		}
		a.saveRun(*rep)
	}
	if finished {
		a.running, a.runDone = false, true
		a.inbox = nil
	}
}

// cancelRun stops the run in flight. The cells already decided stay on screen:
// 取消不是作废，已经得出的结论仍然是结论。
//
// 取消必须存在：巡检会悬在黑洞主机上远超连接超时，没有它界面就是进得去出不来。
func (a *app) cancelRun() {
	if a.api != nil {
		a.api.Cancel()
	}
	// 立刻翻成「不在跑」，不等引擎收尾：引擎要把当前步骤走完才会返回报告，
	// 期间按钮若还停在「取消」，用户会以为自己那一下没点上。那一轮迟到的
	// 报告写进的是已经没人读的 inbox。
	a.running = false
	a.inbox = nil
}

// canRun reports whether 跑一轮 would run anything: the plan selected has a
// case and an environment. 一个只列了拼错的环境的计划不算有：不能退回「空 = 全部」
// 去跑所有环境，那正是这个计划想避开的。
func (a *app) canRun() bool {
	if a.lib == nil {
		return false
	}
	// 看着一份存档，它的计划已经删了：没有「再跑一次眼前这个」可言，不能悄悄
	// 换成别的计划去跑。
	if a.archive != nil {
		if _, ok := a.lib.FindPlan(a.archive.PlanID); !ok {
			return false
		}
	}
	p := a.currentPlan()
	return len(a.lib.PlanCases(p)) > 0 && len(a.lib.PlanEnvs(p)) > 0
}

// unlockedEnvs is the protected environments among envs that the user has
// unlocked for this run. 解锁是按环境的：只解锁了 eu-prod，us-prod 照样挡住。
func (a *app) unlockedEnvs(envs []config.Environment) []string {
	var out []string
	for _, e := range envs {
		if a.lib.Cfg.Protected(e) && a.unlocked[e.ID] {
			out = append(out, e.ID)
		}
	}
	return out
}

// ---------------------------------------------------------------------------
// View
// ---------------------------------------------------------------------------

// runBar is the one control this task owns: 跑一轮, which becomes 取消 while a
// run is in flight. The rest of the toolbar (plan picking, health check)
// is shell.go's; this is the part that has to exist for a run to be startable and
// stoppable at all.
//
// 运行中「跑一轮」不是变灰而是整个消失，换成「取消」：一个同时提供两种时间线
// 入口的工具栏，迟早会把两轮的事件写进同一张矩阵。
func (a *app) runBar(c *ui.Context) {
	ui.Row(c).Gap(8).Children(func() {
		if a.running {
			if widget.Button(c.Key("run-cancel"), a.t(), msgCancelRun()).Clicked() {
				a.cancelRun()
			}
			ui.Text(c, msgRunning()).SingleLine().TextColor(c.Theme().TextMuted)
			return
		}
		if widget.PrimaryButton(c.Key("run-start"), a.t(), msgStartRun()).Disabled(!a.canRun()).Clicked() {
			a.startRun()
		}
	})
}

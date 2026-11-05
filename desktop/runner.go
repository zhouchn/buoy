package main

import (
	"sync"

	"github.com/egoist/mygo/ui"

	"github.com/morn/buoy/core/engine"
	"github.com/morn/buoy/core/paramset"
	"github.com/morn/buoy/core/suite"
)

// ---------------------------------------------------------------------------
// User-facing message templates (centralized for future i18n)
// ---------------------------------------------------------------------------

func msgStartRun() string  { return "跑一轮" }
func msgCancelRun() string { return "取消" }
func msgRunning() string   { return "正在运行…" }
func msgNothingToRun() string {
	return "没有可跑的用例：这个工作区里还没有用例，或者参数集一个都没选"
}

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
	conns    []connObservation
	report   *engine.RunReport
	finished bool
}

// connObservation is one Connected event: which cell dialed, and what that
// dial produced.
type connObservation struct {
	Key  cellKey
	Conn engine.ConnResult
}

// accept records one event. It runs on a target's goroutine, so it touches
// nothing outside this struct — not even app.inbox, which the UI thread
// reassigns on every 取消 and every new run.
//
// 只有 CaseFinished 会改矩阵：一格的结论就是它的 CaseRun，和最终 RunReport 里
// 的那一条是同一个值。TargetStarted / StepFinished 属于泳道和详情面板，在这里
// 被有意丢掉——绝不能顺手拿它们去填格子，那等于在还没有结论的时候先写一个结论。
//
// Connected 是唯一的例外，而且它同样不碰格子的结论：它留存的是「这一格真的
// 拨过号」这个事实。这个事实只存在于事件流里，最终的 CaseRun.Connection 分辨
// 不出「拨号失败」和「从未拨号」，泳道却必须分得出。
func (in *runInbox) accept(ev engine.Event) {
	if in == nil {
		return
	}
	switch ev.Kind {
	case engine.CaseFinished:
		if ev.Case == nil {
			return
		}
		// Copy the value out: the pointer belongs to the engine's goroutine.
		cr := *ev.Case
		in.mu.Lock()
		in.runs = append(in.runs, cr)
		in.mu.Unlock()
	case engine.Connected:
		if ev.Conn == nil {
			return
		}
		obs := connObservation{
			Key: cellKey{
				CaseID:     ev.CaseID,
				ParamSetID: ev.ParamSetID,
				TargetID:   ev.TargetID,
			},
			Conn: *ev.Conn,
		}
		in.mu.Lock()
		in.conns = append(in.conns, obs)
		in.mu.Unlock()
	}
}

// finish records the run's final report.
func (in *runInbox) finish(rep engine.RunReport) {
	in.mu.Lock()
	in.report = &rep
	in.finished = true
	in.mu.Unlock()
}

// take removes and returns everything waiting.
func (in *runInbox) take() (runs []engine.CaseRun, conns []connObservation, rep *engine.RunReport, finished bool) {
	in.mu.Lock()
	defer in.mu.Unlock()
	runs, conns, rep, finished = in.runs, in.conns, in.report, in.finished
	in.runs, in.conns, in.report = nil, nil, nil
	return runs, conns, rep, finished
}

// ---------------------------------------------------------------------------
// Orchestration
// ---------------------------------------------------------------------------

// startRun kicks off a run of this workspace's cases against its targets and
// returns at once. Progress arrives through the inbox; the matrix lights up
// cell by cell as the frames that drain it are built.
func (a *app) startRun() {
	if a.ws == nil || a.api == nil || a.running {
		return
	}
	var cases []suite.Case
	for _, s := range a.ws.Suites {
		cases = append(cases, s.Cases...)
	}
	sets, ok := a.runParamSets()
	if len(cases) == 0 || !ok {
		a.warnings = []string{msgNothingToRun()}
		return
	}

	opts := engine.RunOptions{
		// 空 TargetIDs = 全部目标。目标多选是 Task 11 的界面。
		ParamSets: sets,
		Unlock:    a.unlockAll(),
	}
	if a.testLaunchHook != nil {
		a.testLaunchHook(opts)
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
// 上一轮的格子必须在这一刻清空，而不是等新结论逐格盖上去：两轮的目标集合和
// 参数集可能不同，留下的旧格子会在新矩阵里冒充这一轮的结论。
func (a *app) beginRun() *runInbox {
	in := &runInbox{}
	a.inbox = in
	a.cells = nil
	a.runs = nil
	a.conns = nil
	a.summary = engine.Summary{}
	a.running = true
	return in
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
	runs, conns, rep, finished := a.inbox.take()
	if len(conns) > 0 {
		if a.conns == nil {
			a.conns = make(map[cellKey]engine.ConnResult, len(conns))
		}
		for _, obs := range conns {
			a.conns[obs.Key] = obs.Conn
		}
	}
	if len(runs) > 0 {
		a.runs = append(a.runs, runs...)
		if a.cells == nil {
			a.cells = make(map[cellKey]cellState, len(runs))
		}
		for _, cr := range runs {
			a.cells[cellKey{CaseID: cr.CaseID, ParamSetID: cr.ParamSetID, TargetID: cr.TargetID}] =
				cellState{Status: cr.Status, Note: cr.Note}
		}
		// 摘要用 engine.Summarize，不在这里另数一遍：桶的定义（尤其是未知
		// 状态计入 Total 却不进任何具名桶）是 engine 的事，复制一份迟早分叉。
		//
		// 这是全量重算，规模前提是十几个目标 × 几十行，一帧一次，远在噪音
		// 以下；而且它发生在 UI 线程的 drain 里，不是引擎持锁的回调里。
		a.summary = engine.Summarize(a.runs)
	}
	if rep != nil {
		// 报告是本轮的全部真相，包括从未发过事件的那些条目（比如拼错的
		// 目标 ID）。摘要以它为准。
		for _, cr := range rep.Cases {
			k := cellKey{CaseID: cr.CaseID, ParamSetID: cr.ParamSetID, TargetID: cr.TargetID}
			if _, seen := a.cells[k]; seen {
				continue
			}
			if a.cells == nil {
				a.cells = make(map[cellKey]cellState, len(rep.Cases))
			}
			a.cells[k] = cellState{Status: cr.Status, Note: cr.Note}
		}
		a.summary = rep.Summary
	}
	if finished {
		a.running = false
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

// runParamSets is the parameter sets the next run covers. ok is false when
// the workspace has sets but the user has deselected all of them — there is
// nothing to run, which is not the same as 「没有参数集」.
func (a *app) runParamSets() (sets []paramset.Set, ok bool) {
	if a.ws == nil || len(a.ws.ParamSets) == 0 {
		// 没有参数集的工作区：引擎把它当成一个匿名空参数集，矩阵也是。
		return nil, true
	}
	if len(a.selectedSets) == 0 {
		// 零值即全选。
		return a.ws.ParamSets, true
	}
	for _, s := range a.ws.ParamSets {
		if a.selectedSets[s.ID] {
			sets = append(sets, s)
		}
	}
	return sets, len(sets) > 0
}

// unlockAll reports whether this run may touch protected targets.
//
// 这里有一处真实的接口缺陷，不是实现偷懒：engine.RunOptions.Unlock 是整轮一个
// bool，而解锁是按目标的（a.unlocked）。在这个形状下只有两种映射，一种会把用户
// 没解锁的受保护目标也跑掉，另一种会把已解锁的目标也挡住。这里取后者——绝不
// 向用户没有解锁的受保护环境发消息是红线，代价是部分解锁时那些目标也落成阻塞灰
// （带原因，所以用户看得见为什么）。
//
// 正确形态是把 RunOptions.Unlock 改成按目标的集合（Unlock []string / map），
// 由引擎逐格判定。那是 core 的改动，不在本任务范围内，已在报告里标出。
func (a *app) unlockAll() bool {
	if a.ws == nil || a.ws.Cfg == nil {
		return false
	}
	protected := 0
	for _, t := range a.ws.Cfg.Targets {
		if !t.Protected {
			continue
		}
		protected++
		if !a.unlocked[t.ID] {
			return false
		}
	}
	return protected > 0
}

// ---------------------------------------------------------------------------
// View
// ---------------------------------------------------------------------------

// runBar is the one control this task owns: 跑一轮, which becomes 取消 while a
// run is in flight. The full toolbar (parameter-set picking, target filters)
// is Task 8; this is the part that has to exist for a run to be startable and
// stoppable at all.
//
// 运行中「跑一轮」不是变灰而是整个消失，换成「取消」：一个同时提供两种时间线
// 入口的工具栏，迟早会把两轮的事件写进同一张矩阵。
func (a *app) runBar(c *ui.Context) {
	ui.Row(c).Gap(8).Children(func() {
		if a.running {
			if ui.Button(c.Key("run-cancel"), msgCancelRun()).Clicked() {
				a.cancelRun()
			}
			ui.Text(c, msgRunning()).SingleLine().TextColor(c.Theme().TextMuted)
			return
		}
		if ui.PrimaryButton(c.Key("run-start"), msgStartRun()).Clicked() {
			a.startRun()
		}
	})
}

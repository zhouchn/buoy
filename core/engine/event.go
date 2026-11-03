package engine

import "sync"

// ---------------------------------------------------------------------------
// Execution event stream
// ---------------------------------------------------------------------------
//
// Run blocks until every target has finished, which for a realistic suite is
// tens of seconds. A live view (the desktop swimlane) needs to draw progress
// while that is happening.
//
// 关键约束:事件携带引擎刚产出的实值(*StepRun / *CaseRun / *ConnResult),
// 不另建一套「进度摘要」结构。实时视图与最终报告渲染的是同一批值,因此二者
// 在构造上不可能不一致——「界面显示通过、报告显示失败」这种漂移被从根上排除。

// EventKind identifies what happened. Which pointer fields of Event are
// populated depends on the kind; see Event.
type EventKind string

const (
	// TargetStarted is emitted once per target, before its first case.
	TargetStarted EventKind = "target_started"
	// Connected is emitted once per case, after the connection attempt
	// concludes — success or failure. A protected target that was not
	// unlocked performs no network I/O and therefore emits no Connected.
	Connected EventKind = "connected"
	// StepFinished is emitted once per step, including steps that were
	// skipped because an earlier step failed.
	StepFinished EventKind = "step_finished"
	// CaseFinished is emitted once per case, carrying the very CaseRun that
	// will appear in the final RunReport.
	CaseFinished EventKind = "case_finished"
	// TargetFinished is emitted once per target, after its last case.
	TargetFinished EventKind = "target_finished"
)

// Event is one observation from a run in progress.
//
// Unknown target IDs passed in RunOptions.TargetIDs produce no events: no
// target was ever started. They still appear as error entries in RunReport.
type Event struct {
	Kind      EventKind
	TargetID  string
	CaseID    string
	StepIndex int         // 仅 StepFinished 有意义，从 0 起
	Step      *StepRun    // 仅 StepFinished
	Case      *CaseRun    // 仅 CaseFinished
	Conn      *ConnResult // 仅 Connected
}

// emitter serializes callback invocations across the per-target goroutines.
//
// 持锁调用回调是有意的,不是疏忽:规模前提是十几个目标(设计文档 §5.6),
// 锁争用可以忽略;换来的是「事件消费方不需要自己加锁」这个对整个桌面层
// 成立的保证——GUI 可以直接在回调里改自己的模型。
// 代价是回调里的慢操作会拖住执行,因此消费方应当只做入队/更新,不做 I/O。
type emitter struct {
	mu sync.Mutex
	fn func(Event)
}

// emit delivers ev to the callback. A nil emitter or a nil callback is a
// no-op, so callers never need to branch on whether anyone is listening.
func (e *emitter) emit(ev Event) {
	if e == nil || e.fn == nil {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	e.fn(ev)
}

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
	// Connected is emitted only when a dial was actually attempted, and
	// carries that attempt's outcome — success or failure.
	//
	// 它不是「每个用例一条」：拨号之前就失败的路径(协议预检、输入校验、
	// 凭证解析、wait.topic 渲染)和受保护未解锁的目标都没有发生过连接尝试，
	// 因此不发 Connected。这些用例的事件序列是 TargetStarted → CaseFinished，
	// 结果在 Case.Connection.Status 里（Error 或 Blocked）。消费方不能把
	// Connected 当作画下一格的前提来等。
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
	Kind     EventKind
	TargetID string
	CaseID   string
	// ParamSetID 标识这一格用的是哪个参数集。空串是匿名参数集（调用方没有
	// 传 RunOptions.ParamSets）。TargetStarted / TargetFinished 不带它。
	//
	// 消费方按 (TargetID, CaseID, ParamSetID) 定位格子——少了它，同一用例
	// 在不同参数集下的事件会互相覆盖。
	ParamSetID string
	StepIndex  int         // 仅 StepFinished 有意义，从 0 起
	Step       *StepRun    // 仅 StepFinished
	Case       *CaseRun    // 仅 CaseFinished
	Conn       *ConnResult // 仅 Connected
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
//
// 回调里的 panic 被吞掉，这不是「兜底防御」而是正确性要求：发射点就在
// Run 的 per-target recover 覆盖范围内，一个视图层的空 map 写入或下标越界
// 如果冒上去，会被改写成 msgTargetPanic——用户看到的是「这个目标执行失败」，
// 一个 GUI 的 bug 被当成被测系统的结论报出去。那是「报告是绿的但数据是错的」
// 的镜像，比崩溃更坏。引擎的判定不能由消费方的健康状况决定。
func (e *emitter) emit(ev Event) {
	if e == nil || e.fn == nil {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	defer func() { _ = recover() }()
	e.fn(ev)
}

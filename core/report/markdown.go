package report

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/morn/buoy/core/engine"
	"github.com/morn/buoy/core/message"
)

// ---------------------------------------------------------------------------
// User-facing message templates (centralized for future i18n)
// ---------------------------------------------------------------------------

func msgEnv() string         { return "环境" }
func msgCase() string        { return "用例" }
func msgSent() string        { return "发出" }
func msgReceived() string    { return "收到" }
func msgNoResponse() string  { return "未收到响应" }
func msgAssertFail() string  { return "断言失败" }
func msgActual() string      { return "实际" }
func msgConnFailed() string  { return "连接失败" }
func msgNotRun() string      { return "未执行" }
func msgDetail() string      { return "详细信息" }
func msgNoReason() string    { return "没有拿到失败原因" }
func msgCrossTarget() string { return "同一时刻其他环境" }

func msgStepRef(name string, index int) string {
	if name != "" {
		return name
	}
	return fmt.Sprintf("步骤 %d", index+1)
}

// ---------------------------------------------------------------------------
// Selection identifies a single failure point in a RunReport.
// ---------------------------------------------------------------------------

// Selection specifies which failure to render: one (target, case, param set)
// cell plus a step inside it. StepIndex == -1 denotes a connection-layer
// failure for that cell.
//
// ParamSetID 是格子键的一部分，不是可选的过滤条件：同一个 (目标, 用例) 在一份
// 报告里会出现 N 次，每个参数集一次。少了它就只能取第一条匹配——用户点开参数集
// b 那一格，复制走的是参数集 a 的失败。匿名参数集（调用方没传参数集）的 ID 是
// 空串，正好对上 engine.CaseRun.ParamSetID 的同一约定。
type Selection struct {
	TargetID   string
	CaseID     string
	ParamSetID string
	StepIndex  int // -1 = connection-layer failure
}

// ---------------------------------------------------------------------------
// Markdown renders a single failure as a pasteable Markdown block.
// ---------------------------------------------------------------------------

// Markdown renders a single failure into a block of Markdown suitable for
// pasting into a bug ticket. sel identifies which failure; div provides the
// pre-computed cross-target divergence conclusions. Returns ("", false) when
// the selection does not match any case/step in the report.
func Markdown(rep engine.RunReport, div []Divergence, sel Selection) (string, bool) {
	cr := findCase(rep, sel.TargetID, sel.CaseID, sel.ParamSetID)
	if cr == nil {
		return "", false
	}

	if sel.StepIndex < -1 {
		return "", false
	}
	if sel.StepIndex >= 0 && sel.StepIndex >= len(cr.Steps) {
		return "", false
	}

	var b strings.Builder

	// Line 1: environment / target identification + timestamp.
	envLabel := TargetDisplay(cr.TargetID, cr.TargetLabels)
	ts := rep.StartedAt.Format("2006-01-02 15:04:05")
	fmt.Fprintf(&b, "**%s**:%s · %s\n", msgEnv(), envLabel, ts)

	if sel.StepIndex == -1 {
		renderConnFailure(&b, cr)
	} else {
		renderStepFailure(&b, cr, sel.StepIndex)
	}

	// Cross-target divergence line (omitted when no divergence applies).
	if d := matchDivergence(div, sel); d != nil {
		fmt.Fprintf(&b, "**%s**:%s\n", msgCrossTarget(), d.Summary)
	}

	return b.String(), true
}

// ---------------------------------------------------------------------------
// rendering helpers
// ---------------------------------------------------------------------------

func renderConnFailure(b *strings.Builder, cr *engine.CaseRun) {
	fmt.Fprintf(b, "**%s**:%s\n", msgCase(), cr.CaseID)

	// 标题跟着结论走：被保护未解锁的目标没有「连接失败」，它根本没拨号。
	title := msgConnFailed()
	if cr.Connection.Status == engine.Blocked {
		title = msgNotRun()
	}
	// 原因可能在 Connection.Error（失败），也可能在 Note（被跳过的说明）。
	// 两者都空时也要说一句话——一份只有标题的报告什么都没告诉接手的人。
	reason := cr.Connection.Error
	if reason == "" {
		reason = cr.Note
	}
	if reason == "" {
		reason = msgNoReason()
	}
	fmt.Fprintf(b, "**%s**:%s\n", title, reason)

	if cr.Connection.Detail != "" {
		fmt.Fprintf(b, "**%s**:%s\n", msgDetail(), cr.Connection.Detail)
	}
}

func renderStepFailure(b *strings.Builder, cr *engine.CaseRun, idx int) {
	step := cr.Steps[idx]
	fmt.Fprintf(b, "**%s**:%s / %s\n", msgCase(), cr.CaseID, msgStepRef(step.Name, idx))

	if step.Sent != nil {
		fmt.Fprintf(b, "**%s** `%s` → `%s`\n", msgSent(), step.Sent.Topic, compactBody(step.Sent))
	}

	if step.Received != nil {
		fmt.Fprintf(b, "**%s** `%s` → `%s`\n", msgReceived(), step.Received.Topic, compactBody(step.Received))
	} else {
		fmt.Fprintf(b, "**%s** %s\n", msgReceived(), msgNoResponse())
	}

	for _, a := range step.Assertions {
		if a.Passed {
			continue
		}
		if a.Expected != "" && a.Actual != "" {
			fmt.Fprintf(b, "**%s**:`%s`,%s `%s`\n", msgAssertFail(), a.Expected, msgActual(), a.Actual)
		} else {
			fmt.Fprintf(b, "**%s**:%s\n", msgAssertFail(), a.Message)
		}
	}
}

func compactBody(m *message.Message) string {
	if m.Body != nil {
		if bs, err := json.Marshal(m.Body); err == nil {
			return string(bs)
		}
	}
	if len(m.Raw) > 0 {
		return string(m.Raw)
	}
	return ""
}

// ---------------------------------------------------------------------------
// lookup helpers
// ---------------------------------------------------------------------------

func findCase(rep engine.RunReport, targetID, caseID, paramSetID string) *engine.CaseRun {
	for i := range rep.Cases {
		c := &rep.Cases[i]
		if c.TargetID == targetID && c.CaseID == caseID && c.ParamSetID == paramSetID {
			return c
		}
	}
	return nil
}

func matchDivergence(divs []Divergence, sel Selection) *Divergence {
	for i := range divs {
		d := &divs[i]
		if d.StepIndex != sel.StepIndex {
			continue
		}
		// Connection-layer divergences (StepIndex == -1) have empty CaseID
		// because they are target-wide, not case-specific. 参数集不在豁免之列：
		// 结论只在它成立的那个参数集里成立。
		if d.ParamSetID != sel.ParamSetID {
			continue
		}
		if sel.StepIndex != -1 && d.CaseID != sel.CaseID {
			continue
		}
		for _, t := range d.FailedTargets {
			if t == sel.TargetID {
				return d
			}
		}
	}
	return nil
}

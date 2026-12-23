package report

import (
	"encoding/json"
	"fmt"
	"slices"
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
func msgConn() string        { return "连接" }
func msgConnOK() string      { return "正常" }
func msgNotRun() string      { return "未执行" }
func msgDetail() string      { return "详细信息" }
func msgNoReason() string    { return "没有拿到失败原因" }
func msgCrossEnv() string    { return "同一时刻其他环境" }
func msgClientsUsed() string { return "各环境的客户端" }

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
// Client 是格子键的一部分，不是可选的过滤条件：同一个 (环境, 用例) 在一份
// 报告里会出现 N 次，每个客户端一次。少了它就只能取第一条匹配——用户点开客户端
// b 那一格，复制走的是客户端 a 的失败。匿名客户端（调用方没传客户端）的 ID 是
// 空串，正好对上 engine.CaseRun.Client 的同一约定。
type Selection struct {
	EnvID     string
	CaseID    string
	Client    string
	StepIndex int // ConnStep = connection-layer failure
}

// ---------------------------------------------------------------------------
// Markdown renders a single failure as a pasteable Markdown block.
// ---------------------------------------------------------------------------

// Markdown renders a single failure into a block of Markdown suitable for
// pasting into a bug ticket. sel identifies which failure; div provides the
// pre-computed cross-target divergence conclusions. Returns ("", false) when
// the selection does not match any case/step in the report.
func Markdown(rep engine.RunReport, div []Divergence, sel Selection) (string, bool) {
	cr := findCase(rep, sel.EnvID, sel.CaseID, sel.Client)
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
	envLabel := cr.EnvDisplay()
	ts := rep.StartedAt.Format("2006-01-02 15:04:05")
	fmt.Fprintf(&b, "**%s**:%s · %s\n", msgEnv(), envLabel, ts)

	if sel.StepIndex == -1 {
		renderConn(&b, cr)
	} else {
		renderStepFailure(&b, cr, sel.StepIndex)
	}

	// Cross-target divergence line (omitted when no divergence applies).
	// 标签和结论都来自 core 的导出入口，排版是这里自己的事：共用的是判断与
	// 措辞，不是渲染出来的字节。这一行要贴进缺陷单给人读，加粗不是装饰，
	// 是让读的人一眼看到结论（规格 §5.7 的样子）。
	if d := Match(div, sel); d != nil {
		fmt.Fprintf(&b, "**%s**:%s\n", CrossTargetLabel(), CrossTargetLine(d))
		// 客户端不同，差异就不一定是环境的：看缺陷单的人要知道各用了谁。
		if all := slices.Concat(d.Failed, d.Passed); clientsDiffer(all) {
			used := make([]string, len(all))
			for i, m := range all {
				used[i] = m.EnvName + " " + m.ClientName
			}
			fmt.Fprintf(&b, "**%s**:%s\n%s\n", msgClientsUsed(), strings.Join(used, " · "), msgClientsDiffer())
		}
	}

	return b.String(), true
}

// CrossTargetLabel is the label 「同一时刻其他环境」 that introduces the
// conclusion. CrossTargetLine is the conclusion itself; it returns "" for a
// nil divergence, so a caller can hand it Match's result directly and treat
// the empty string as 「这一格没有差异可说」.
//
// 这一行是这个工具差异化最浓缩的体现：别的工具只告诉你欧洲挂了，它顺手告诉
// 你同一时刻其他环境是好的，把「可能是代码 bug」缩小成「是那一套部署的配置
// 问题」。理由同 TargetDisplay——这个判断和这句措辞只允许有一份，所以它们
// 从这里导出，而不是让每个消费方照着重写。
//
// 导出的是内容与标签，不是拼好的整行：排版归呈现层。缺陷单里那一行要加粗
// （加粗是 Markdown 的标记，面板会把星号原样显示出来），面板按界面自己的
// 中文排版走。把整行锁成同一串字节，就等于顺手把呈现层的差异也消灭掉，
// 代价是那一行在缺陷单里丢掉字重——而字重正是它存在的方式。
func CrossTargetLabel() string { return msgCrossEnv() }

// CrossTargetLine is the conclusion text itself. See CrossTargetLabel.
func CrossTargetLine(d *Divergence) string {
	if d == nil {
		return ""
	}
	return d.Summary
}

// ---------------------------------------------------------------------------
// rendering helpers
// ---------------------------------------------------------------------------

func renderConn(b *strings.Builder, cr *engine.CaseRun) {
	fmt.Fprintf(b, "**%s**:%s\n", msgCase(), cr.CaseID)

	// 连接段正常时也能选中来复制：照实说，不能贴出一句「连接失败」。
	if cr.Connection.Status == engine.Pass {
		fmt.Fprintf(b, "**%s**:%s\n", msgConn(), msgConnOK())
		return
	}

	// 标题跟着结论走：被保护未解锁的环境没有「连接失败」，它根本没拨号。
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

func findCase(rep engine.RunReport, targetID, caseID, client string) *engine.CaseRun {
	for i := range rep.Cases {
		c := &rep.Cases[i]
		if c.EnvID == targetID && c.CaseID == caseID && c.Client == client {
			return c
		}
	}
	return nil
}

// Match picks the cross-target conclusion that applies to sel, or nil when no
// divergence applies to that cell.
//
// 它是导出的，因为「这一格适用哪条结论」这个判断只允许有一份。它曾经是未
// 导出的，于是桌面面板为了在详情里显示同一行，照着重写了一份——两份判定迟早
// 分叉，而分叉的那一刻，面板上写的和粘进缺陷单的会是两句话。
func Match(divs []Divergence, sel Selection) *Divergence {
	for i := range divs {
		d := &divs[i]
		if d.StepIndex != sel.StepIndex {
			continue
		}
		// Connection-layer divergences have empty CaseID because they are
		// target-wide, not case-specific.
		if sel.StepIndex != ConnStep && d.CaseID != sel.CaseID {
			continue
		}
		// 环境和客户端都要对上：结论只属于失败的那一格，同一环境里别的
		// 客户端那一格可能根本没出问题。
		for _, m := range d.Failed {
			if m.EnvID == sel.EnvID && m.Client == sel.Client {
				return d
			}
		}
	}
	return nil
}

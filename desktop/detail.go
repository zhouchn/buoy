package main

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"

	"github.com/morn/buoy/core/engine"
	"github.com/morn/buoy/core/message"
	"github.com/morn/buoy/core/report"
)

// ---------------------------------------------------------------------------
// User-facing message templates (centralized for future i18n)
//
// 面板读的人是开发，但界面自己的标签仍然不说协议词汇（规格 §5 的反目标）。
// 报文内容里出现的字段名是数据，不是界面文案，不受这一条约束。
// ---------------------------------------------------------------------------

func msgDetailSent() string       { return "发出报文" }
func msgDetailReceived() string   { return "收到报文" }
func msgDetailAssertions() string { return "断言明细" }
func msgDetailTopic() string      { return "主题" }
func msgDetailNoMessage() string  { return "没有发出报文" }
func msgDetailNoResponse() string { return "没有收到响应" }
func msgDetailNoAssertions() string {
	return "这一步没有检查项"
}
func msgDetailNoResult() string { return "这一格还没有结果" }
func msgUndecodable() string    { return "这份报文解不开，看原始字节" }
func msgCopyMarkdown() string   { return "复制为 Markdown" }
func msgCopied() string         { return "已复制" }

func msgTabStructured() string { return "结构" }
func msgTabHex() string        { return "十六进制" }
func msgTabText() string       { return "文本" }

func msgOtherEnvironments() string { return "同一时刻其他环境" }

// msgParamSetContext marks which parameter set a cross-target conclusion holds
// under. 参数集是结论的前提，不是结论的一部分——core/report 的文案刻意不提它，
// 因为同一句话在另一个参数集下可能根本不成立。标明它是呈现层的事。
func msgParamSetContext(name string) string {
	return fmt.Sprintf("（参数集：%s）", name)
}

func msgDetailHeader(stepName string, st engine.Status) string {
	return fmt.Sprintf("%s · %s", stepName, statusText(st))
}

func msgAssertPassMark() string { return "✓" }
func msgAssertFailMark() string { return "✗" }

func msgExpectedActual(expected, actual string) string {
	return fmt.Sprintf("期望 %s，实际 %s", expected, actual)
}

// ---------------------------------------------------------------------------
// Payload views
// ---------------------------------------------------------------------------

// The three ways one message can be read. 原始字节视图始终可看（规格 §5.5）：
// 解不开的报文恰恰是最需要看字节的那一种。
const (
	tabStructured = 0
	tabHex        = 1
	tabText       = 2
)

// defaultPayloadTab is the view a message opens on. A message the codec could
// not decode opens on 十六进制 rather than on an empty 结构 panel: making the
// user first stare at nothing and then find the tab themselves is the same
// failure as showing nothing at all.
func defaultPayloadTab(m *message.Message) int {
	if m != nil && m.Body == nil && len(m.Raw) > 0 {
		return tabHex
	}
	return tabStructured
}

// failedFieldColor is the highlight behind a field a failed assertion named.
// It is a tint rather than a solid fill: the field's own text has to stay
// readable, and the assertion list beside it carries the conclusion in words.
func failedFieldColor(t ui.Theme) ui.Color { return t.Danger.Alpha(0.28) }

// failedFields are the field names the failed assertions of a step named,
// e.g. "body.ttl" → "ttl". Assertions without a path (「不该收到消息」) name
// no field and so highlight nothing.
func failedFields(step engine.StepRun) []string {
	var out []string
	for _, r := range step.Assertions {
		if r.Passed || r.Assertion.Path == "" {
			continue
		}
		if f := lastPathSegment(r.Assertion.Path); f != "" {
			out = append(out, f)
		}
	}
	return out
}

func lastPathSegment(path string) string {
	parts := strings.Split(path, ".")
	return parts[len(parts)-1]
}

// jsonSpans renders body as indented JSON, one span per line, with the lines
// that carry a failed assertion's field highlighted.
//
// 高亮只落在失败的字段上。把每个被断言过的字段都标出来等于没有标：开发打开
// 这个面板要找的就是「哪个字段不对」，一屏红色会把那一行重新藏起来。
func jsonSpans(body any, failed []string, hl ui.Color) []ui.Span {
	bs, err := json.MarshalIndent(body, "", "  ")
	if err != nil {
		return []ui.Span{{Text: msgUndecodable()}}
	}
	lines := strings.Split(string(bs), "\n")
	spans := make([]ui.Span, 0, len(lines))
	for i, line := range lines {
		text := line
		if i < len(lines)-1 {
			text += "\n"
		}
		sp := ui.Span{Text: text}
		if lineNamesField(line, failed) {
			sp.Background = hl
			sp.Radius = 3
		}
		spans = append(spans, sp)
	}
	return spans
}

func lineNamesField(line string, fields []string) bool {
	for _, f := range fields {
		if strings.Contains(line, `"`+f+`":`) {
			return true
		}
	}
	return false
}

// hexView is the raw bytes, offset + hex + printable column.
func hexView(raw []byte) string {
	if len(raw) == 0 {
		return ""
	}
	return hex.Dump(raw)
}

// textView is the raw bytes read as text, with everything unprintable
// replaced by a dot. 它不是「解码」：解不开的字节在这里仍然看得见，只是看不懂。
func textView(raw []byte) string {
	var b strings.Builder
	b.Grow(len(raw))
	for i := 0; i < len(raw); {
		r, size := utf8.DecodeRune(raw[i:])
		switch {
		case r == utf8.RuneError && size == 1:
			b.WriteByte('.')
		case r == '\n' || r == '\t':
			b.WriteRune(r)
		case unicode.IsPrint(r):
			b.WriteRune(r)
		default:
			b.WriteByte('.')
		}
		i += size
	}
	return b.String()
}

// ---------------------------------------------------------------------------
// Cross-target divergence lookup
// ---------------------------------------------------------------------------

// matchDivergence picks the cross-target conclusion that applies to sel.
//
// 这是 core/report 里同名未导出函数的对应物。重复一份判定逻辑是债，不是选择：
// 面板要显示这一行，而 report 只把它编进 Markdown 字符串里，没有导出查询入口。
// 正确形态是 core/report 导出 Match(divs, sel) *Divergence，面板和 Markdown
// 共用它；那是 core 的改动，不在本任务范围内，已在报告里标出。
func matchDivergence(divs []report.Divergence, sel report.Selection) *report.Divergence {
	for i := range divs {
		d := &divs[i]
		if d.StepIndex != sel.StepIndex || d.ParamSetID != sel.ParamSetID {
			continue
		}
		// 连接层的差异是整个目标的事，不属于某条用例，所以它的 CaseID 是空的。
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

// paramSetName is the name the user gave a parameter set, falling back to its
// ID. 匿名参数集（工作区没有定义参数集）没有名字，也没有上下文可标。
func (a *app) paramSetName(id string) string {
	if id == "" {
		return ""
	}
	if a.ws != nil {
		for _, ps := range a.ws.ParamSets {
			if ps.ID == id {
				if ps.Name != "" {
					return ps.Name
				}
				return ps.ID
			}
		}
	}
	return id
}

// ---------------------------------------------------------------------------
// View
// ---------------------------------------------------------------------------

const (
	detailGap        float32 = 12
	detailTitleSize  float32 = 12
	detailBodySize   float32 = 11
	detailPanelRadiu float32 = 4
)

// detailView is the third step of the drill-down: 矩阵（哪几格挂了）→ 泳道
// （时间花在哪一步）→ 这里（这一步到底发生了什么）。
//
// stepIndex == -1 是连接段：那一格没有任何业务步骤，它的结论全在连接层，而
// 它恰恰是用户最需要点进来的一种格子。
func (a *app) detailView(c *ui.Context, k cellKey, stepIndex int) {
	run := a.findRun(k)
	if run == nil {
		ui.Text(c, msgDetailNoResult()).TextColor(c.Theme().TextMuted)
		return
	}
	a.syncDetailTabs(k, stepIndex, run)

	ui.Column(c).Gap(detailGap).Children(func() {
		a.detailHeader(c, k, stepIndex, run)

		if stepIndex < 0 || stepIndex >= len(run.Steps) {
			a.connectionDetail(c, run)
		} else {
			a.stepDetail(c, run.Steps[stepIndex])
		}

		a.divergenceLine(c, k, stepIndex)
	})
}

// findRun locates the CaseRun for one cell among the current run's results.
func (a *app) findRun(k cellKey) *engine.CaseRun {
	for i := range a.runs {
		r := &a.runs[i]
		if r.CaseID == k.CaseID && r.ParamSetID == k.ParamSetID && r.TargetID == k.TargetID {
			return r
		}
	}
	return nil
}

// syncDetailTabs resets the two payload tabs whenever the user drills into a
// different segment, so that each message opens on the view that can actually
// show it. Without this, one undecodable payload would leave every later
// message stuck on 十六进制.
func (a *app) syncDetailTabs(k cellKey, stepIndex int, run *engine.CaseRun) {
	want := selectedSegment{Cell: k, StepIndex: stepIndex}
	if a.detailTabsFor == want {
		return
	}
	a.detailTabsFor = want
	a.detailSentTab, a.detailRecvTab = tabStructured, tabStructured
	// 上一段的「已复制」不属于这一段：留着它等于声称用户复制过这一条。
	a.detailCopyNote = ""
	if stepIndex >= 0 && stepIndex < len(run.Steps) {
		step := run.Steps[stepIndex]
		a.detailSentTab = defaultPayloadTab(step.Sent)
		a.detailRecvTab = defaultPayloadTab(step.Received)
	}
}

// detailHeader is the one line above the three columns: which step this is,
// how it ended, and the button that turns it into something pasteable.
func (a *app) detailHeader(c *ui.Context, k cellKey, stepIndex int, run *engine.CaseRun) {
	name, st := msgConnectionStep(), run.Connection.Status
	if stepIndex >= 0 && stepIndex < len(run.Steps) {
		step := run.Steps[stepIndex]
		name, st = step.Name, step.Status
		if name == "" {
			name = fmt.Sprintf("步骤 %d", stepIndex+1)
		}
	}

	ui.Row(c).Gap(detailGap).Children(func() {
		ui.Text(c, msgDetailHeader(name, st)).SingleLine().FontSize(detailTitleSize).Bold()
		if ui.Button(c.Key("detail-copy"), msgCopyMarkdown()).Clicked() {
			a.copyFailureMarkdown(c, k, stepIndex)
		}
		if a.detailCopyNote != "" {
			ui.Text(c, a.detailCopyNote).SingleLine().
				FontSize(detailBodySize).TextColor(c.Theme().TextMuted)
		}
	})
}

// copyFailureMarkdown puts the core/report rendering of this failure on the
// clipboard — the same Markdown the CLI and the old frontend produce, 同一时刻
// 其他环境那一行包含在内。
//
// ParamSetID 必须是这一格的参数集：同一个 (目标, 用例) 在一份报告里每个参数集
// 出现一次，传空串会一条都匹配不上，而不是「宽松一点」。
func (a *app) copyFailureMarkdown(c *ui.Context, k cellKey, stepIndex int) {
	if a.api == nil {
		return
	}
	md, err := a.api.FailureReport(k.TargetID, k.CaseID, k.ParamSetID, stepIndex)
	if err != nil {
		// 失败时不写剪贴板：交出一句错误文案，比让用户把它粘进缺陷单更好。
		a.detailCopyNote = err.Error()
		return
	}
	c.Services().WriteClipboard(md)
	a.detailCopyNote = msgCopied()
}

// connectionDetail is what a connection segment has to say: the conclusion in
// one sentence, its technical detail, and the engine's note for a cell that
// was deliberately skipped.
func (a *app) connectionDetail(c *ui.Context, run *engine.CaseRun) {
	theme := *c.Theme()
	ui.Column(c).Gap(4).Children(func() {
		conn := run.Connection
		switch {
		case conn.Error != "":
			ui.Text(c, conn.Error).TextColor(theme.Danger)
		case run.Note != "":
			ui.Text(c, run.Note).TextColor(theme.TextMuted)
		default:
			ui.Text(c, statusText(conn.Status)).TextColor(theme.TextMuted)
		}
		if conn.Detail != "" {
			ui.Text(c, conn.Detail).FontSize(detailBodySize).TextColor(theme.TextMuted)
		}
	})
}

// stepDetail is the three columns: what went out, what came back, and what
// was checked against it.
func (a *app) stepDetail(c *ui.Context, step engine.StepRun) {
	failed := failedFields(step)
	ui.Row(c).Gap(detailGap).Children(func() {
		a.payloadColumn(c, "sent", msgDetailSent(), step.Sent, &a.detailSentTab, nil, msgDetailNoMessage())
		a.payloadColumn(c, "recv", msgDetailReceived(), step.Received, &a.detailRecvTab, failed, msgDetailNoResponse())
		assertionColumn(c, step)
	})
}

// payloadColumn is one message: its topic, the three ways to read it, and the
// body in whichever one is chosen. failed names the fields a failed assertion
// pointed at; only the received message has any.
func (a *app) payloadColumn(
	c *ui.Context,
	key, title string,
	m *message.Message,
	tab *int,
	failed []string,
	emptyText string,
) {
	theme := *c.Theme()
	ui.Column(c).Grow(1).Gap(4).Children(func() {
		ui.Text(c, title).SingleLine().FontSize(detailTitleSize).Bold()
		if m == nil {
			ui.Text(c, emptyText).FontSize(detailBodySize).TextColor(theme.TextMuted)
			return
		}
		ui.Text(c, msgDetailTopic()+"："+m.Topic).
			SingleLine().FontSize(detailBodySize).TextColor(theme.TextMuted)

		ui.Tabs(c.Key("detail-tabs-"+key), tab, msgTabStructured(), msgTabHex(), msgTabText())

		ui.Box(c).Background(theme.Surface).Radius(detailPanelRadiu).Children(func() {
			switch *tab {
			case tabHex:
				ui.Text(c, hexView(m.Raw)).FontSize(detailBodySize)
			case tabText:
				ui.Text(c, textView(m.Raw)).FontSize(detailBodySize)
			default:
				if m.Body == nil {
					ui.Text(c, msgUndecodable()).
						FontSize(detailBodySize).TextColor(theme.TextMuted)
					return
				}
				ui.RichText(c, jsonSpans(m.Body, failed, failedFieldColor(theme))...).
					FontSize(detailBodySize)
			}
		})
	})
}

// assertionColumn lists every check this step ran, failed ones first in color.
// 通过的检查也列出来：一条「全都查过了，只有这一条不对」的清单，比只写失败的
// 那一条更能让人相信这个结论。
func assertionColumn(c *ui.Context, step engine.StepRun) {
	theme := *c.Theme()
	ui.Column(c).Grow(1).Gap(4).Children(func() {
		ui.Text(c, msgDetailAssertions()).SingleLine().FontSize(detailTitleSize).Bold()
		if len(step.Assertions) == 0 {
			ui.Text(c, msgDetailNoAssertions()).FontSize(detailBodySize).TextColor(theme.TextMuted)
			if step.Error != "" {
				ui.Text(c, step.Error).FontSize(detailBodySize).TextColor(theme.Danger)
			}
			return
		}
		for _, r := range step.Assertions {
			mark, color := msgAssertPassMark(), theme.TextMuted
			if !r.Passed {
				mark, color = msgAssertFailMark(), theme.Danger
			}
			ui.Text(c, mark+" "+r.Message).FontSize(detailBodySize).TextColor(color)
			if !r.Passed && r.Expected != "" && r.Actual != "" {
				ui.Text(c, msgExpectedActual(r.Expected, r.Actual)).
					FontSize(detailBodySize).TextColor(theme.TextMuted)
			}
		}
		if step.Error != "" {
			ui.Text(c, step.Error).FontSize(detailBodySize).TextColor(theme.Danger)
		}
	})
}

// divergenceLine is the line this whole tool exists for: 同一时刻其他环境
// 是什么情况。别的工具只会告诉你欧洲挂了；这一行顺手告诉你同一时刻其他环境
// 是好的，把「可能是代码 bug」一句话缩小成「是那一套部署的配置问题」。
//
// 它只在真的存在差异时出现。所有环境一起失败不是差异——那是代码层面的问题，
// 硬写一句「其他环境正常」会把人引到错误的方向上。
func (a *app) divergenceLine(c *ui.Context, k cellKey, stepIndex int) {
	if a.api == nil {
		return
	}
	d := matchDivergence(a.api.divergences(), report.Selection{
		TargetID:   k.TargetID,
		CaseID:     k.CaseID,
		ParamSetID: k.ParamSetID,
		StepIndex:  stepIndex,
	})
	if d == nil {
		return
	}
	theme := *c.Theme()
	ui.Column(c).Gap(2).Children(func() {
		ui.Text(c, msgOtherEnvironments()+"："+d.Summary).FontSize(detailBodySize)
		if name := a.paramSetName(d.ParamSetID); name != "" {
			ui.Text(c, msgParamSetContext(name)).
				SingleLine().FontSize(detailBodySize).TextColor(theme.TextMuted)
		}
	})
}

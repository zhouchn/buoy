package report

import (
	"encoding/json"
	"fmt"
	"sort"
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

// Selection specifies which failure to render: one (target, case, step) triple.
// StepIndex == -1 denotes a connection-layer failure for that target and case.
type Selection struct {
	TargetID  string
	CaseID    string
	StepIndex int // -1 = connection-layer failure
}

// ---------------------------------------------------------------------------
// Markdown renders a single failure as a pasteable Markdown block.
// ---------------------------------------------------------------------------

// Markdown renders a single failure into a block of Markdown suitable for
// pasting into a bug ticket. sel identifies which failure; div provides the
// pre-computed cross-target divergence conclusions. Returns ("", false) when
// the selection does not match any case/step in the report.
func Markdown(rep engine.RunReport, div []Divergence, sel Selection) (string, bool) {
	cr := findCase(rep, sel.TargetID, sel.CaseID)
	if cr == nil {
		return "", false
	}

	if sel.StepIndex >= 0 && sel.StepIndex >= len(cr.Steps) {
		return "", false
	}

	var b strings.Builder

	// Line 1: environment / target identification + timestamp.
	envLabel := renderLabels(cr.TargetLabels, cr.TargetID)
	ts := rep.StartedAt.Format("2006-01-02 15:04:05")
	fmt.Fprintf(&b, "**%s**:%s · %s\n", msgEnv(), envLabel, ts)

	if sel.StepIndex == -1 {
		renderConnFailure(&b, cr)
	} else {
		renderStepFailure(&b, cr, sel.StepIndex)
	}

	// Cross-target divergence line (omitted when no divergence applies).
	if d := matchDivergence(div, cr, sel); d != nil {
		fmt.Fprintf(&b, "**%s**:%s\n", msgCrossTarget(), d.Summary)
	}

	return b.String(), true
}

// ---------------------------------------------------------------------------
// rendering helpers
// ---------------------------------------------------------------------------

func renderConnFailure(b *strings.Builder, cr *engine.CaseRun) {
	fmt.Fprintf(b, "**%s**:%s\n", msgCase(), cr.CaseID)
	fmt.Fprintf(b, "**%s**:%s\n", msgConnFailed(), cr.Connection.Error)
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

func renderLabels(labels map[string]string, targetID string) string {
	if len(labels) == 0 {
		return targetID
	}
	var parts []string
	if v, ok := labels["region"]; ok {
		parts = append(parts, v)
	}
	if v, ok := labels["env"]; ok {
		parts = append(parts, v)
	}
	// Include any other label values in sorted key order.
	if len(parts) == 0 {
		keys := make([]string, 0, len(labels))
		for k := range labels {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			parts = append(parts, labels[k])
		}
	}
	return strings.Join(parts, " · ")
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

func findCase(rep engine.RunReport, targetID, caseID string) *engine.CaseRun {
	for i := range rep.Cases {
		if rep.Cases[i].TargetID == targetID && rep.Cases[i].CaseID == caseID {
			return &rep.Cases[i]
		}
	}
	return nil
}

func matchDivergence(divs []Divergence, cr *engine.CaseRun, sel Selection) *Divergence {
	for i := range divs {
		d := &divs[i]
		if sel.StepIndex == -1 {
			// Connection-layer divergence: CaseID and StepName are empty.
			if d.CaseID != "" || d.StepName != "" {
				continue
			}
		} else {
			if d.CaseID != sel.CaseID {
				continue
			}
			step := cr.Steps[sel.StepIndex]
			if d.StepName != step.Name {
				continue
			}
		}
		for _, t := range d.FailedTargets {
			if t == sel.TargetID {
				return d
			}
		}
	}
	return nil
}

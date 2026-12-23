// Package report produces structured reports and cross-target divergence
// attribution from engine run results.
package report

import (
	"fmt"
	"sort"
	"strings"

	"github.com/morn/buoy/core/engine"
)

// Divergence describes a cross-target inconsistency at one
// (CaseID, Role or Client, StepIndex) point. StepIndex is ConnStep for
// connection-layer divergences.
//
// Role / Client 是结论成立的前提，不是装饰：差异只在同一角色（没设角色时是
// 同一客户端）内部成立。有角色时 Client 是空串，各环境实际用的客户端在
// Failed / Passed 里。
type Divergence struct {
	CaseID    string
	Role      string
	Client    string
	StepIndex int // ConnStep = connection-layer divergence
	StepName  string
	Failed    []Member
	Passed    []Member
	Summary   string // 面向人的一句话，可直接贴入缺陷单
}

// ---------------------------------------------------------------------------
// User-facing message templates (centralized for future i18n)
// ---------------------------------------------------------------------------

func msgStepDivergence(failedList, detail, passedList string, failedCount int) string {
	base := fmt.Sprintf("%s 失败（%s），同一时刻 %s 正常", failedList, detail, passedList)
	if failedCount == 1 {
		return base + " → 仅 " + failedList + " 不一致"
	}
	return base
}

func msgConnDivergence(failedList, passedList string, failedCount int) string {
	base := fmt.Sprintf("%s 连接失败，同一时刻 %s 连接正常", failedList, passedList)
	if failedCount == 1 {
		return base + " → 仅 " + failedList + " 不一致"
	}
	return base
}

func msgStatusFallback(s engine.Status) string {
	switch s {
	case engine.Fail:
		return "断言失败"
	case engine.Timeout:
		return "等待超时"
	case engine.Error:
		return "执行出错"
	default:
		return "状态异常"
	}
}

// groupKey identifies a unique attribution point.
// stepIndex 参与分组：两个同名步骤（或两个都没命名的步骤）必须是两个归因点，
// 否则会被折叠成一个，报出一条根本不存在的差异。
//
// group 同理，而且后果更重：差异的定义是「同一角色（或同一客户端）下，一些
// 环境通过而另一些失败」。少了这一维，同一个环境会在一组里同时以「通过」和
// 「失败」出现，报出一条根本不存在的跨环境差异。
type groupKey struct {
	group     groupID
	caseID    string
	stepIndex int
	stepName  string
}

// Attribute analyses a RunReport and returns divergences: points where
// some targets pass and others fail the same check. Blocked targets and
// Skipped steps are excluded. Uniform failures (all targets fail) are
// not divergences — they indicate a code-level issue, not an environment
// inconsistency.
func Attribute(rep engine.RunReport) []Divergence {
	groups := make(map[groupKey][]Member)
	var order []groupID
	seen := make(map[groupID]bool)

	for _, cr := range rep.Cases {
		// Blocked targets do not participate in attribution at all.
		if cr.Status == engine.Blocked {
			continue
		}
		g := groupOf(cr)
		if !seen[g] {
			seen[g] = true
			order = append(order, g)
		}
		for i, step := range cr.Steps {
			if m, ok := stepMember(cr, i); ok {
				k := groupKey{group: g, caseID: cr.CaseID, stepIndex: i, stepName: step.Name}
				groups[k] = append(groups[k], m)
			}
		}
	}

	var divs []Divergence

	// Connection layer: at most one divergence per group.
	for _, g := range order {
		failed, passed, v := judge(connMembers(rep.Cases, g))
		if v != Differs {
			continue
		}
		divs = append(divs, Divergence{
			Role:      g.role,
			Client:    g.client,
			StepIndex: ConnStep,
			Failed:    failed,
			Passed:    passed,
			Summary: msgConnDivergence(
				joinTargets(displays(failed)),
				joinTargets(displays(passed)),
				len(failed),
			),
		})
	}

	// Step layer.
	for key, ms := range groups {
		failed, passed, v := judge(ms)
		if v != Differs {
			continue
		}
		divs = append(divs, Divergence{
			CaseID:    key.caseID,
			Role:      key.group.role,
			Client:    key.group.client,
			StepIndex: key.stepIndex,
			StepName:  key.stepName,
			Failed:    failed,
			Passed:    passed,
			Summary: msgStepDivergence(
				joinTargets(displays(failed)),
				failed[0].Detail,
				joinTargets(displays(passed)),
				len(failed),
			),
		})
	}

	// Stable ordering: connection layer first, then by CaseID, Role, Client,
	// StepIndex, StepName.
	sort.Slice(divs, func(i, j int) bool {
		if divs[i].CaseID != divs[j].CaseID {
			return divs[i].CaseID < divs[j].CaseID
		}
		if divs[i].Role != divs[j].Role {
			return divs[i].Role < divs[j].Role
		}
		if divs[i].Client != divs[j].Client {
			return divs[i].Client < divs[j].Client
		}
		if divs[i].StepIndex != divs[j].StepIndex {
			return divs[i].StepIndex < divs[j].StepIndex
		}
		if divs[i].StepName != divs[j].StepName {
			return divs[i].StepName < divs[j].StepName
		}
		return strings.Join(ids(divs[i].Failed), ",") < strings.Join(ids(divs[j].Failed), ",")
	})

	return divs
}

// ids returns the stable machine keys (target IDs) for a set of members.
func ids(ms []Member) []string {
	out := make([]string, len(ms))
	for i, m := range ms {
		out[i] = m.EnvID
	}
	return out
}

// displays returns the human-facing names for a set of members.
func displays(ms []Member) []string {
	out := make([]string, len(ms))
	for i, m := range ms {
		out[i] = m.EnvName
	}
	return out
}

// firstFailedMessage returns the Message of the first failed assertion in a step.
func firstFailedMessage(step engine.StepRun) string {
	for _, a := range step.Assertions {
		if !a.Passed {
			return a.Message
		}
	}
	if step.Error != "" {
		return step.Error
	}
	return msgStatusFallback(step.Status)
}

// joinTargets formats target IDs for human-readable output.
func joinTargets(ids []string) string {
	return strings.Join(ids, " · ")
}

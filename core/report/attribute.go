// Package report produces structured reports and cross-target divergence
// attribution from engine run results.
package report

import (
	"fmt"
	"sort"
	"strings"

	"github.com/morn/buoy/core/engine"
)

// Divergence describes a cross-target inconsistency at one (CaseID, StepIndex) point.
// StepIndex is -1 for connection-layer divergences.
type Divergence struct {
	CaseID        string
	StepIndex     int // -1 = connection-layer divergence
	StepName      string
	FailedTargets []string
	PassedTargets []string
	Summary       string // 面向人的一句话，可直接贴入缺陷单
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
type groupKey struct {
	caseID    string
	stepIndex int
	stepName  string
}

// targetOutcome records one target's result for a groupKey.
type targetOutcome struct {
	targetID string
	labels   map[string]string
	passed   bool
	detail   string // first failed assertion message, or connection error
}

// TargetDisplay renders a target for human-facing conclusions: 区域/环境在前，
// 不透明的 ID 放在括号里作为稳定的机器键。
//
// 一个目标的身份只允许有这一种写法。这个产品的全部卖点就是并排扫视环境，
// 四处各写一套（有的用 " · "、有的省掉 ID、有的因为 map 按键排序把环境排到
// 区域前面）会让同一个目标在报告、归因和泳道上看起来像三个不同的东西。
// 前端的 TargetDisplay()（src/labels.ts）是这个函数的逐字对应物。
func TargetDisplay(id string, labels map[string]string) string {
	region, env := labels["region"], labels["env"]
	switch {
	case region != "" && env != "":
		return fmt.Sprintf("%s/%s（%s）", region, env, id)
	case region != "":
		return fmt.Sprintf("%s（%s）", region, id)
	case env != "":
		return fmt.Sprintf("%s（%s）", env, id)
	}
	if len(labels) == 0 {
		return id
	}
	keys := make([]string, 0, len(labels))
	for k := range labels {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, k+"="+labels[k])
	}
	return fmt.Sprintf("%s（%s）", strings.Join(parts, " "), id)
}

// Attribute analyses a RunReport and returns divergences: points where
// some targets pass and others fail the same check. Blocked targets and
// Skipped steps are excluded. Uniform failures (all targets fail) are
// not divergences — they indicate a code-level issue, not an environment
// inconsistency.
func Attribute(rep engine.RunReport) []Divergence {
	// Collect outcomes grouped by (caseID, stepIndex, stepName).
	groups := make(map[groupKey][]targetOutcome)

	// 连接层按目标聚合，而不是按 (目标, 用例)：一个连不上的目标跑 N 条用例
	// 会产出 N 条一模一样的结论，对读的人毫无增量。
	connByTarget := make(map[string]*targetOutcome)
	var connOrder []string

	for _, cr := range rep.Cases {
		// Blocked targets do not participate in attribution at all.
		if cr.Status == engine.Blocked {
			continue
		}

		// Connection-layer attribution: one outcome per target.
		o, seen := connByTarget[cr.TargetID]
		if !seen {
			o = &targetOutcome{targetID: cr.TargetID, labels: cr.TargetLabels, passed: true}
			connByTarget[cr.TargetID] = o
			connOrder = append(connOrder, cr.TargetID)
		}
		if cr.Connection.Status != engine.Pass {
			o.passed = false
			if o.detail == "" {
				o.detail = cr.Connection.Error
			}
		}

		// Step-level attribution.
		for i, step := range cr.Steps {
			// Skipped steps do not participate in that step's attribution.
			if step.Status == engine.Skipped {
				continue
			}

			sk := groupKey{caseID: cr.CaseID, stepIndex: i, stepName: step.Name}
			passed := step.Status == engine.Pass
			var detail string
			if !passed {
				detail = firstFailedMessage(step)
			}
			groups[sk] = append(groups[sk], targetOutcome{
				targetID: cr.TargetID,
				labels:   cr.TargetLabels,
				passed:   passed,
				detail:   detail,
			})
		}
	}

	var divs []Divergence

	// Connection layer: at most one divergence for the whole run.
	var connOutcomes []targetOutcome
	for _, id := range connOrder {
		connOutcomes = append(connOutcomes, *connByTarget[id])
	}
	if failed, passed, _, ok := split(connOutcomes); ok {
		divs = append(divs, Divergence{
			StepIndex:     -1,
			FailedTargets: ids(failed),
			PassedTargets: ids(passed),
			Summary: msgConnDivergence(
				joinTargets(displays(failed)),
				joinTargets(displays(passed)),
				len(failed),
			),
		})
	}

	// Step layer.
	for key, outcomes := range groups {
		failed, passed, firstDetail, ok := split(outcomes)
		if !ok {
			continue
		}
		divs = append(divs, Divergence{
			CaseID:        key.caseID,
			StepIndex:     key.stepIndex,
			StepName:      key.stepName,
			FailedTargets: ids(failed),
			PassedTargets: ids(passed),
			Summary: msgStepDivergence(
				joinTargets(displays(failed)),
				firstDetail,
				joinTargets(displays(passed)),
				len(failed),
			),
		})
	}

	// Stable ordering: connection layer first, then by CaseID, StepIndex, StepName.
	sort.Slice(divs, func(i, j int) bool {
		if divs[i].CaseID != divs[j].CaseID {
			return divs[i].CaseID < divs[j].CaseID
		}
		if divs[i].StepIndex != divs[j].StepIndex {
			return divs[i].StepIndex < divs[j].StepIndex
		}
		if divs[i].StepName != divs[j].StepName {
			return divs[i].StepName < divs[j].StepName
		}
		return strings.Join(divs[i].FailedTargets, ",") < strings.Join(divs[j].FailedTargets, ",")
	})

	return divs
}

// split separates outcomes into failed and passed, sorted by target ID.
// ok is false when the results are uniform (all pass or all fail) — a uniform
// failure is a code-level issue, not an environment inconsistency.
func split(outcomes []targetOutcome) (failed, passed []targetOutcome, firstDetail string, ok bool) {
	for _, o := range outcomes {
		if o.passed {
			passed = append(passed, o)
		} else {
			failed = append(failed, o)
		}
	}
	if len(failed) == 0 || len(passed) == 0 {
		return nil, nil, "", false
	}
	sort.Slice(failed, func(i, j int) bool { return failed[i].targetID < failed[j].targetID })
	sort.Slice(passed, func(i, j int) bool { return passed[i].targetID < passed[j].targetID })
	for _, o := range failed {
		if o.detail != "" {
			firstDetail = o.detail
			break
		}
	}
	return failed, passed, firstDetail, true
}

// ids returns the stable machine keys (target IDs) for a set of outcomes.
func ids(outcomes []targetOutcome) []string {
	out := make([]string, len(outcomes))
	for i, o := range outcomes {
		out[i] = o.targetID
	}
	return out
}

// displays returns the human-facing names (区域/环境) for a set of outcomes.
func displays(outcomes []targetOutcome) []string {
	out := make([]string, len(outcomes))
	for i, o := range outcomes {
		out[i] = TargetDisplay(o.targetID, o.labels)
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

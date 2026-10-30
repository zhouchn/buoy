// Package report produces structured reports and cross-target divergence
// attribution from engine run results.
package report

import (
	"fmt"
	"sort"
	"strings"

	"github.com/morn/buoy/core/engine"
)

// Divergence describes a cross-target inconsistency at one (CaseID, StepName) point.
// StepName is empty for connection-layer divergences.
type Divergence struct {
	CaseID        string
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
type groupKey struct {
	caseID   string
	stepName string // empty for connection layer
}

// targetOutcome records one target's result for a groupKey.
type targetOutcome struct {
	targetID string
	passed   bool
	detail   string // first failed assertion message, or connection error
}

// Attribute analyses a RunReport and returns divergences: points where
// some targets pass and others fail the same check. Blocked targets and
// Skipped steps are excluded. Uniform failures (all targets fail) are
// not divergences — they indicate a code-level issue, not an environment
// inconsistency.
func Attribute(rep engine.RunReport) []Divergence {
	// Collect outcomes grouped by (caseID, stepName).
	groups := make(map[groupKey][]targetOutcome)

	for _, cr := range rep.Cases {
		// Blocked targets do not participate in attribution at all.
		if cr.Status == engine.Blocked {
			continue
		}

		// Connection-layer attribution: group by (caseID, "").
		connKey := groupKey{caseID: cr.CaseID}
		if cr.Connection.Status != engine.Pass {
			groups[connKey] = append(groups[connKey], targetOutcome{
				targetID: cr.TargetID,
				passed:   false,
				detail:   cr.Connection.Error,
			})
		} else {
			groups[connKey] = append(groups[connKey], targetOutcome{
				targetID: cr.TargetID,
				passed:   true,
			})
		}

		// Step-level attribution.
		for _, step := range cr.Steps {
			// Skipped steps do not participate in that step's attribution.
			if step.Status == engine.Skipped {
				continue
			}

			sk := groupKey{caseID: cr.CaseID, stepName: step.Name}
			passed := step.Status == engine.Pass
			var detail string
			if !passed {
				detail = firstFailedMessage(step)
			}
			groups[sk] = append(groups[sk], targetOutcome{
				targetID: cr.TargetID,
				passed:   passed,
				detail:   detail,
			})
		}
	}

	// Build divergences: only when both passed and failed targets exist.
	var divs []Divergence
	for key, outcomes := range groups {
		var failed, passed []string
		var firstDetail string
		for _, o := range outcomes {
			if o.passed {
				passed = append(passed, o.targetID)
			} else {
				failed = append(failed, o.targetID)
				if firstDetail == "" {
					firstDetail = o.detail
				}
			}
		}

		// Uniform results (all pass or all fail) → no divergence.
		if len(failed) == 0 || len(passed) == 0 {
			continue
		}

		sort.Strings(failed)
		sort.Strings(passed)

		var summary string
		if key.stepName == "" {
			summary = msgConnDivergence(
				joinTargets(failed),
				joinTargets(passed),
				len(failed),
			)
		} else {
			summary = msgStepDivergence(
				joinTargets(failed),
				firstDetail,
				joinTargets(passed),
				len(failed),
			)
		}

		divs = append(divs, Divergence{
			CaseID:        key.caseID,
			StepName:      key.stepName,
			FailedTargets: failed,
			PassedTargets: passed,
			Summary:       summary,
		})
	}

	// Stable ordering: by CaseID then StepName.
	sort.Slice(divs, func(i, j int) bool {
		if divs[i].CaseID != divs[j].CaseID {
			return divs[i].CaseID < divs[j].CaseID
		}
		return divs[i].StepName < divs[j].StepName
	})

	return divs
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

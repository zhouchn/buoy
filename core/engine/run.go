package engine

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/mqttx"
	"github.com/morn/buoy/core/suite"
)

// ---------------------------------------------------------------------------
// User-facing message templates (centralized; see also runner.go)
// ---------------------------------------------------------------------------

func msgTargetNotFound(id string) string {
	return fmt.Sprintf("目标 %s 未在配置中找到", id)
}

func msgTargetBlocked(targetID, caseID string) string {
	return fmt.Sprintf("目标 %s 受保护，用例 %s 被跳过（如需执行请使用 --unlock）", targetID, caseID)
}

func msgCheckDial(targetID string, err error) string {
	return fmt.Sprintf("目标 %s 健康检查连接失败: %v", targetID, err)
}

func msgCheckCredResolve(targetID, alias string, err error) string {
	return fmt.Sprintf("目标 %s 健康检查解析凭证 %q 失败: %v", targetID, alias, err)
}

// ---------------------------------------------------------------------------
// Public types
// ---------------------------------------------------------------------------

// RunOptions controls which targets and cases to execute.
type RunOptions struct {
	TargetIDs []string          // 空 = 全部目标
	Tags      []string          // 空 = 全部用例
	Inputs    map[string]string // 用户输入参数
	Unlock    bool              // 显式解锁受保护目标
}

// Summary aggregates outcome counts for a run.
type Summary struct {
	Total    int
	Passed   int
	Failed   int
	TimedOut int
	Errored  int
	Blocked  int
}

// RunReport is the complete result of running a suite across targets.
type RunReport struct {
	StartedAt time.Time
	Elapsed   time.Duration
	Cases     []CaseRun
	Summary   Summary
}

// ---------------------------------------------------------------------------
// Run: multi-target concurrent execution
// ---------------------------------------------------------------------------

// Run executes the filtered cases against selected targets concurrently
// (one goroutine per target, cases serial within each target).
func (r *Runner) Run(ctx context.Context, s *suite.Suite, o RunOptions) RunReport {
	start := time.Now()

	targets := r.resolveTargets(o.TargetIDs)
	cases := s.FilterByTags(o.Tags)

	// Pre-allocate per-target result slices; merge after all complete.
	type targetResult struct {
		runs []CaseRun
	}
	results := make([]targetResult, len(targets))

	var wg sync.WaitGroup
	for i, tgt := range targets {
		wg.Add(1)
		go func(idx int, t config.Target) {
			defer wg.Done()
			var runs []CaseRun
			for _, c := range cases {
				// Protection lock: short-circuit before dial.
				if t.Protected && !o.Unlock {
					runs = append(runs, blockedRun(t.ID, c.ID))
					continue
				}
				cr := r.RunCase(ctx, t, c, o.Inputs)
				runs = append(runs, cr)
			}
			results[idx] = targetResult{runs: runs}
		}(i, tgt)
	}
	wg.Wait()

	// Merge results.
	var allRuns []CaseRun
	for _, tr := range results {
		allRuns = append(allRuns, tr.runs...)
	}

	report := RunReport{
		StartedAt: start,
		Elapsed:   time.Since(start),
		Cases:     allRuns,
		Summary:   summarize(allRuns),
	}
	return report
}

// blockedRun produces a CaseRun for a protected target that was not unlocked.
// No network I/O occurs — this is the pre-dial short-circuit.
func blockedRun(targetID, caseID string) CaseRun {
	return CaseRun{
		TargetID: targetID,
		CaseID:   caseID,
		Connection: ConnResult{
			TargetID: targetID,
			Status:   Blocked,
			Error:    msgTargetBlocked(targetID, caseID),
		},
		Status: Blocked,
	}
}

// summarize computes aggregate counts from a slice of CaseRun.
func summarize(runs []CaseRun) Summary {
	var s Summary
	s.Total = len(runs)
	for _, cr := range runs {
		switch cr.Status {
		case Pass:
			s.Passed++
		case Fail:
			s.Failed++
		case Timeout:
			s.TimedOut++
		case Error:
			s.Errored++
		case Blocked:
			s.Blocked++
		}
	}
	return s
}

// resolveTargets returns the subset of configured targets matching the given
// IDs. Empty IDs means all targets.
func (r *Runner) resolveTargets(ids []string) []config.Target {
	if len(ids) == 0 {
		return r.Cfg.Targets
	}
	var targets []config.Target
	for _, id := range ids {
		if t, ok := r.Cfg.Target(id); ok {
			targets = append(targets, t)
		}
		// Silently skip unknown IDs — they produce no CaseRun.
		// The caller can detect this via Summary.Total being less than expected.
	}
	return targets
}

// ---------------------------------------------------------------------------
// Check: health probe (connect only, no publish)
// ---------------------------------------------------------------------------

// Check probes connectivity to the selected targets (or all if targetIDs is
// empty). It connects and immediately disconnects — no messages are published,
// even for protected targets.
func (r *Runner) Check(ctx context.Context, targetIDs []string) []ConnResult {
	targets := r.resolveTargets(targetIDs)

	results := make([]ConnResult, len(targets))
	var wg sync.WaitGroup

	for i, tgt := range targets {
		wg.Add(1)
		go func(idx int, t config.Target) {
			defer wg.Done()
			results[idx] = r.probeTarget(ctx, t)
		}(i, tgt)
	}
	wg.Wait()

	return results
}

// probeTarget dials the target's broker and immediately closes the connection.
func (r *Runner) probeTarget(ctx context.Context, t config.Target) ConnResult {
	start := time.Now()

	var username, password string
	if t.Broker.CredentialRef != "" {
		cred, err := r.Creds.Resolve(t.Broker.CredentialRef)
		if err != nil {
			return ConnResult{
				TargetID: t.ID,
				Status:   Error,
				Elapsed:  time.Since(start),
				Error:    msgCheckCredResolve(t.ID, t.Broker.CredentialRef, err),
			}
		}
		username = cred.Username
		password = cred.Password
	}

	client, err := mqttx.Dial(ctx, mqttx.Options{
		Host:     t.Broker.Host,
		Port:     t.Broker.Port,
		TLS:      t.Broker.TLS,
		Protocol: t.Broker.Protocol,
		ClientID: mqttx.NewClientID(r.Cfg.ClientIDPrefix),
		Username: username,
		Password: password,
	})
	if err != nil {
		return ConnResult{
			TargetID: t.ID,
			Status:   Error,
			Elapsed:  time.Since(start),
			Error:    msgCheckDial(t.ID, err),
		}
	}
	client.Close()

	return ConnResult{
		TargetID:  t.ID,
		Connected: true,
		Status:    Pass,
		Elapsed:   time.Since(start),
	}
}

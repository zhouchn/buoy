package engine

import (
	"context"
	"sync"
	"time"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/mqttx"
	"github.com/morn/buoy/core/suite"
)

// ---------------------------------------------------------------------------
// Public types
// ---------------------------------------------------------------------------

// RunOptions controls which targets and cases to execute.
type RunOptions struct {
	TargetIDs []string          // 空 = 全部目标
	Tags      []string          // 空 = 全部用例
	Inputs    map[string]string // 用户输入参数
	Unlock    bool              // 显式解锁受保护目标

	// OnEvent receives execution events while the run is in progress.
	// nil 表示不发射。回调由引擎串行调用（见 emitter），消费方无需加锁。
	OnEvent func(Event)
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

	targets, missing := r.resolveTargets(o.TargetIDs)
	cases := s.FilterByTags(o.Tags)

	// Produce error entries for unknown target IDs (user-facing: typo feedback).
	var missingRuns []CaseRun
	for _, id := range missing {
		missingRuns = append(missingRuns, CaseRun{
			TargetID: id,
			Connection: ConnResult{
				TargetID: id,
				Status:   Error,
				Error:    msgTargetNotFound(id),
			},
			Status: Error,
		})
	}

	// Pre-allocate per-target result slices; merge after all complete.
	type targetResult struct {
		runs []CaseRun
	}
	results := make([]targetResult, len(targets))

	em := &emitter{fn: o.OnEvent}

	var wg sync.WaitGroup
	for i, tgt := range targets {
		wg.Add(1)
		go func(idx int, t config.Target) {
			// wg.Done 注册在最外层，无论后面的收尾逻辑出什么事都会执行。
			defer wg.Done()

			// runs 提到 goroutine 体外：panic 时必须在「已经跑完的用例」后面
			// 追加那条合成的错误记录，而不是把它们整个替换掉——否则界面已经
			// 收到 case-1 的 CaseFinished，最终报告里却根本没有 case-1，
			// 这正是本任务要消灭的「实时视图与报告不一致」。
			var runs []CaseRun
			// 正在跑的那个用例的 ID。panic 合成的 CaseRun 必须带上它：
			// 消费方按 (TargetID, CaseID) 定位格子，空 CaseID 会长出一条
			// 用例 id 为空的泳道，而 FailureReport(t, "", n) 永远解析不到它。
			var currentCaseID string
			defer func() {
				if rv := recover(); rv != nil {
					panicked := CaseRun{
						TargetID:     t.ID,
						CaseID:       currentCaseID,
						TargetLabels: t.Labels,
						Connection: ConnResult{
							TargetID: t.ID,
							Status:   Error,
							Error:    msgTargetPanic(t.ID, rv),
						},
						Status: Error,
					}
					runs = append(runs, panicked)
					em.emit(Event{
						Kind: CaseFinished, TargetID: t.ID,
						CaseID: currentCaseID, Case: &panicked,
					})
				}
				results[idx] = targetResult{runs: runs}
				// 即使发生 panic 也要收尾：否则界面上这条泳道永远停在「运行中」。
				em.emit(Event{Kind: TargetFinished, TargetID: t.ID})
			}()

			em.emit(Event{Kind: TargetStarted, TargetID: t.ID})
			for _, c := range cases {
				currentCaseID = c.ID
				// Protection lock: short-circuit before dial.
				// 没有拨号，所以不发 Connected；但 CaseFinished 必须照发，
				// 否则 GUI 的这一格永远等不到结果。
				var cr CaseRun
				if t.Protected && !o.Unlock {
					cr = blockedRun(t, c.ID)
				} else {
					cr = r.runCase(ctx, t, c, o.Inputs, em)
				}
				runs = append(runs, cr)
				em.emit(Event{
					Kind: CaseFinished, TargetID: t.ID, CaseID: c.ID, Case: &cr,
				})
			}
		}(i, tgt)
	}
	wg.Wait()

	// Merge results.
	var allRuns []CaseRun
	allRuns = append(allRuns, missingRuns...)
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
// The explanation goes into Note (not ConnResult.Error) because this is a
// safe, expected outcome, not an error.
func blockedRun(t config.Target, caseID string) CaseRun {
	targetID := t.ID
	return CaseRun{
		TargetID:     targetID,
		TargetLabels: t.Labels,
		CaseID:       caseID,
		Connection: ConnResult{
			TargetID: targetID,
			Status:   Blocked,
		},
		Status: Blocked,
		Note:   msgTargetBlocked(targetID, caseID),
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
		default:
			// Skipped or any future status: count toward Total but not
			// into a named bucket. This keeps Total == sum of all buckets
			// as an enforced invariant rather than a coincidence.
		}
	}
	return s
}

// resolveTargets returns the subset of configured targets matching the given
// IDs, plus the list of IDs that were not found. Empty IDs means all targets.
func (r *Runner) resolveTargets(ids []string) (targets []config.Target, missing []string) {
	if len(ids) == 0 {
		return r.Cfg.Targets, nil
	}
	for _, id := range ids {
		if t, ok := r.Cfg.Target(id); ok {
			targets = append(targets, t)
		} else {
			missing = append(missing, id)
		}
	}
	return targets, missing
}

// ---------------------------------------------------------------------------
// Check: health probe (connect only, no publish)
// ---------------------------------------------------------------------------

// Check probes connectivity to the selected targets (or all if targetIDs is
// empty). It connects and immediately disconnects — no messages are published,
// even for protected targets.
func (r *Runner) Check(ctx context.Context, targetIDs []string) []ConnResult {
	targets, missing := r.resolveTargets(targetIDs)

	// Produce error entries for unknown target IDs.
	var missingResults []ConnResult
	for _, id := range missing {
		missingResults = append(missingResults, ConnResult{
			TargetID: id,
			Status:   Error,
			Error:    msgTargetNotFound(id),
		})
	}

	results := make([]ConnResult, len(targets))
	var wg sync.WaitGroup

	for i, tgt := range targets {
		wg.Add(1)
		go func(idx int, t config.Target) {
			defer func() {
				if rv := recover(); rv != nil {
					results[idx] = ConnResult{
						TargetID: t.ID,
						Status:   Error,
						Error:    msgTargetPanic(t.ID, rv),
					}
				}
				wg.Done()
			}()
			results[idx] = r.probeTarget(ctx, t)
		}(i, tgt)
	}
	wg.Wait()

	return append(missingResults, results...)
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
		Host:           t.Broker.Host,
		Port:           t.Broker.Port,
		TLS:            t.Broker.TLS,
		Protocol:       t.Broker.Protocol,
		ClientID:       mqttx.NewClientID(r.Cfg.ClientIDPrefix),
		Username:       username,
		Password:       password,
		ConnectTimeout: r.Cfg.ConnectTimeout(),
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

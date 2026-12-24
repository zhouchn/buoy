package engine

import (
	"context"
	"slices"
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
	EnvIDs []string // 空 = 全部环境
	Tags   []string // 空 = 全部用例
	// Unlock 是本轮显式解锁的受保护环境 ID。解锁是按环境的：只解锁了 eu-prod，
	// us-prod 照样挡住。nil 表示一个也没解锁。
	Unlock []string

	// OnEvent receives execution events while the run is in progress.
	// nil 表示不发射。回调由引擎串行调用（见 emitter），消费方无需加锁。
	OnEvent func(Event)
}

// Summary aggregates outcome counts for a run.
type Summary struct {
	Total    int `json:"total"`
	Passed   int `json:"passed"`
	Failed   int `json:"failed"`
	TimedOut int `json:"timed_out"`
	Errored  int `json:"errored"`
	Blocked  int `json:"blocked"`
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

// cellClients are the clients t is run as, each in turn: its clients, or
// one anonymous run ("") when it lists none.
func cellClients(t config.Environment) []string {
	if len(t.Clients) == 0 {
		return []string{""}
	}
	return t.Clients
}

// clientLabels is client id's name and role for results; "" for the
// anonymous run.
func (r *Runner) clientLabels(id string) (name, role string) {
	if c, ok := r.Cfg.Client(id); ok {
		return c.DisplayName(), c.Role
	}
	return id, ""
}

// Run executes the filtered cases against selected targets concurrently
// (one goroutine per target, cases serial within each target).
func (r *Runner) Run(ctx context.Context, s *suite.Suite, o RunOptions) RunReport {
	start := time.Now()

	targets, missing := r.resolveTargets(o.EnvIDs)
	cases := s.FilterByTags(o.Tags)

	// Produce error entries for unknown target IDs (user-facing: typo feedback).
	var missingRuns []CaseRun
	for _, id := range missing {
		missingRuns = append(missingRuns, CaseRun{
			EnvID: id,
			Connection: ConnResult{
				EnvID:  id,
				Status: Error,
				Error:  msgEnvNotFound(id),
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
		go func(idx int, t config.Environment) {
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
			// 同理，panic 时正在跑的那个客户端也要带上：格子的键是
			// (EnvID, CaseID, Client)，少一维就会错位到别的客户端上。
			var currentClient string
			defer func() {
				if rv := recover(); rv != nil {
					panicked := CaseRun{
						EnvID:     t.ID,
						CaseID:    currentCaseID,
						Client:    currentClient,
						EnvLabels: r.labels(t),
						EnvName:   t.DisplayName(),
						Connection: ConnResult{
							EnvID:  t.ID,
							Status: Error,
							Error:  msgEnvPanic(t.DisplayName(), rv),
						},
						Status: Error,
					}
					panicked.ClientName, panicked.ClientRole = r.clientLabels(currentClient)
					runs = append(runs, panicked)
					em.emit(Event{
						Kind: CaseFinished, EnvID: t.ID,
						CaseID: currentCaseID, Client: currentClient,
						Case: &panicked,
					})
				}
				results[idx] = targetResult{runs: runs}
				// 即使发生 panic 也要收尾：否则界面上这条泳道永远停在「运行中」。
				em.emit(Event{Kind: TargetFinished, EnvID: t.ID})
			}()

			em.emit(Event{Kind: TargetStarted, EnvID: t.ID})
			for _, c := range cases {
				currentCaseID = c.ID
				// 环境内依旧串行：用例 × 客户端两层都在这一个 goroutine 里跑完。
				for _, clientID := range cellClients(t) {
					currentClient = clientID
					// Protection lock: short-circuit before dial.
					// 没有拨号，所以不发 Connected；但 CaseFinished 必须照发，
					// 否则 GUI 的这一格永远等不到结果。
					var cr CaseRun
					if r.Cfg.Protected(t) && !slices.Contains(o.Unlock, t.ID) {
						cr = blockedRun(t, c.ID, msgEnvBlocked(t.DisplayName(), c.ID))
						cr.EnvLabels = r.labels(t)
					} else {
						cr = r.runCase(ctx, t, c, clientID, em)
					}
					cr.Client = clientID
					cr.ClientName, cr.ClientRole = r.clientLabels(clientID)
					runs = append(runs, cr)
					em.emit(Event{
						Kind: CaseFinished, EnvID: t.ID, CaseID: c.ID,
						Client: clientID, Case: &cr,
					})
				}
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
		Summary:   Summarize(allRuns),
	}
	return report
}

// blockedRun produces a CaseRun for a cell that was deliberately not executed.
// No network I/O occurs — this is the pre-dial short-circuit.
//
// 两种阻塞共用它：受保护环境未解锁，以及这一格缺必填参数。两者都不是故障，
// 只是「这一格没跑」，所以原因走 Note 而不是 ConnResult.Error；调用方传入
// note 说明是哪一种。
func blockedRun(t config.Environment, caseID, note string) CaseRun {
	targetID := t.ID
	return CaseRun{
		EnvID:   targetID,
		EnvName: t.DisplayName(),
		CaseID:  caseID,
		Connection: ConnResult{
			EnvID:  targetID,
			Status: Blocked,
		},
		Status: Blocked,
		Note:   note,
	}
}

// Summarize computes aggregate counts from a slice of CaseRun.
//
// 它是导出的，因为实时视图也要数：桌面端在每格出结论后刷新摘要栏，用的必须
// 是这一个函数。另写一份迟早会在下面那个 default 分支上分叉——而「未知状态
// 不得当成通过」正是结果矩阵的红线。
func Summarize(runs []CaseRun) Summary {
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
func (r *Runner) resolveTargets(ids []string) (targets []config.Environment, missing []string) {
	if len(ids) == 0 {
		return r.Cfg.Environments, nil
	}
	for _, id := range ids {
		if t, ok := r.Cfg.Environment(id); ok {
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
			EnvID:  id,
			Status: Error,
			Error:  msgEnvNotFound(id),
		})
	}

	results := make([]ConnResult, len(targets))
	var wg sync.WaitGroup

	for i, tgt := range targets {
		wg.Add(1)
		go func(idx int, t config.Environment) {
			defer func() {
				if rv := recover(); rv != nil {
					results[idx] = ConnResult{
						EnvID:  t.ID,
						Status: Error,
						Error:  msgEnvPanic(t.DisplayName(), rv),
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
func (r *Runner) probeTarget(ctx context.Context, t config.Environment) ConnResult {
	start := time.Now()

	// 巡检用环境的第一个客户端；没有就匿名。遗嘱不带：探一下就断，不该替
	// 设备发一条掉线消息。
	var cl *config.Client
	if ids := cellClients(t); ids[0] != "" {
		if c, ok := r.Cfg.Client(ids[0]); ok {
			c.Will = nil
			cl = &c
		}
	}
	p := Compose(r.Cfg.EnvEndpoint(t), cl)
	password := ""
	if p.Username != "" {
		pw, err := r.password(*cl)
		if err != nil {
			note := passwordFault(cl.DisplayName(), err)
			if note == "" {
				note = msgCheckPassword(t.DisplayName(), err)
			}
			return ConnResult{EnvID: t.ID, Status: Error, Elapsed: time.Since(start), Error: note}
		}
		password = pw
	}

	o := mqttx.Options{ConnectParams: p, Password: password, ConnectTimeout: r.Cfg.ConnectTimeout()}
	client, err := mqttx.Dial(ctx, checkOptions(o, r.Cfg.ClientIDPrefix))
	if err != nil {
		// 健康检查同样要说清「拨过号但没连上」：Check 没有事件流，这个字段
		// 是它唯一能把这件事说出口的地方。
		return ConnResult{
			EnvID:   t.ID,
			Dialed:  true,
			Status:  Error,
			Elapsed: time.Since(start),
			Error:   msgCheckDial(t.DisplayName(), err),
		}
	}
	client.Close()

	return ConnResult{
		EnvID:     t.ID,
		Dialed:    true,
		Connected: true,
		Status:    Pass,
		Elapsed:   time.Since(start),
	}
}

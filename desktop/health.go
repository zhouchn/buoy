package main

import (
	"context"
	"reflect"
	"time"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/engine"
)

// ---------------------------------------------------------------------------
// User-facing message templates (centralized for future i18n)
// ---------------------------------------------------------------------------

func msgChecking() string    { return "检查中…" }
func msgHealthCheck() string { return "巡检" }

// ---------------------------------------------------------------------------
// 巡检：矩阵的列头和「连接层」一行画的是它（主界面改版 spec §5.2、§5.7）。
//
// 只连不发（engine.Runner.Check），受保护的环境也巡检。它在自己的 goroutine
// 里跑，结果经 healthCh 回到界面线程，由 drainHealth 折进 a.health——和运行
// 结果走 drainRun 是同一个办法：界面线程从不等网络。
// ---------------------------------------------------------------------------

// healthMaxAge is how old a check may be before opening the matrix checks
// again.
const healthMaxAge = 5 * time.Minute

// envHealth is what the last check said about one environment.
type envHealth struct {
	Result engine.ConnResult
	// At is when the result came back; zero while there is none yet.
	At time.Time
	// Checking is set from asking until the answer is drained.
	Checking bool
}

// healthBatch is one check's answers, with the generation each environment
// was asked at: an answer whose generation is no longer current is about a
// config that has since changed, and is dropped.
type healthBatch struct {
	results []engine.ConnResult
	gens    map[string]int
}

// startHealthCheck checks the environments ids in the background. One
// already being checked is not asked again.
func (a *app) startHealthCheck(ids []string, now time.Time) {
	if a.lib == nil || a.lib.Cfg == nil {
		return
	}
	if a.health == nil {
		a.health = map[string]envHealth{}
	}
	if a.healthCh == nil {
		a.healthCh = make(chan healthBatch, 8)
	}
	if a.healthGen == nil {
		a.healthGen = map[string]int{}
	}
	if a.healthCtx == nil {
		a.healthCtx, a.healthCancel = context.WithCancel(context.Background())
	}
	var ask []string
	gens := map[string]int{}
	for _, id := range ids {
		h := a.health[id]
		if h.Checking {
			continue
		}
		h.Checking = true
		a.health[id] = h
		ask = append(ask, id)
		gens[id] = a.healthGen[id]
	}
	if len(ask) == 0 {
		return
	}
	r := &engine.Runner{Cfg: a.lib.Cfg, Passwords: a.lib.Passwords}
	// 拷出来再进 goroutine：那边读 a.services 会和下一帧抢。
	svc, ch, ctx := a.services, a.healthCh, a.healthCtx
	go func() {
		b := healthBatch{results: r.Check(ctx, ask), gens: gens}
		// 停掉了（重新载入）就不交：那个通道已经没人读，缓冲满了会永远堵在这。
		select {
		case ch <- b:
		case <-ctx.Done():
			return
		}
		svc.Invalidate() // 零值 Services 什么都不做（测试里没有窗口）
	}()
}

// drainHealth folds the checks that came back into a.health, on the UI
// thread. A result for an environment that is gone by now is dropped.
func (a *app) drainHealth() {
	if a.healthCh == nil {
		return
	}
	for {
		select {
		case b := <-a.healthCh:
			now := time.Now()
			for _, r := range b.results {
				if a.lib == nil || a.lib.Cfg == nil {
					return
				}
				if g, asked := b.gens[r.EnvID]; asked && g != a.healthGen[r.EnvID] {
					continue // 问的时候是旧配置：forgetHealth 已经清过它
				}
				if _, ok := a.lib.Cfg.Environment(r.EnvID); !ok {
					delete(a.health, r.EnvID)
					continue
				}
				a.health[r.EnvID] = envHealth{Result: r, At: now}
			}
		default:
			return
		}
	}
}

// stopHealthChecks stops every check in flight; their answers are not
// handed in.
func (a *app) stopHealthChecks() {
	if a.healthCancel != nil {
		a.healthCancel()
	}
}

// forgetHealth drops what is known about ids' reachability, including the
// answers of checks still in flight: their config changed.
func (a *app) forgetHealth(ids ...string) {
	if a.healthGen == nil {
		a.healthGen = map[string]int{}
	}
	for _, id := range ids {
		a.healthGen[id]++
		delete(a.health, id)
	}
}

// connectChanged is the environments of next whose connection differs from
// prev's — another endpoint or default client, or one of those edited: the
// ones whose last check no longer says anything.
func connectChanged(prev, next *config.Config) []string {
	var out []string
	for _, e := range next.Environments {
		p, ok := prev.Environment(e.ID)
		if !ok || !reflect.DeepEqual(envConnection(prev, p), envConnection(next, e)) {
			out = append(out, e.ID)
		}
	}
	return out
}

// envConnection is what e's health check connects with: its endpoint and
// its default client, as they are. 角色只管和谁对比，不影响连不连得上。
func envConnection(c *config.Config, e config.Environment) [2]any {
	cl, _ := c.Client(defaultClient(e))
	cl.Role = ""
	return [2]any{c.EnvEndpoint(e), cl}
}

// healthStale is those of ids never checked, or checked longer ago than
// healthMaxAge, and not being checked now.
func (a *app) healthStale(now time.Time, ids []string) []string {
	var out []string
	for _, id := range ids {
		h, ok := a.health[id]
		switch {
		case ok && h.Checking:
		case !ok || h.At.IsZero() || now.Sub(h.At) > healthMaxAge:
			out = append(out, id)
		}
	}
	return out
}

// autoHealthCheckEnabled lets the matrix check on its own; tests turn it
// off (main_datadir_test.go).
var autoHealthCheckEnabled = true

// autoHealthCheck checks, on entering the matrix, the plan's environments
// whose last check is missing or older than healthMaxAge (spec §5.7「打开
// 矩阵时」). 停在矩阵上不再自己重拨：那会每 5 分钟去敲一遍生产 broker。
func (a *app) autoHealthCheck(now time.Time) {
	if !autoHealthCheckEnabled || a.lib == nil {
		return
	}
	var plan []string
	for _, e := range a.lib.PlanEnvs(a.currentPlan()) {
		plan = append(plan, e.ID)
	}
	if ids := a.healthStale(now, plan); len(ids) > 0 {
		a.startHealthCheck(ids, now)
	}
}

// anyChecking reports whether some environment is being checked.
func (a *app) anyChecking() bool {
	for _, h := range a.health {
		if h.Checking {
			return true
		}
	}
	return false
}

// allEnvIDs is every environment of the library, in file order.
func (a *app) allEnvIDs() []string {
	if a.lib == nil || a.lib.Cfg == nil {
		return nil
	}
	ids := make([]string, 0, len(a.lib.Cfg.Environments))
	for _, e := range a.lib.Cfg.Environments {
		ids = append(ids, e.ID)
	}
	return ids
}

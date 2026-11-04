package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/morn/buoy/core/creds"
	"github.com/morn/buoy/core/engine"
	"github.com/morn/buoy/core/mqttx/testbroker"

	// Force registration of codecs and verifiers.
	_ "github.com/morn/buoy/core/codec"
	_ "github.com/morn/buoy/core/verify"
)

// ---------------------------------------------------------------------------
// Harness
// ---------------------------------------------------------------------------

// recorder is a runSink that captures everything the run emits. failAfter < 0
// never fails; failAfter >= 0 makes the n-th event (0-based) and everything
// after it fail, standing in for a window the user has closed.
type recorder struct {
	mu        sync.Mutex
	events    []engine.Event
	report    *engine.RunReport
	doneCalls int
	failAfter int
}

func newRecorder() *recorder { return &recorder{failAfter: -1} }

func (r *recorder) sink() runSink {
	return runSink{event: r.onEvent, done: r.onDone}
}

func (r *recorder) onEvent(ev engine.Event) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.events = append(r.events, ev)
	if r.failAfter >= 0 && len(r.events) > r.failAfter {
		return errors.New("page gone")
	}
	return nil
}

func (r *recorder) onDone(rep engine.RunReport) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.doneCalls++
	r.report = &rep
	if r.failAfter >= 0 {
		return errors.New("page gone")
	}
	return nil
}

func (r *recorder) kinds() []engine.EventKind {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]engine.EventKind, len(r.events))
	for i, ev := range r.events {
		out[i] = ev.Kind
	}
	return out
}

func (r *recorder) snapshot() (*engine.RunReport, int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.report, r.doneCalls
}

// openRunnableWorkspace writes a workspace whose single target is a live
// in-process broker and whose single case waits for a reply nobody sends, so
// the step runs for waitMS unless something cancels it.
func openRunnableWorkspace(t *testing.T, waitMS int) *API {
	t.Helper()
	host, port := testbroker.Start(t)

	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "targets.yaml"), fmt.Sprintf(`
targets:
  - id: dock-1
    labels:
      site: harbor
    broker:
      host: %s
      port: %d
      protocol: "5"
defaultTimeoutMs: %d
connectTimeoutMs: 2000
clientIdPrefix: buoy-desktop-test
`, host, port, waitMS))

	suitesDir := filepath.Join(dir, "suites")
	if err := os.MkdirAll(suitesDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(suitesDir, "quiet.yaml"), `
name: quiet
cases:
  - id: q1
    name: 等一条不会来的回复
    steps:
      - name: ping
        publish:
          topic: quiet/req
          payload: "{}"
        wait:
          mode: subscribe
          topic: quiet/res
`)

	api := &API{creds: creds.Chain{}}
	view := api.Open(dir)
	if len(view.Warnings) != 0 {
		t.Fatalf("workspace warnings: %v", view.Warnings)
	}
	return api
}

// ---------------------------------------------------------------------------

func TestRunStreamsEventsAndFinalReport(t *testing.T) {
	api := openRunnableWorkspace(t, 100)
	rec := newRecorder()
	api.setSink(rec.sink())

	if err := api.Run([]string{"q1"}, []string{"dock-1"}, nil, false); err != nil {
		t.Fatalf("Run: %v", err)
	}
	api.running.Wait()

	want := []engine.EventKind{
		engine.TargetStarted,
		engine.Connected,
		engine.StepFinished,
		engine.CaseFinished,
		engine.TargetFinished,
	}
	if got := rec.kinds(); !equalKinds(got, want) {
		t.Fatalf("event kinds = %v, want %v", got, want)
	}

	report, doneCalls := rec.snapshot()
	if doneCalls != 1 {
		t.Fatalf("done called %d times, want 1", doneCalls)
	}
	if report == nil || len(report.Cases) != 1 {
		t.Fatalf("report = %+v, want 1 case", report)
	}
	// 实时视图和最终报告必须是同一批值，不是两次独立的判定。
	if report.Cases[0].Status != engine.Timeout {
		t.Errorf("report status = %q, want %q", report.Cases[0].Status, engine.Timeout)
	}
	if report.Summary.TimedOut != 1 {
		t.Errorf("summary.TimedOut = %d, want 1", report.Summary.TimedOut)
	}
}

func TestRunCancelsWhenWindowIsGone(t *testing.T) {
	// 步骤本身要等 30s。只有取消真的传下去了，这个测试才会快。
	api := openRunnableWorkspace(t, 30000)
	rec := newRecorder()
	rec.failAfter = 0 // 第一条事件就发不出去：窗口已经关了
	api.setSink(rec.sink())

	if err := api.Run([]string{"q1"}, []string{"dock-1"}, nil, false); err != nil {
		t.Fatalf("Run: %v", err)
	}

	start := time.Now()
	waitFor(t, &api.running, 5*time.Second)
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Fatalf("goroutine took %v to exit; the run was not cancelled", elapsed)
	}

	api.mu.Lock()
	leftover := api.cancel
	api.mu.Unlock()
	if leftover != nil {
		t.Error("API still holds a cancel func after the run exited")
	}
}

func TestCancelStopsRunInProgress(t *testing.T) {
	api := openRunnableWorkspace(t, 30000)
	rec := newRecorder()
	api.setSink(rec.sink())

	if err := api.Run([]string{"q1"}, []string{"dock-1"}, nil, false); err != nil {
		t.Fatalf("Run: %v", err)
	}
	// 等第一条事件，确认 run 真的起来了，再取消。
	waitForEvents(t, rec, 1, 5*time.Second)
	api.Cancel()

	waitFor(t, &api.running, 5*time.Second)

	report, _ := rec.snapshot()
	if report == nil {
		t.Fatal("no final report after cancel")
	}
	// 取消后仍然发报告：界面需要知道这一轮结束了。
	if len(report.Cases) != 1 {
		t.Fatalf("report cases = %d, want 1", len(report.Cases))
	}
}

func TestRunWithoutAWindowCancelsImmediately(t *testing.T) {
	// 没有窗口就没人在看。30s 的步骤必须立刻被取消，而不是把连接占满。
	api := openRunnableWorkspace(t, 30000)

	if err := api.Run([]string{"q1"}, []string{"dock-1"}, nil, false); err != nil {
		t.Fatalf("Run: %v", err)
	}
	waitFor(t, &api.running, 5*time.Second)
}

func TestCancelWithoutRunIsNoop(t *testing.T) {
	api := &API{}
	api.Cancel()
	api.Cancel()
}

func TestCancelAfterRunFinishedIsNoop(t *testing.T) {
	api := openRunnableWorkspace(t, 100)
	rec := newRecorder()
	api.setSink(rec.sink())

	if err := api.Run([]string{"q1"}, []string{"dock-1"}, nil, false); err != nil {
		t.Fatalf("Run: %v", err)
	}
	api.running.Wait()
	api.Cancel()

	if _, doneCalls := rec.snapshot(); doneCalls != 1 {
		t.Errorf("done called %d times, want 1", doneCalls)
	}
}

func TestRunRejectsBadArgumentsWithoutStarting(t *testing.T) {
	api := openRunnableWorkspace(t, 100)
	rec := newRecorder()
	api.setSink(rec.sink())

	if err := api.Run([]string{"nope"}, []string{"dock-1"}, nil, false); err == nil {
		t.Fatal("Run accepted an unknown case ID")
	}
	api.running.Wait()

	if got := rec.kinds(); len(got) != 0 {
		t.Errorf("emitted %v for a rejected run, want nothing", got)
	}
	if _, doneCalls := rec.snapshot(); doneCalls != 0 {
		t.Errorf("done called %d times for a rejected run, want 0", doneCalls)
	}
	api.mu.Lock()
	leftover := api.cancel
	api.mu.Unlock()
	if leftover != nil {
		t.Error("a rejected run left a cancel func behind")
	}
}

// 生产里两轮运行共用同一个 windowSink，而载荷里没有任何东西带着轮次身份。
// 这个测试因此只用一个 recorder：给每轮各发一个 sink 会把被取代那轮的越界
// 发射藏起来，正是真实缺陷的反面。
func TestSupersededRunGoesSilent(t *testing.T) {
	api := openRunnableWorkspace(t, 30000)
	rec := newRecorder()
	api.setSink(rec.sink())

	if err := api.Run([]string{"q1"}, []string{"dock-1"}, nil, false); err != nil {
		t.Fatalf("first Run: %v", err)
	}
	waitForEvents(t, rec, 1, 5*time.Second)

	if err := api.Run([]string{"q1"}, []string{"dock-1"}, nil, false); err != nil {
		t.Fatalf("second Run: %v", err)
	}
	// 让第二轮也尽快收尾，这样整条用例只剩下「第一轮有没有闭嘴」这一个变量。
	api.Cancel()
	// 第一轮必须被取消，否则这里要等满 30s 的步骤超时。
	waitFor(t, &api.running, 10*time.Second)

	// 被取代的那一轮如果照发报告，finishRun 会把 running 翻成 false、
	// 用一份作废的总数覆盖摘要，而第二轮还在跑。
	if _, doneCalls := rec.snapshot(); doneCalls != 1 {
		t.Errorf("done called %d times, want 1 (被取代的那一轮不许发报告)", doneCalls)
	}
}

// ---------------------------------------------------------------------------

func equalKinds(got, want []engine.EventKind) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}

// waitFor fails the test if wg does not finish within d, rather than hanging
// the whole suite on a leaked goroutine.
func waitFor(t *testing.T, wg *sync.WaitGroup, d time.Duration) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(d):
		t.Fatalf("run goroutine still alive after %v", d)
	}
}

func waitForEvents(t *testing.T, rec *recorder, n int, d time.Duration) {
	t.Helper()
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		if len(rec.kinds()) >= n {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("only %d events after %v, want %d", len(rec.kinds()), d, n)
}

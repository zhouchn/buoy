package main

import (
	"testing"
	"time"

	"github.com/morn/buoy/core/engine"
)

// TestConnectionSegmentAlwaysPresent verifies that a CaseRun whose Steps are
// empty but whose Connection.Status is Error still produces exactly one
// segment — the connection segment with StepIndex == -1. This is the "连接段
// 永远画得出来" invariant: the cell the user most needs to click into (because
// the failure reason is in Connection.Error) must not render as an empty lane.
func TestConnectionSegmentAlwaysPresent(t *testing.T) {
	run := engine.CaseRun{
		TargetID:   "t1",
		CaseID:     "c1",
		Connection: engine.ConnResult{Status: engine.Error, Error: "拨号失败"},
		Steps:      nil,
		Status:     engine.Error,
		Elapsed:    500 * time.Millisecond,
	}

	segs := layout(run, true, 2*time.Second, 0.5)

	if len(segs) != 1 {
		t.Fatalf("expected 1 segment, got %d: %+v", len(segs), segs)
	}
	if segs[0].StepIndex != -1 {
		t.Errorf("expected StepIndex == -1 (connection), got %d", segs[0].StepIndex)
	}
	if segs[0].Status != engine.Error {
		t.Errorf("expected status Error, got %s", segs[0].Status)
	}
}

// TestBlockedTargetStillHasClickableConnectionSegment verifies that a blocked
// target (Status == Blocked) produces a connection segment that spans the
// entire axis. Blocked targets never dialed, so Connection.Elapsed is
// meaningless (it may be non-zero). The segment must fill the axis so the
// user has something to click — not a zero-width sliver computed from a
// duration that never happened.
func TestBlockedTargetStillHasClickableConnectionSegment(t *testing.T) {
	run := engine.CaseRun{
		TargetID: "t1",
		CaseID:   "c1",
		Connection: engine.ConnResult{
			Status:  engine.Blocked,
			Elapsed: 42 * time.Millisecond, // non-zero but never dialed
		},
		Steps:   nil,
		Status:  engine.Blocked,
		Elapsed: 0,
		Note:    "受保护未解锁",
	}

	axis := 5 * time.Second
	pxPerMs := float32(0.2)
	segs := layout(run, false, axis, pxPerMs)

	if len(segs) != 1 {
		t.Fatalf("expected 1 segment, got %d: %+v", len(segs), segs)
	}
	seg := segs[0]
	if seg.StepIndex != -1 {
		t.Errorf("expected StepIndex == -1 (connection), got %d", seg.StepIndex)
	}

	// The segment must span the full axis, not Connection.Elapsed.
	expectedWidth := float32(axis.Milliseconds()) * pxPerMs
	if seg.Width < expectedWidth {
		t.Errorf("blocked segment width = %v, want >= %v (full axis)", seg.Width, expectedWidth)
	}
}

// TestSegmentKeepsStepNameWhenColorIsStatus verifies that each segment's Label
// is the step's name, not its status. When every step passes, the color is
// identical for all segments; the label is the only thing that tells the user
// which step is which.
func TestSegmentKeepsStepNameWhenColorIsStatus(t *testing.T) {
	run := engine.CaseRun{
		TargetID: "t1",
		CaseID:   "c1",
		Connection: engine.ConnResult{
			Status:    engine.Pass,
			Connected: true,
			Elapsed:   100 * time.Millisecond,
		},
		Steps: []engine.StepRun{
			{Name: "连接", Status: engine.Pass, Elapsed: 200 * time.Millisecond},
			{Name: "发布", Status: engine.Pass, Elapsed: 300 * time.Millisecond},
			{Name: "订阅", Status: engine.Pass, Elapsed: 150 * time.Millisecond},
		},
		Status:  engine.Pass,
		Elapsed: 750 * time.Millisecond,
	}

	segs := layout(run, true, 1*time.Second, 1.0)

	// There should be 1 connection segment + 3 step segments = 4 total.
	if len(segs) < 4 {
		t.Fatalf("expected at least 4 segments, got %d: %+v", len(segs), segs)
	}

	// Connection segment label is fixed.
	if segs[0].StepIndex != -1 {
		t.Errorf("first segment should be connection (StepIndex -1), got %d", segs[0].StepIndex)
	}

	// Step segments: each label must be its step's name, and all must be
	// distinct (otherwise, in an all-green lane, segments are indistinguishable).
	seen := make(map[string]bool)
	for _, seg := range segs[1:] {
		if seg.Label == "" {
			t.Errorf("segment %d has empty label", seg.StepIndex)
		}
		if seen[seg.Label] {
			t.Errorf("duplicate label %q at step index %d", seg.Label, seg.StepIndex)
		}
		seen[seg.Label] = true
	}

	// Verify the labels match the step names, not the status.
	for i, seg := range segs[1:] {
		want := run.Steps[i].Name
		if seg.Label != want {
			t.Errorf("segment %d label = %q, want step name %q", i, seg.Label, want)
		}
	}
}

// TestDialFailureIsLaidOutByItsRealElapsed：拨号失败不是「从未拨号」。
//
// 旧判别式 `dialed := conn.Connected` 把两件事混为一谈：拨号失败的目标真的
// 拨过号、有真实耗时，却被按「从未拨号」画满整条轴。正确的判别式是「有没有
// 收到 Connected 事件」——引擎只在真的发生过拨号尝试时才发它。
func TestDialFailureIsLaidOutByItsRealElapsed(t *testing.T) {
	run := engine.CaseRun{
		TargetID: "t1",
		CaseID:   "c1",
		Connection: engine.ConnResult{
			Status:    engine.Error,
			Connected: false, // 拨号失败：连上没成，但确实拨了
			Elapsed:   300 * time.Millisecond,
			Error:     "连不上这个环境的服务器",
		},
		Status:  engine.Error,
		Elapsed: 300 * time.Millisecond,
	}

	axis := 5 * time.Second
	pxPerMs := float32(0.2)
	// dialed == true：这一格收到过 Connected 事件。
	segs := layout(run, true, axis, pxPerMs)

	if len(segs) != 1 {
		t.Fatalf("expected 1 segment, got %d: %+v", len(segs), segs)
	}
	wantWidth := float32(run.Connection.Elapsed.Milliseconds()) * pxPerMs
	fullAxis := float32(axis.Milliseconds()) * pxPerMs
	if segs[0].Width != wantWidth {
		t.Errorf("拨号失败段宽 = %v, want %v（它自己的耗时，不是整条轴 %v）",
			segs[0].Width, wantWidth, fullAxis)
	}
}

// TestNeverDialedSegmentStillFillsTheAxis：没收到 Connected 事件的格子
// （受保护未解锁、拨号之前就失败的预检）仍然按整条轴画——它的
// Connection.Elapsed 没有意义。
func TestNeverDialedSegmentStillFillsTheAxis(t *testing.T) {
	run := engine.CaseRun{
		TargetID:   "t1",
		CaseID:     "c1",
		Connection: engine.ConnResult{Status: engine.Blocked, Elapsed: 42 * time.Millisecond},
		Status:     engine.Blocked,
		Note:       "受保护未解锁",
	}
	axis := 5 * time.Second
	pxPerMs := float32(0.2)
	segs := layout(run, false, axis, pxPerMs)
	if len(segs) != 1 {
		t.Fatalf("expected 1 segment, got %d", len(segs))
	}
	if want := float32(axis.Milliseconds()) * pxPerMs; segs[0].Width < want {
		t.Errorf("从未拨号的段宽 = %v, want >= %v", segs[0].Width, want)
	}
}

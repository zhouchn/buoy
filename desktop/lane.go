package main

import (
	"fmt"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/morn/buoy/core/engine"
)

// ---------------------------------------------------------------------------
// User-facing message templates (centralized for future i18n)
// ---------------------------------------------------------------------------

func msgConnectionStep() string { return "连接" }
func msgLaneHeader(caseID, targetID string) string {
	return fmt.Sprintf("%s · %s", caseID, targetID)
}

// ---------------------------------------------------------------------------
// Model
// ---------------------------------------------------------------------------

// segment is one visual segment on a swimlane timeline. StepIndex == -1 marks
// the connection segment, which is always present (even when no dial happened).
//
// Label is the step's name — not its status. In an all-pass lane, color is
// identical for every segment; only the label tells the user which step is
// which. Status drives the color via statusColor.
type segment struct {
	StepIndex int
	Width     float32
	Status    engine.Status
	Label     string
}

// minSegmentPx is the minimum pixel width so a zero-elapsed segment is still
// visible and clickable.
const minSegmentPx float32 = 4

// layout turns one CaseRun into positioned segments on a shared time axis.
// It is a pure function: no UI, no side effects.
//
// Two layout conclusions ported from the React implementation (lanes.ts):
//
//  1. The connection segment is always produced. Dial failures, credential
//     parse errors, protocol pre-checks, parameter render errors, and
//     protected-but-unlocked targets all have no business steps to draw,
//     but they are exactly the cells the user most needs to click into —
//     the failure reason is in Connection.Error. Drawing only business
//     segments would render an empty lane with a name.
//
//  2. Targets that never dialed span the full axis, not Connection.Elapsed.
//     Their Connection.Elapsed may be non-zero but is meaningless. Drawing
//     them by elapsed would produce a sliver whose width has no relationship
//     to reality.
//
// 「拨过号吗」读的是 Connection.Dialed，不是 Connection.Connected：拨号失败
// 和从未拨号的 Connected 都是 false，混为一谈会把一个花了 300ms 连不上的环境
// 画成它整轮什么都没做。这个事实由引擎落在数据上，所以这里仍然是纯函数——
// 实时事件流和从磁盘重建的历史报告走的是同一条判别式。
func layout(run engine.CaseRun, axis time.Duration, pxPerMs float32) []segment {
	conn := run.Connection

	safePx := func(d time.Duration) float32 {
		v := float32(d.Milliseconds()) * pxPerMs
		if v < 0 {
			return 0
		}
		return v
	}

	max := func(a, b float32) float32 {
		if a > b {
			return a
		}
		return b
	}

	// Connection segment (StepIndex == -1) — always present.
	var connWidth float32
	if conn.Dialed {
		connWidth = safePx(conn.Elapsed)
	} else {
		// 从未拨号（受保护未解锁、拨号之前就失败的预检）：填满整条轴。
		connWidth = safePx(axis)
	}
	segs := []segment{{
		StepIndex: -1,
		Width:     max(connWidth, minSegmentPx),
		Status:    conn.Status,
		Label:     msgConnectionStep(),
	}}

	// If the connection layer did not pass, no business steps ran. The engine
	// never produced step results, so drawing them would be fabrication.
	if conn.Status != engine.Pass {
		return segs
	}

	// Business-layer step segments.
	for i, step := range run.Steps {
		w := safePx(step.Elapsed)
		segs = append(segs, segment{
			StepIndex: i,
			Width:     max(w, minSegmentPx),
			Status:    step.Status,
			Label:     step.Name,
		})
	}

	return segs
}

// ---------------------------------------------------------------------------
// Selected segment
// ---------------------------------------------------------------------------

// selectedSegment records which segment the user clicked in the lane. The
// detail panel (Task 10) reads it; this task only writes it.
type selectedSegment struct {
	Cell      cellKey
	StepIndex int // -1 = connection segment
}

// ---------------------------------------------------------------------------
// View
// ---------------------------------------------------------------------------

const (
	laneHeight float32 = 28
	laneGap    float32 = 2
	laneRadius float32 = 5
)

// laneView draws the swimlane for one cell below the matrix. It shows the
// connection segment and each business step as colored bars, with the step
// name inside when width allows.
func (a *app) laneView(c *ui.Context, rep reportView, k cellKey) {
	// 这一格属于 rep，不是属于「当前那一轮」：曾经两处各自遍历 a.runs，
	// 换一份报告时泳道还画着上一份的耗时。
	run := rep.findRun(k)
	if run == nil {
		// No result for this cell (pending / not run yet).
		ui.Text(c, statusText("")).TextColor(c.Theme().TextMuted)
		return
	}

	// Determine the shared axis: use the run's own elapsed, with a floor.
	axis := run.Elapsed
	if axis < time.Millisecond {
		axis = time.Millisecond
	}

	// pxPerMs: a reasonable default assuming ~800px available width.
	// In practice, the Row will handle overflow; this just sizes the segments.
	const laneWidthPx float32 = 700
	pxPerMs := laneWidthPx / float32(axis.Milliseconds())

	segs := layout(*run, axis, pxPerMs)
	// th，不是 theme：theme 是配色包的名字，在这里当局部变量用会把它遮掉。
	th := *c.Theme()
	tok := a.t()

	defer a.reproduceButton(c, rep, k)
	ui.Row(c).Gap(laneGap).Height(laneHeight).Children(func() {
		for _, seg := range segs {
			seg := seg // capture
			color := statusColor(tok.Status, seg.Status)
			label := seg.Label
			tooltip := label
			if seg.Status != engine.Pass {
				tooltip = label + " · " + statusText(seg.Status)
			}

			box := ui.Box(c).
				Width(seg.Width).
				Height(laneHeight).
				Background(color).
				Radius(laneRadius).
				Label(label).
				Tooltip(tooltip)

			if seg.Width > 40 {
				box.Children(func() {
					ui.Text(c, label).
						SingleLine().
						FontSize(tok.Text.Meta).
						TextColor(th.Background)
				})
			}

			if box.Clicked() {
				a.selectedSeg = &selectedSegment{
					Cell:      k,
					StepIndex: seg.StepIndex,
				}
			}
		}
	})
}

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
//  2. Blocked targets span the full axis, not Connection.Elapsed. A blocked
//     target never dialed; its Connection.Elapsed may be non-zero but is
//     meaningless. Drawing it by elapsed would produce a sliver whose width
//     has no relationship to reality.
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

	// Did a dial actually happen? A blocked or pre-check-failed target has
	// no Connected event. Its conclusion lives in the final CaseRun.Connection,
	// but .Elapsed there is unreliable for blocked targets.
	dialed := conn.Connected

	// Connection segment (StepIndex == -1) — always present.
	var connWidth float32
	if dialed {
		connWidth = safePx(conn.Elapsed)
	} else {
		// Blocked / pre-dial-failure: fill the entire axis.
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
	laneHeight    float32 = 28
	laneGap       float32 = 2
	laneRadius    float32 = 3
	laneLabelSize float32 = 11
)

// laneView draws the swimlane for one cell below the matrix. It shows the
// connection segment and each business step as colored bars, with the step
// name inside when width allows.
func (a *app) laneView(c *ui.Context, k cellKey) {
	// Find the CaseRun for this cell.
	var run *engine.CaseRun
	for i := range a.runs {
		r := &a.runs[i]
		if r.CaseID == k.CaseID && r.ParamSetID == k.ParamSetID && r.TargetID == k.TargetID {
			run = r
			break
		}
	}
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
	theme := *c.Theme()

	ui.Row(c).Gap(laneGap).Height(laneHeight).Children(func() {
		for _, seg := range segs {
			seg := seg // capture
			color := statusColor(theme, seg.Status)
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
						FontSize(laneLabelSize).
						TextColor(theme.Background)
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

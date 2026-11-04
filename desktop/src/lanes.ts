import type { Status } from "./mygo";
import type { CaseLane } from "./state";

/** One visual segment on the swimlane timeline. */
export type Segment = {
  stepIndex: number;
  x: number;
  width: number;
  status: Status;
  label: string;
  /** True for the currently-executing trailing segment of a running lane. */
  running?: boolean;
};

/** Minimum pixel width so a zero-elapsed segment is still clickable. */
const MIN_PX = 4;

/**
 * layout turns one (target, case) lane into positioned segments on a shared
 * time axis. Pure — no DOM, no side effects.
 *
 * @param lane   One CaseLane from the state tree.
 * @param axisMs Total duration of the shared axis in milliseconds.
 * @param pxPerMs Pixels per millisecond (shared across all lanes).
 * @returns Positioned segments; empty when the connection layer failed.
 */
export function layout(lane: CaseLane, axisMs: number, pxPerMs: number): Segment[] {
  // Connection-layer failure → no segments at all.
  // conn undefined means connection never happened (blocked / pre-dial failure).
  // conn.Connected false means the attempt failed (error, timeout, refused —
  // whatever Status string core/ uses today or adds later).
  if (!lane.conn || !lane.conn.Connected) return [];

  const safePx = (ms: number): number => {
    const v = ms * pxPerMs;
    return Number.isFinite(v) ? v : 0;
  };

  const segments: Segment[] = [];
  let cursorMs = 0;
  // Extra pixel offset accumulated from hole placeholders (whose elapsed is
  // unknown, so they only occupy pixel space, not timeline space).
  let holePxOffset = 0;

  // Connection segment (stepIndex = -1)
  const connMs = lane.conn.Elapsed;
  const connW = safePx(connMs);
  segments.push({
    stepIndex: -1,
    x: 0,
    width: Math.max(connW, MIN_PX),
    status: lane.conn.Status,
    label: "连接",
  });
  cursorMs = connMs;

  // Step segments — steps is sparse; holes get a placeholder.
  for (let i = 0; i < lane.steps.length; i++) {
    const step = lane.steps[i];
    const x = safePx(cursorMs) + holePxOffset;

    if (step === undefined) {
      // Hole: step not yet received. Show a minimum-width placeholder so later
      // segments are not collapsed leftward.
      segments.push({
        stepIndex: i,
        x,
        width: MIN_PX,
        status: "skipped", // unknown — not arrived yet, not asserting success
        label: "",
        running: true,
      });
      holePxOffset += MIN_PX;
      continue;
    }

    const w = safePx(step.Elapsed);
    segments.push({
      stepIndex: i,
      x,
      width: Math.max(w, MIN_PX),
      status: step.Status,
      label: step.Name,
    });
    cursorMs += step.Elapsed;
  }

  // Running tail: if the case hasn't finished, append a growing segment.
  if (!lane.run) {
    const x = safePx(cursorMs) + holePxOffset;
    const remainMs = Math.max(axisMs - cursorMs, 0);
    const w = safePx(remainMs);
    segments.push({
      stepIndex: lane.steps.length,
      x,
      width: Math.max(w, MIN_PX),
      status: "pass",
      label: "",
      running: true,
    });
  }

  return segments;
}

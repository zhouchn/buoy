import { useMemo, useRef } from "react";
import type { RunState } from "../state";
import { Swimlane } from "./Swimlane";
import { targetDisplay } from "../labels";

type Props = {
  run: RunState;
  /** Called when a segment is clicked; receives target, case, and step index. */
  onSegmentClick?: (targetID: string, caseID: string, stepIndex: number) => void;
};

/** Width in pixels of the bar area (label excluded). */
const BAR_PX = 600;

/**
 * Compute the elapsed ms of a single (target, case) cell from its live data.
 * Uses conn.Elapsed + known steps, never CaseRun.Elapsed, so it works mid-run.
 */
function laneElapsed(conn: { Elapsed: number } | undefined, steps: ({ Elapsed: number } | undefined)[]): number {
  let ms = conn?.Elapsed ?? 0;
  for (const s of steps) {
    if (s) ms += s.Elapsed;
  }
  return ms;
}

/**
 * SwimlaneDeck renders every (target, case) lane with a shared time axis.
 * The shared axis is the whole point of the swimlane view — it makes cross-
 * target duration differences visible at a glance.
 */
export function SwimlaneDeck({ run, onSegmentClick }: Props) {
  const ref = useRef<HTMLDivElement>(null);

  // Flatten all lanes and compute the shared axis.
  const lanes = useMemo(() => {
    const result: { targetID: string; caseID: string; label: string }[] = [];
    for (const [targetID, target] of Object.entries(run.targets)) {
      for (const [caseID, cell] of Object.entries(target.cases)) {
        // 目标身份只有一种写法（见 src/labels.ts）。此前这里 join 的是
        // Object.values(labels)，而 Go 按键排序序列化 map，于是渲染成
        // 「线上 / 欧洲」——环境在区域之前，与报告和归因里的顺序相反。
        const name = targetDisplay(targetID, target.labels);
        const label = Object.keys(target.cases).length > 1
          ? `${name} · ${caseID}`
          : name;
        result.push({ targetID, caseID, label });
      }
    }
    return result;
  }, [run.targets]);

  const axisMs = useMemo(() => {
    let max = 0;
    for (const target of Object.values(run.targets)) {
      for (const cell of Object.values(target.cases)) {
        // For finished cases, prefer CaseRun.Elapsed (authoritative).
        // For running cases, sum what we know.
        const ms = cell.run?.Elapsed ?? laneElapsed(cell.conn, cell.steps);
        if (ms > max) max = ms;
      }
    }
    return max;
  }, [run.targets]);

  const pxPerMs = axisMs > 0 ? BAR_PX / axisMs : 0;

  if (lanes.length === 0) return null;

  return (
    <div className="swimlane-deck" ref={ref}>
      {lanes.map(({ targetID, caseID, label }) => {
        const cell = run.targets[targetID]?.cases[caseID];
        if (!cell) return null;
        return (
          <Swimlane
            key={`${targetID}:${caseID}`}
            lane={cell}
            label={label}
            axisMs={axisMs}
            pxPerMs={pxPerMs}
            onSegmentClick={
              onSegmentClick
                ? (stepIndex) => onSegmentClick(targetID, caseID, stepIndex)
                : undefined
            }
          />
        );
      })}
    </div>
  );
}

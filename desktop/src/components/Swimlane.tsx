import { layout, type Segment } from "../lanes";
import type { CaseLane } from "../state";

type Props = {
  /** The (target, case) cell to render as a lane. */
  lane: CaseLane;
  /** Label shown at the left of the lane (e.g. target name). */
  label: string;
  /** Total axis duration in ms — shared across all lanes. */
  axisMs: number;
  /** Pixels per millisecond — shared across all lanes. */
  pxPerMs: number;
  /** Lane height in px. */
  height?: number;
  /** Called when a segment is clicked; receives the step index (-1 = connection). */
  onSegmentClick?: (stepIndex: number) => void;
};

const LANE_HEIGHT = 28;
const LABEL_WIDTH = 120;

const statusColor: Record<string, string> = {
  pass: "var(--lane-pass, #4ade80)",
  fail: "var(--lane-fail, #f87171)",
  timeout: "var(--lane-timeout, #fbbf24)",
  error: "var(--lane-error, #fb923c)",
  blocked: "var(--lane-blocked, #94a3b8)",
  skipped: "var(--lane-skipped, #cbd5e1)",
  // pending 是「还不知道」：既不是引擎决定跳过，也不是通过。
  pending: "var(--lane-pending, #d4d4d8)",
};

/** 未知状态（core 以后新加的 Status）不涂成任何已有结论的颜色。 */
const UNKNOWN_FILL = "var(--lane-unknown, #a1a1aa)";

function isKnown(status: string): boolean {
  return Object.prototype.hasOwnProperty.call(statusColor, status);
}

function segmentFill(seg: Segment): string {
  if (seg.running) return "var(--lane-running, #60a5fa)";
  // reducer 和两侧的 summarize 都刻意不猜未知状态；渲染层也不许猜，
  // 尤其不许猜成「通过」——那是把一个没人知道结论的格子涂成绿色。
  return isKnown(seg.status) ? statusColor[seg.status] : UNKNOWN_FILL;
}

function segmentClass(seg: Segment): string {
  return isKnown(seg.status)
    ? `swimlane-seg swimlane-seg-${seg.status}`
    : "swimlane-seg swimlane-seg-unknown";
}

/** Swimlane renders one horizontal lane from pre-computed segments. No layout math here. */
export function Swimlane({
  lane,
  label,
  axisMs,
  pxPerMs,
  height = LANE_HEIGHT,
  onSegmentClick,
}: Props) {
  const segments = layout(lane, axisMs, pxPerMs);

  return (
    <div className="swimlane" style={{ display: "flex", alignItems: "center", height }}>
      <span
        className="swimlane-label"
        style={{
          width: LABEL_WIDTH,
          minWidth: LABEL_WIDTH,
          overflow: "hidden",
          textOverflow: "ellipsis",
          whiteSpace: "nowrap",
          fontSize: 12,
          paddingRight: 8,
        }}
        title={label}
      >
        {label}
      </span>
      <svg
        className="swimlane-bar"
        style={{ flex: 1 }}
        height={height}
        role="img"
        aria-label={label}
      >
        {segments.map((seg) => (
          <g key={seg.stepIndex}>
            <rect
              x={seg.x}
              y={2}
              width={seg.width}
              height={height - 4}
              rx={3}
              fill={segmentFill(seg)}
              opacity={seg.running ? 0.5 : 1}
              className={segmentClass(seg)}
              data-step-index={seg.stepIndex}
              style={{ cursor: onSegmentClick ? "pointer" : undefined }}
              onClick={onSegmentClick ? () => onSegmentClick(seg.stepIndex) : undefined}
            />
            {seg.status === "timeout" && !seg.running && (
              <rect
                x={seg.x}
                y={2}
                width={seg.width}
                height={height - 4}
                rx={3}
                fill="url(#hatch)"
                pointerEvents="none"
              />
            )}
            {seg.label && seg.width > 30 && (
              <text
                x={seg.x + seg.width / 2}
                y={height / 2 + 1}
                textAnchor="middle"
                dominantBaseline="central"
                fontSize={10}
                fill="var(--lane-text, #1e293b)"
                pointerEvents="none"
              >
                {seg.label}
              </text>
            )}
          </g>
        ))}
        {/* Hatched pattern for timeout segments */}
        <defs>
          <pattern
            id="hatch"
            patternUnits="userSpaceOnUse"
            width={6}
            height={6}
            patternTransform="rotate(45)"
          >
            <line x1={0} y1={0} x2={0} y2={6} stroke="rgba(0,0,0,0.2)" strokeWidth={2} />
          </pattern>
        </defs>
      </svg>
    </div>
  );
}

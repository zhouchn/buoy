import type { HealthGroup } from "../health";

interface HealthGridProps {
  groups: HealthGroup[];
  running: boolean;
}

/** Formats elapsed duration (nanoseconds from Go) as a human-readable string. */
function formatElapsed(ns: number): string {
  const ms = ns / 1e6;
  if (ms < 1) return "<1ms";
  if (ms < 1000) return `${Math.round(ms)}ms`;
  return `${(ms / 1000).toFixed(1)}s`;
}

/**
 * HealthGrid shows probe results grouped by region. Each cell displays
 * pass/fail status and handshake duration. Protected targets appear here
 * without any lock indicator — a health check only connects and never
 * publishes, so the protection mechanism does not apply.
 */
export function HealthGrid({ groups, running }: HealthGridProps) {
  if (groups.length === 0 && !running) {
    return (
      <div className="health-grid empty">
        <p className="empty-hint">没有目标可巡检</p>
      </div>
    );
  }

  return (
    <div className="health-grid">
      {groups.map((group) => (
        <div key={group.region} className="health-region">
          <h3 className="region-label">
            {group.region || "未分组"}
          </h3>
          <div className="health-cells">
            {group.cells.map((cell) => {
              const passed = cell.result?.Status === "pass";
              const hasResult = cell.result !== undefined;
              const statusClass = hasResult
                ? passed ? "pass" : "fail"
                : "pending";

              // Show env label or other non-region labels for identification.
              const displayLabels = Object.entries(cell.target.labels)
                .filter(([k]) => k !== "region")
                .map(([, v]) => v);

              return (
                <div
                  key={cell.target.id}
                  className={`health-cell ${statusClass}`}
                >
                  <span className="health-cell-name">
                    {displayLabels.length > 0
                      ? displayLabels.join(" / ")
                      : cell.target.id}
                  </span>
                  {hasResult && (
                    <span className="health-cell-elapsed">
                      {formatElapsed(cell.result!.Elapsed)}
                    </span>
                  )}
                  {hasResult && !passed && cell.result!.Error && (
                    <span className="health-cell-error" title={cell.result!.Error}>
                      {passed ? "" : "失败"}
                    </span>
                  )}
                  {!hasResult && (
                    <span className="health-cell-pending">
                      {running ? "检测中..." : "等待"}
                    </span>
                  )}
                </div>
              );
            })}
          </div>
        </div>
      ))}
    </div>
  );
}

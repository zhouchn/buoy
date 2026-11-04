import type { Summary } from "../mygo";

type Props = {
  summary: Summary;
  running: boolean;
  onCancel: () => void;
};

// 只列有计数的桶。一条全是 0 的摘要条比没有摘要条更难读。
const buckets: { key: keyof Summary; label: string; tone: string }[] = [
  { key: "Passed", label: "通过", tone: "pass" },
  { key: "Failed", label: "失败", tone: "fail" },
  { key: "TimedOut", label: "超时", tone: "timeout" },
  { key: "Errored", label: "错误", tone: "error" },
  { key: "Blocked", label: "受保护", tone: "blocked" },
];

/** SummaryBar shows the outcome distribution of the run and lets it be cancelled. */
export function SummaryBar({ summary, running, onCancel }: Props) {
  return (
    <div className="summary-bar">
      {running && <span className="summary-running">运行中</span>}
      {buckets.map(
        (b) =>
          summary[b.key] > 0 && (
            <span key={b.key} className={`summary-count summary-${b.tone}`}>
              {`${b.label} ${summary[b.key]}`}
            </span>
          )
      )}
      <span className="summary-total">{`共 ${summary.Total}`}</span>
      {running && (
        <button className="summary-cancel" onClick={onCancel}>
          取消
        </button>
      )}
    </div>
  );
}

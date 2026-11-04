import type { CaseView } from "../mygo";

interface CaseListProps {
  cases: CaseView[];
  selectedIDs: Set<string>;
  onToggle: (id: string) => void;
}

/** A list of test cases that the user can select for a run. */
export function CaseList({ cases, selectedIDs, onToggle }: CaseListProps) {
  if (cases.length === 0) {
    return (
      <div className="case-list empty">
        <p className="empty-hint">还没有用例，请在工作区的 suites 目录下添加用例文件</p>
      </div>
    );
  }

  return (
    <div className="case-list">
      {cases.map((c) => (
        <label key={c.id} className="case-item">
          <input
            type="checkbox"
            checked={selectedIDs.has(c.id)}
            onChange={() => onToggle(c.id)}
          />
          <span className="case-name">{c.name}</span>
          {c.description && (
            <span className="case-desc">{c.description}</span>
          )}
          <span className="case-suite">{c.suiteName}</span>
        </label>
      ))}
    </div>
  );
}

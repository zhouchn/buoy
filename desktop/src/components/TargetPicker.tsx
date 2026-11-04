import { useState } from "react";
import type { TargetView } from "../mygo";
import type { TargetGroup } from "../grouping";

interface TargetPickerProps {
  groups: TargetGroup[];
  selectedIDs: Set<string>;
  unlockedIDs: Set<string>;
  onToggle: (id: string) => void;
  onUnlock: (id: string) => void;
  onSetCredential: (alias: string, username: string, password: string) => void;
}

/** Displays targets grouped by region, with lock/unlock and credential entry. */
export function TargetPicker({
  groups,
  selectedIDs,
  unlockedIDs,
  onToggle,
  onUnlock,
  onSetCredential,
}: TargetPickerProps) {
  if (groups.length === 0) {
    return (
      <div className="target-picker empty">
        <p className="empty-hint">还没有目标，请在工作区的 targets.yaml 中配置目标</p>
      </div>
    );
  }

  return (
    <div className="target-picker">
      {groups.map((group) => (
        <div key={group.region} className="target-group">
          {group.region && <h3 className="region-label">{group.region}</h3>}
          <div className="target-cells">
            {group.targets.map((t) => (
              <TargetCell
                key={t.id}
                target={t}
                selected={selectedIDs.has(t.id)}
                unlocked={unlockedIDs.has(t.id)}
                onToggle={() => onToggle(t.id)}
                onUnlock={() => onUnlock(t.id)}
                onSetCredential={onSetCredential}
              />
            ))}
          </div>
        </div>
      ))}
    </div>
  );
}

interface TargetCellProps {
  target: TargetView;
  selected: boolean;
  unlocked: boolean;
  onToggle: () => void;
  onUnlock: () => void;
  onSetCredential: (alias: string, username: string, password: string) => void;
}

function TargetCell({
  target,
  selected,
  unlocked,
  onToggle,
  onUnlock,
  onSetCredential,
}: TargetCellProps) {
  const [showCredForm, setShowCredForm] = useState(false);
  const [credUser, setCredUser] = useState("");
  const [credPass, setCredPass] = useState("");

  const isProtected = target.protected;
  const isLocked = isProtected && !unlocked;
  const needsCred = target.credAlias !== "" && !target.credReady;

  // Labels rendered as human-readable values (never the ID).
  const labelEntries = Object.entries(target.labels).filter(
    ([k]) => k !== "region"
  );

  function handleUnlock() {
    if (window.confirm("确认解锁此受保护目标？解锁后可对其运行用例。")) {
      onUnlock();
    }
  }

  function handleCredSubmit() {
    if (credUser && credPass) {
      onSetCredential(target.credAlias, credUser, credPass);
      setShowCredForm(false);
      setCredUser("");
      setCredPass("");
    }
  }

  return (
    <div className={`target-cell${selected ? " selected" : ""}${isLocked ? " locked" : ""}`}>
      <div className="target-cell-header">
        <input
          type="checkbox"
          checked={selected}
          disabled={isLocked}
          onChange={onToggle}
        />
        <span className="target-labels">
          {labelEntries.map(([k, v]) => (
            <span key={k} className="target-label-value">{v}</span>
          ))}
          {labelEntries.length === 0 && (
            <span className="target-label-value">
              {Object.values(target.labels).join(" / ") || "(未标注)"}
            </span>
          )}
        </span>

        {isLocked && (
          <button className="unlock-button" onClick={handleUnlock} title="解锁">
            🔒
          </button>
        )}
        {isProtected && unlocked && (
          <span className="unlocked-badge" title="已解锁">🔓</span>
        )}
      </div>

      {needsCred && (
        <div className="cred-status">
          <span className="cred-missing">凭证未配置</span>
          {!showCredForm && (
            <button className="cred-fill-button" onClick={() => setShowCredForm(true)}>
              填写凭证
            </button>
          )}
          {showCredForm && (
            <div className="cred-form">
              <input
                type="text"
                placeholder="用户名"
                value={credUser}
                onChange={(e) => setCredUser(e.target.value)}
              />
              <input
                type="password"
                placeholder="密码"
                value={credPass}
                onChange={(e) => setCredPass(e.target.value)}
              />
              <button onClick={handleCredSubmit} disabled={!credUser || !credPass}>
                保存
              </button>
              <button onClick={() => setShowCredForm(false)}>取消</button>
            </div>
          )}
        </div>
      )}
    </div>
  );
}

import { useState, useCallback, useEffect, useMemo, useReducer } from "react";
import type { WorkspaceView, InputView } from "./mygo";
import { API, events } from "./mygo";
import { initialState, runReducer } from "./state";
import { SummaryBar } from "./components/SummaryBar";
import { groupTargetsByRegion } from "./grouping";
import { groupCheckResults } from "./health";
import type { HealthGroup } from "./health";
import { CaseList } from "./components/CaseList";
import { TargetPicker } from "./components/TargetPicker";
import { InputForm } from "./components/InputForm";
import { SwimlaneDeck } from "./components/SwimlaneDeck";
import { DetailPanel, type Selection } from "./components/DetailPanel";
import { HealthGrid } from "./components/HealthGrid";

export function App() {
  const [workspace, setWorkspace] = useState<WorkspaceView | null>(null);
  const [selectedCases, setSelectedCases] = useState<Set<string>>(new Set());
  const [selectedTargets, setSelectedTargets] = useState<Set<string>>(new Set());
  const [unlockedTargets, setUnlockedTargets] = useState<Set<string>>(new Set());
  const [inputValues, setInputValues] = useState<Record<string, string>>({});
  const [runError, setRunError] = useState<string | null>(null);
  const [run, dispatch] = useReducer(runReducer, initialState);
  const [selection, setSelection] = useState<Selection | null>(null);
  const [checkRunning, setCheckRunning] = useState(false);
  const [checkGroups, setCheckGroups] = useState<HealthGroup[]>([]);

  // 进度事件在后台 goroutine 里发出，整个会话期间都要订阅着。
  useEffect(() => {
    const offEvent = events.run.on((ev) => dispatch({ type: "event", event: ev }));
    const offDone = events.runDone.on((report) => dispatch({ type: "done", report }));
    return () => {
      offEvent();
      offDone();
    };
  }, []);

  // Gather all inputs from selected cases, deduplicating by name.
  const activeInputs = useMemo(() => {
    if (!workspace) return [];
    const seen = new Map<string, InputView>();
    for (const c of workspace.cases) {
      if (selectedCases.has(c.id)) {
        for (const inp of c.inputs) {
          if (!seen.has(inp.name)) {
            seen.set(inp.name, inp);
          }
        }
      }
    }
    return Array.from(seen.values());
  }, [workspace, selectedCases]);

  // Initialize input values from defaults when cases change.
  const effectiveValues = useMemo(() => {
    const vals = { ...inputValues };
    for (const inp of activeInputs) {
      if (!(inp.name in vals) && inp.default) {
        vals[inp.name] = inp.default;
      }
    }
    return vals;
  }, [activeInputs, inputValues]);

  const targetGroups = useMemo(
    () => (workspace ? groupTargetsByRegion(workspace.targets) : []),
    [workspace]
  );

  const toggleCase = useCallback((id: string) => {
    setSelectedCases((prev) => {
      const next = new Set(prev);
      if (next.has(id)) next.delete(id);
      else next.add(id);
      return next;
    });
  }, []);

  const toggleTarget = useCallback((id: string) => {
    setSelectedTargets((prev) => {
      const next = new Set(prev);
      if (next.has(id)) next.delete(id);
      else next.add(id);
      return next;
    });
  }, []);

  const unlockTarget = useCallback((id: string) => {
    setUnlockedTargets((prev) => {
      const next = new Set(prev);
      next.add(id);
      return next;
    });
  }, []);

  const handleInputChange = useCallback((name: string, value: string) => {
    setInputValues((prev) => ({ ...prev, [name]: value }));
  }, []);

  const handleSetCredential = useCallback(
    async (alias: string, username: string, password: string) => {
      try {
        await API.setCredential(alias, username, password);
        // Refresh workspace to update credReady status.
        if (workspace) {
          const refreshed = await API.open(workspace.dir);
          setWorkspace(refreshed);
        }
      } catch (e) {
        setRunError(e instanceof Error ? e.message : String(e));
      }
    },
    [workspace]
  );

  const handleRun = useCallback(async () => {
    if (!workspace) return;
    setRunError(null);
    const caseIDs = Array.from(selectedCases);
    const targetIDs = Array.from(selectedTargets);
    // Pass unlock=true when any selected target is protected and was unlocked.
    // The backend validates that all protected targets have unlock=true.
    const hasProtected = workspace.targets.some(
      (t) => targetIDs.includes(t.id) && t.protected
    );
    const unlock = hasProtected && targetIDs
      .filter((id) => workspace.targets.find((t) => t.id === id)?.protected)
      .every((id) => unlockedTargets.has(id));

    // 必须先清场再发起：Run 一返回，后台 goroutine 的事件就可能到了。
    setSelection(null);
    dispatch({ type: "start" });
    try {
      await API.run(caseIDs, targetIDs, effectiveValues, unlock);
    } catch (e) {
      // 参数没过校验，后台什么都没跑，这一轮不存在。
      dispatch({ type: "reset" });
      setRunError(e instanceof Error ? e.message : String(e));
    }
  }, [workspace, selectedCases, selectedTargets, unlockedTargets, effectiveValues]);

  const handleCancel = useCallback(() => {
    void API.cancel();
  }, []);

  const handleSegmentClick = useCallback(
    (targetID: string, caseID: string, stepIndex: number) => {
      setSelection({ targetID, caseID, stepIndex });
    },
    [],
  );

  const handleCloseDetail = useCallback(() => {
    setSelection(null);
  }, []);

  const handleCheck = useCallback(async () => {
    if (!workspace) return;
    setCheckRunning(true);
    setCheckGroups([]);
    try {
      const ids = workspace.targets.map((t) => t.id);
      const results = await API.check(ids);
      setCheckGroups(groupCheckResults(workspace.targets, results));
    } catch (e) {
      setRunError(e instanceof Error ? e.message : String(e));
    } finally {
      setCheckRunning(false);
    }
  }, [workspace]);

  if (!workspace) {
    return (
      <div className="shell">
        <p className="placeholder">Buoy</p>
      </div>
    );
  }

  const canRun = selectedCases.size > 0 && selectedTargets.size > 0;

  return (
    <div className="shell">
      <h1>{workspace.name}</h1>

      {workspace.warnings.length > 0 && (
        <div className="warnings">
          {workspace.warnings.map((w, i) => (
            <p key={i} className="warning">{w}</p>
          ))}
        </div>
      )}

      <section className="health-section">
        <h2>健康巡检</h2>
        <button className="check-button" onClick={handleCheck} disabled={checkRunning}>
          {checkRunning ? "巡检中..." : "一键巡检"}
        </button>
        {(checkGroups.length > 0 || checkRunning) && (
          <HealthGrid groups={checkGroups} running={checkRunning} />
        )}
      </section>

      <div className="run-layout">
        <section className="run-section">
          <h2>选择用例</h2>
          <CaseList
            cases={workspace.cases}
            selectedIDs={selectedCases}
            onToggle={toggleCase}
          />
        </section>

        <section className="run-section">
          <h2>选择目标</h2>
          <TargetPicker
            groups={targetGroups}
            selectedIDs={selectedTargets}
            unlockedIDs={unlockedTargets}
            onToggle={toggleTarget}
            onUnlock={unlockTarget}
            onSetCredential={handleSetCredential}
          />
        </section>

        <section className="run-section">
          <h2>参数</h2>
          {activeInputs.length === 0 && selectedCases.size > 0 && (
            <p className="empty-hint">所选用例不需要参数</p>
          )}
          {selectedCases.size === 0 && (
            <p className="empty-hint">请先选择用例</p>
          )}
          {activeInputs.length > 0 && (
            <InputForm
              inputs={activeInputs}
              values={effectiveValues}
              onChange={handleInputChange}
              canRun={canRun}
              onRun={handleRun}
            />
          )}
          {activeInputs.length === 0 && canRun && (
            <button className="run-button" onClick={handleRun}>
              运行
            </button>
          )}
        </section>
      </div>

      {(run.running || run.summary.Total > 0) && (
        <>
          <SummaryBar summary={run.summary} running={run.running} onCancel={handleCancel} />
          <SwimlaneDeck run={run} onSegmentClick={handleSegmentClick} />
          {selection && (() => {
            const target = run.targets[selection.targetID];
            const cell = target?.cases[selection.caseID];
            const step = selection.stepIndex >= 0 ? cell?.steps[selection.stepIndex] : undefined;
            return (
              <DetailPanel
                selection={selection}
                step={step}
                conn={cell?.conn}
                onClose={handleCloseDetail}
              />
            );
          })()}
        </>
      )}

      {runError && (
        <div className="run-error">
          <p>{runError}</p>
        </div>
      )}
    </div>
  );
}

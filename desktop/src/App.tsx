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

/**
 * 装载失败的工作区也会返回一个视图（原因在 warnings 里），而 Go 的 nil 切片
 * 序列化成 JSON null。界面必须在工作区有问题时照常打开并说清哪个文件坏了，
 * 所以这些切片在进入状态之前就归一到 []，而不是让每个消费点各自提防。
 */
function normalizeWorkspace(ws: WorkspaceView): WorkspaceView {
  return {
    ...ws,
    targets: ws.targets ?? [],
    suites: ws.suites ?? [],
    cases: ws.cases ?? [],
    warnings: ws.warnings ?? [],
  };
}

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
  const [recent, setRecent] = useState<string[]>([]);
  const [openError, setOpenError] = useState<string | null>(null);
  const [opening, setOpening] = useState(false);

  // 进度事件在后台 goroutine 里发出，整个会话期间都要订阅着。
  useEffect(() => {
    const offEvent = events.run.on((ev) => dispatch({ type: "event", event: ev }));
    const offDone = events.runDone.on((report) => dispatch({ type: "done", report }));
    return () => {
      offEvent();
      offDone();
    };
  }, []);

  // 最近打开列表是空状态里唯一的「不用再翻一次目录」的出路。
  useEffect(() => {
    void API.recent()
      .then(setRecent)
      .catch(() => setRecent([]));
  }, []);

  // 打开一个工作区。上一轮的勾选、参数、巡检和泳道都属于上一个工作区，
  // 留着它们就是让界面在两个工作区的数据上同时作结论。
  const openWorkspace = useCallback(async (dir: string) => {
    setOpening(true);
    setOpenError(null);
    try {
      const ws = normalizeWorkspace(await API.open(dir));
      setSelectedCases(new Set());
      setSelectedTargets(new Set());
      setUnlockedTargets(new Set());
      setInputValues({});
      setCheckGroups([]);
      setSelection(null);
      setRunError(null);
      dispatch({ type: "reset" });
      setWorkspace(ws);
      setRecent(await API.recent().catch(() => []));
    } catch (e) {
      setOpenError(e instanceof Error ? e.message : String(e));
    } finally {
      setOpening(false);
    }
  }, []);

  const handlePickWorkspace = useCallback(async () => {
    setOpenError(null);
    try {
      const dir = await API.pickWorkspace();
      // 空字符串表示用户取消了选择，不是错误。
      if (dir) await openWorkspace(dir);
    } catch (e) {
      setOpenError(e instanceof Error ? e.message : String(e));
    }
  }, [openWorkspace]);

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
          const refreshed = normalizeWorkspace(await API.open(workspace.dir));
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

  const handleCancelCheck = useCallback(() => {
    void API.cancelCheck();
  }, []);

  // 空状态就是应用的第一屏，也是唯一的入口：没有它，workspace 永远停在 null。
  if (!workspace) {
    return (
      <div className="shell welcome">
        <h1>Buoy</h1>
        <p className="welcome-lead">
          打开一个工作区开始。工作区是一个文件夹，里面放着描述部署目标的
          targets.yaml 和存放用例的 suites 目录。
        </p>
        <button
          className="open-workspace-button"
          onClick={handlePickWorkspace}
          disabled={opening}
          data-testid="open-workspace"
        >
          {opening ? "打开中…" : "选择工作区文件夹…"}
        </button>

        {recent.length > 0 && (
          <div className="recent">
            <h2>最近打开</h2>
            <ul className="recent-list">
              {recent.map((dir) => (
                <li key={dir}>
                  <button
                    className="recent-item"
                    onClick={() => void openWorkspace(dir)}
                    disabled={opening}
                    title={dir}
                  >
                    {dir}
                  </button>
                </li>
              ))}
            </ul>
          </div>
        )}

        {openError && (
          <div className="run-error">
            <p>{openError}</p>
          </div>
        )}
      </div>
    );
  }

  const canRun = selectedCases.size > 0 && selectedTargets.size > 0;

  return (
    <div className="shell">
      <header className="shell-header">
        <h1>{workspace.name}</h1>
        <button
          className="switch-workspace-button"
          onClick={handlePickWorkspace}
          disabled={opening}
          data-testid="switch-workspace"
        >
          切换工作区…
        </button>
      </header>

      {openError && (
        <div className="run-error">
          <p>{openError}</p>
        </div>
      )}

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
        {/* 巡检会悬在一个黑洞主机上远超连接超时。没有取消，这一区就是
            「进得去出不来」：唯一的控件被禁用，用户只能杀掉应用。 */}
        {checkRunning && (
          <button
            className="check-cancel-button"
            onClick={handleCancelCheck}
            data-testid="cancel-check"
          >
            取消巡检
          </button>
        )}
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
          {selection && (
            <DetailPanel
              selection={selection}
              cell={run.targets[selection.targetID]?.cases[selection.caseID]}
              running={run.running}
              onClose={handleCloseDetail}
            />
          )}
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

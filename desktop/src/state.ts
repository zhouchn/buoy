import type { CaseRun, ConnResult, Event, RunReport, Status, StepRun, Summary } from "./mygo";

// ---------------------------------------------------------------------------
// 视图状态
//
// 这里只做一件事：把引擎发来的值放到它自己那一格里。状态不自己推，计数也只是把
// 事件给的 CaseRun.Status 数一遍——live 视图和最终报告渲染的是同一批值，二者给出
// 不同结论在构造上就不可能发生。
//
// 格子是二维的：(目标, 用例)。一个目标跑多个用例时，每个用例的 StepIndex 都从 0
// 重新开始(见 core/engine/run.go 的 per-case 循环)，所以按目标拉平成一条 steps
// 会让后一个用例的步骤盖在前一个的前几格上，而前一个用例多出来的尾巴还留在后面
// ——拼出一条谁也没跑过的步骤表。那不是丢数据，是造数据。
// ---------------------------------------------------------------------------

/** One (target, case) cell. */
export type CaseLane = {
  caseID: string;
  /**
   * 连接层结果。只有真正拨过号才有：预检、参数、凭证、wait.topic 这些拨号之前
   * 就失败的路径，以及受保护未解锁的目标，都没有 Connected 事件，这里会一直是
   * undefined。格子不能等它才肯渲染。拨号前就失败的原因在 run.Connection 里。
   */
  conn?: ConnResult;
  /** 按 StepIndex 落位；还没到的位置是 undefined。 */
  steps: (StepRun | undefined)[];
  /**
   * CaseFinished 带来的那个 CaseRun，整个存着——状态、Note、连接层错误、耗时
   * 都在里面，和最终报告里的是同一个值。摘要也是数它的 Status。
   */
  run?: CaseRun;
};

/** One target's lane: its labels plus one cell per case. */
export type TargetState = {
  targetID: string;
  /** 区域/环境等分类信息。只有 CaseFinished 带得到，所以一开始是空的。 */
  labels: Record<string, string>;
  finished: boolean;
  cases: Record<string, CaseLane>;
};

/** The whole live view of one run. */
export type RunState = {
  targets: Record<string, TargetState>;
  summary: Summary;
  running: boolean;
};

/** Actions a component may dispatch into runReducer. */
export type RunAction =
  | { type: "start" }
  | { type: "event"; event: Event }
  | { type: "done"; report: RunReport }
  | { type: "reset" };

const emptySummary: Summary = {
  Total: 0,
  Passed: 0,
  Failed: 0,
  TimedOut: 0,
  Errored: 0,
  Blocked: 0,
};

export const initialState: RunState = {
  targets: {},
  summary: emptySummary,
  running: false,
};

/** 一次运行的起点：上一轮的格子全部丢掉，而不是叠在上面。 */
export function startRun(): RunState {
  return { ...initialState, running: true };
}

// Status -> Summary 的桶。缺项（skipped 以及 core 以后新加的状态）只计入 Total，
// 和 Go 侧 summarize 的约定一致：Total 永远等于各桶之和加上未分类项。
const bucketOf: Partial<Record<Status, keyof Summary>> = {
  pass: "Passed",
  fail: "Failed",
  timeout: "TimedOut",
  error: "Errored",
  blocked: "Blocked",
};

/**
 * 摘要是把每个格子的 CaseRun.Status 数一遍，不是累加计数器。格子按
 * (目标, 用例) 定位，所以 Emit 重试把同一条 CaseFinished 送两遍也只覆盖同一格，
 * 计数不会翻倍。
 */
function summarize(targets: Record<string, TargetState>): Summary {
  const s: Summary = { ...emptySummary };
  for (const target of Object.values(targets)) {
    for (const cell of Object.values(target.cases)) {
      if (!cell.run) continue;
      s.Total++;
      const bucket = bucketOf[cell.run.Status];
      if (bucket) s[bucket]++;
    }
  }
  return s;
}

function emptyTarget(targetID: string): TargetState {
  return { targetID, labels: {}, finished: false, cases: {} };
}

function emptyCase(caseID: string): CaseLane {
  return { caseID, steps: [] };
}

function updateTarget(s: RunState, targetID: string, patch: Partial<TargetState>): RunState {
  const target = s.targets[targetID] ?? emptyTarget(targetID);
  return { ...s, targets: { ...s.targets, [targetID]: { ...target, ...patch } } };
}

function updateCase(
  s: RunState,
  targetID: string,
  caseID: string,
  patch: (cell: CaseLane) => Partial<CaseLane>
): RunState {
  const target = s.targets[targetID] ?? emptyTarget(targetID);
  const cell = target.cases[caseID] ?? emptyCase(caseID);
  return updateTarget(s, targetID, {
    cases: { ...target.cases, [caseID]: { ...cell, ...patch(cell) } },
  });
}

/** Places a step at its own index, growing the cell with holes as needed. */
function placeStep(cell: CaseLane, index: number, run: StepRun): (StepRun | undefined)[] {
  const steps = cell.steps.slice();
  while (steps.length <= index) steps.push(undefined);
  steps[index] = run;
  return steps;
}

/**
 * mergeSteps 把 CaseRun 里的权威步骤列表并回稀疏的实时列表。按索引覆盖，
 * 报告优先。
 *
 * 没有这一步，任何一条没抵达的 StepFinished 都会在泳道里留下一个永久的空洞
 * ——在运行结束之后、真相已知之后：摘要说失败 1，泳道里没有失败的步骤，
 * 详情面板永远显示「步骤数据加载中…」。而权威列表当时就在手里。
 * 实时视图与最终报告被允许不一致的地方只有这一处，这里把它关掉。
 */
function mergeSteps(
  existing: (StepRun | undefined)[],
  authoritative: StepRun[] | null | undefined
): (StepRun | undefined)[] {
  if (!authoritative || authoritative.length === 0) return existing;
  const steps = existing.slice();
  while (steps.length < authoritative.length) steps.push(undefined);
  for (let i = 0; i < authoritative.length; i++) steps[i] = authoritative[i];
  return steps;
}

/** Folds the CaseRun a CaseFinished (or the final report) carries onto its cell. */
function applyCase(s: RunState, c: CaseRun): RunState {
  const target = s.targets[c.TargetID] ?? emptyTarget(c.TargetID);
  const labelled = updateTarget(s, c.TargetID, { labels: c.TargetLabels ?? target.labels });
  const next = updateCase(labelled, c.TargetID, c.CaseID, (cell) => ({
    run: c,
    steps: mergeSteps(cell.steps, c.Steps),
  }));
  return { ...next, summary: summarize(next.targets) };
}

/**
 * reduce folds one engine event onto the view state. Pure.
 *
 * 事件由 Go 侧串行发射，但这里一律按事件自带的键落位（格子按 TargetID + CaseID、
 * 步骤按 StepIndex），不依赖到达顺序，也不要求 TargetStarted 先到。
 */
export function reduce(s: RunState, e: Event): RunState {
  switch (e.Kind) {
    case "target_started":
      // 已经有泳道就什么都不做：重放不该抹掉先到的格子。
      return s.targets[e.TargetID] ? s : updateTarget(s, e.TargetID, {});

    case "connected": {
      const conn = e.Conn;
      return conn ? updateCase(s, e.TargetID, e.CaseID, () => ({ conn })) : s;
    }

    case "step_finished": {
      const run = e.Step;
      if (!run || e.StepIndex < 0) return s;
      return updateCase(s, e.TargetID, e.CaseID, (cell) => ({
        steps: placeStep(cell, e.StepIndex, run),
      }));
    }

    case "case_finished":
      return e.Case ? applyCase(s, e.Case) : s;

    case "target_finished":
      if (s.targets[e.TargetID]?.finished) return s;
      return updateTarget(s, e.TargetID, { finished: true });

    default:
      // core 以后加了新的 EventKind 不该让旧界面崩，也不该让它乱动。
      return s;
  }
}

/**
 * finishRun reconciles the view against the run's final report. Pure.
 *
 * 报告是权威：拼错的目标 ID 一条事件都没发过，却仍然出现在 Cases 里，
 * 只有在这里才能长出格子。摘要也直接取报告的，不再自己数。
 */
export function finishRun(s: RunState, report: RunReport): RunState {
  let next = s;
  for (const c of report.Cases ?? []) {
    next = applyCase(next, c);
  }

  // 运行结束了，没有泳道还能在跑。
  const targets: Record<string, TargetState> = {};
  for (const [id, target] of Object.entries(next.targets)) {
    targets[id] = target.finished ? target : { ...target, finished: true };
  }

  return { ...next, targets, summary: report.Summary, running: false };
}

/** The reducer a component hands to useReducer. */
export function runReducer(s: RunState, a: RunAction): RunState {
  switch (a.type) {
    case "start":
      return startRun();
    case "event":
      return reduce(s, a.event);
    case "done":
      return finishRun(s, a.report);
    case "reset":
      return initialState;
  }
}

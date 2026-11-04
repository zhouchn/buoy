import type { CaseRun, ConnResult, Event, RunReport, Status, StepRun, Summary } from "./mygo";

// ---------------------------------------------------------------------------
// 视图状态
//
// 这里只做一件事：把引擎发来的值放到泳道上。状态不自己推，计数也只是把事件
// 给的 Status 数一遍——live 视图和最终报告渲染的是同一批值，二者给出不同结论
// 在构造上就不可能发生。
// ---------------------------------------------------------------------------

/** One target's lane. */
export type TargetState = {
  targetID: string;
  /** 区域/环境等分类信息。只有 CaseFinished 带得到，所以一开始是空的。 */
  labels: Record<string, string>;
  /**
   * 连接层结果。只有真正拨过号才有：预检、参数、凭证、wait.topic 这些
   * 拨号之前就失败的路径，以及受保护未解锁的目标，都没有 Connected 事件，
   * 这里会一直是 undefined。泳道不能等它才肯渲染。
   */
  conn?: ConnResult;
  /** 按 StepIndex 落位；还没到的位置是 undefined。 */
  steps: (StepRun | undefined)[];
  /** 来自 CaseFinished 的 CaseRun.Status，不是从 steps 推出来的。 */
  status?: Status;
  finished: boolean;
};

/** The whole live view of one run. */
export type RunState = {
  targets: Record<string, TargetState>;
  /**
   * 每个（目标、用例）最后一次 CaseFinished 给出的状态。summary 由它数出来，
   * 所以 Emit 重试把同一条事件送两遍也不会让计数翻倍。
   */
  caseStatus: Record<string, Status>;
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
  caseStatus: {},
  summary: emptySummary,
  running: false,
};

/** 一次运行的起点：上一轮的泳道全部丢掉，而不是叠在上面。 */
export function startRun(): RunState {
  return { ...initialState, running: true };
}

// Status -> Summary 的桶。缺项(skipped 以及 core 以后新加的状态)只计入
// Total，和 Go 侧 summarize 的约定一致：Total 永远等于各桶之和加上未分类项。
const bucketOf: Partial<Record<Status, keyof Summary>> = {
  pass: "Passed",
  fail: "Failed",
  timeout: "TimedOut",
  error: "Errored",
  blocked: "Blocked",
};

function summarize(caseStatus: Record<string, Status>): Summary {
  const s: Summary = { ...emptySummary };
  for (const status of Object.values(caseStatus)) {
    s.Total++;
    const bucket = bucketOf[status];
    if (bucket) s[bucket]++;
  }
  return s;
}

function caseKey(targetID: string, caseID: string): string {
  return `${targetID}\u0000${caseID}`;
}

function emptyLane(targetID: string): TargetState {
  return { targetID, labels: {}, steps: [], finished: false };
}

function laneOf(s: RunState, targetID: string): TargetState {
  return s.targets[targetID] ?? emptyLane(targetID);
}

function withLane(s: RunState, targetID: string, patch: Partial<TargetState>): RunState {
  return {
    ...s,
    targets: { ...s.targets, [targetID]: { ...laneOf(s, targetID), ...patch } },
  };
}

/** Places a step at its own index, growing the lane with holes as needed. */
function placeStep(lane: TargetState, index: number, run: StepRun): (StepRun | undefined)[] {
  const steps = lane.steps.slice();
  while (steps.length <= index) steps.push(undefined);
  steps[index] = run;
  return steps;
}

/** Folds the CaseRun a CaseFinished (or the final report) carries onto a lane. */
function applyCase(s: RunState, c: CaseRun): RunState {
  const lane = laneOf(s, c.TargetID);
  const next = withLane(s, c.TargetID, {
    labels: c.TargetLabels ?? lane.labels,
    status: c.Status,
  });
  const caseStatus = { ...s.caseStatus, [caseKey(c.TargetID, c.CaseID)]: c.Status };
  return { ...next, caseStatus, summary: summarize(caseStatus) };
}

/**
 * reduce folds one engine event onto the view state. Pure.
 *
 * 事件由 Go 侧串行发射，但这里一律按事件自带的键落位(目标按 TargetID、
 * 步骤按 StepIndex)，不依赖到达顺序，也不要求 TargetStarted 先到。
 */
export function reduce(s: RunState, e: Event): RunState {
  switch (e.Kind) {
    case "target_started":
      // 已经有泳道就什么都不做：重放不该抹掉先到的步骤。
      return s.targets[e.TargetID] ? s : withLane(s, e.TargetID, {});

    case "connected":
      return e.Conn ? withLane(s, e.TargetID, { conn: e.Conn }) : s;

    case "step_finished":
      if (!e.Step || e.StepIndex < 0) return s;
      return withLane(s, e.TargetID, {
        steps: placeStep(laneOf(s, e.TargetID), e.StepIndex, e.Step),
      });

    case "case_finished":
      return e.Case ? applyCase(s, e.Case) : s;

    case "target_finished":
      if (s.targets[e.TargetID]?.finished) return s;
      return withLane(s, e.TargetID, { finished: true });

    default:
      // core 以后加了新的 EventKind 不该让旧界面崩，也不该让它乱动。
      return s;
  }
}

/**
 * finishRun reconciles the view against the run's final report. Pure.
 *
 * 报告是权威：拼错的目标 ID 一条事件都没发过，却仍然出现在 Cases 里，
 * 只有在这里才能长出泳道。摘要也直接取报告的，不再自己数。
 */
export function finishRun(s: RunState, report: RunReport): RunState {
  let next: RunState = { ...s, caseStatus: {} };
  for (const c of report.Cases ?? []) {
    next = applyCase(next, c);
  }

  // 运行结束了，没有泳道还能在跑。
  const targets: Record<string, TargetState> = {};
  for (const [id, lane] of Object.entries(next.targets)) {
    targets[id] = lane.finished ? lane : { ...lane, finished: true };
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

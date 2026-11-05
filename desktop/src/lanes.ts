import type { Status } from "./mygo";
import type { CaseLane } from "./state";

/**
 * SegmentStatus 是段的显示状态。它比引擎的 Status 多两个值，因为泳道要表达
 * 引擎从不表达的东西：「还不知道」。它和引擎的 Skipped（引擎决定不跑）是相反
 * 的两个结论，按 class 或 data- 属性查询的工具必须分得开。
 */
export type SegmentStatus = Status | "pending";

/** One visual segment on the swimlane timeline. */
export type Segment = {
  stepIndex: number;
  x: number;
  width: number;
  status: SegmentStatus;
  label: string;
  /** True for the currently-executing trailing segment of a running lane. */
  running?: boolean;
};

/** Minimum pixel width so a zero-elapsed segment is still clickable. */
const MIN_PX = 4;

/**
 * layout turns one (target, case) lane into positioned segments on a shared
 * time axis. Pure — no DOM, no side effects.
 *
 * 连接段永远画得出来。这是两层结论的下半层：拨号失败、凭证解析失败、协议预检
 * 失败、参数渲染失败，以及被保护未解锁的目标，全都没有业务步骤可画，但它们
 * 恰恰是用户最需要点开的那一格——失败原因就在 conn.Error 里。只画业务段就等于
 * 渲染出一条有名字的空白泳道：摘要说「错误 1」，而没有任何可点的东西。
 *
 * @param lane   One CaseLane from the state tree.
 * @param axisMs Total duration of the shared axis in milliseconds.
 * @param pxPerMs Pixels per millisecond (shared across all lanes).
 * @returns Positioned segments; empty only when nothing at all is known yet.
 */
export function layout(lane: CaseLane, axisMs: number, pxPerMs: number): Segment[] {
  // 拨号真的发生过时，结果在 lane.conn（Connected 事件）里。拨号之前就失败的
  // 路径和被阻塞的目标没有 Connected 事件，结论只在最终的 run.Connection 里。
  //
  // 读 run.Connection 的 .Status / .Error 是安全的；.Elapsed 不是——被阻塞的
  // 目标那里是非零值，而它从未拨过号。这条段因此按整条轴画满，而不是按一个
  // 根本不存在的耗时画。
  const dialed = lane.conn !== undefined;
  const conn = lane.conn ?? lane.run?.Connection;
  if (!conn) return [];

  const safePx = (ms: number): number => {
    const v = ms * pxPerMs;
    return Number.isFinite(v) ? v : 0;
  };

  const segments: Segment[] = [];

  // Connection segment (stepIndex = -1) — always present.
  const connMs = dialed ? conn.Elapsed : 0;
  const connWidth = dialed ? safePx(connMs) : safePx(axisMs);
  segments.push({
    stepIndex: -1,
    x: 0,
    width: Math.max(connWidth, MIN_PX),
    status: conn.Status,
    label: "连接",
  });

  // 连接层没有成功就不画业务段：引擎一个步骤都没跑过，画出来的只会是
  // 「这一步通过了」的形状。T8 的「连接层失败的目标不产生任何步骤段」说的
  // 正是这个，它对步骤段成立，对连接段不成立。
  if (conn.Status !== "pass") return segments;

  let cursorMs = connMs;
  // Extra pixel offset accumulated from hole placeholders (whose elapsed is
  // unknown, so they only occupy pixel space, not timeline space).
  let holePxOffset = 0;

  // Step segments — steps is sparse; holes get a placeholder.
  for (let i = 0; i < lane.steps.length; i++) {
    const step = lane.steps[i];
    const x = safePx(cursorMs) + holePxOffset;

    if (step === undefined) {
      // Hole: step not yet received. Show a minimum-width placeholder so later
      // segments are not collapsed leftward.
      segments.push({
        stepIndex: i,
        x,
        width: MIN_PX,
        status: "pending", // 还不知道——不是引擎决定跳过，也不是通过
        label: "",
        running: true,
      });
      holePxOffset += MIN_PX;
      continue;
    }

    const w = safePx(step.Elapsed);
    segments.push({
      stepIndex: i,
      x,
      width: Math.max(w, MIN_PX),
      status: step.Status,
      label: step.Name,
    });
    cursorMs += step.Elapsed;
  }

  // Running tail: if the case hasn't finished, append a growing segment.
  if (!lane.run) {
    const x = safePx(cursorMs) + holePxOffset;
    const remainMs = Math.max(axisMs - cursorMs, 0);
    const w = safePx(remainMs);
    segments.push({
      stepIndex: lane.steps.length,
      x,
      width: Math.max(w, MIN_PX),
      status: "pending", // 正在跑，结论还没有
      label: "",
      running: true,
    });
  }

  return segments;
}

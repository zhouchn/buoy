import { describe, test, expect } from "vitest";
import { layout, type Segment } from "./lanes";
import type { CaseLane } from "./state";
import type { ConnResult, StepRun, Status } from "./mygo";

function makeConn(over: Partial<ConnResult> = {}): ConnResult {
  return {
    TargetID: "t1",
    Connected: true,
    Subscribed: true,
    Elapsed: 50,
    Status: "pass",
    Error: "",
    Detail: "",
    ...over,
  };
}

function makeStep(name: string, elapsed: number, status: Status = "pass"): StepRun {
  return {
    Name: name,
    Sent: null,
    Received: null,
    Assertions: [],
    Elapsed: elapsed,
    Status: status,
    Error: "",
    Detail: "",
    SkippedUndecodable: 0,
  };
}

function makeLane(over: Partial<CaseLane> = {}): CaseLane {
  return { caseID: "c1", steps: [], ...over };
}

describe("layout", () => {
  test("段的 x 为前序步骤耗时之和，width 正比于本步耗时", () => {
    const lane = makeLane({
      conn: makeConn({ Elapsed: 20 }),
      steps: [makeStep("发送指令", 100), makeStep("验证响应", 200)],
    });
    const segs = layout(lane, 320, 2);

    // Connection segment: x=0, width=20*2=40
    const connSeg = segs.find((s) => s.stepIndex === -1)!;
    expect(connSeg.x).toBe(0);
    expect(connSeg.width).toBe(40);

    // Step 0: x = 20*2 = 40, width = 100*2 = 200
    const s0 = segs.find((s) => s.stepIndex === 0)!;
    expect(s0.x).toBe(40);
    expect(s0.width).toBe(200);

    // Step 1: x = (20+100)*2 = 240, width = 200*2 = 400
    const s1 = segs.find((s) => s.stepIndex === 1)!;
    expect(s1.x).toBe(240);
    expect(s1.width).toBe(400);
  });

  test("同一时间轴下，耗时长的目标的总宽度更大", () => {
    const fast = makeLane({
      conn: makeConn({ Elapsed: 10 }),
      steps: [makeStep("步骤A", 80)],
    });
    const slow = makeLane({
      conn: makeConn({ Elapsed: 40 }),
      steps: [makeStep("步骤A", 400)],
    });
    const axisMs = 440;
    const pxPerMs = 1;

    const fastSegs = layout(fast, axisMs, pxPerMs);
    const slowSegs = layout(slow, axisMs, pxPerMs);

    const totalWidth = (segs: Segment[]) =>
      segs.reduce((sum, s) => sum + s.width, 0);

    expect(totalWidth(slowSegs)).toBeGreaterThan(totalWidth(fastSegs));
  });

  test("零耗时步骤仍有最小可见宽度", () => {
    const lane = makeLane({
      conn: makeConn({ Elapsed: 0 }),
      steps: [makeStep("瞬时步骤", 0)],
    });
    const segs = layout(lane, 100, 2);
    // Even with 0 elapsed, every segment must have positive width
    for (const s of segs) {
      expect(s.width).toBeGreaterThan(0);
    }
  });

  test("运行中的目标末尾有一个未完成段", () => {
    // No `run` means the case hasn't finished → it's running
    const lane = makeLane({
      conn: makeConn({ Elapsed: 10 }),
      steps: [makeStep("已完成", 50)],
      // no `run` → still running
    });
    const axisMs = 200;
    const segs = layout(lane, axisMs, 1);

    const runningSeg = segs.find((s) => s.running);
    expect(runningSeg).toBeDefined();
    // The running segment should start after connection + step 0
    expect(runningSeg!.x).toBe(60);
    // Its width fills toward the axis end
    expect(runningSeg!.width).toBe(140);
  });

  // C1：连接层失败不产生任何*步骤*段——但连接段必须永远画得出来。
  // 只画业务段会渲染出一条有名字的空白泳道：摘要说「错误 1」，而用户没有
  // 任何可点的东西，失败原因就在一个字段之外却从未被渲染。
  test("连接层失败只抑制步骤段，连接段仍然可点", () => {
    // conn undefined → connection-layer failure (blocked or pre-dial failure)
    const blocked = makeLane({
      conn: undefined,
      steps: [],
      run: {
        TargetID: "t1",
        TargetLabels: {},
        CaseID: "c1",
        Connection: makeConn({ Connected: false, Status: "error", Error: "auth failed" }),
        Steps: [],
        Status: "blocked",
        Elapsed: 5,
        Note: "",
      },
    });
    const blockedSegs = layout(blocked, 1000, 1);
    expect(blockedSegs.filter((s) => s.stepIndex >= 0)).toEqual([]);
    expect(blockedSegs).toHaveLength(1);
    expect(blockedSegs[0].stepIndex).toBe(-1);
    expect(blockedSegs[0].status).toBe("error");
    // 没拨过号，耗时未知：这一段按整条轴画满，而不是按一个不存在的耗时画。
    expect(blockedSegs[0].width).toBe(1000);

    // conn exists but Connected false + status error → also connection-layer failure
    const errorConn = makeLane({
      conn: makeConn({ Connected: false, Status: "error", Error: "refused" }),
      steps: [],
    });
    const errorSegs = layout(errorConn, 1000, 1);
    expect(errorSegs.filter((s) => s.stepIndex >= 0)).toEqual([]);
    expect(errorSegs).toHaveLength(1);
    expect(errorSegs[0].status).toBe("error");
    expect(errorSegs[0].width).toBeGreaterThan(0);

    // conn exists but Connected false + status timeout → connection-layer failure
    const timedOut = makeLane({
      conn: makeConn({ Connected: false, Status: "timeout", Elapsed: 5000 }),
      steps: [],
    });
    const timedOutSegs = layout(timedOut, 1000, 1);
    expect(timedOutSegs.filter((s) => s.stepIndex >= 0)).toEqual([]);
    expect(timedOutSegs).toHaveLength(1);
    expect(timedOutSegs[0].status).toBe("timeout");

    // conn exists but Connected false + status fail → connection-layer failure
    const refused = makeLane({
      conn: makeConn({ Connected: false, Status: "fail" }),
      steps: [],
    });
    const refusedSegs = layout(refused, 1000, 1);
    expect(refusedSegs.filter((s) => s.stepIndex >= 0)).toEqual([]);
    expect(refusedSegs).toHaveLength(1);
    expect(refusedSegs[0].status).toBe("fail");
  });

  // 什么都还不知道的格子（连 CaseFinished 都没到）才是真的无段可画。
  test("连一条结论都没有的格子不画任何段", () => {
    expect(layout(makeLane({ conn: undefined, steps: [] }), 1000, 1)).toEqual([]);
  });

  test("axisMs 为 0 时不产生 NaN 或 Infinity", () => {
    const lane = makeLane({
      conn: makeConn({ Elapsed: 0 }),
      steps: [makeStep("步骤X", 0)],
    });
    const segs = layout(lane, 0, 0);
    for (const s of segs) {
      expect(Number.isFinite(s.x)).toBe(true);
      expect(Number.isFinite(s.width)).toBe(true);
      expect(s.width).toBeGreaterThan(0); // min width still applies
    }
  });

  test("共享时间轴保证耗时比例真实反映在总宽度比例中", () => {
    // Two targets with very different durations, same shared axis & scale.
    // If pxPerMs were computed per-lane, both bars would fill the same width
    // and the view would be worthless. Only a shared scale preserves the ratio.
    const fast = makeLane({
      conn: makeConn({ Elapsed: 5 }),
      steps: [makeStep("快步骤", 45)],
      run: {
        TargetID: "t1", TargetLabels: {}, CaseID: "c1",
        Connection: makeConn({ Elapsed: 5 }),
        Steps: [makeStep("快步骤", 45)],
        Status: "pass", Elapsed: 50, Note: "",
      },
    });
    const slow = makeLane({
      conn: makeConn({ Elapsed: 20 }),
      steps: [makeStep("慢步骤", 980)],
      run: {
        TargetID: "t2", TargetLabels: {}, CaseID: "c1",
        Connection: makeConn({ Elapsed: 20 }),
        Steps: [makeStep("慢步骤", 980)],
        Status: "pass", Elapsed: 1000, Note: "",
      },
    });

    // The caller computes these once for all lanes — that is the invariant.
    const axisMs = 1000; // max of (50, 1000)
    const barPx = 600;
    const pxPerMs = barPx / axisMs;

    const fastSegs = layout(fast, axisMs, pxPerMs);
    const slowSegs = layout(slow, axisMs, pxPerMs);

    const totalWidth = (segs: Segment[]) => segs.reduce((sum, s) => sum + s.width, 0);
    const fastW = totalWidth(fastSegs);
    const slowW = totalWidth(slowSegs);

    // The slow target is 20x the fast target. With a shared axis, the ratio
    // of total widths must be roughly proportional. A per-lane scale would
    // make them equal-ish — this assertion catches that.
    expect(slowW / fastW).toBeGreaterThan(10);
  });

  test("稀疏 steps 数组不崩溃，不吞掉空洞", () => {
    // steps[1] is a hole
    const steps: (StepRun | undefined)[] = [
      makeStep("步骤0", 100),
      undefined,
      makeStep("步骤2", 50),
    ];
    const lane = makeLane({ conn: makeConn({ Elapsed: 10 }), steps });
    const segs = layout(lane, 500, 1);

    // Step 2 must exist at stepIndex 2
    const s2 = segs.find((s) => s.stepIndex === 2);
    expect(s2).toBeDefined();

    // Step 0 must exist
    const s0 = segs.find((s) => s.stepIndex === 0);
    expect(s0).toBeDefined();

    // 空洞是「还不知道」，不能和引擎真正的 Skipped（引擎决定不跑）同名——
    // 按 class 或 data- 属性查询的工具分不清这相反的两个结论。
    const hole = segs.find((s) => s.stepIndex === 1);
    expect(hole).toBeDefined();
    expect(hole!.width).toBeGreaterThan(0);
    expect(hole!.status).toBe("pending");
    expect(hole!.status).not.toBe("skipped");

    // Step 2's x must be greater than step 0's x + step 0's width
    // (the hole is between them, so step 2 can't start right after step 0)
    expect(s2!.x).toBeGreaterThan(s0!.x + s0!.width);
  });
});

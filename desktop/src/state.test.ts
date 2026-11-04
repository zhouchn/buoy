import { describe, test, expect } from "vitest";
import type { CaseRun, ConnResult, Event, StepRun, Status } from "./mygo";
import { initialState, reduce, startRun, finishRun } from "./state";

// ---------------------------------------------------------------------------
// Fixtures
// ---------------------------------------------------------------------------

function step(name: string, status: Status, elapsed = 0): StepRun {
  return {
    Name: name,
    Sent: null,
    Received: null,
    Assertions: [],
    Elapsed: elapsed,
    Status: status,
    Error: "",
    SkippedUndecodable: 0,
  };
}

function conn(targetID: string, status: Status, elapsed: number): ConnResult {
  return {
    TargetID: targetID,
    Connected: status === "pass",
    Subscribed: status === "pass",
    Elapsed: elapsed,
    Status: status,
    Error: "",
  };
}

function caseRun(
  targetID: string,
  caseID: string,
  status: Status,
  over: Partial<CaseRun> = {}
): CaseRun {
  return {
    TargetID: targetID,
    TargetLabels: { site: "harbor", tier: "alpha" },
    CaseID: caseID,
    Connection: conn(targetID, status === "blocked" ? "blocked" : "pass", 12),
    Steps: [],
    Status: status,
    Elapsed: 0,
    Note: "",
    ...over,
  };
}

function ev(over: Partial<Event> & Pick<Event, "Kind">): Event {
  return {
    TargetID: "",
    CaseID: "",
    StepIndex: 0,
    Step: null,
    Case: null,
    Conn: null,
    ...over,
  };
}

const started = (targetID: string) => ev({ Kind: "target_started", TargetID: targetID });

/** Folds a whole event sequence onto the initial state. */
function play(...events: Event[]) {
  return events.reduce(reduce, startRun());
}

// ---------------------------------------------------------------------------

describe("reduce", () => {
  test("TargetStarted 建出一条处于运行中的泳道", () => {
    const s = play(started("harbor-a"));

    expect(Object.keys(s.targets)).toEqual(["harbor-a"]);
    const lane = s.targets["harbor-a"];
    expect(lane.targetID).toBe("harbor-a");
    expect(lane.finished).toBe(false);
    expect(lane.status).toBeUndefined();
    expect(lane.conn).toBeUndefined();
    expect(lane.steps).toEqual([]);
    expect(s.running).toBe(true);
  });

  test("Connected 把连接结果挂到泳道上，连接耗时来自事件", () => {
    const c = conn("harbor-a", "pass", 42);
    const s = play(started("harbor-a"), ev({ Kind: "connected", TargetID: "harbor-a", Conn: c }));

    expect(s.targets["harbor-a"].conn).toEqual(c);
    expect(s.targets["harbor-a"].conn?.Elapsed).toBe(42);
  });

  test("StepFinished 按 StepIndex 落位，而不是按到达顺序追加", () => {
    // 索引 2 先到、索引 0 后到。按到达顺序 push 会把它们排成 [2, 0]。
    const third = step("third", "pass");
    const first = step("first", "pass");
    const s = play(
      started("harbor-a"),
      ev({ Kind: "step_finished", TargetID: "harbor-a", StepIndex: 2, Step: third }),
      ev({ Kind: "step_finished", TargetID: "harbor-a", StepIndex: 0, Step: first })
    );

    const steps = s.targets["harbor-a"].steps;
    expect(steps.length).toBe(3);
    expect(steps[0]).toEqual(first);
    expect(steps[1]).toBeUndefined();
    expect(steps[2]).toEqual(third);
  });

  test("CaseFinished 的 Status 覆盖由步骤推出的状态", () => {
    // 每一步都是 pass，自己推只能推出 pass；引擎却判定为 error
    // （例如断言求值失败后补的收尾）。泳道必须用事件给的那个值。
    const s = play(
      started("harbor-a"),
      ev({ Kind: "step_finished", TargetID: "harbor-a", StepIndex: 0, Step: step("a", "pass") }),
      ev({ Kind: "step_finished", TargetID: "harbor-a", StepIndex: 1, Step: step("b", "pass") }),
      ev({
        Kind: "case_finished",
        TargetID: "harbor-a",
        CaseID: "c1",
        Case: caseRun("harbor-a", "c1", "error"),
      })
    );

    expect(s.targets["harbor-a"].status).toBe("error");
    expect(s.summary.Errored).toBe(1);
    expect(s.summary.Passed).toBe(0);
  });

  test("TargetFinished 把该泳道标记为结束", () => {
    const s = play(started("harbor-a"), ev({ Kind: "target_finished", TargetID: "harbor-a" }));

    expect(s.targets["harbor-a"].finished).toBe(true);
  });

  test("摘要计数等于各 CaseFinished 的状态分布", () => {
    const s = play(
      started("harbor-a"),
      started("harbor-b"),
      ev({
        Kind: "case_finished",
        TargetID: "harbor-a",
        CaseID: "c1",
        Case: caseRun("harbor-a", "c1", "pass"),
      }),
      ev({
        Kind: "case_finished",
        TargetID: "harbor-a",
        CaseID: "c2",
        Case: caseRun("harbor-a", "c2", "timeout"),
      }),
      ev({
        Kind: "case_finished",
        TargetID: "harbor-b",
        CaseID: "c1",
        Case: caseRun("harbor-b", "c1", "fail"),
      }),
      ev({
        Kind: "case_finished",
        TargetID: "harbor-b",
        CaseID: "c2",
        Case: caseRun("harbor-b", "c2", "pass"),
      })
    );

    expect(s.summary).toEqual({
      Total: 4,
      Passed: 2,
      Failed: 1,
      TimedOut: 1,
      Errored: 0,
      Blocked: 0,
    });
  });

  test("Blocked 目标计入 blocked，且不显示连接耗时", () => {
    // 受保护未解锁的目标根本没有拨号，事件序列里没有 Connected。
    const s = play(
      started("harbor-locked"),
      ev({
        Kind: "case_finished",
        TargetID: "harbor-locked",
        CaseID: "c1",
        Case: caseRun("harbor-locked", "c1", "blocked", { Note: "受保护，已跳过" }),
      }),
      ev({ Kind: "target_finished", TargetID: "harbor-locked" })
    );

    expect(s.summary.Blocked).toBe(1);
    const lane = s.targets["harbor-locked"];
    expect(lane.status).toBe("blocked");
    expect(lane.finished).toBe(true);
    expect(lane.conn).toBeUndefined();
  });

  test("同一事件重放两次结果不变", () => {
    const events: Event[] = [
      started("harbor-a"),
      ev({ Kind: "connected", TargetID: "harbor-a", Conn: conn("harbor-a", "pass", 7) }),
      ev({ Kind: "step_finished", TargetID: "harbor-a", StepIndex: 0, Step: step("a", "pass") }),
      ev({
        Kind: "case_finished",
        TargetID: "harbor-a",
        CaseID: "c1",
        Case: caseRun("harbor-a", "c1", "pass"),
      }),
      ev({ Kind: "target_finished", TargetID: "harbor-a" }),
    ];

    const once = play(...events);
    const twice = events.reduce(reduce, once);

    expect(twice).toEqual(once);
    expect(twice.summary.Total).toBe(1);
  });

  test("收到未知 Kind 时保持原状态不抛异常", () => {
    const s = play(started("harbor-a"));
    // core 以后新加的 EventKind，今天的 TS 类型里还没有。
    const unknown = {
      ...ev({ Kind: "target_started" }),
      Kind: "quantum_entangled",
    } as unknown as Event;

    expect(() => reduce(s, unknown)).not.toThrow();
    expect(reduce(s, unknown)).toBe(s);
  });

  test("先于 TargetStarted 到达的事件也会建出泳道", () => {
    // Go 侧串行发射，但前端不得把顺序当作前提。
    const s = play(ev({ Kind: "step_finished", TargetID: "harbor-a", StepIndex: 0, Step: step("a", "pass") }));

    expect(s.targets["harbor-a"].steps[0]?.Name).toBe("a");
  });

  test("CaseFinished 带来的 labels 落到泳道上", () => {
    const s = play(
      started("harbor-a"),
      ev({
        Kind: "case_finished",
        TargetID: "harbor-a",
        CaseID: "c1",
        Case: caseRun("harbor-a", "c1", "pass"),
      })
    );

    expect(s.targets["harbor-a"].labels).toEqual({ site: "harbor", tier: "alpha" });
  });
});

describe("startRun / finishRun", () => {
  test("startRun 丢弃上一轮的泳道并置为运行中", () => {
    const stale = play(
      started("harbor-a"),
      ev({
        Kind: "case_finished",
        TargetID: "harbor-a",
        CaseID: "c1",
        Case: caseRun("harbor-a", "c1", "pass"),
      })
    );
    expect(Object.keys(stale.targets)).toHaveLength(1);
    expect(stale.summary.Total).toBe(1);

    const fresh = startRun();
    expect(fresh.targets).toEqual({});
    expect(fresh.summary).toEqual(initialState.summary);
    expect(fresh.running).toBe(true);
    expect(initialState.running).toBe(false);
  });

  test("finishRun 以最终报告为准，并补上没有发过事件的目标", () => {
    // 拼错的目标 ID 一条事件都不发，却出现在报告里。
    const s = play(
      started("harbor-a"),
      ev({
        Kind: "case_finished",
        TargetID: "harbor-a",
        CaseID: "c1",
        Case: caseRun("harbor-a", "c1", "pass"),
      }),
      ev({ Kind: "target_finished", TargetID: "harbor-a" })
    );

    const ghost = caseRun("harbor-typo", "c1", "error", {
      TargetLabels: {},
      Connection: conn("harbor-typo", "error", 0),
    });
    const done = finishRun(s, {
      StartedAt: "2026-11-04T00:00:00Z",
      Elapsed: 1000,
      Cases: [ghost, caseRun("harbor-a", "c1", "pass")],
      Summary: { Total: 2, Passed: 1, Failed: 0, TimedOut: 0, Errored: 1, Blocked: 0 },
    });

    expect(done.running).toBe(false);
    expect(done.summary).toEqual({
      Total: 2,
      Passed: 1,
      Failed: 0,
      TimedOut: 0,
      Errored: 1,
      Blocked: 0,
    });
    expect(done.targets["harbor-typo"]).toMatchObject({
      targetID: "harbor-typo",
      status: "error",
      finished: true,
    });
    expect(done.targets["harbor-typo"].conn).toBeUndefined();
    expect(done.targets["harbor-a"].finished).toBe(true);
  });
});

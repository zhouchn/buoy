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
    Detail: "",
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
    Detail: "",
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

const stepDone = (targetID: string, caseID: string, index: number, run: StepRun) =>
  ev({ Kind: "step_finished", TargetID: targetID, CaseID: caseID, StepIndex: index, Step: run });

const connected = (targetID: string, caseID: string, status: Status, elapsed: number) =>
  ev({
    Kind: "connected",
    TargetID: targetID,
    CaseID: caseID,
    Conn: conn(targetID, status, elapsed),
  });

const caseDone = (c: CaseRun) =>
  ev({ Kind: "case_finished", TargetID: c.TargetID, CaseID: c.CaseID, Case: c });

/** Folds a whole event sequence onto a fresh run state. */
function play(...events: Event[]) {
  return events.reduce(reduce, startRun());
}

/** The (target, case) cell, for brevity in assertions. */
function cell(s: ReturnType<typeof play>, targetID: string, caseID: string) {
  return s.targets[targetID].cases[caseID];
}

// ---------------------------------------------------------------------------

describe("reduce", () => {
  test("TargetStarted 建出一条处于运行中的泳道", () => {
    const s = play(started("harbor-a"));

    expect(Object.keys(s.targets)).toEqual(["harbor-a"]);
    const lane = s.targets["harbor-a"];
    expect(lane.targetID).toBe("harbor-a");
    expect(lane.finished).toBe(false);
    expect(lane.cases).toEqual({});
    expect(s.running).toBe(true);
  });

  test("Connected 把连接结果挂到该用例的格子上，连接耗时来自事件", () => {
    const c = conn("harbor-a", "pass", 42);
    const s = play(
      started("harbor-a"),
      ev({ Kind: "connected", TargetID: "harbor-a", CaseID: "c1", Conn: c })
    );

    expect(cell(s, "harbor-a", "c1").conn).toEqual(c);
    expect(cell(s, "harbor-a", "c1").conn?.Elapsed).toBe(42);
  });

  test("StepFinished 按 StepIndex 落位，而不是按到达顺序追加", () => {
    // 索引 2 先到、索引 0 后到。按到达顺序 push 会把它们排成 [2, 0]。
    const third = step("third", "pass");
    const first = step("first", "pass");
    const s = play(
      started("harbor-a"),
      stepDone("harbor-a", "c1", 2, third),
      stepDone("harbor-a", "c1", 0, first)
    );

    const steps = cell(s, "harbor-a", "c1").steps;
    expect(steps.length).toBe(3);
    expect(steps[0]).toEqual(first);
    expect(steps[1]).toBeUndefined();
    expect(steps[2]).toEqual(third);
  });

  test("同一目标上两个用例的步骤互不串台", () => {
    // 引擎对每个用例都从 StepIndex 0 重新开始计数。按目标拉平成一条 steps，
    // 短用例会盖住长用例的前几格，长用例多出来的尾巴还留在后面，拼出一条
    // 谁也没跑过的步骤表。
    const longCase = [step("l0", "pass"), step("l1", "pass"), step("l2", "fail")];
    const shortCase = [step("s0", "pass"), step("s1", "pass")];

    const s = play(
      started("harbor-a"),
      ...longCase.map((r, i) => stepDone("harbor-a", "long", i, r)),
      caseDone(caseRun("harbor-a", "long", "fail")),
      ...shortCase.map((r, i) => stepDone("harbor-a", "short", i, r)),
      caseDone(caseRun("harbor-a", "short", "pass"))
    );

    expect(cell(s, "harbor-a", "long").steps).toEqual(longCase);
    expect(cell(s, "harbor-a", "short").steps).toEqual(shortCase);
    expect(cell(s, "harbor-a", "long").run?.Status).toBe("fail");
    expect(cell(s, "harbor-a", "short").run?.Status).toBe("pass");
    expect(s.summary).toMatchObject({ Total: 2, Passed: 1, Failed: 1 });
  });

  test("CaseFinished 的 Status 覆盖由步骤推出的状态", () => {
    // 每一步都是 pass，自己推只能推出 pass；引擎却判定为 error
    // （例如断言求值失败后补的收尾）。格子必须用事件给的那个值。
    const s = play(
      started("harbor-a"),
      stepDone("harbor-a", "c1", 0, step("a", "pass")),
      stepDone("harbor-a", "c1", 1, step("b", "pass")),
      caseDone(caseRun("harbor-a", "c1", "error"))
    );

    expect(cell(s, "harbor-a", "c1").run?.Status).toBe("error");
    expect(s.summary.Errored).toBe(1);
    expect(s.summary.Passed).toBe(0);
  });

  test("CaseFinished 把整个 CaseRun 存下来，不只留一个状态", () => {
    // 拨号之前就失败的路径没有 Connected 事件，原因只在 CaseRun 里。
    const failed = caseRun("harbor-a", "c1", "error", {
      Connection: { ...conn("harbor-a", "error", 0), Error: "解析凭证失败" },
      Note: "",
      Elapsed: 35,
    });
    const s = play(started("harbor-a"), caseDone(failed));

    expect(cell(s, "harbor-a", "c1").run).toEqual(failed);
    expect(cell(s, "harbor-a", "c1").run?.Connection.Error).toBe("解析凭证失败");
    expect(cell(s, "harbor-a", "c1").conn).toBeUndefined();
  });

  test("TargetFinished 把该泳道标记为结束", () => {
    const s = play(started("harbor-a"), ev({ Kind: "target_finished", TargetID: "harbor-a" }));

    expect(s.targets["harbor-a"].finished).toBe(true);
  });

  test("摘要计数等于各 CaseFinished 的状态分布", () => {
    const s = play(
      started("harbor-a"),
      started("harbor-b"),
      caseDone(caseRun("harbor-a", "c1", "pass")),
      caseDone(caseRun("harbor-a", "c2", "timeout")),
      caseDone(caseRun("harbor-b", "c1", "fail")),
      caseDone(caseRun("harbor-b", "c2", "pass"))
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
      caseDone(caseRun("harbor-locked", "c1", "blocked", { Note: "受保护，已跳过" })),
      ev({ Kind: "target_finished", TargetID: "harbor-locked" })
    );

    expect(s.summary.Blocked).toBe(1);
    expect(s.targets["harbor-locked"].finished).toBe(true);
    expect(cell(s, "harbor-locked", "c1").run?.Status).toBe("blocked");
    expect(cell(s, "harbor-locked", "c1").conn).toBeUndefined();
  });

  test("同一事件重放两次结果不变", () => {
    const events: Event[] = [
      started("harbor-a"),
      ev({
        Kind: "connected",
        TargetID: "harbor-a",
        CaseID: "c1",
        Conn: conn("harbor-a", "pass", 7),
      }),
      stepDone("harbor-a", "c1", 0, step("a", "pass")),
      caseDone(caseRun("harbor-a", "c1", "pass")),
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
    const s = play(stepDone("harbor-a", "c1", 0, step("a", "pass")));

    expect(cell(s, "harbor-a", "c1").steps[0]?.Name).toBe("a");
    expect(s.targets["harbor-a"].finished).toBe(false);
  });

  test("CaseFinished 带来的 labels 落到泳道上", () => {
    const s = play(started("harbor-a"), caseDone(caseRun("harbor-a", "c1", "pass")));

    expect(s.targets["harbor-a"].labels).toEqual({ site: "harbor", tier: "alpha" });
  });
});

describe("startRun / finishRun", () => {
  test("startRun 丢弃上一轮的泳道并置为运行中", () => {
    const stale = play(started("harbor-a"), caseDone(caseRun("harbor-a", "c1", "pass")));
    expect(Object.keys(stale.targets)).toHaveLength(1);
    expect(stale.summary.Total).toBe(1);

    const fresh = startRun();
    expect(fresh.targets).toEqual({});
    expect(fresh.summary).toEqual(initialState.summary);
    expect(fresh.running).toBe(true);
    expect(initialState.running).toBe(false);
  });

  // I2 复现：报告里的 c.Steps 是权威列表，已经在手，却从未折回 cell.steps。
  // 任何未抵达的 StepFinished 在泳道里永久留下空洞——在运行结束之后、
  // 真相已知之后。摘要说失败 1，泳道里没有失败步骤，详情面板永远显示
  // 「步骤数据加载中…」。
  test("finishRun 用报告里的步骤补齐没收到的 StepFinished", () => {
    const s = play(started("harbor-a"), connected("harbor-a", "c1", "pass", 10));

    const failing = step("验证响应", "fail", 30);
    const done = finishRun(s, {
      StartedAt: "2026-11-04T00:00:00Z",
      Elapsed: 1000,
      Cases: [
        caseRun("harbor-a", "c1", "fail", { Steps: [failing] }),
      ],
      Summary: { Total: 1, Passed: 0, Failed: 1, TimedOut: 0, Errored: 0, Blocked: 0 },
    });

    const c = cell(done, "harbor-a", "c1");
    expect(c.run!.Steps).toHaveLength(1);
    expect(c.steps).toHaveLength(1);
    expect(c.steps[0]).toEqual(failing);
  });

  // 报告优先：一条迟到的、与报告不符的 StepFinished 不该覆盖权威结论，
  // 而已经收到的步骤也不该被报告之外的内容抹掉。
  test("报告里的步骤覆盖同索引的实时步骤，并保留报告更长时的全部索引", () => {
    const stale = step("步骤一", "pass", 5);
    const s = play(
      started("harbor-a"),
      connected("harbor-a", "c1", "pass", 10),
      stepDone("harbor-a", "c1", 0, stale)
    );

    const authoritative = step("步骤一", "fail", 7);
    const second = step("步骤二", "skipped", 0);
    const done = finishRun(s, {
      StartedAt: "2026-11-04T00:00:00Z",
      Elapsed: 1000,
      Cases: [caseRun("harbor-a", "c1", "fail", { Steps: [authoritative, second] })],
      Summary: { Total: 1, Passed: 0, Failed: 1, TimedOut: 0, Errored: 0, Blocked: 0 },
    });

    const c = cell(done, "harbor-a", "c1");
    expect(c.steps).toHaveLength(2);
    expect(c.steps[0]).toEqual(authoritative);
    expect(c.steps[1]).toEqual(second);
  });

  test("finishRun 以最终报告为准，并补上没有发过事件的目标", () => {
    // 拼错的目标 ID 一条事件都不发，却出现在报告里。
    const s = play(
      started("harbor-a"),
      caseDone(caseRun("harbor-a", "c1", "pass")),
      ev({ Kind: "target_finished", TargetID: "harbor-a" })
    );

    const ghost = caseRun("harbor-typo", "", "error", {
      TargetLabels: {},
      Connection: { ...conn("harbor-typo", "error", 0), Error: "目标未在配置中找到" },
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
    expect(done.targets["harbor-typo"].finished).toBe(true);
    expect(cell(done, "harbor-typo", "").run).toEqual(ghost);
    expect(cell(done, "harbor-typo", "").conn).toBeUndefined();
    expect(done.targets["harbor-a"].finished).toBe(true);
  });
});

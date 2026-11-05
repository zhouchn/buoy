import { describe, test, expect, afterEach } from "vitest";
import { render, cleanup } from "@testing-library/react";
import "@testing-library/jest-dom/vitest";
import { Swimlane } from "./Swimlane";
import type { CaseLane } from "../state";
import type { ConnResult, StepRun, Status } from "../mygo";

afterEach(cleanup);

function makeConn(over: Partial<ConnResult> = {}): ConnResult {
  return {
    TargetID: "t1",
    Connected: true,
    Subscribed: true,
    Elapsed: 10,
    Status: "pass",
    Error: "",
    Detail: "",
    ...over,
  };
}

function makeStep(name: string, status: Status): StepRun {
  return {
    Name: name,
    Sent: null,
    Received: null,
    Assertions: [],
    Elapsed: 20,
    Status: status,
    Error: "",
    Detail: "",
    SkippedUndecodable: 0,
  };
}

function lane(over: Partial<CaseLane> = {}): CaseLane {
  return { caseID: "c1", conn: makeConn(), steps: [], ...over };
}

describe("Swimlane", () => {
  // I5：reducer 和两侧的 summarize 都刻意不猜未知状态，渲染层却把同一个
  // 未知值涂成了通过色——把一个没人知道结论的格子画成绿色。
  test("未知状态不涂成通过色，也不落进 pass 的 class", () => {
    const l = lane({
      steps: [makeStep("未来状态", "quarantined" as Status)],
      run: {
        TargetID: "t1",
        TargetLabels: {},
        CaseID: "c1",
        Connection: makeConn(),
        Steps: [],
        Status: "pass",
        Elapsed: 30,
        Note: "",
      },
    });

    const { container } = render(
      <Swimlane lane={l} label="t1" axisMs={100} pxPerMs={1} />
    );

    const seg = container.querySelector('[data-step-index="0"]')!;
    expect(seg).not.toBeNull();
    expect(seg.getAttribute("class")).toContain("swimlane-seg-unknown");
    expect(seg.getAttribute("class")).not.toContain("swimlane-seg-pass");
    expect(seg.getAttribute("fill")).not.toContain("lane-pass");
  });

  // 空洞（还不知道）与引擎真正的 Skipped（引擎决定不跑）是相反的两个结论，
  // 按 class 查询的工具必须分得开。
  test("空洞占位段有自己的 class，不与 skipped 同名", () => {
    const l = lane({ steps: [undefined, makeStep("第二步", "pass")] });

    const { container } = render(
      <Swimlane lane={l} label="t1" axisMs={100} pxPerMs={1} />
    );

    const hole = container.querySelector('[data-step-index="0"]')!;
    expect(hole).not.toBeNull();
    expect(hole.getAttribute("class")).toContain("swimlane-seg-pending");
    expect(hole.getAttribute("class")).not.toContain("swimlane-seg-skipped");
  });

  // C1：连接失败的泳道必须有可点的东西，否则用户只看到一条空白泳道。
  test("连接失败的泳道有一个可点的连接段", () => {
    const clicks: number[] = [];
    const l = lane({
      conn: makeConn({ Connected: false, Status: "error", Error: "连不上" }),
    });

    const { container } = render(
      <Swimlane
        lane={l}
        label="t1"
        axisMs={100}
        pxPerMs={1}
        onSegmentClick={(i) => clicks.push(i)}
      />
    );

    const seg = container.querySelector('[data-step-index="-1"]') as SVGElement;
    expect(seg).not.toBeNull();
    seg.dispatchEvent(new MouseEvent("click", { bubbles: true }));
    expect(clicks).toEqual([-1]);
  });
});

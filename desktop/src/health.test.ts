import { describe, test, expect } from "vitest";
import { groupCheckResults } from "./health";
import type { ConnResult, TargetView } from "./mygo";

function makeTarget(id: string, labels: Record<string, string>, prot = false): TargetView {
  return { id, labels, protected: prot, credAlias: "", credReady: true };
}

function makeResult(targetID: string, status: "pass" | "error", elapsed: number): ConnResult {
  return {
    TargetID: targetID,
    Connected: status === "pass",
    Subscribed: false,
    Elapsed: elapsed,
    Status: status,
    Error: status === "error" ? "dial failed" : "",
    Detail: "",
  };
}

describe("groupCheckResults", () => {
  test("按区域分组，组内按环境排序", () => {
    const targets: TargetView[] = [
      makeTarget("t1", { region: "north", env: "beta" }),
      makeTarget("t2", { region: "north", env: "alpha" }),
      makeTarget("t3", { region: "south", env: "gamma" }),
    ];
    const results: ConnResult[] = [
      makeResult("t1", "pass", 42),
      makeResult("t2", "pass", 18),
      makeResult("t3", "error", 100),
    ];

    const groups = groupCheckResults(targets, results);
    expect(groups).toHaveLength(2);

    const north = groups.find((g) => g.region === "north");
    expect(north).toBeDefined();
    expect(north!.cells).toHaveLength(2);
    // Sorted by env label value
    expect(north!.cells[0].target.id).toBe("t2"); // alpha
    expect(north!.cells[1].target.id).toBe("t1"); // beta

    const south = groups.find((g) => g.region === "south");
    expect(south).toBeDefined();
    expect(south!.cells).toHaveLength(1);
    expect(south!.cells[0].result?.Status).toBe("error");
  });

  test("缺少 labels 的目标归入一个未分组区，不被丢掉", () => {
    const targets: TargetView[] = [
      makeTarget("labeled", { region: "east", env: "dev" }),
      makeTarget("bare", {}),
    ];
    const results: ConnResult[] = [
      makeResult("labeled", "pass", 10),
      makeResult("bare", "pass", 20),
    ];

    const groups = groupCheckResults(targets, results);
    // Both targets must appear — dropping one is worse than ugly rendering.
    const allIDs = groups.flatMap((g) => g.cells.map((c) => c.target.id));
    expect(allIDs).toContain("bare");
    expect(allIDs).toContain("labeled");

    const ungrouped = groups.find((g) => g.region === "");
    expect(ungrouped).toBeDefined();
    expect(ungrouped!.cells).toHaveLength(1);
    expect(ungrouped!.cells[0].target.id).toBe("bare");
  });

  test("零目标时返回空数组而不抛异常", () => {
    const groups = groupCheckResults([], []);
    expect(groups).toEqual([]);
  });
});

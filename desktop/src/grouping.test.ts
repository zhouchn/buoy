import { describe, test, expect } from "vitest";
import { groupTargetsByRegion } from "./grouping";
import type { TargetView } from "./mygo";

describe("groupTargetsByRegion", () => {
  test("groups targets by their region label", () => {
    const targets: TargetView[] = [
      { id: "t1", labels: { region: "north", env: "dev" }, protected: false, credAlias: "", credReady: true },
      { id: "t2", labels: { region: "north", env: "staging" }, protected: false, credAlias: "", credReady: true },
      { id: "t3", labels: { region: "south", env: "dev" }, protected: false, credAlias: "", credReady: true },
    ];

    const groups = groupTargetsByRegion(targets);
    expect(groups).toHaveLength(2);

    const north = groups.find((g) => g.region === "north");
    expect(north).toBeDefined();
    expect(north!.targets).toHaveLength(2);

    const south = groups.find((g) => g.region === "south");
    expect(south).toBeDefined();
    expect(south!.targets).toHaveLength(1);
  });

  test("returns empty array for empty input", () => {
    const groups = groupTargetsByRegion([]);
    expect(groups).toEqual([]);
  });

  test("targets without region label go into an unnamed group", () => {
    const targets: TargetView[] = [
      { id: "t1", labels: { env: "dev" }, protected: false, credAlias: "", credReady: true },
      { id: "t2", labels: { region: "north", env: "dev" }, protected: false, credAlias: "", credReady: true },
    ];

    const groups = groupTargetsByRegion(targets);
    expect(groups).toHaveLength(2);

    const unnamed = groups.find((g) => g.region === "");
    expect(unnamed).toBeDefined();
    expect(unnamed!.targets).toHaveLength(1);
  });

  test("preserves target order within each group", () => {
    const targets: TargetView[] = [
      { id: "t1", labels: { region: "north", env: "a" }, protected: false, credAlias: "", credReady: true },
      { id: "t2", labels: { region: "north", env: "b" }, protected: false, credAlias: "", credReady: true },
      { id: "t3", labels: { region: "north", env: "c" }, protected: false, credAlias: "", credReady: true },
    ];

    const groups = groupTargetsByRegion(targets);
    expect(groups).toHaveLength(1);
    expect(groups[0].targets.map((t) => t.id)).toEqual(["t1", "t2", "t3"]);
  });

  test("preserves group order by first appearance", () => {
    const targets: TargetView[] = [
      { id: "t1", labels: { region: "south" }, protected: false, credAlias: "", credReady: true },
      { id: "t2", labels: { region: "north" }, protected: false, credAlias: "", credReady: true },
      { id: "t3", labels: { region: "south" }, protected: false, credAlias: "", credReady: true },
    ];

    const groups = groupTargetsByRegion(targets);
    expect(groups[0].region).toBe("south");
    expect(groups[1].region).toBe("north");
  });
});

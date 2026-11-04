import type { ConnResult, TargetView } from "./mygo";
import { groupTargetsByRegion } from "./grouping";

/** One cell in the health grid: a target paired with its probe result. */
export interface HealthCell {
  target: TargetView;
  result: ConnResult | undefined;
}

/** A group of health cells sharing the same region label. */
export interface HealthGroup {
  region: string;
  cells: HealthCell[];
}

/**
 * Groups check results by region and sorts targets within each group by
 * their "env" label value. Targets without labels end up in a group with
 * region === "". Every target appears exactly once — dropping a target is
 * far worse than rendering it awkwardly.
 *
 * Reuses `groupTargetsByRegion` from grouping.ts to keep region grouping
 * logic in one place.
 */
export function groupCheckResults(
  targets: TargetView[],
  results: ConnResult[],
): HealthGroup[] {
  const resultMap = new Map<string, ConnResult>();
  for (const r of results) {
    resultMap.set(r.TargetID, r);
  }

  const rawGroups = groupTargetsByRegion(targets);

  return rawGroups.map((g) => {
    const cells: HealthCell[] = g.targets
      .map((t) => ({
        target: t,
        result: resultMap.get(t.id),
      }))
      .sort((a, b) => {
        const envA = a.target.labels["env"] ?? "";
        const envB = b.target.labels["env"] ?? "";
        return envA.localeCompare(envB);
      });
    return { region: g.region, cells };
  });
}

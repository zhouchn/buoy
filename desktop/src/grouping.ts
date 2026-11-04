import type { TargetView } from "./mygo";

/** A group of targets sharing the same region label. */
export interface TargetGroup {
  /** The region label value, or "" if the target has no region label. */
  region: string;
  targets: TargetView[];
}

/**
 * Groups targets by their "region" label value, preserving insertion order
 * for both groups (by first appearance) and targets within each group.
 */
export function groupTargetsByRegion(targets: TargetView[]): TargetGroup[] {
  const map = new Map<string, TargetView[]>();

  for (const t of targets) {
    const region = t.labels["region"] ?? "";
    const list = map.get(region);
    if (list) {
      list.push(t);
    } else {
      map.set(region, [t]);
    }
  }

  const groups: TargetGroup[] = [];
  for (const [region, tgts] of map) {
    groups.push({ region, targets: tgts });
  }
  return groups;
}

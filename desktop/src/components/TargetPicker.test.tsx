import { describe, test, expect, afterEach, vi } from "vitest";
import { render, screen, cleanup } from "@testing-library/react";
import "@testing-library/jest-dom/vitest";
import { TargetPicker } from "./TargetPicker";
import type { TargetGroup } from "../grouping";
import type { TargetView } from "../mygo";

afterEach(cleanup);

function makeTarget(overrides: Partial<TargetView> = {}): TargetView {
  return {
    id: "t1",
    labels: { region: "north", env: "dev" },
    protected: false,
    credAlias: "",
    credReady: true,
    ...overrides,
  };
}

function makeGroups(targets: TargetView[]): TargetGroup[] {
  // Simple single-group wrapper for tests.
  return [{ region: "north", targets }];
}

describe("TargetPicker", () => {
  test("protected, not-unlocked target has disabled checkbox and toggle does not select it", () => {
    const target = makeTarget({ id: "prod", protected: true });
    const onToggle = vi.fn();

    render(
      <TargetPicker
        groups={makeGroups([target])}
        selectedIDs={new Set()}
        unlockedIDs={new Set()}
        onToggle={onToggle}
        onUnlock={() => {}}
        onSetCredential={() => {}}
      />
    );

    const checkbox = screen.getByRole("checkbox");
    expect(checkbox).toBeDisabled();

    // Attempting to click a disabled checkbox should not fire the handler.
    checkbox.click();
    expect(onToggle).not.toHaveBeenCalled();
  });

  test("unlocked protected target has enabled checkbox and unlocked state is visible", () => {
    const target = makeTarget({ id: "prod", protected: true });

    render(
      <TargetPicker
        groups={makeGroups([target])}
        selectedIDs={new Set()}
        unlockedIDs={new Set(["prod"])}
        onToggle={() => {}}
        onUnlock={() => {}}
        onSetCredential={() => {}}
      />
    );

    const checkbox = screen.getByRole("checkbox");
    expect(checkbox).not.toBeDisabled();

    // The unlocked badge must be visible on screen before the user presses run.
    expect(screen.getByTitle("已解锁")).toBeVisible();
  });

  test("non-protected target is always tickable", () => {
    const target = makeTarget({ id: "dev", protected: false });
    const onToggle = vi.fn();

    render(
      <TargetPicker
        groups={makeGroups([target])}
        selectedIDs={new Set()}
        unlockedIDs={new Set()}
        onToggle={onToggle}
        onUnlock={() => {}}
        onSetCredential={() => {}}
      />
    );

    const checkbox = screen.getByRole("checkbox");
    expect(checkbox).not.toBeDisabled();
  });

  // ledger #7：一个目标的身份只有一种写法（src/labels.ts 的 targetDisplay）。
  // 选择器此前只显示非 region 标签，于是同一个目标在选择器、泳道和报告里
  // 是三种不同的字符串——而这个产品的全部卖点就是并排扫视环境。
  test("target cell uses the one shared target-identity format", () => {
    const target = makeTarget({
      id: "solo",
      labels: { region: "north" },
      protected: false,
    });

    const { container } = render(
      <TargetPicker
        groups={makeGroups([target])}
        selectedIDs={new Set()}
        unlockedIDs={new Set()}
        onToggle={() => {}}
        onUnlock={() => {}}
        onSetCredential={() => {}}
      />
    );

    // querySelector 返回 null 时 toBeDefined() 照样通过——这条断言此前
    // 什么也没检查。
    const cellLabels = container.querySelector(".target-labels");
    expect(cellLabels).not.toBeNull();
    expect(cellLabels).toBeInTheDocument();
    expect(cellLabels!.textContent).toBe("north（solo）");

    // The target must still render and be tickable.
    const checkbox = screen.getByRole("checkbox");
    expect(checkbox).not.toBeDisabled();
  });
});

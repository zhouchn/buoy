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

  test("target with only region label does not duplicate region in cell body", () => {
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

    // The region value appears in the group header (h3), but must not appear
    // inside the target cell's label area.
    const cellLabels = container.querySelector(".target-labels");
    expect(cellLabels).toBeDefined();
    expect(cellLabels!.textContent).not.toContain("north");

    // The target must still render and be tickable.
    const checkbox = screen.getByRole("checkbox");
    expect(checkbox).not.toBeDisabled();
  });
});

import { describe, test, expect, afterEach, vi } from "vitest";
import { render, screen, cleanup, fireEvent } from "@testing-library/react";
import "@testing-library/jest-dom/vitest";
import { SummaryBar } from "./SummaryBar";
import type { Summary } from "../mygo";

afterEach(cleanup);

function makeSummary(over: Partial<Summary> = {}): Summary {
  return { Total: 0, Passed: 0, Failed: 0, TimedOut: 0, Errored: 0, Blocked: 0, ...over };
}

describe("SummaryBar", () => {
  test("显示每个非零状态的计数", () => {
    render(
      <SummaryBar
        summary={makeSummary({ Total: 5, Passed: 3, Failed: 1, Blocked: 1 })}
        running={false}
        onCancel={() => {}}
      />
    );

    expect(screen.getByText("通过 3")).toBeVisible();
    expect(screen.getByText("失败 1")).toBeVisible();
    expect(screen.getByText("受保护 1")).toBeVisible();
    expect(screen.getByText("共 5")).toBeVisible();
  });

  test("计数为零的状态不出现", () => {
    render(
      <SummaryBar summary={makeSummary({ Total: 1, Passed: 1 })} running={false} onCancel={() => {}} />
    );

    expect(screen.queryByText(/^失败/)).not.toBeInTheDocument();
    expect(screen.queryByText(/^超时/)).not.toBeInTheDocument();
    expect(screen.queryByText(/^错误/)).not.toBeInTheDocument();
    expect(screen.queryByText(/^受保护/)).not.toBeInTheDocument();
  });

  test("运行中可以取消", () => {
    const onCancel = vi.fn();
    render(<SummaryBar summary={makeSummary()} running={true} onCancel={onCancel} />);

    fireEvent.click(screen.getByRole("button", { name: "取消" }));
    expect(onCancel).toHaveBeenCalledTimes(1);
  });

  test("运行结束后没有取消按钮", () => {
    render(
      <SummaryBar summary={makeSummary({ Total: 1, Passed: 1 })} running={false} onCancel={() => {}} />
    );

    expect(screen.queryByRole("button", { name: "取消" })).not.toBeInTheDocument();
  });
});

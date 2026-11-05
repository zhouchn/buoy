import { describe, test, expect, afterEach, vi, beforeEach } from "vitest";
import { render, screen, cleanup, fireEvent, within } from "@testing-library/react";
import "@testing-library/jest-dom/vitest";
import { DetailPanel, type Selection } from "./DetailPanel";
import type { StepRun, ConnResult, Message, Result, Assertion } from "../mygo";
import type { CaseLane } from "../state";

afterEach(cleanup);

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

function makeAssertion(over: Partial<Assertion> = {}): Assertion {
  return { Path: "", Kind: "equals", Expected: "", Min: null, Max: null, ...over };
}

function makeResult(over: Partial<Result> = {}): Result {
  return {
    Assertion: makeAssertion(),
    Passed: true,
    Expected: "",
    Actual: "",
    Message: "",
    ...over,
  };
}

function makeMessage(over: Partial<Message> = {}): Message {
  return {
    Topic: "t/test",
    Raw: "",
    Body: null,
    Properties: {},
    CorrelationData: "",
    At: "",
    ...over,
  };
}

function makeStep(over: Partial<StepRun> = {}): StepRun {
  return {
    Name: "test-step",
    Sent: null,
    Received: null,
    Assertions: [],
    Elapsed: 100,
    Status: "pass",
    Error: "",
    Detail: "",
    SkippedUndecodable: 0,
    ...over,
  };
}

function makeConn(over: Partial<ConnResult> = {}): ConnResult {
  return {
    TargetID: "tgt-a",
    Connected: true,
    Subscribed: true,
    Elapsed: 50,
    Status: "pass",
    Error: "",
    Detail: "",
    ...over,
  };
}

/** 面板现在拿的是整个格子：步骤、连接结果和说明文字都从这里取。 */
function makeCell(over: Partial<CaseLane> = {}): CaseLane {
  return { caseID: "case-1", conn: makeConn(), steps: [], ...over };
}

const sel: Selection = { targetID: "tgt-a", caseID: "case-1", stepIndex: 0 };
const connSel: Selection = { targetID: "tgt-a", caseID: "case-1", stepIndex: -1 };

// ---------------------------------------------------------------------------
// Tests
// ---------------------------------------------------------------------------

describe("DetailPanel", () => {
  test("renders three columns for a step with sent, received, and assertions", () => {
    const step = makeStep({
      Sent: makeMessage({ Body: { action: "ping" }, Raw: btoa('{"action":"ping"}') }),
      Received: makeMessage({ Body: { ttl: 600 }, Raw: btoa('{"ttl":600}') }),
      Assertions: [
        makeResult({ Passed: false, Expected: "300", Actual: "600", Message: "ttl wrong", Assertion: makeAssertion({ Path: "body.ttl" }) }),
      ],
    });

    render(<DetailPanel selection={sel} cell={makeCell({ steps: [step] })} running={false} onClose={() => {}} />);

    expect(screen.getByText("发出报文")).toBeVisible();
    expect(screen.getByText("收到报文")).toBeVisible();
    expect(screen.getByText("断言明细")).toBeVisible();
  });

  test("shows '无数据' when no message", () => {
    render(<DetailPanel selection={sel} cell={makeCell({ steps: [makeStep()] })} running={false} onClose={() => {}} />);
    const empties = screen.getAllByText("无数据");
    expect(empties.length).toBeGreaterThanOrEqual(2);
  });

  test("shows loading message when step is undefined (sparse hole)", () => {
    render(<DetailPanel selection={sel} cell={makeCell()} running={false} onClose={() => {}} />);
    expect(screen.getByText("步骤数据加载中…")).toBeVisible();
  });

  test("shows connection failure for stepIndex -1", () => {
    const conn = makeConn({ Connected: false, Status: "error", Error: "TLS timeout" });
    render(<DetailPanel selection={connSel} cell={makeCell({ conn })} running={false} onClose={() => {}} />);
    expect(screen.getByText("连接失败")).toBeVisible();
    expect(screen.getByText("TLS timeout")).toBeVisible();
  });

  // ledger #26：连接失败的视图不能只有一个标题。这是每一次连接失败用户都会
  // 落到的地方，一片空白等于「我们知道它红了，但不告诉你为什么」。
  test("连接层没有任何数据时仍然给出一句能据以行动的话", () => {
    render(
      <DetailPanel
        selection={connSel}
        cell={{ caseID: "case-1", steps: [] }}
        running={false}
        onClose={() => {}}
      />,
    );
    expect(screen.getByText("连接失败")).toBeVisible();
    expect(screen.getByText(/没有拿到失败原因/)).toBeVisible();
  });

  // 拨号之前就失败的路径和被阻塞的目标没有 Connected 事件，结论只在
  // CaseRun.Connection / CaseRun.Note 里。面板必须去那里取，否则用户点开
  // 的是一片空白。
  test("没有 Connected 事件时从最终结果里取连接层结论", () => {
    const cell: CaseLane = {
      caseID: "case-1",
      steps: [],
      run: {
        TargetID: "tgt-a",
        TargetLabels: {},
        CaseID: "case-1",
        Connection: makeConn({
          Connected: false,
          Status: "error",
          Error: "目标 tgt-a 的凭证 \"ops\" 读取失败",
          Detail: "keychain: item not found",
        }),
        Steps: [],
        Status: "error",
        Elapsed: 0,
        Note: "",
      },
    };

    render(<DetailPanel selection={connSel} cell={cell} running={false} onClose={() => {}} />);
    expect(screen.getByText(/凭证/)).toBeVisible();
    // 技术细节只在「详细信息」折叠里。
    expect(screen.getByText("详细信息")).toBeVisible();
  });

  test("被保护未解锁的目标说「未执行」，并显示 Note", () => {
    const cell: CaseLane = {
      caseID: "case-1",
      steps: [],
      run: {
        TargetID: "tgt-a",
        TargetLabels: {},
        CaseID: "case-1",
        Connection: makeConn({ Connected: false, Status: "blocked", Error: "" }),
        Steps: [],
        Status: "blocked",
        Elapsed: 0,
        Note: "目标 tgt-a 受保护，用例 case-1 未执行（需先解锁该目标）",
      },
    };

    render(<DetailPanel selection={connSel} cell={cell} running={false} onClose={() => {}} />);
    expect(screen.getByText("未执行")).toBeVisible();
    expect(screen.getByText(/受保护/)).toBeVisible();
  });

  // C2：运行途中的「复制报告」会悄悄交出上一次运行的报告。
  test("运行途中禁用复制报告", () => {
    render(
      <DetailPanel
        selection={sel}
        cell={makeCell({ steps: [makeStep()] })}
        running={true}
        onClose={() => {}}
      />,
    );
    expect(screen.getByTestId("copy-report")).toBeDisabled();
  });

  test("falls back to raw view when Body is null but Raw exists", () => {
    const step = makeStep({
      Received: makeMessage({ Body: null, Raw: btoa("\x00\xff\xfe") }),
    });

    render(<DetailPanel selection={sel} cell={makeCell({ steps: [step] })} running={false} onClose={() => {}} />);
    expect(screen.getByText("无法解码为结构化数据，已切换为原始字节视图")).toBeVisible();
  });

  test("JSON toggle disabled when decode not possible", () => {
    const step = makeStep({
      Received: makeMessage({ Body: null, Raw: btoa("binary") }),
    });

    render(<DetailPanel selection={sel} cell={makeCell({ steps: [step] })} running={false} onClose={() => {}} />);

    // Find all JSON buttons — the one in the received column should be disabled
    const jsonBtns = screen.getAllByRole("button", { name: "JSON" });
    const disabledBtns = jsonBtns.filter((b) => (b as HTMLButtonElement).disabled);
    expect(disabledBtns.length).toBeGreaterThanOrEqual(1);
  });

  test("highlights failed assertion fields in JSON", () => {
    const step = makeStep({
      Received: makeMessage({ Body: { ttl: 600, name: "ok" }, Raw: btoa('{"ttl":600,"name":"ok"}') }),
      Assertions: [
        makeResult({
          Passed: false,
          Expected: "300",
          Actual: "600",
          Message: "ttl wrong",
          Assertion: makeAssertion({ Path: "body.ttl" }),
        }),
      ],
    });

    render(<DetailPanel selection={sel} cell={makeCell({ steps: [step] })} running={false} onClose={() => {}} />);
    const highlights = document.querySelectorAll(".detail-highlight");
    expect(highlights.length).toBeGreaterThan(0);
    // The highlighted span should contain "ttl"
    const highlighted = Array.from(highlights).find((el) =>
      el.textContent?.includes('"ttl"'),
    );
    expect(highlighted).toBeTruthy();
  });

  test("shows failed assertion details", () => {
    const step = makeStep({
      Assertions: [
        makeResult({ Passed: false, Expected: "300", Actual: "600", Message: "ttl wrong" }),
        makeResult({ Passed: true, Message: "name ok" }),
      ],
    });

    render(<DetailPanel selection={sel} cell={makeCell({ steps: [step] })} running={false} onClose={() => {}} />);
    expect(screen.getByText("ttl wrong")).toBeVisible();
    expect(screen.getByText("name ok")).toBeVisible();
    expect(screen.getByText("失败")).toBeVisible();
    expect(screen.getByText("通过")).toBeVisible();
  });

  test("close button fires onClose", () => {
    const onClose = vi.fn();
    render(<DetailPanel selection={sel} cell={makeCell({ steps: [makeStep()] })} running={false} onClose={onClose} />);
    fireEvent.click(screen.getByLabelText("关闭"));
    expect(onClose).toHaveBeenCalledTimes(1);
  });

  test("copy button calls API.failureReport and writes to clipboard", async () => {
    // Mock clipboard via defineProperty (navigator.clipboard is readonly)
    const writeText = vi.fn().mockResolvedValue(undefined);
    const origClipboard = navigator.clipboard;
    Object.defineProperty(navigator, "clipboard", {
      value: { writeText },
      writable: true,
      configurable: true,
    });

    const { API: MockAPI } = await import("../mygo");
    vi.spyOn(MockAPI, "failureReport").mockResolvedValue("# Report\nfailure details");

    render(<DetailPanel selection={sel} cell={makeCell({ steps: [makeStep()] })} running={false} onClose={() => {}} />);
    fireEvent.click(screen.getByTestId("copy-report"));

    // Wait for async operations
    await vi.waitFor(() => {
      expect(screen.getByText("已复制")).toBeVisible();
    });

    expect(MockAPI.failureReport).toHaveBeenCalledWith("tgt-a", "case-1", 0);
    expect(writeText).toHaveBeenCalledWith("# Report\nfailure details");

    // Restore
    Object.defineProperty(navigator, "clipboard", {
      value: origClipboard,
      writable: true,
      configurable: true,
    });
    vi.restoreAllMocks();
  });

  test("copy button shows error state on failure", async () => {
    const { API: MockAPI } = await import("../mygo");
    vi.spyOn(MockAPI, "failureReport").mockRejectedValue(new Error("no run"));

    render(<DetailPanel selection={sel} cell={makeCell({ steps: [makeStep()] })} running={false} onClose={() => {}} />);
    fireEvent.click(screen.getByTestId("copy-report"));

    await vi.waitFor(() => {
      expect(screen.getByText("复制失败")).toBeVisible();
    });
    // 「还没有执行过运行」和「剪贴板不可用」是两件完全不同的事，
    // 一个裸的「复制失败」把它们抹平了。
    expect(screen.getByTestId("copy-error")).toHaveTextContent("no run");

    vi.restoreAllMocks();
  });

  test("no MQTT terminology in rendered output", () => {
    const step = makeStep({
      Name: "send-data",
      Sent: makeMessage({ Body: { action: "ping" }, Raw: btoa('{"action":"ping"}') }),
      Received: makeMessage({ Body: { ttl: 300 }, Raw: btoa('{"ttl":300}') }),
      Assertions: [makeResult({ Passed: true, Message: "check ok" })],
    });

    const { container } = render(
      <DetailPanel selection={sel} cell={makeCell({ steps: [step] })} running={false} onClose={() => {}} />,
    );

    const text = container.textContent ?? "";
    const mqttTerms = ["QoS", "retain", "clean session", "correlation data", "response topic", "subscribe", "topic"];
    for (const term of mqttTerms) {
      // Case-insensitive check, but only for user-visible labels/headings, not
      // data values that came from the message itself.
      // We check the top-level labels and headers only.
      const labels = container.querySelectorAll(
        ".detail-col-title, .detail-conn-title, .detail-step-name, .detail-toolbar, .detail-decode-warn",
      );
      for (const label of labels) {
        const labelText = label.textContent ?? "";
        expect(labelText.toLowerCase()).not.toContain(term.toLowerCase());
      }
    }
  });

  test("handles raw toggle for sent and received columns", () => {
    const step = makeStep({
      Sent: makeMessage({ Body: { a: 1 }, Raw: btoa('{"a":1}') }),
      Received: makeMessage({ Body: { b: 2 }, Raw: btoa('{"b":2}') }),
    });

    render(<DetailPanel selection={sel} cell={makeCell({ steps: [step] })} running={false} onClose={() => {}} />);

    // Find raw buttons and click one
    const rawBtns = screen.getAllByRole("button", { name: "原始字节" });
    expect(rawBtns.length).toBe(2);
    fireEvent.click(rawBtns[0]);

    // Should now show hex content
    const hexElements = document.querySelectorAll(".detail-hex");
    expect(hexElements.length).toBeGreaterThan(0);
  });

  test("shows step name or fallback index", () => {
    render(
      <DetailPanel selection={sel} cell={makeCell({ steps: [makeStep({ Name: "" })] })} running={false} onClose={() => {}} />,
    );
    expect(screen.getByText("步骤 1")).toBeVisible();

    cleanup();

    render(
      <DetailPanel selection={sel} cell={makeCell({ steps: [makeStep({ Name: "my-step" })] })} running={false} onClose={() => {}} />,
    );
    expect(screen.getByText("my-step")).toBeVisible();
  });
});

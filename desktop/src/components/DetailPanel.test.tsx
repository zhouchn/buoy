import { describe, test, expect, afterEach, vi, beforeEach } from "vitest";
import { render, screen, cleanup, fireEvent, within } from "@testing-library/react";
import "@testing-library/jest-dom/vitest";
import { DetailPanel, type Selection } from "./DetailPanel";
import type { StepRun, ConnResult, Message, Result, Assertion } from "../mygo";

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
    ...over,
  };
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

    render(<DetailPanel selection={sel} step={step} conn={makeConn()} onClose={() => {}} />);

    expect(screen.getByText("发出报文")).toBeVisible();
    expect(screen.getByText("收到报文")).toBeVisible();
    expect(screen.getByText("断言明细")).toBeVisible();
  });

  test("shows '无数据' when no message", () => {
    render(<DetailPanel selection={sel} step={makeStep()} conn={makeConn()} onClose={() => {}} />);
    const empties = screen.getAllByText("无数据");
    expect(empties.length).toBeGreaterThanOrEqual(2);
  });

  test("shows loading message when step is undefined (sparse hole)", () => {
    render(<DetailPanel selection={sel} step={undefined} conn={makeConn()} onClose={() => {}} />);
    expect(screen.getByText("步骤数据加载中…")).toBeVisible();
  });

  test("shows connection failure for stepIndex -1", () => {
    const conn = makeConn({ Connected: false, Status: "error", Error: "TLS timeout" });
    render(<DetailPanel selection={connSel} step={undefined} conn={conn} onClose={() => {}} />);
    expect(screen.getByText("连接失败")).toBeVisible();
    expect(screen.getByText("TLS timeout")).toBeVisible();
  });

  test("shows connection failure without conn data", () => {
    render(<DetailPanel selection={connSel} step={undefined} conn={undefined} onClose={() => {}} />);
    expect(screen.getByText("连接失败")).toBeVisible();
    expect(screen.getByText("连接未建立")).toBeVisible();
  });

  test("falls back to raw view when Body is null but Raw exists", () => {
    const step = makeStep({
      Received: makeMessage({ Body: null, Raw: btoa("\x00\xff\xfe") }),
    });

    render(<DetailPanel selection={sel} step={step} conn={makeConn()} onClose={() => {}} />);
    expect(screen.getByText("无法解码为结构化数据，已切换为原始字节视图")).toBeVisible();
  });

  test("JSON toggle disabled when decode not possible", () => {
    const step = makeStep({
      Received: makeMessage({ Body: null, Raw: btoa("binary") }),
    });

    render(<DetailPanel selection={sel} step={step} conn={makeConn()} onClose={() => {}} />);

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

    render(<DetailPanel selection={sel} step={step} conn={makeConn()} onClose={() => {}} />);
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

    render(<DetailPanel selection={sel} step={step} conn={makeConn()} onClose={() => {}} />);
    expect(screen.getByText("ttl wrong")).toBeVisible();
    expect(screen.getByText("name ok")).toBeVisible();
    expect(screen.getByText("失败")).toBeVisible();
    expect(screen.getByText("通过")).toBeVisible();
  });

  test("close button fires onClose", () => {
    const onClose = vi.fn();
    render(<DetailPanel selection={sel} step={makeStep()} conn={makeConn()} onClose={onClose} />);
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

    render(<DetailPanel selection={sel} step={makeStep()} conn={makeConn()} onClose={() => {}} />);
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

    render(<DetailPanel selection={sel} step={makeStep()} conn={makeConn()} onClose={() => {}} />);
    fireEvent.click(screen.getByTestId("copy-report"));

    await vi.waitFor(() => {
      expect(screen.getByText("复制失败")).toBeVisible();
    });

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
      <DetailPanel selection={sel} step={step} conn={makeConn()} onClose={() => {}} />,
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

    render(<DetailPanel selection={sel} step={step} conn={makeConn()} onClose={() => {}} />);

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
      <DetailPanel selection={sel} step={makeStep({ Name: "" })} conn={makeConn()} onClose={() => {}} />,
    );
    expect(screen.getByText("步骤 1")).toBeVisible();

    cleanup();

    render(
      <DetailPanel selection={sel} step={makeStep({ Name: "my-step" })} conn={makeConn()} onClose={() => {}} />,
    );
    expect(screen.getByText("my-step")).toBeVisible();
  });
});

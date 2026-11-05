import { describe, test, expect, afterEach, vi, beforeEach } from "vitest";
import { render, screen, cleanup, fireEvent, act, within } from "@testing-library/react";
import "@testing-library/jest-dom/vitest";
import type { CaseRun, ConnResult, Event, RunReport, StepRun, WorkspaceView } from "./mygo";
import { App } from "./App";
import { API, events } from "./mygo";

// ---------------------------------------------------------------------------
// 路径测试：挂载真实的 <App />，桩掉 API，走一遍「打开工作区 → 运行 →
// 点开失败段」。
//
// 这一类测试此前整个分支里一个都没有：每个 Go 测试都从 api.Open(dir) 进入，
// 每个前端测试都从「组件已经拿到 props」进入，于是组件之间的接缝无人负责。
// 应用根本没有打开工作区的入口（C0）、连接失败的泳道上没有任何可点的东西
// （C1）、运行途中能复制到上一轮的报告（C2）、坏掉的工作区一键白屏（I3）
// ——四条都只有从这里才看得见。
// ---------------------------------------------------------------------------

// API 和 events 都是模块里的普通对象，整桩在这里：真实的 events.run.on 会去
// 找宿主运行时，而测试里没有那个窗口。
const runListeners: ((ev: Event) => void)[] = [];
const doneListeners: ((rep: RunReport) => void)[] = [];

function stubAPI() {
  vi.spyOn(API, "recent").mockResolvedValue([]);
  vi.spyOn(API, "pickWorkspace").mockResolvedValue("");
  vi.spyOn(API, "open").mockResolvedValue(emptyWorkspace());
  vi.spyOn(API, "run").mockResolvedValue(undefined);
  vi.spyOn(API, "cancel").mockResolvedValue(undefined);
  vi.spyOn(API, "check").mockResolvedValue([]);
  vi.spyOn(API, "cancelCheck").mockResolvedValue(undefined);
  vi.spyOn(API, "failureReport").mockResolvedValue("# 报告");
  vi.spyOn(API, "setCredential").mockResolvedValue(undefined);
  vi.spyOn(API, "checkCredential").mockResolvedValue(true);

  vi.spyOn(events.run, "on").mockImplementation((fn) => {
    runListeners.push(fn as (ev: Event) => void);
    return () => {};
  });
  vi.spyOn(events.runDone, "on").mockImplementation((fn) => {
    doneListeners.push(fn as (rep: RunReport) => void);
    return () => {};
  });
}

// ---------------------------------------------------------------------------
// Fixtures
// ---------------------------------------------------------------------------

function emptyWorkspace(): WorkspaceView {
  return { name: "ws", dir: "/tmp/ws", targets: [], suites: [], cases: [], warnings: [] };
}

function workspace(): WorkspaceView {
  return {
    name: "航道工作区",
    dir: "/tmp/ws",
    targets: [
      {
        id: "pier-1",
        labels: { region: "北岸", env: "预发" },
        protected: false,
        credAlias: "",
        credReady: true,
      },
    ],
    suites: [{ name: "信号", caseCount: 1 }],
    cases: [
      {
        id: "signal-1",
        name: "信号回执",
        description: "",
        suiteName: "信号",
        inputs: [],
      },
    ],
    warnings: [],
  };
}

function conn(over: Partial<ConnResult> = {}): ConnResult {
  return {
    TargetID: "pier-1",
    Connected: true,
    Subscribed: true,
    Elapsed: 10,
    Status: "pass",
    Error: "",
    Detail: "",
    ...over,
  };
}

function caseRun(over: Partial<CaseRun> = {}): CaseRun {
  return {
    TargetID: "pier-1",
    TargetLabels: { region: "北岸", env: "预发" },
    CaseID: "signal-1",
    Connection: conn(),
    Steps: [] as StepRun[],
    Status: "pass",
    Elapsed: 20,
    Note: "",
    ...over,
  };
}

function emit(ev: Partial<Event> & Pick<Event, "Kind">) {
  const full: Event = {
    TargetID: "",
    CaseID: "",
    StepIndex: 0,
    Step: null,
    Case: null,
    Conn: null,
    ...ev,
  };
  act(() => {
    for (const fn of runListeners) fn(full);
  });
}

function finish(rep: RunReport) {
  act(() => {
    for (const fn of doneListeners) fn(rep);
  });
}

/** 从空状态走到「工作区已打开」，这是其余所有测试的起点。 */
async function openWorkspace(ws: WorkspaceView = workspace()) {
  vi.spyOn(API, "pickWorkspace").mockResolvedValue("/tmp/ws");
  vi.spyOn(API, "open").mockResolvedValue(ws);

  render(<App />);
  await act(async () => {
    fireEvent.click(screen.getByTestId("open-workspace"));
  });
}

/** 勾上唯一的用例和唯一的目标，然后点运行。 */
async function startRun() {
  const caseBox = within(screen.getByText("信号回执").closest("label")!).getByRole("checkbox");
  fireEvent.click(caseBox);

  const targetSection = screen.getByText("选择目标").closest("section")!;
  fireEvent.click(within(targetSection).getByRole("checkbox"));

  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "运行" }));
  });
}

beforeEach(() => {
  runListeners.length = 0;
  doneListeners.length = 0;
  stubAPI();
});

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
});

// ---------------------------------------------------------------------------

describe("App 的第一屏", () => {
  // C0：workspace 为 null 时此前只渲染一个单词「Buoy」，而 setWorkspace 的
  // 唯一调用点在凭证刷新里——workspace 永远无法从 null 变成非 null。
  // 一个人打开打包好的应用，看到的是一个空窗口。
  test("空状态有引导文字和一个真的能打开工作区的入口", async () => {
    render(<App />);

    expect(screen.getByTestId("open-workspace")).toBeVisible();
    expect(screen.getByText(/targets\.yaml/)).toBeVisible();
  });

  test("点击入口 → 选目录 → 工作区打开，用例和目标都在屏幕上", async () => {
    await openWorkspace();

    expect(API.pickWorkspace).toHaveBeenCalled();
    expect(API.open).toHaveBeenCalledWith("/tmp/ws");
    expect(screen.getByText("航道工作区")).toBeVisible();
    expect(screen.getByText("信号回执")).toBeVisible();
    expect(screen.getByText(/北岸\/预发（pier-1）/)).toBeVisible();
  });

  test("取消目录选择不是错误，也不会打开任何东西", async () => {
    vi.spyOn(API, "pickWorkspace").mockResolvedValue("");
    render(<App />);

    await act(async () => {
      fireEvent.click(screen.getByTestId("open-workspace"));
    });

    expect(API.open).not.toHaveBeenCalled();
    expect(screen.getByTestId("open-workspace")).toBeVisible();
  });

  test("最近打开的工作区可以一键重开", async () => {
    vi.spyOn(API, "recent").mockResolvedValue(["/tmp/ws"]);
    vi.spyOn(API, "open").mockResolvedValue(workspace());

    render(<App />);
    const item = await screen.findByTitle("/tmp/ws");
    await act(async () => {
      fireEvent.click(item);
    });

    expect(API.open).toHaveBeenCalledWith("/tmp/ws");
    expect(screen.getByText("航道工作区")).toBeVisible();
  });

  // I3：targets.yaml 坏掉时后端跳过 buildView，三个切片序列化成 JSON null，
  // 前端在 for...of null 上抛异常、React 卸载、白窗口。目录选择器一落地，
  // 「用户选了一个坏掉的目录」就是一键白屏。
  test("工作区坏掉时界面照常打开，并说清哪个文件坏了", async () => {
    const broken = {
      name: "ws",
      dir: "/tmp/ws",
      targets: null,
      suites: null,
      cases: null,
      warnings: ["加载目标配置 /tmp/ws/targets.yaml 失败: yaml: line 2: 格式错误"],
    } as unknown as WorkspaceView;

    await openWorkspace(broken);

    expect(screen.getByText(/targets\.yaml 失败/)).toBeVisible();
    // 界面还活着：标题和各区块都在。
    expect(screen.getByText("选择用例")).toBeVisible();
    expect(screen.getByText("选择目标")).toBeVisible();
  });
});

describe("App 的运行路径", () => {
  // C1：连接层失败时泳道此前只有一个标签加一个空 <svg>，没有任何可点的
  // 东西。失败文案就在 conn.Error 里，一个字段之外，从未被渲染。
  test("连接失败的泳道能点开，并显示失败原因", async () => {
    await openWorkspace();
    await startRun();

    const failed = conn({
      Connected: false,
      Status: "error",
      Error: "目标 pier-1 连接失败",
      Detail: "dial tcp 127.0.0.1:1883: connect: connection refused",
    });
    emit({ Kind: "target_started", TargetID: "pier-1" });
    emit({ Kind: "connected", TargetID: "pier-1", CaseID: "signal-1", Conn: failed });
    emit({
      Kind: "case_finished",
      TargetID: "pier-1",
      CaseID: "signal-1",
      Case: caseRun({ Connection: failed, Status: "error" }),
    });
    finish({
      StartedAt: "2026-11-05T00:00:00Z",
      Elapsed: 30,
      Cases: [caseRun({ Connection: failed, Status: "error" })],
      Summary: { Total: 1, Passed: 0, Failed: 0, TimedOut: 0, Errored: 1, Blocked: 0 },
    });

    const seg = document.querySelector('[data-step-index="-1"]');
    expect(seg).not.toBeNull();

    act(() => {
      seg!.dispatchEvent(new MouseEvent("click", { bubbles: true }));
    });

    expect(screen.getByTestId("detail-panel")).toBeVisible();
    expect(screen.getByText("目标 pier-1 连接失败")).toBeVisible();
    // 技术细节在折叠里，不上屏。
    expect(screen.getByText("详细信息")).toBeVisible();
  });

  // 拨号之前就失败的路径（凭证、参数、预检）连 Connected 事件都没有，
  // 结论只在最终的 CaseRun.Connection 里。泳道同样必须可点。
  test("连 Connected 事件都没有的失败也能点开", async () => {
    await openWorkspace();
    await startRun();

    const failed = conn({
      Connected: false,
      Status: "error",
      Error: "目标 pier-1 的凭证 \"ops\" 读取失败",
    });
    emit({ Kind: "target_started", TargetID: "pier-1" });
    emit({
      Kind: "case_finished",
      TargetID: "pier-1",
      CaseID: "signal-1",
      Case: caseRun({ Connection: failed, Status: "error" }),
    });

    const seg = document.querySelector('[data-step-index="-1"]');
    expect(seg).not.toBeNull();
    act(() => {
      seg!.dispatchEvent(new MouseEvent("click", { bubbles: true }));
    });

    expect(screen.getByText(/凭证/)).toBeVisible();
  });

  // C2：详情面板在运行途中就能打开——那正是实时泳道的全部意义——而复制
  // 按钮此前没有按 run.running 门控，拿到的是上一轮的报告。
  test("运行途中不能复制报告", async () => {
    await openWorkspace();
    await startRun();

    emit({ Kind: "target_started", TargetID: "pier-1" });
    emit({ Kind: "connected", TargetID: "pier-1", CaseID: "signal-1", Conn: conn() });

    const seg = document.querySelector('[data-step-index="-1"]');
    act(() => {
      seg!.dispatchEvent(new MouseEvent("click", { bubbles: true }));
    });

    expect(screen.getByTestId("copy-report")).toBeDisabled();
  });

  test("运行结束之后才允许复制报告", async () => {
    await openWorkspace();
    await startRun();

    emit({ Kind: "target_started", TargetID: "pier-1" });
    emit({ Kind: "connected", TargetID: "pier-1", CaseID: "signal-1", Conn: conn() });
    finish({
      StartedAt: "2026-11-05T00:00:00Z",
      Elapsed: 30,
      Cases: [caseRun()],
      Summary: { Total: 1, Passed: 1, Failed: 0, TimedOut: 0, Errored: 0, Blocked: 0 },
    });

    const seg = document.querySelector('[data-step-index="-1"]');
    act(() => {
      seg!.dispatchEvent(new MouseEvent("click", { bubbles: true }));
    });

    expect(screen.getByTestId("copy-report")).not.toBeDisabled();
  });
});

describe("App 的健康巡检", () => {
  // I4：巡检期间该区域唯一的控件是禁用的，而巡检可以悬在一个黑洞主机上
  // 远超连接超时。没有取消，用户唯一的出路是杀掉应用。
  test("巡检途中有取消按钮，点它会取消", async () => {
    await openWorkspace();

    let release: (v: ConnResult[]) => void = () => {};
    vi.spyOn(API, "check").mockReturnValue(
      new Promise<ConnResult[]>((resolve) => {
        release = resolve;
      }),
    );

    await act(async () => {
      fireEvent.click(screen.getByRole("button", { name: "一键巡检" }));
    });

    const cancel = screen.getByTestId("cancel-check");
    expect(cancel).toBeVisible();
    fireEvent.click(cancel);
    expect(API.cancelCheck).toHaveBeenCalled();

    await act(async () => {
      release([]);
    });
  });
});

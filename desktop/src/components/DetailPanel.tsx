import { useState, useCallback, useMemo } from "react";
import type { Message, Result, ConnResult } from "../mygo";
import { API } from "../mygo";
import type { CaseLane } from "../state";

// ---------------------------------------------------------------------------
// Selection identifies which segment the user clicked.
// ---------------------------------------------------------------------------

export type Selection = {
  targetID: string;
  caseID: string;
  stepIndex: number; // -1 = connection layer
};

type Props = {
  selection: Selection;
  /**
   * 被选中的那一格。面板自己从格子里取步骤、连接结果和说明文字：这三者
   * 来自哪个字段是「连接层失败怎么呈现」这件事的一部分，不该由每个调用方
   * 各自拼一遍。
   */
  cell: CaseLane | undefined;
  /** 本轮运行是否仍在进行。运行中不允许复制报告。 */
  running: boolean;
  onClose: () => void;
};

// ---------------------------------------------------------------------------
// Copy button states
// ---------------------------------------------------------------------------

type CopyState = "idle" | "copied" | "error";

// ---------------------------------------------------------------------------
// Hex formatting
// ---------------------------------------------------------------------------

/** Turn a base64-encoded Raw string into a hex + text dual view. */
function hexView(raw: string): { hex: string; text: string } {
  if (!raw) return { hex: "", text: "" };
  let bytes: number[];
  try {
    const decoded = atob(raw);
    bytes = Array.from(decoded, (c) => c.charCodeAt(0));
  } catch {
    // If raw is already plain text (not base64), treat it as UTF-8.
    const encoder = new TextEncoder();
    bytes = Array.from(encoder.encode(raw));
  }

  const hexParts: string[] = [];
  const textParts: string[] = [];
  for (const b of bytes) {
    hexParts.push(b.toString(16).padStart(2, "0"));
    textParts.push(b >= 32 && b < 127 ? String.fromCharCode(b) : ".");
  }
  return { hex: hexParts.join(" "), text: textParts.join("") };
}

// ---------------------------------------------------------------------------
// JSON formatting with failure path highlighting
// ---------------------------------------------------------------------------

/** Try to pretty-print JSON body. Returns null if decoding fails. */
function formatBody(body: unknown): string | null {
  if (body === null || body === undefined) return null;
  try {
    return JSON.stringify(body, null, 2);
  } catch {
    return null;
  }
}

/** The paths that failed assertions, for highlighting. */
function failedPaths(assertions: Result[]): Set<string> {
  const paths = new Set<string>();
  for (const a of assertions) {
    if (!a.Passed && a.Assertion.Path) {
      // The path is like "body.ttl" — extract the last segment for matching
      // against JSON keys.
      paths.add(a.Assertion.Path);
    }
  }
  return paths;
}

/**
 * Render JSON with failing fields highlighted. Returns JSX spans.
 * We walk lines of the pretty-printed JSON and highlight any line whose
 * key matches a failed assertion path's last segment.
 */
function HighlightedJSON({
  json,
  failed,
}: {
  json: string;
  failed: Set<string>;
}) {
  if (failed.size === 0) {
    return <pre className="detail-json">{json}</pre>;
  }

  // Extract the last segment of each path for matching.
  const leafKeys = new Set<string>();
  for (const p of failed) {
    const parts = p.split(".");
    leafKeys.add(parts[parts.length - 1]);
  }

  const lines = json.split("\n");
  return (
    <pre className="detail-json">
      {lines.map((line, i) => {
        // Match `"key":` at the start (after whitespace).
        const m = line.match(/^\s*"([^"]+)"\s*:/);
        const isFailedKey = m != null && leafKeys.has(m[1]);
        return (
          <span
            key={i}
            className={isFailedKey ? "detail-highlight" : undefined}
          >
            {line}
            {i < lines.length - 1 ? "\n" : ""}
          </span>
        );
      })}
    </pre>
  );
}

// ---------------------------------------------------------------------------
// Message column
// ---------------------------------------------------------------------------

type ViewMode = "json" | "raw";

function MessageColumn({
  title,
  message,
  failedAssertPaths,
}: {
  title: string;
  message: Message | null | undefined;
  failedAssertPaths?: Set<string>;
}) {
  const bodyStr = useMemo(
    () => (message ? formatBody(message.Body) : null),
    [message],
  );

  // If Body decoding failed (body null but raw exists), default to raw.
  const canDecode = bodyStr !== null;
  const [userMode, setUserMode] = useState<ViewMode>("json");
  const mode: ViewMode = canDecode ? userMode : "raw";
  const decodeFailed = !canDecode && message?.Raw;

  const rawData = useMemo(
    () => (message?.Raw ? hexView(message.Raw) : null),
    [message?.Raw],
  );

  if (!message) {
    return (
      <div className="detail-col">
        <div className="detail-col-header">
          <span className="detail-col-title">{title}</span>
        </div>
        <p className="detail-empty">无数据</p>
      </div>
    );
  }

  return (
    <div className="detail-col">
      <div className="detail-col-header">
        <span className="detail-col-title">{title}</span>
        <div className="detail-toggle" role="group" aria-label="视图切换">
          <button
            className={`detail-toggle-btn ${mode === "json" ? "active" : ""}`}
            onClick={() => setUserMode("json")}
            disabled={!canDecode}
            title={!canDecode ? "无法解码为结构化数据" : undefined}
          >
            JSON
          </button>
          <button
            className={`detail-toggle-btn ${mode === "raw" ? "active" : ""}`}
            onClick={() => setUserMode("raw")}
          >
            原始字节
          </button>
        </div>
      </div>

      {decodeFailed && (
        <p className="detail-decode-warn">无法解码为结构化数据，已切换为原始字节视图</p>
      )}

      {mode === "json" && bodyStr !== null && (
        <HighlightedJSON
          json={bodyStr}
          failed={failedAssertPaths ?? new Set()}
        />
      )}

      {mode === "raw" && rawData && (
        <div className="detail-raw">
          <pre className="detail-hex">{rawData.hex}</pre>
          <pre className="detail-text">{rawData.text}</pre>
        </div>
      )}

      {mode === "raw" && !rawData && (
        <p className="detail-empty">无原始数据</p>
      )}
    </div>
  );
}

// ---------------------------------------------------------------------------
// Assertions column
// ---------------------------------------------------------------------------

function AssertionColumn({ assertions }: { assertions: Result[] }) {
  if (assertions.length === 0) {
    return (
      <div className="detail-col">
        <div className="detail-col-header">
          <span className="detail-col-title">断言明细</span>
        </div>
        <p className="detail-empty">无断言</p>
      </div>
    );
  }

  return (
    <div className="detail-col">
      <div className="detail-col-header">
        <span className="detail-col-title">断言明细</span>
      </div>
      <ul className="detail-assertions">
        {assertions.map((a, i) => (
          <li key={i} className={a.Passed ? "detail-assert-pass" : "detail-assert-fail"}>
            <span className="detail-assert-status">{a.Passed ? "通过" : "失败"}</span>
            <span className="detail-assert-msg">{a.Message}</span>
            {!a.Passed && a.Expected && a.Actual && (
              <span className="detail-assert-diff">
                期望 <code>{a.Expected}</code>，实际 <code>{a.Actual}</code>
              </span>
            )}
          </li>
        ))}
      </ul>
    </div>
  );
}

// ---------------------------------------------------------------------------
// Connection failure panel
// ---------------------------------------------------------------------------

/**
 * 连接层那一段的详情。这是每一次连接失败用户都会落到的视图，所以它不能
 * 只有一个标题：失败原因在 conn.Error，被保护目标的说明在 CaseRun.Note，
 * 两者都没有时也要给出一句能据以行动的话，而不是留一片空白。
 */
function ConnectionFailure({
  conn,
  note,
}: {
  conn: ConnResult | undefined;
  note: string;
}) {
  const blocked = conn?.Status === "blocked";
  const title = blocked ? "未执行" : conn?.Status === "pass" ? "连接成功" : "连接失败";
  const text = conn?.Error || note;

  return (
    <div className="detail-conn-fail">
      <p className="detail-conn-title">{title}</p>
      {text && <p className="detail-conn-error">{text}</p>}
      {!text && (
        <p className="detail-conn-error">
          {conn?.Status === "pass"
            ? "已连接到该目标，本次没有记录到连接层问题。"
            : "没有拿到失败原因。可在上方「一键巡检」中复核该目标是否可达。"}
        </p>
      )}
      {conn?.Detail && (
        <details className="detail-conn-detail">
          <summary>详细信息</summary>
          <pre>{conn.Detail}</pre>
        </details>
      )}
    </div>
  );
}

// ---------------------------------------------------------------------------
// DetailPanel
// ---------------------------------------------------------------------------

export function DetailPanel({ selection, cell, running, onClose }: Props) {
  const [copyState, setCopyState] = useState<CopyState>("idle");
  const [copyError, setCopyError] = useState<string | null>(null);

  const step = selection.stepIndex >= 0 ? cell?.steps[selection.stepIndex] : undefined;
  // 拨号真的发生过时结果在 cell.conn；拨号之前就失败的路径和被阻塞的目标
  // 没有 Connected 事件，结论只在最终的 CaseRun.Connection 里。读它的
  // .Error / .Status 是安全的，.Elapsed 不是（被阻塞的目标那里是非零值）。
  const conn = cell?.conn ?? cell?.run?.Connection;
  const note = cell?.run?.Note ?? "";

  const handleCopy = useCallback(async () => {
    setCopyError(null);
    try {
      const md = await API.failureReport(
        selection.targetID,
        selection.caseID,
        selection.stepIndex,
      );
      await navigator.clipboard.writeText(md);
      setCopyState("copied");
      setTimeout(() => setCopyState("idle"), 2000);
    } catch (e) {
      // 失败原因必须露出来：「还没有执行过运行」和「剪贴板不可用」是两件
      // 完全不同的事，一个裸的「复制失败」把它们抹平了。
      setCopyError(e instanceof Error ? e.message : String(e));
      setCopyState("error");
      setTimeout(() => setCopyState("idle"), 2000);
    }
  }, [selection]);

  const copyLabel = copyState === "copied" ? "已复制" : copyState === "error" ? "复制失败" : "复制报告";

  // 运行途中的报告属于上一轮：后端在接受新一轮时就把它作废了，这里也不该
  // 把按钮摆在那里让人点出一个错误。
  const copyButton = (
    <button
      className="detail-copy-btn"
      onClick={handleCopy}
      disabled={running}
      title={running ? "运行结束后才能生成报告" : undefined}
      data-testid="copy-report"
    >
      {copyLabel}
    </button>
  );

  const copyErrorLine = copyError && (
    <p className="detail-copy-error" data-testid="copy-error">{copyError}</p>
  );

  // Connection-layer segment (stepIndex === -1): no business-layer columns.
  if (selection.stepIndex === -1) {
    return (
      <div className="detail-panel" data-testid="detail-panel">
        <div className="detail-toolbar">
          {copyButton}
          <button className="detail-close-btn" onClick={onClose} aria-label="关闭">
            ×
          </button>
        </div>
        <ConnectionFailure conn={conn} note={note} />
        {copyErrorLine}
      </div>
    );
  }

  // Step not arrived yet (sparse hole).
  if (!step) {
    return (
      <div className="detail-panel" data-testid="detail-panel">
        <div className="detail-toolbar">
          <button className="detail-close-btn" onClick={onClose} aria-label="关闭">
            ×
          </button>
        </div>
        <p className="detail-loading">步骤数据加载中…</p>
      </div>
    );
  }

  const failed = failedPaths(step.Assertions);

  return (
    <div className="detail-panel" data-testid="detail-panel">
      <div className="detail-toolbar">
        <span className="detail-step-name">{step.Name || `步骤 ${selection.stepIndex + 1}`}</span>
        {copyButton}
        <button className="detail-close-btn" onClick={onClose} aria-label="关闭">
          ×
        </button>
      </div>

      {copyErrorLine}

      {step.Error && <p className="detail-step-error">{step.Error}</p>}
      {step.Detail && (
        <details className="detail-step-detail">
          <summary>详细信息</summary>
          <pre>{step.Detail}</pre>
        </details>
      )}

      {step.SkippedUndecodable > 0 && (
        <p className="detail-decode-warn">
          等待期间跳过了 {step.SkippedUndecodable} 条无法解码的消息
        </p>
      )}

      <div className="detail-columns">
        <MessageColumn title="发出报文" message={step.Sent} />
        <MessageColumn
          title="收到报文"
          message={step.Received}
          failedAssertPaths={failed}
        />
        <AssertionColumn assertions={step.Assertions} />
      </div>
    </div>
  );
}

import { useState, useCallback, useMemo } from "react";
import type { Message, Result, StepRun, ConnResult } from "../mygo";
import { API } from "../mygo";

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
  /** The step data; undefined when not yet received (sparse array hole). */
  step: StepRun | undefined;
  /** Connection result for this (target, case) cell. */
  conn: ConnResult | undefined;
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

function ConnectionFailure({ conn }: { conn: ConnResult | undefined }) {
  return (
    <div className="detail-conn-fail">
      <p className="detail-conn-title">连接失败</p>
      {conn?.Error && <p className="detail-conn-error">{conn.Error}</p>}
      {!conn && <p className="detail-conn-error">连接未建立</p>}
    </div>
  );
}

// ---------------------------------------------------------------------------
// DetailPanel
// ---------------------------------------------------------------------------

export function DetailPanel({ selection, step, conn, onClose }: Props) {
  const [copyState, setCopyState] = useState<CopyState>("idle");

  const handleCopy = useCallback(async () => {
    try {
      const md = await API.failureReport(
        selection.targetID,
        selection.caseID,
        selection.stepIndex,
      );
      await navigator.clipboard.writeText(md);
      setCopyState("copied");
      setTimeout(() => setCopyState("idle"), 2000);
    } catch {
      setCopyState("error");
      setTimeout(() => setCopyState("idle"), 2000);
    }
  }, [selection]);

  const copyLabel = copyState === "copied" ? "已复制" : copyState === "error" ? "复制失败" : "复制报告";

  // Connection-layer failure (stepIndex === -1): no business-layer columns.
  if (selection.stepIndex === -1) {
    return (
      <div className="detail-panel" data-testid="detail-panel">
        <div className="detail-toolbar">
          <button className="detail-copy-btn" onClick={handleCopy} data-testid="copy-report">
            {copyLabel}
          </button>
          <button className="detail-close-btn" onClick={onClose} aria-label="关闭">
            ×
          </button>
        </div>
        <ConnectionFailure conn={conn} />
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
        <button className="detail-copy-btn" onClick={handleCopy} data-testid="copy-report">
          {copyLabel}
        </button>
        <button className="detail-close-btn" onClick={onClose} aria-label="关闭">
          ×
        </button>
      </div>

      {step.Error && <p className="detail-step-error">{step.Error}</p>}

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

import { useEffect, useState } from "react";
import { readBoard } from "./board-client";
import { useLive } from "./live";
import { t } from "./pwa-language";

type Span = {
  Kind: string;
  Turn: string;
  Child: string;
  Call: string;
  StartID: string;
  EndID: string;
  Start: string;
  End: string;
  Millis: number;
};
type Run = {
  Execution: string;
  Session: string;
  State: string;
  Started: string;
  Ended?: string;
  LastReport?: string;
  VerifiedAt?: string;
  Truncated: boolean;
  Review: {
    Calls: number;
    Failures: number;
    Retries: number;
    Incomplete: number;
    ActiveMS: number;
    WaitMS: number;
    ObservedMS: number;
    OverlapMS: number;
    Turns: number;
    Spans: Span[];
  };
};
const duration = (ms: number) =>
  (ms / 1000).toLocaleString(undefined, { maximumFractionDigits: 3 }) + " s";
const kind: Record<string, string> = {
  wait_approval: t("Approval", "等待审批"),
  wait_user: t("User", "等待用户"),
  child_start: t("Child", "子任务"),
  tool_start: t("Tool", "工具调用"),
  turn_start: t("Turn", "轮次"),
};

export function ExecutionReview({
  project,
  ticket,
  logout,
}: {
  project: string;
  ticket: string;
  logout: () => void;
}) {
  const [open, toggle] = useState(false);
  const [runs, set] = useState<Run[]>();
  const [failed, fail] = useState(false);
  const [offset, go] = useState(0);
  const [sequence, refresh] = useState(0);
  // Keep keyed, expanded runs mounted while refreshing the same page.
  const reload = () => refresh((n) => n + 1);
  const changePage = (next: number) => {
    set(undefined);
    go(next);
  };
  useLive("activity board projects", () => {
    if (open) reload();
  });
  useEffect(() => {
    if (!open) return;
    const c = new AbortController();
    fail(false);
    const query = new URLSearchParams({
      project_id: project,
      ticket_id: ticket,
      offset: String(offset),
      limit: "5",
    });
    readBoard("/activity?" + query, c.signal, logout)
      .then((data) => {
        if (!Array.isArray(data.executions)) throw Error();
        if (!c.signal.aborted) set(data.executions);
      })
      .catch(() => {
        if (!c.signal.aborted) {
          set(undefined);
          fail(true);
        }
      });
    const timer = setInterval(reload, 60000);
    return () => {
      clearInterval(timer);
      c.abort();
    };
  }, [project, ticket, open, offset, sequence]);
  return (
    <details
      onToggle={(e) => {
        toggle(e.currentTarget.open);
        if (!e.currentTarget.open) {
          set(undefined);
          go(0);
        }
      }}
    >
      <summary>{t("Execution review", "执行复盘")}</summary>
      {open && (
        <>
          <p>
            {t(
              "Historical observations. A turn is inferred only from an exclusive execution window. Silence is unclassified. Turn end is not acceptance.",
              "历史观测。仅按会话唯一执行区间推断轮次归属。静默时间不分类，轮次结束不代表验收。",
            )}
          </p>
          {failed ? (
            <p role="alert">
              {t("Unavailable", "暂不可用")}{" "}
              <button type="button" onClick={reload}>
                {t("Retry", "重试")}
              </button>
            </p>
          ) : !runs ? (
            <p role="status">{t("Reading…", "正在读取…")}</p>
          ) : !runs.length ? (
            <p>{t("No attributable observations", "暂无可归属的观测")}</p>
          ) : null}
          {runs?.map(({ Review: r, ...x }) => (
            <details key={x.Execution}>
              <summary>
                {new Date(x.Started).toLocaleString()} · {x.State} · {r.Turns}{" "}
                {t("turns", "轮")}
              </summary>
              <p>
                {t("Session / execution", "会话 / 执行")} · {x.Session} /{" "}
                {x.Execution}
              </p>
              <p>
                {t("Observed wall time", "已观测墙钟时间")}{" "}
                {duration(r.ObservedMS)} ·{" "}
                {t("Tools and children", "工具与子任务")} {duration(r.ActiveMS)}{" "}
                · {t("Explicit wait", "明确等待")} {duration(r.WaitMS)} ·{" "}
                {t("Overlap", "重叠")} {duration(r.OverlapMS)}
              </p>
              <p>
                {t("Calls", "调用")} {r.Calls} · {t("Failures", "失败")}{" "}
                {r.Failures} · {t("Confirmed retries", "有据重试")} {r.Retries}
              </p>
              {(x.Truncated || r.Incomplete > 0) && (
                <p role="status">
                  {t("Partial history", "记录不完整")} · {r.Incomplete}{" "}
                  {t("gaps", "处缺口")}{" "}
                  {x.Truncated &&
                    t("Latest 2000 events only", "仅最近 2000 条")}
                </p>
              )}
              {x.LastReport && (
                <p>
                  {t("Last report", "最近进展回执")} · {x.LastReport}
                </p>
              )}
              {x.VerifiedAt && (
                <p>
                  {t("Last provider verification", "最近来源验证")} ·{" "}
                  {new Date(x.VerifiedAt).toLocaleString()}
                </p>
              )}
              <button
                type="button"
                onClick={() => document.getElementById("tab-checks")?.click()}
              >
                {t("Review outcomes", "核对验收与成果")}
              </button>
              {r.Spans.map((s) => (
                <details key={s.StartID}>
                  <summary>
                    {kind[s.Kind] || s.Kind} ·{" "}
                    {new Date(s.Start).toLocaleTimeString()} ·{" "}
                    {duration(s.Millis)}
                  </summary>
                  <p>
                    {s.Start} → {s.End}
                  </p>
                  <p>
                    {t("Turn", "轮次")} {s.Turn} {s.Child && " · " + s.Child}{" "}
                    {s.Call && " · " + s.Call}
                  </p>
                  <small>
                    {t("Event references", "事件依据")} · {s.StartID} →{" "}
                    {s.EndID}
                  </small>
                </details>
              ))}
            </details>
          ))}
          {(offset > 0 || runs?.length === 5) && (
            <p>
              <button
                type="button"
                disabled={!offset}
                onClick={() => changePage(offset - 5)}
              >
                {t("Previous", "上一页")}
              </button>
              <button
                type="button"
                disabled={runs?.length !== 5}
                onClick={() => changePage(offset + 5)}
              >
                {t("Next", "下一页")}
              </button>
            </p>
          )}
        </>
      )}
    </details>
  );
}

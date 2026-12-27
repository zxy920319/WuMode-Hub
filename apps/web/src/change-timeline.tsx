import { useEffect, useState } from "react";
import { t } from "./pwa-language";
import { mergeDate } from "./merge-date";
import { zh } from "./pwa-language";

type Merge = {
  id: string;
  merge: {
    summary: string;
    url: string;
    pr: number;
    merged_at: string;
    sha: string;
    target: string;
  };
  linked: string[] | null;
  mentioned: string[] | null;
  evidence:
    | {
        id: string;
        kind: string;
        coverage?: string;
        at: string;
        sha?: string;
      }[]
    | null;
};
type RecordRow = {
  At: string;
  Revision: number;
  Action: string;
  Product: string;
  Environment: string;
  Version: string;
  Stage: string;
  Evidence: string;
  Release: string;
};
type Page = {
  items?: Merge[];
  next_offset?: number;
  records?: RecordRow[];
  more?: boolean;
};
type Chain = {
  History: {
    Original: string;
    Successor: string;
    Reason: string;
    Relation: string;
    Action: string;
    Coverage: string;
    Scope: string;
    At: string;
  }[];
  Tickets: Record<string, { Key: string; Title: string }>;
  Effective: string[];
  Review: string[];
};

function useSource<T>(url: string) {
  const [attempt, retry] = useState(0);
  const [result, set] = useState<{ url: string; data?: T; failed?: boolean }>();
  useEffect(() => {
    const ctrl = new AbortController();
    set(undefined);
    fetch(url, { signal: ctrl.signal, redirect: "error", cache: "no-store" })
      .then(async (r) => {
        if (!r.ok) throw Error();
        const data = await r.json();
        if (!ctrl.signal.aborted) set({ url, data });
      })
      .catch(() => {
        if (!ctrl.signal.aborted) set({ url, failed: true });
      });
    return () => ctrl.abort();
  }, [url, attempt]);
  const current = result?.url === url ? result : undefined;
  return {
    data: current?.data,
    status: current?.failed ? (
      <p role="alert">
        {t("Source unavailable", "来源不可用")}{" "}
        <button type="button" onClick={() => retry((x) => x + 1)}>
          {t("Retry", "重试")}
        </button>
      </p>
    ) : (
      <p role="status">{t("Reading…", "正在读取…")}</p>
    ),
  };
}
function ChainView({ url, project }: { url: string; project: string }) {
  const { data, status } = useSource<Chain>(url);
  if (!data) return status;
  function label(id: string) {
    const card = data?.Tickets[id];
    return card ? (
      <a
        href={
          "#board?project=" +
          project +
          "&ticket=" +
          encodeURIComponent(card.Key)
        }
      >
        {card.Key} {card.Title}
      </a>
    ) : (
      t("Unavailable", "不可用")
    );
  }
  return (
    <div className="change-chain">
      {data.History.map((x, i) => (
        <div key={i}>
          <small>
            {new Date(x.At).toLocaleString()} · {x.Relation || x.Action} ·{" "}
            {x.Coverage}
          </small>
          <p>
            {label(x.Original)} → {label(x.Successor)}
          </p>
          <p>
            {x.Reason} {x.Scope}
          </p>
        </div>
      ))}
      {!data.History.length && (
        <p>{t("No recorded decision", "没有已记录的变更决定")}</p>
      )}
      <strong>{t("Current requirement", "当前有效要求")}</strong>{" "}
      {data.Effective.map((id) => (
        <span key={id}>{label(id)}</span>
      ))}
      {!data.Effective.length && t("None confirmed", "暂无可确认的要求")}
      {!!data.Review.length && (
        <p>
          {t(
            "Partial or superseded versions need review",
            "部分覆盖或版本变化，需重新核对",
          )}
        </p>
      )}
    </div>
  );
}
function Linked({
  base,
  project,
  item,
  ticket,
}: {
  base: string;
  project: string;
  item: Merge;
  ticket: string;
}) {
  const [open, toggle] = useState(false);
  const args = new URLSearchParams({
    view: "requirements",
    ticket,
    id: item.id,
    pr: String(item.merge.pr),
  });
  return (
    <details onToggle={(e) => toggle(e.currentTarget.open)}>
      <summary>
        {ticket} · {t("Requirement history", "需求沿革")}
      </summary>
      {open && <ChainView project={project} url={base + "?" + args} />}
    </details>
  );
}
const kinds: Record<string, string> = {
  check: t("Check", "检查"),
  release: t("Release", "发布"),
  deployment: t("Deployment", "部署"),
  runtime: t("Runtime", "运行验证"),
  rollback: t("Rollback", "回滚"),
  reverted: t("Reverted", "已回退"),
  restore: t("Restore", "恢复"),
  review: t("Review", "评审"),
  result: t("Step result", "步骤结果"),
  unknown: t("Unknown", "未知"),
};
export function Timeline({
  url,
  project,
  inspect,
}: {
  url: string;
  project: string;
  inspect: (id: string) => void;
}) {
  const [ledger, switchSource] = useState(false);
  const [offset, go] = useState(0);
  const [filter, search] = useState("");
  const args = new URLSearchParams({
    view: ledger ? "evidence" : "merges",
    offset: String(offset),
  });
  if (!ledger && filter)
    args.set(
      /^#?\d+$/.test(filter)
        ? "pr"
        : /^[a-z][a-z0-9]+-\d+$/i.test(filter)
          ? "ticket"
          : "query",
      filter.replace(/^#(?=\d+$)/, ""),
    );
  const { data, status } = useSource<Page>(url + "?" + args);
  const more = !!data?.more || data?.next_offset !== undefined;
  return (
    <div className="change-timeline">
      <div className="change-tabs">
        {[false, true].map((mode) => (
          <button
            type="button"
            key={String(mode)}
            aria-pressed={ledger === mode}
            onClick={() => {
              switchSource(mode);
              go(0);
            }}
          >
            {mode
              ? t("Delivery evidence", "交付与回滚证据")
              : t("Merged changes", "合并变更")}
          </button>
        ))}
      </div>
      {!ledger && (
        <form
          onSubmit={(e) => {
            e.preventDefault();
            search(String(new FormData(e.currentTarget).get("q") || "").trim());
            go(0);
          }}
        >
          <label>
            {t("Find a change", "查找变更")}
            <input
              type="search"
              defaultValue={filter}
              name="q"
              maxLength={80}
              placeholder={t(
                "Feature, ticket key or #PR",
                "功能、完整票号或 #PR",
              )}
            />
          </label>
          <button>{t("Search", "查询")}</button>
        </form>
      )}
      {ledger && (
        <small>
          {t(
            "Includes non-PR work. Each record describes one step only.",
            "包含非 PR 交付。单步通过仅代表该步骤。",
          )}
        </small>
      )}
      {!data ? (
        status
      ) : !data.items?.length && !data.records?.length ? (
        <p role="status">{t("No matching records", "没有匹配的记录")}</p>
      ) : null}
      {data?.items?.map((x) => (
        <article key={x.id}>
          <header>
            <time>{mergeDate(x.merge.merged_at, zh)}</time>
            <a href={x.merge.url} target="_blank" rel="noreferrer">
              PR #{x.merge.pr} ↗
            </a>
          </header>
          <h4>
            {x.merge.summary || t("See source for details", "请回源核对摘要")}
          </h4>
          <small>
            {t("Merged", "已合并")} · {x.merge.target} ·{" "}
            {x.merge.sha.slice(0, 9)}
          </small>
          {!x.evidence?.some(
            (e) =>
              ["runtime", "deployment", "rollback"].includes(e.kind) &&
              e.sha === x.merge.sha,
          ) && <p>{t("Deployment not confirmed", "部署情况未知")}</p>}
          {x.evidence
            ?.filter((e) => kinds[e.kind])
            .map((e) => (
              <p key={e.id}>
                {kinds[e.kind]} · {e.coverage || t("Scope unknown", "范围未知")}{" "}
                · {e.sha?.slice(0, 9) || t("Version unknown", "版本未知")} ·{" "}
                {new Date(e.at).toLocaleString()}
              </p>
            ))}
          {x.linked?.map((ticket) => (
            <Linked
              key={ticket}
              item={x}
              base={url}
              project={project}
              ticket={ticket}
            />
          ))}
          {!!x.mentioned?.length && (
            <p>
              {t("Author mentions", "作者提及")} · {x.mentioned.join("、")}
            </p>
          )}
          <button type="button" onClick={() => inspect(x.id)}>
            {t("Author notes and sources", "作者说明与证据来源")}
          </button>
        </article>
      ))}
      {data?.records?.map((x) => (
        <article key={x.Revision}>
          <header>
            <time>{new Date(x.At).toLocaleString()}</time>
            <small>#{x.Revision}</small>
          </header>
          <h4>
            {x.Product || x.Release} · {kinds[x.Action] || x.Action} {x.Stage}
          </h4>
          <small>
            {x.Environment} {x.Version}
          </small>
          <pre>{x.Evidence}</pre>
        </article>
      ))}
      {(offset > 0 || more) && (
        <header>
          <button disabled={!offset} onClick={() => go(offset - 20)}>
            {t("Previous", "上一页")}
          </button>
          <span>{1 + offset / 20}</span>
          <button disabled={!more} onClick={() => go(offset + 20)}>
            {t("Next", "下一页")}
          </button>
        </header>
      )}
    </div>
  );
}

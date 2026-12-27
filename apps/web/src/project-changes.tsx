import { Timeline } from "./change-timeline";
import { HubIcon } from "./hub-icon";
import { useEffect, useState, useRef } from "react";
import { mergeDate } from "./merge-date";
import { zh, t } from "./pwa-language";
import "./project-changes.css";

import { DeliveryFacts, type Revision } from "./delivery-facts";
type Change = {
  Facts: Revision[];
  ID: string;
  Repo: number;
  Number: number;
  Status: string;
  URL: string;
  SHA: string;
  Merged: string | null;
  Data: {
    Sections?: Record<string, string>;
    Title: string;
    Body: string;
    Base: string;
    Head: string;
  };
  Notes: { At: string; Actor: string; Body: string }[];
};
const base = "/app/board/workspace";
export function ProjectChanges({
  project,
  csrf,
  repository,
  lastSync,
  archived,
  onBound,
  onSpec,
  disabled,
}: {
  project: string;
  csrf: string;
  repository?: string;
  lastSync?: string;
  archived: boolean;
  onBound: () => void;
  onSpec: (title: string, url: string, id: string) => void;
  disabled: boolean;
}) {
  const url = base + "/changes/" + encodeURIComponent(project);
  const [items, setItems] = useState<Change[]>([]);
  const [repo, setRepo] = useState(repository);
  const [value, setValue] = useState("");
  const [busy, wait] = useState(false);
  const [detail, inspect] = useState(
    () => new URLSearchParams(location.hash.split("?")[1]).get("change") || "",
  );
  const [admin, manage] = useState(!!detail);
  const [offset, go] = useState(0);
  const [more, setMore] = useState(false);
  const [refs, reference] = useState<Change[]>([]);
  const [updates, updated] = useState(0);
  const [error, warn] = useState("");
  const request = useRef({ key: "", id: "" });
  async function reload(signal?: AbortSignal) {
    const response = await fetch(
      url +
        "?view=manage&offset=" +
        offset +
        (detail ? "&id=" + encodeURIComponent(detail) : ""),
      { signal, redirect: "error", cache: "no-store" },
    );
    if (!response.ok) throw Error();
    const rows: Change[] = (await response.json()) || [];
    const sources = await fetch(url + "?view=sources", {
      signal,
      redirect: "error",
      cache: "no-store",
    });
    if (!sources.ok) throw Error();
    const links = await sources.json();
    if (!signal?.aborted) {
      reference(links || []);
      setMore(rows.length > 20);
      setItems(rows.slice(0, 20));
    }
  }
  useEffect(() => setRepo(repository), [repository]);
  useEffect(() => {
    if (!admin) return;
    const c = new AbortController();
    wait(true);
    warn("");
    setItems([]);
    reload(c.signal)
      .catch(() => !c.signal.aborted && warn(t("Read failed", "读取失败")))
      .finally(() => !c.signal.aborted && wait(false));
    return () => c.abort();
  }, [admin, offset, detail]);
  async function save(action: string, body: string, note = "") {
    if (busy) return;
    wait(true);
    warn("");
    const key = JSON.stringify([action, body, note]);
    if (key !== request.current.key)
      request.current = { key, id: crypto.randomUUID() };
    try {
      const result = await fetch(base, {
        method: "POST",
        redirect: "error",
        cache: "no-store",
        headers: { "Content-Type": "application/json", "X-CSRF-Token": csrf },
        body: JSON.stringify({
          Action: action,
          Project: project,
          ID: request.current.id,
          Name: action === "bind" ? body : "",
          Body: body,
          Note: note,
        }),
      });
      if (!result.ok) {
        warn(
          result.status === 409
            ? t(
                "Source changed. Refresh and verify.",
                "来源有变化，请刷新核对。",
              )
            : t(
                "Check the repository, PR link and access.",
                "请核对仓库、PR 链接和访问权限。",
              ),
        );
        return false;
      }
      if (action === "sync") onBound();
      if (action === "bind") {
        setRepo(body);
        onBound();
      }
      await reload();
      updated((n) => n + 1);
      request.current.key = "";
      setValue("");
      return true;
    } catch {
      warn(
        t(
          "Result unknown. Retry with the same input.",
          "结果未知，请用相同内容重试。",
        ),
      );
      return false;
    } finally {
      wait(false);
    }
  }
  const [query, search] = useState("");
  const selected = detail;
  const matches = items.filter((x) =>
    [
      x.URL,
      "#" + x.Number,
      x.Merged,
      mergeDate(x.Merged, zh),
      x.Data.Title,
      x.Data.Body,
      x.SHA,
      ...x.Notes.map((n) => n.Body),
      ...x.Facts.map((r) =>
        [r.Fact.Subject, r.Fact.Summary, r.Fact.Criterion].join(" "),
      ),
    ]
      .join(" ")
      .toLowerCase()
      .includes(query.trim().toLowerCase()),
  );
  const merged = items.filter((x) => x.Status === "merged");
  return (
    <section className="project-changes" data-area="changes" aria-busy={busy}>
      <header>
        <strong>{t("Change log", "变更记录")}</strong>
        <a href={url + "/CHANGELOG.md"} download="CHANGELOG.md">
          {t("Export Markdown", "导出 Markdown")}
        </a>
      </header>
      <button
        type="button"
        disabled={busy}
        onClick={() => {
          manage(!admin);
          inspect("");
          go(0);
          search("");
        }}
      >
        {admin
          ? t("Back to timeline", "返回变更记录")
          : t("Manage sources and import PRs", "管理来源与导入 PR")}
      </button>
      <div hidden={admin}>
        <Timeline
          project={project}
          url={url}
          inspect={(id) => {
            inspect(id);
            manage(true);
            go(0);
            search("");
          }}
          key={String(lastSync) + updates}
        />
      </div>
      {admin && (
        <>
          {repo && (
            <small>
              GitHub · {repo} ·{" "}
              {lastSync
                ? t("Last successful sync", "最近同步成功") +
                  " " +
                  new Date(lastSync).toLocaleString()
                : t("No successful sync recorded", "尚无成功同步记录")}
            </small>
          )}
          {repo && !archived && (
            <button
              disabled={disabled || busy}
              onClick={() => void save("sync", "")}
            >
              {t("Reconcile recent merges", "核对最近合并")}
            </button>
          )}
          {!archived && (
            <form
              onSubmit={(e) => {
                e.preventDefault();
                if (disabled) return;
                void save(repo ? "import" : "bind", value.trim());
              }}
            >
              <label>
                {repo
                  ? t("GitHub pull request", "GitHub PR 链接")
                  : t(
                      "GitHub owner/repository or authorized App id:123",
                      "GitHub 仓库 owner/repo 或已授权的 App 仓库 id:123",
                    )}
                <input
                  value={value}
                  required
                  placeholder={
                    repo ? "https://github.com/…/pull/72" : "owner/repository"
                  }
                  onChange={(e) => setValue(e.target.value)}
                />
              </label>
              <button disabled={disabled || busy || !value.trim()}>
                {repo ? t("Import", "导入") : t("Connect", "连接")}
              </button>
            </form>
          )}
          {error && <p role="alert">{error}</p>}
          {!busy && !error && !merged.length && (
            <p>
              {t(
                "Import a merged PR to save your first delivery. No ticket needed.",
                "导入已合并的 PR 即可保存首条成果，无需建票。",
              )}
            </p>
          )}
          {items.length > 0 && (
            <label>
              {t("Search this page", "搜索本页记录")}
              <input
                type="search"
                value={query}
                onChange={(e) => search(e.target.value)}
                placeholder={t(
                  "Date, PR, repository or text",
                  "日期、PR、仓库或关键词",
                )}
              />
            </label>
          )}
          {!!items.length && query.trim() && (
            <>
              {!matches.length && (
                <p role="status">
                  {t("No matching changes", "没有匹配的交付记录")}
                </p>
              )}
              <button type="button" onClick={() => search("")}>
                {t("Clear search", "清除搜索")}
              </button>
            </>
          )}
          {matches.map((x) => (
            <details open={selected === x.ID} key={x.ID} id={"change-" + x.ID}>
              <summary>
                #{x.Number} · {x.Data.Title || x.URL} ·{" "}
                {x.Merged
                  ? mergeDate(x.Merged, zh)
                  : x.Status === "pending"
                    ? t("Pending verification", "待核对")
                    : x.Status === "closed"
                      ? t("Closed without merge", "关闭未合并")
                      : t("Open", "尚未合并")}
              </summary>
              {x.Status === "merged" && !archived && (
                <button
                  disabled={disabled || busy}
                  onClick={() =>
                    onSpec(x.Data.Title || "PR #" + x.Number, x.URL, x.ID)
                  }
                >
                  {t("Draft spec from delivery", "从成果起草规格")}
                </button>
              )}
              <button
                onClick={() =>
                  void navigator.clipboard
                    .writeText(
                      location.href.split("#")[0] +
                        "#board?project=" +
                        project +
                        "&change=" +
                        x.ID,
                    )
                    .catch(() => warn(t("Copy failed", "复制失败")))
                }
              >
                {t("Copy link", "复制链接")}
              </button>
              <a href={x.URL} target="_blank" rel="noreferrer">
                GitHub <HubIcon name="ArrowUpRight" />
              </a>
              {!archived && (
                <button
                  disabled={busy}
                  onClick={() => void save("import", x.URL)}
                >
                  {t("Recheck", "重新核对")}
                </button>
              )}
              {x.Merged && (
                <p>
                  {x.Data.Head} → {x.Data.Base}
                  <br />
                  {x.Merged} · {x.SHA}
                </p>
              )}
              <small>
                {t(
                  "Author notes. Checks, release and deployment unverified.",
                  "以下为作者记录。检查、发布、部署和运行状态未独立核实。",
                )}
              </small>
              {x.Data.Sections ? (
                <>
                  {Object.entries({
                    Problem: t("Problem", "问题"),
                    Outcome: t("Outcome", "最终行为"),
                    Decisions: t("Decisions", "取舍"),
                    Verification: t("Verification", "验证"),
                    Next: t("Next", "后续想法"),
                  }).map(([key, title]) => (
                    <div key={key}>
                      <strong>{title}</strong>
                      <pre>
                        {x.Data.Sections?.[key] || t("Not recorded", "未记录")}
                      </pre>
                    </div>
                  ))}
                  <details>
                    <summary>{t("Original PR description", "PR 原文")}</summary>
                    <pre>{x.Data.Body}</pre>
                  </details>
                </>
              ) : (
                <pre>{x.Data.Body || t("Not recorded", "未记录")}</pre>
              )}
              {x.Merged && (
                <DeliveryFacts
                  row={x}
                  rows={refs}
                  project={project}
                  save={save}
                  disabled={busy}
                  archived={archived}
                />
              )}
              {x.Notes.map((n, i) => (
                <div key={i}>
                  <small>
                    {n.At} · {n.Actor}
                  </small>
                  <pre>{n.Body}</pre>
                </div>
              ))}
              {x.Merged && !archived && (
                <form
                  onSubmit={async (e) => {
                    e.preventDefault();
                    const form = e.currentTarget;
                    const note = String(new FormData(form).get("note") || "");
                    if (note.trim() && (await save("annotate", x.ID, note)))
                      form.reset();
                  }}
                >
                  <label>
                    {t(
                      "Context, verification or follow-up",
                      "补充背景、验证或后续想法",
                    )}
                    <textarea name="note" required maxLength={5000} />
                  </label>
                  <button disabled={busy}>{t("Append", "追加说明")}</button>
                </form>
              )}
            </details>
          ))}
          {!detail && (offset > 0 || more) && (
            <header>
              <button
                disabled={busy || !offset}
                onClick={() => go(offset - 20)}
              >
                {t("Previous", "上一页")}
              </button>
              <button disabled={busy || !more} onClick={() => go(offset + 20)}>
                {t("Next", "下一页")}
              </button>
            </header>
          )}
        </>
      )}
    </section>
  );
}

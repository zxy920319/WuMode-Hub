import { useState, useEffect } from "react";
import { t } from "./pwa-language";
import type { Target } from "./template-options";
import type { Card } from "./board-client";

export type MainChange = {
  Repository: number;
  Branch: string;
  PR: number;
  Ticket: string;
  SHA: string;
  Status: string;
  Reason: string;
  At: string;
};
export type ReleaseTarget = {
  Attention?: string[];
  Product: string;
  Target: Target;
  Main: MainChange[] | null;
  Pending: number;
  Build: string;
  Running: string;
  VerifiedAt: string | null;
  Artifacts: string[] | null;
  Unknown: string;
  Evidence: string;
  Release: string;
};
export const targetKey = (r: ReleaseTarget) =>
  JSON.stringify([
    r.Product,
    r.Target.Repository,
    r.Target.Branch,
    r.Target.Environment,
  ]);
export const destination = (r: ReleaseTarget) =>
  [
    r.Product || t("Unassigned", "待确认目标"),
    r.Target.Environment,
    r.Target.FullName || r.Target.Repository,
    r.Target.Branch,
  ]
    .filter(Boolean)
    .join(" · ");
export const pendingCount = (rows: ReleaseTarget[]) =>
  rows.reduce((n, r) => n + r.Pending, 0);
export function releaseLabel(s: string) {
  const names: Record<string, string> = {
    waiting: "待发布",
    await_batch: "待发布",
    pending: "待授权",
    approved: "已授权，等待执行",
    running: "部署中",
    verify: "待验证",
    delivered: "已交付",
    failed: "交付异常",
    unknown: "缺少运行证据",
    rollback: "已回滚",
    reverted: "已撤回",
    paused: "已暂缓",
    defer: "已暂缓",
    exempt: "无需部署",
    waive: "已豁免",
    confirm_target: "缺少目标信息",
    excluded: "本批未包含",
    superseded: "已被替代",
  };
  return t(s.replaceAll("_", " "), names[s] || s);
}
export const shortVersion = (s: string) =>
  s?.match(/^[0-9a-f]{40}$/) ? s.slice(0, 10) : s || t("Unknown", "未知");
export const when = (value: string | null) =>
  value ? new Date(value).toLocaleString() : "—";
export function ReleaseInventory({
  rows,
  project,
  stage,
  cards,
  open,
  prepare,
}: {
  rows: ReleaseTarget[];
  project: string;
  stage?: string;
  cards: Card[];
  open: (c: Card) => void;
  prepare?: (target?: ReleaseTarget) => void;
}) {
  const [filter, set] = useState(
      () =>
        new URLSearchParams(location.hash.split("?")[1]).get("release") || "",
    ),
    [status, choose] = useState("");
  useEffect(() => {
    const params = new URLSearchParams(location.hash.split("?")[1]);
    if (params.get("project") !== project || !params.has("release")) return;
    const panel = document.querySelector<HTMLDetailsElement>(
      ".project-board .delivery-summary",
    );
    if (panel) {
      panel.open = true;
      panel.scrollIntoView({ block: "start" });
    }
  }, [project]);
  const states = Array.from(
    new Set(rows.flatMap((r) => (r.Main || []).map((m) => m.Status))),
  );
  const selected = rows.find((r) => targetKey(r) === filter);
  const visible = (selected ? [selected] : rows)
    .map((r) => ({
      ...r,
      Main: (r.Main || []).filter((m) => !status || m.Status === status),
    }))
    .filter((r) => !status || r.Main.length);
  const lookup = new Map(cards.map((c) => [c.ID, c]));
  function configure() {
    if (prepare) {
      prepare(selected || (rows.length === 1 ? rows[0] : undefined));
      return;
    }
    const el = document.querySelector<HTMLDetailsElement>(
      ".delivery-summary .template-editor",
    );
    if (el) {
      el.open = true;
      el.querySelector("summary")?.focus();
      el.scrollIntoView({ block: "start" });
    }
  }
  return (
    <section
      className="release-inventory"
      aria-label={t("Version comparison", "版本对照")}
    >
      <div className="release-toolbar">
        <label>
          {t("Target", "目标")}{" "}
          <select
            value={selected ? filter : ""}
            onChange={(e) => set(e.target.value)}
          >
            <option value="">{t("All targets", "全部目标")}</option>
            {rows.map((r) => (
              <option key={targetKey(r)} value={targetKey(r)}>
                {destination(r)}
              </option>
            ))}
          </select>
        </label>
        <label>
          {t("Status", "状态")}{" "}
          <select value={status} onChange={(e) => choose(e.target.value)}>
            <option value="">{t("All states", "全部状态")}</option>
            {states.map((s) => (
              <option key={s} value={s}>
                {releaseLabel(s)}
              </option>
            ))}
          </select>
        </label>
        {stage !== "archived" && (
          <button type="button" onClick={configure}>
            {stage === "developing"
              ? t("Prepare first deployment", "准备首次部署")
              : t("Prepare deployment", "准备部署")}
          </button>
        )}
      </div>
      {!visible.length && (
        <p>
          {rows.length
            ? t("No matching changes", "没有符合筛选的变更")
            : t(
                "No synchronized main or runtime evidence yet.",
                "还没有同步主线或运行证据。",
              )}
        </p>
      )}
      {visible.map((r) => (
        <article key={targetKey(r)}>
          <strong>{destination(r)}</strong>
          <dl>
            {[
              [t("Running", "运行"), r.Running],
              [t("Build", "构建"), r.Build],
              [
                "Main",
                rows.find((x) => targetKey(x) === targetKey(r))?.Main?.[0]
                  ?.SHA || "",
              ],
              [t("Last verified", "上次验证"), when(r.VerifiedAt)],
            ].map(([label, v]) => (
              <div key={label}>
                <dt>{label}</dt>
                <dd title={v}>{shortVersion(v)}</dd>
              </div>
            ))}
          </dl>
          <p>
            {[r.Release, r.Unknown, r.Evidence, ...(r.Artifacts || [])]
              .filter(Boolean)
              .join(" · ")}
          </p>
          <details open={!!status}>
            <summary>
              {t("Differences", "差异")} {r.Pending} ·{" "}
              {t("Changes shown", "所列变更")} {r.Main.length}
            </summary>
            {r.Main.map((m) => {
              const card = lookup.get(m.Ticket);
              return (
                <div className="release-line" key={m.SHA + m.Ticket}>
                  <b>{releaseLabel(m.Status)}</b>
                  {card ? (
                    <button type="button" onClick={() => open(card)}>
                      {card.Key} · {card.Title}
                    </button>
                  ) : m.Ticket ? (
                    <a
                      href={
                        "#board?project=" +
                        encodeURIComponent(project) +
                        "&ticket=" +
                        encodeURIComponent(m.Ticket) +
                        "&history=1"
                      }
                    >
                      {m.Ticket}
                    </a>
                  ) : (
                    t("No ticket", "无关联工单")
                  )}
                  {m.PR > 0 &&
                    (r.Target.FullName ? (
                      <a
                        href={
                          "https://github.com/" +
                          r.Target.FullName.split("/")
                            .map(encodeURIComponent)
                            .join("/") +
                          "/pull/" +
                          m.PR
                        }
                        rel="noreferrer"
                        target="_blank"
                      >
                        PR #{m.PR}
                      </a>
                    ) : (
                      "PR #" + m.PR
                    ))}
                  <code>{m.SHA}</code>
                  <small>
                    {when(m.At)} ·{" "}
                    {m.Reason ||
                      r.Unknown ||
                      t("See release record", "查看批次记录")}
                  </small>
                </div>
              );
            })}
          </details>
        </article>
      ))}
    </section>
  );
}

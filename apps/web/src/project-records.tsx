import { postJSON } from "./post-json";
import { FileLibrary } from "./file-library";
import { useLive } from "./live";
import { useState, useEffect, useLayoutEffect, useRef } from "react";
import { t } from "./pwa-language";
const observations = ["effective", "unchanged", "regressed", "unknown"];
type Entry = {
  scope?: string;
  target?: string;
  ref?: string;
  id: string;
  title: string;
  kind: string;
  body: string;
  source: string;
  version: number;
};
type Data = {
  items: Entry[];
  tasks: { title: string; state: string; id: string }[];
};
const base = "/app/board/workspace";
export function ProjectRecords({
  project,
  csrf,
  disabled,
  reports,
  onEditing,
}: {
  onEditing: (value: boolean) => void;
  project: string;
  csrf: string;
  disabled: boolean;
  reports: { id: string; title: string; revision: number }[];
}) {
  const fresh = (): Entry => ({
    id: crypto.randomUUID(),
    title: "",
    kind: "reference",
    source: "",
    body: "",
    version: 0,
  });
  const [data, set] = useState<Data>({ items: [], tasks: [] }),
    [d, edit] = useState(fresh),
    [problem, warn] = useState(false),
    [busy, wait] = useState(false);
  const [unconfirmed, check] = useState(false);
  const fields = useRef<HTMLFieldSetElement>(null);
  // Focus during the transition commit, before any subsequent typing.
  // A deferred focus could steal input from the next field on a fast Tab.
  useLayoutEffect(() => {
    if (!d.version) return;
    fields.current?.scrollIntoView({block:"center"});
    fields.current?.querySelector<HTMLElement>("input:enabled,textarea:enabled,select:enabled")?.focus({preventScroll:true});
  }, [d.id, d.kind, d.version]);
  const dirty = Boolean(d.version || d.title || d.source || d.body || d.scope || d.target || d.ref);
  useEffect(() => {
    onEditing(dirty || busy);
    return () => onEditing(false);
  }, [dirty, busy, onEditing]);
  function discard() {
    return !busy && !unconfirmed && (!dirty || confirm(t("Discard unsaved record?", "放弃尚未保存的资料？")));
  }
  const missing = [
    !d.title.trim() && t("Title","标题"),
    !d.source.trim() && t("Source","来源"),
    !d.body.trim() && t("Content or attachment","内容或附件"),
    d.kind === "approved" && (!d.target || !d.ref?.trim()) && t("Target","目标"),
  ].filter(Boolean);
  async function load() {
    const res = await fetch(base + "/records/" + project, {
      cache: "no-store",
    });
    if (!res.ok) throw Error();
    const next: Data = await res.json();
    set(next);
    return next;
  }
  useEffect(() => {
    load().catch(() => warn(true));
  }, [project]);
  useLive(
    "projects",
    () => {
      void load().catch(() => warn(true));
    },
    busy,
  );
  async function save() {
    if (busy || missing.length) return;
    wait(true);
    warn(false);
    try {
      if (!unconfirmed) {
        const res = await postJSON(base, csrf, {
          Project: project,
          Action: "record",
          ID: d.id,
          Kind: d.kind,
          Title: d.title,
          Body: d.body,
          Note: d.source,
          Version: d.version,
          AppliesTo: d.scope,
          TargetKind: d.target,
          TargetRef: d.ref,
        });
        if (!res.ok) throw Error();
        check(true);
      }
      const result = await load();
      if (!result.items.some(row => row.id === d.id && row.version > d.version)) throw Error();
      check(false);
      edit(fresh());
    } catch {
      warn(true);
    } finally {
      wait(false);
    }
  }
  const kinds: Record<string, string> = {
    reference: t("Reference", "资料"),
    attachment: t("Attachment", "附件"),
    tool: t("Tool", "工具"),
    candidate: t("Proposal", "复盘候选"),
    approved: t("Approved", "已批准"),
    deferred: t("Deferred", "暂缓"),
    implemented: t("Implemented · awaiting verification", "已落实 · 待验证"),
    effective: t("Verified effective", "已验证有效"),
    unchanged: t("No improvement", "未改善"),
    regressed: t("Regression", "回退"),
    unknown: t("Unknown", "效果未知"),
    rejected: t("Rejected", "已拒绝"),
    action: t("Follow-up", "行动"),
  };
  return (
    <details>
      <summary>
        {t("Resources, tools and follow-ups", "资料、工具与复盘行动")}
      </summary>
      {!disabled && <FileLibrary csrf={csrf} project={project} />}
      {unconfirmed && <p role="status">{t("Saved. Waiting to verify the new revision.", "已提交，等待核对新版本。")}
        <button type="button" disabled={busy} onClick={save}>{t("Check saved version", "核对已保存版本")}</button>
      </p>}
      {problem && !unconfirmed && (
        <p role="alert">
          {t(
            "Check the source, version and file size. Reload before retrying.",
            "请检查来源、版本和文件大小，刷新后重试。",
          )}
        </p>
      )}
      <fieldset ref={fields} disabled={disabled || busy || unconfirmed}>
        {!d.version ? (
          <label>
            {t("Record type", "类别")}
            <select
              value={d.kind}
              onChange={(e) => {
                if (discard()) edit({ ...fresh(), kind: e.target.value });
              }}
            >
              {Object.keys(kinds)
                .slice(0, 4)
                .map((k) => (
                  <option key={k} value={k}>
                    {kinds[k]}
                  </option>
                ))}
            </select>
          </label>
        ) : (
          <strong>
            {kinds[d.kind]} · v{d.version + 1}
          </strong>
        )}
        <label>
          {t("Record name", "名称")}
          <input
            value={d.title} aria-invalid={dirty && !d.title.trim()}
            disabled={
              d.version > 0 &&
              !["tool", "reference", "attachment"].includes(d.kind)
            }
            onChange={(e) => edit({ ...d, title: e.target.value })}
          />
        </label>
        {d.kind === "candidate" && (
          <label>
            {t("Applicable scope", "适用范围")}
            <input
              value={d.scope || ""}
              onChange={(e) => edit({ ...d, scope: e.target.value })}
            />
          </label>
        )}
        {d.kind === "approved" && (
          <>
            <label>
              {t("Target type", "原件类型")}
              <select
                value={d.target || ""}
                onChange={(e) =>
                  edit({ ...d, target: e.target.value, ref: "" })
                }
              >
                <option value="">—</option>
                {[
                  "Charter",
                  "Instructions",
                  "Skill",
                  "Spec",
                  "Ticket",
                  "Memory",
                  "Project",
                ].map((k) => (
                  <option key={k}>{k}</option>
                ))}
              </select>
            </label>
            <label>
              {t("Target reference", "目标原件")}
              {d.target === "Ticket" ? (
                <select
                  value={d.ref || ""}
                  onChange={(e) => edit({ ...d, ref: e.target.value })}
                >
                  <option value="">—</option>
                  {data.tasks.map((a) => (
                    <option key={a.id} value={a.id}>
                      {a.title}
                    </option>
                  ))}
                </select>
              ) : (
                <input
                  value={d.ref || ""}
                  onChange={(e) => edit({ ...d, ref: e.target.value })}
                />
              )}
            </label>
          </>
        )}
        {d.kind === "candidate" ||
        d.kind === "action" ||
        observations.includes(d.kind) ? (
          <label>
            {observations.includes(d.kind)
              ? t("Later case", "后续案例")
              : d.kind === "action"
                ? t("Existing action ticket", "已有行动票")
                : t("Link original", "关联原件")}
            <select
              value={d.source} aria-invalid={dirty && !d.source.trim()}
              onChange={(e) => edit({ ...d, source: e.target.value })}
            >
              <option value="">—</option>
              {d.kind !== "candidate"
                ? data.tasks
                    .filter(
                      (a) =>
                        !observations.includes(d.kind) ||
                        !data.items.some(
                          (r) =>
                            r.id === d.id &&
                            r.kind === "action" &&
                            r.source === a.id,
                        ),
                    )
                    .map((a) => (
                      <option key={a.id} value={a.id}>
                        {a.title} · {a.state}
                      </option>
                    ))
                : reports.map((r) => (
                    <option
                      key={r.id + r.revision}
                      value={r.id + "@" + r.revision}
                    >
                      {r.title} · v{r.revision}
                    </option>
                  ))}
            </select>
          </label>
        ) : (
          <label>
            {d.kind === "implemented"
              ? t("Change version or URL", "落实版本或链接")
              : t("Source or verification evidence", "来源或验证依据")}
            <input
              value={d.source} aria-invalid={dirty && !d.source.trim()}
              disabled={["approved", "rejected", "deferred"].includes(d.kind)}
              onChange={(e) => edit({ ...d, source: e.target.value })}
            />
          </label>
        )}
        {d.kind === "attachment" ? (
          <label>
            {t("File up to 768 KiB", "文件上限 768 KiB")}
            <input
              key={d.id}
              type="file"
              onChange={async (e) => {
                const f = e.target.files?.[0];
                if (!f || !f.size || f.size > 786432) {
                  warn(true);
                  e.target.value = "";
                  return;
                }
                wait(true);
                try {
                  const bytes = new Uint8Array(await f.arrayBuffer());
                  let s = "";
                  for (const v of bytes) s += String.fromCharCode(v);
                  edit({ ...d, title: d.title || f.name, body: btoa(s) });
                  warn(false);
                } catch {
                  warn(true);
                } finally {
                  wait(false);
                }
              }}
            />
          </label>
        ) : d.kind === "tool" ? (
          <label>
            {t("Readiness", "就绪情况")}
            <select
              value={d.body} aria-invalid={dirty && !d.body.trim()}
              onChange={(e) => edit({ ...d, body: e.target.value })}
            >
              <option value="">—</option>
              <option value="ready">{t("Ready", "已就绪")}</option>
              <option value="missing">{t("Missing", "缺失")}</option>
            </select>
          </label>
        ) : (
          <label>
            {d.kind === "implemented"
              ? t("Expected improvement", "期望改善")
              : observations.includes(d.kind)
                ? t("Observed evidence", "观察证据")
                : d.kind === "candidate"
                  ? t("Proposal and evidence", "建议及依据")
                  : t("Details or decision reason", "说明或决定理由")}
            <textarea
              value={d.body} aria-invalid={dirty && !d.body.trim()}
              onChange={(e) => edit({ ...d, body: e.target.value })}
            />
          </label>
        )}
        {dirty && missing.length > 0 && <small role="status">
          {t("Required", "请补充")} · {missing.join(" / ")}
        </small>}
        <button type="button" disabled={missing.length > 0}
          onClick={save}
        >
          {t("Save record", "保存记录")}
        </button>
        <button type="button" onClick={() => { if(discard()) edit(fresh()); }}>
          {t("Clear form", "清空表单")}
        </button>
      </fieldset>
      {data.items.map((r, i) => {
        const task = data.tasks.find((a) => a.id === r.source);
        const report = reports.find(
          (a) => a.id + "@" + a.revision === r.source,
        );
        const latest = data.items.findIndex((a) => a.id === r.id) === i;
        return (
          <details key={r.id + r.version}>
            <summary>
              {r.title} · {kinds[r.kind]} · v{r.version}
            </summary>
            <p>
              {task
                ? task.title + " · " + task.state
                : report
                  ? report.title + " · v" + report.revision
                  : r.source}
            </p>
            {r.kind === "attachment" ? (
              <a
                download={r.title}
                href={"data:application/octet-stream;base64," + r.body}
              >
                {t("Download file", "下载文件")}
              </a>
            ) : (
              <p style={{ whiteSpace: "pre-wrap" }}>{r.body}</p>
            )}
            {latest &&
              !disabled &&
              !busy &&
              (r.kind === "candidate"
                ? ["approved", "rejected", "deferred"]
                : r.kind === "deferred"
                  ? ["approved", "rejected"]
                  : r.kind === "action"
                    ? ["implemented"]
                    : r.kind === "implemented" || observations.includes(r.kind)
                      ? observations
                      : r.kind === "approved"
                        ? ["action"]
                        : ["tool", "reference", "attachment"].includes(r.kind)
                          ? [r.kind]
                          : []
              ).map((k) => (
                <button
                  type="button"
                  key={k}
                  disabled={disabled || busy || unconfirmed}
                  onClick={() => {
                    if (!discard()) return;
                    edit({
                      ...r,
                      kind: k,
                      source:
                        k === "action" ||
                        k === "implemented" ||
                        observations.includes(k)
                          ? ""
                          : r.source,
                      body: k === r.kind && k !== "attachment" ? r.body : "",
                    });
                  }}
                >
                  {k === r.kind && !observations.includes(k)
                    ? t("New revision", "新增版本")
                    : kinds[k]}
                </button>
              ))}
          </details>
        );
      })}
    </details>
  );
}

import { useState } from "react";
import {
  destination,
  releaseLabel,
  targetKey,
  type ReleaseTarget,
} from "./release-inventory";
import type { Binding } from "./template-options";
import { t } from "./pwa-language";
type Entry = { Ticket: string; SHA: string; PR: number; Status: string };
export type Pinned = {
  CI: string;
  Migration: string;
  Downtime: string;
  Backup: string;
  Rollback: string;
  Carry: string;
  Changes: Entry[];
};
const fields = {
  CI: "CI 结果及证据",
  Migration: "迁移或无需迁移的依据",
  Downtime: "停机风险",
  Backup: "备份检查",
  Rollback: "回退条件与步骤",
};
const carried = (p: Pinned) =>
  p.Changes.some((m) =>
    ["paused", "defer", "waive", "exempt", "superseded"].includes(m.Status),
  );
function Contents({
  preview,
  commits,
}: {
  preview: Pinned;
  commits: string[];
}) {
  const known = new Set(preview.Changes.map((m) => m.SHA));
  return (
    <>
      <h4>{t("Full scope", "实际带入的变更")}</h4>
      {preview.Changes.map((m) => (
        <p key={m.Ticket + m.SHA}>
          {m.Ticket || "无票"} · {m.PR ? "PR #" + m.PR : "直接提交"} ·{" "}
          {releaseLabel(m.Status)} · <code>{m.SHA}</code>
        </p>
      ))}
      {commits
        .filter((sha) => !known.has(sha))
        .map((sha) => (
          <p key={sha}>
            未关联提交 · <code>{sha}</code>
          </p>
        ))}
      {carried(preview) && (
        <p role="alert">
          包含暂缓或例外项。无法隔离时请取消，或由本人明确记录本次一并发布的原因。
          {preview.Carry}
        </p>
      )}
    </>
  );
}
export function BatchReview({
  preview,
  previous,
  commits,
  artifact,
  disabled,
  decide,
}: {
  preview: Pinned;
  previous: string;
  commits: string[];
  artifact: string;
  disabled: boolean;
  decide?: (s: string) => void;
}) {
  return (
    <details className="batch-review">
      <summary>核对发布范围 · {commits.length} 项提交</summary>
      <p>
        {previous || "首次发布"} → {commits[0]} · {artifact}
      </p>
      <Contents preview={preview} commits={commits} />
      {Object.entries(fields).map(([field, label]) => (
        <p key={field}>
          {label} · {preview[field as keyof typeof fields]}
        </p>
      ))}
      {decide && (
        <>
          {[
            ["approved", "本人批准此版本及全部变更"],
            ["paused", "暂缓本批"],
            ["cancelled", "取消本批"],
          ].map(([value, label]) => (
            <button
              type="button"
              disabled={disabled}
              key={value}
              onClick={() => decide(value)}
            >
              {label}
            </button>
          ))}
        </>
      )}
    </details>
  );
}
type Draft = Record<string, string>;
export function BatchEditor({
  rows,
  initial,
  binding,
  busy,
  project,
  cancel,
  submit,
}: {
  rows: ReleaseTarget[];
  initial: ReleaseTarget | null;
  binding?: Binding;
  busy: boolean;
  project: string;
  cancel: () => void;
  submit: (v: { Action: string; [key: string]: unknown }) => void;
}) {
  const [key, pick] = useState(initial ? targetKey(initial) : "");
  const row = rows.find((r) => targetKey(r) === key);
  const store = "wumode:preview:" + project + ":" + key;
  const [saved, note] = useState("");
  const [draft, set] = useState<Draft>({});
  const edit = (name: string, value: string) => {
    set({ ...draft, [name]: value });
    note("");
  };
  const changes = (row?.Main || [])
    .filter((m) => m.Status !== "delivered")
    .map(({ Ticket, SHA, PR, Status }) => ({ Ticket, SHA, PR, Status }));
  const preview: Pinned = {
    CI: draft.CI,
    Migration: draft.Migration,
    Downtime: draft.Downtime,
    Backup: draft.Backup,
    Rollback: draft.Rollback,
    Carry: draft.Carry || "",
    Changes: changes,
  };
  const known=[...new Set(changes.map(m=>m.SHA).filter(sha=>/^[a-f0-9]{40}$/.test(sha)))];
  const manifest=draft.manifest??known.join("\n");
  const commits = manifest.trim().split(/\s+/).filter(Boolean);
  const product = row?.Product || draft.product?.trim(),
    environment = row?.Target.Environment || draft.env?.trim();
  const errors = new Map<string,string>();
  if (!row || !binding || row.Target.Repository !== binding.ID)
    errors.set("target","请选择已绑定主仓库的目标。没有记录时先同步主线。");
  if(!product)errors.set("product","请填写产品。");
  if(!environment)errors.set("env","请填写环境。");
  if (row?.VerifiedAt && !row.Running) errors.set("target","请先重新核验运行基线。");
  if (
    !commits.length ||
    commits.some((s) => !/^[a-f0-9]{40}$/.test(s)) ||
    commits.length !== new Set(commits).size ||
    changes.some((m) => !commits.includes(m.SHA))
  )
    errors.set("manifest","请提供完整且不重复的主线 SHA 范围，必须包含上列变更。");
  for(const [field,label] of Object.entries({artifact:"制品标识",...fields,...(carried(preview)?{Carry:"一并发布的原因"}:{})})){
    if(!draft[field]?.trim())errors.set(field,"请填写"+label+"。");
  }
  const attr=(name:string)=>({
    name,value:name==="manifest"?manifest:draft[name]||"",
    "aria-invalid":errors.has(name),
    "aria-describedby":errors.has(name)?"missing-"+name:undefined,
    onChange:(e:{target:{value:string}})=>edit(name,e.target.value),
  });
  const hint=(name:string)=>errors.has(name)&&<small id={"missing-"+name}>{errors.get(name)}</small>;
  return (
    <form
      className="batch-editor"
      onSubmit={(e) => {
        e.preventDefault();
        if (errors.size || !row || !binding || !product || !environment)
          return;
        submit({
          Action: "request",
          Release: crypto.randomUUID(),
          Product: product,
          Environment: environment,
          Previous: row.Running,
          Version: commits[0],
          Artifacts: [draft.artifact],
          Commits: commits,
          Tickets: [...new Set(changes.map((m) => m.Ticket).filter(Boolean))],
          Scope: "完整主线增量",
          Preview: preview,
          Targets: {
            [product]: {
              Kind: "service",
              Environment: environment,
              FullName: binding.FullName,
              Branch: binding.Target,
              Repository: binding.ID,
            },
          },
        });
      }}
    >
      <h3>准备发布</h3>
      <p>保存和提交都不会部署。请勿填写密钥。确认后新增的提交留在下一批。</p>
      {!!errors.size&&<section aria-label="待核对项">
        <h4>还有 {errors.size} 项待核对</h4>
        {[...errors].map(([name,label])=><button type="button" key={name}
          onClick={e=>(e.currentTarget.form?.elements.namedItem(name) as HTMLElement|null)?.focus()}>{label}</button>)}
      </section>}
      <label>
        发布目标
        <select
          name="target" aria-invalid={errors.has("target")} aria-describedby={errors.has("target")?"missing-target":undefined}
          value={key}
          onChange={(e) => {
            pick(e.target.value);
            set({});
            note("");
          }}
        >
          <option value="">选择目标</option>
          {rows.map((r) => (
            <option key={targetKey(r)} value={targetKey(r)}>
              {destination(r)}
            </option>
          ))}
        </select>{hint("target")}
      </label>
      {!row?.Product && (
        <label>
          产品
          <input {...attr("product")} />{hint("product")}
        </label>
      )}
      {!row?.Target.Environment && (
        <label>
          环境
          <input {...attr("env")} />{hint("env")}
        </label>
      )}
      <p>
        当前 · {row?.Running || row?.Unknown || "首次发布"} → 目标 ·{" "}
        {commits[0] || "待填写"}
      </p>
      <label>
        主线完整提交范围，最新在前。使用 git rev-list --first-parent{" "}
        {row?.Running ? row.Running + ".." : ""}目标SHA
        <textarea {...attr("manifest")} />{hint("manifest")}
      </label>
      <Contents preview={preview} commits={commits} />
      {carried(preview) && (
        <label>
          一并发布的原因
          <input {...attr("Carry")} />{hint("Carry")}
        </label>
      )}
      {Object.entries({ artifact: "制品标识", ...fields }).map(
        ([field, label]) => (
          <label key={field}>
            {label}
            <input {...attr(field)} />{hint(field)}
          </label>
        ),
      )}
      <small>{known.length?"已从台账带入已知变更，请按最新在前核对顺序并补全未关联提交。":"暂无可带入的提交，请先核对主线。"}</small>
      <div>
        <button
          type="button"
          onClick={() => {
            try {
              sessionStorage.setItem(store, JSON.stringify({...draft,manifest}));
              note("本页会话草稿已保存");
            } catch {
              note("草稿未保存");
            }
          }}
        >
          保存草稿
        </button>
        <button
          type="button"
          onClick={() => {
            try {
              set(JSON.parse(sessionStorage.getItem(store) || "{}"));
              note("请重新核对当前范围");
            } catch {
              note("草稿不可用");
            }
          }}
        >
          读取草稿
        </button>
        <button type="button" onClick={cancel}>
          取消准备
        </button>
        <button type="submit" disabled={busy || !!errors.size}>
          提交待授权
        </button>
      </div>
      <output>{saved}</output>
    </form>
  );
}

import { postJSON } from "./post-json";
import { useEffect, useState } from "react";
import { t } from "./pwa-language";
type Review = {
  kind: string;
  note: string;
  at: string;
  version: number;
  id: string;
};
export function ResultReviews({
  project,
  ticket,
  csrf,
}: {
  project: string;
  ticket: string;
  csrf: string;
}) {
  const [rows, set] = useState<Review[]>([]),
    [busy, wait] = useState(true),
    [error, warn] = useState(false),
    [note, edit] = useState(""),
    [kind, choose] = useState("addition");
  type Submission = { Key:string; Kind:string; Note:string; Version:number };
  const slot = "witchup-draft::" + window.witchupDrafts.current() + ":result:" + project + ":" + ticket;
  const [pending, keep] = useState<Submission | undefined>(() => {
    try { return JSON.parse(sessionStorage.getItem(slot) || "null") || undefined; }
    catch { return undefined; }
  });
  const [status, say] = useState("");
  const url = "/app/board/workspace";
  function remember(value?: Submission) {
    keep(value);
    try {
      if(value) sessionStorage.setItem(slot, JSON.stringify(value));
      else sessionStorage.removeItem(slot);
    } catch { if(value) say(t("Keep this tab open to verify.", "请保持当前页面打开以核对结果。")); }
  }
  async function reload(request = pending) {
    wait(true);
    try {
      const res = await fetch(url + "/reviews?" + new URLSearchParams({project,ticket}), {
        cache:"no-store",redirect:"error"
      });
      if (!res.ok) {
        if ([401,403,404].includes(res.status)) set([]);
        throw Error(String(res.status));
      }
      const history: Review[] = await res.json();
      set(history);
      if (request) {
        if (history.some(row => row.id === request.Key)) {
          remember(); edit(""); choose("addition");
          say(t("Review verified", "已核对复核记录"));
        } else {
          edit(request.Note); choose(request.Kind);
          say(t("No matching receipt yet. Verify before starting another operation.", "尚未查到本次回执，请先核对，再决定重试或另行编辑。"));
        }
      } else say("");
      warn(false);
    } catch(e) {
      warn(true);
      say(["401","403","404"].includes((e as Error).message)
        ? t("Check sign-in and task access.", "请核对登录、项目和任务权限。")
        : t("Could not read review history.", "未能读取复核历史。"));
    } finally { wait(false); }
  }
  useEffect(() => { void reload(); }, []);
  async function submit() {
    if (busy) return;
    const request = pending ?? {Key:crypto.randomUUID(),Kind:kind,Note:note.trim(),Version:rows.length};
    remember(request);
    wait(true);
    try {
      const response=await postJSON(url, csrf, {Action:"review", Project:project, ID:ticket, ...request});
      if ([400,401,403,404].includes(response.status)) {
        remember(); wait(false);
        say(t("Not saved. Check input and access.", "未保存，请核对输入与权限。"));
        return;
      }
    } catch { /* a lost response must be reconciled with the original ID */ }
    await reload(request);
  }
  const labels: Record<string, string> = {
    addition: t("Separate request", "独立新增需求"),
    defect: t("Original requirement affected", "原要求存在缺陷"),
    verified: t("Correction verified", "整改已核验"),
  };
  const open =
    rows.filter((r) => r.kind !== "addition").at(-1)?.kind === "defect";
  return (
    <details className="detail-review" open={open || error || !!pending || !!status}>
      <summary>
        {open
          ? t("Correction needed", "原卡待整改")
          : t("Result history and follow-up", "成果历史与后续")}
      </summary>
      {rows.map((r) => (
        <p key={r.id}>
          <strong>{labels[r.kind]}</strong> · {new Date(r.at).toLocaleString()}{" "}
          · v{r.version}
          <br />
          {r.note}
        </p>
      ))}
      {status && <p role={error ? "alert" : "status"}>{status}</p>}
      {error ? (
        <button
          disabled={busy}
          onClick={() => void reload()}
        >
          {t("Reload to verify", "重新读取核对结果")}
        </button>
      ) : (
        pending ? <fieldset disabled={busy}>
          <p>{labels[pending.Kind]} · {pending.Note}</p>
          <button onClick={()=>void reload()}>{t("Check receipt","核对回执")}</button>
          <button disabled={pending.Version!==rows.length} onClick={submit}>{t("Retry same request","按原请求重试")}</button>
          <button onClick={()=>{if(confirm(t("Start a separate operation? Verify the original first.", "已核对原记录，确定以新操作重新编辑？"))) {remember();say("");}}}>{t("Edit as new","作为新操作编辑")}</button>
        </fieldset> : <fieldset disabled={busy}>
          <select
            aria-label={t("Follow-up type", "后续类型")}
            value={kind}
            onChange={(e) => {
              choose(e.target.value);
            }}
          >
            {Object.entries(labels)
              .filter(([k]) => k !== "verified" || open)
              .map(([k, label]) => (
                <option key={k} value={k}>
                  {label}
                </option>
              ))}
          </select>
          <label>
            {kind === "addition"
              ? t("New task title", "新任务标题")
              : kind === "defect"
                ? t(
                    "Affected criteria and observed defect",
                    "受影响的验收项及缺陷",
                  )
                : t("Evidence for all corrections", "全部整改的验证证据")}
            <textarea
              value={note}
              maxLength={200}
              onChange={(e) => {
                edit(e.target.value);
              }}
            />
          </label>
          <button
            disabled={!note.trim()}
            onClick={submit}
          >
            {kind === "addition"
              ? t("Create separate task", "另建任务")
              : t("Record review", "记录复核")}
          </button>
        </fieldset>
      )}
    </details>
  );
}

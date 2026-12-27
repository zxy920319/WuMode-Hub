import { useState, useRef } from "react";
import { t } from "./pwa-language";

type Link = {
  ticket_id: string;
  request_id: string;
  pr: number;
  target: string;
  head: string;
  reason: string;
  linked_at: string;
  binding_revision: number;
  policy_revision: number;
};
type Check = Pick<Link, "target" | "head" | "binding_revision" | "policy_revision"> & {
  checked_at: string;
  decision: string;
  mapping: Record<number, string[]>;
};
type History = { links: Link[]; checks: Check[] };

export function PullLinks({project, ticket, csrf}: {
  project: string; ticket: string; csrf: string;
}) {
  const [history, setHistory] = useState<History>();
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState("");
  const request = useRef({input: "", id: ""});
  const base = "/app/board/workspace";
  async function update(action = "", body = "", note = "") {
    if (busy) return;
    setBusy(true);
    setMessage("");
    try {
      if (action) {
        const input = JSON.stringify([action, body, note]);
        if (input !== request.current.input)
          request.current = {input, id: crypto.randomUUID()};
        const response = await fetch(base, {
          method: "POST", redirect: "error", cache: "no-store",
          headers: {"Content-Type": "application/json", "X-CSRF-Token": csrf},
          body: JSON.stringify({Project: project, ID: request.current.id,
            Action: action, TicketID: ticket, Body: body, Note: note}),
        });
        if (!response.ok) {
          setMessage(response.status === 409 || response.status === 400
            ? t("Check the PR, target, ticket and backfill reason.", "请核对 PR、目标分支、工单和补录原因。")
            : t("Could not verify the PR. Try again later.", "暂时无法核对 PR，请稍后重试。"));
          return;
        }
      }
      const result = await fetch(base + "/pull-links/" + project, {cache: "no-store", redirect: "error"});
      if (!result.ok) throw Error();
      const data: History = await result.json();
      setHistory(data);
      request.current.input = "";
      if (action) setMessage(action === "link_pull"
        ? t("Link saved. Recheck open PRs to review this commit.", "已保存关联。可重新检查开放的 PR，核对这次提交。")
        : t("Open PRs checked.", "已检查开放的 PR。"));
    } catch {
      setMessage(t("Result unknown. Refresh before retrying.", "结果未知，请先刷新记录再重试。"));
    } finally { setBusy(false); }
  }
  return <details onToggle={e => { if (e.currentTarget.open) void update(); }}>
    <summary>{t("Link an existing PR", "关联已有 PR")}</summary>
    <p>{t("Status publishing is off. GitHub can reuse a check across PRs with the same commit, even when Hub is offline.", "当前未向 GitHub 写入验票状态。同一提交的多个 PR 可能共用绿灯，Hub 离线后旧绿灯仍可能有效。")}</p>
    <form onSubmit={e => {
      e.preventDefault();
      e.stopPropagation();
      const data = new FormData(e.currentTarget);
      void update("link_pull", String(data.get("url")).trim(), String(data.get("reason")).trim());
    }}>
      <label>{t("GitHub PR URL", "GitHub PR 地址")}
        <input type="url" required name="url" placeholder="https://github.com/example/demo/pull/42" />
      </label>
      <label>{t("Backfill reason (required for work without an active run)", "补录原因（没有执行记录时必填）")}
        <input name="reason" maxLength={256} />
      </label>
      <button disabled={busy} type="submit">{t("Link PR", "关联 PR")}</button>
      <button disabled={busy} type="button" onClick={()=>void update("recheck_pulls")}>{t("Recheck open PRs", "重新检查开放的 PR")}</button>
      <button disabled={busy} type="button" onClick={()=>void update()}>{t("Refresh history", "刷新记录")}</button>
    </form>
    <p role="status">{busy ? t("Checking…","正在核对…") : message}</p>
    {history?.links.filter(l=>l.ticket_id===ticket).map(l=>{
      const check=history.checks.find(c=>c.head===l.head && c.target===l.target &&
        c.binding_revision===l.binding_revision && c.policy_revision===l.policy_revision &&
        c.mapping[l.pr]?.includes(ticket));
      return <p key={l.request_id}>PR #{l.pr} → {l.target} · <code>{l.head.slice(0,8)}</code>{" "}
        · {new Date(l.linked_at).toLocaleString()} {l.reason}
        <br/>{check ? <>
          {check.decision==="success" ? t("Local check passed", "本地核对通过") : t("Review ticket links", "请复核关联")}
          {" · "}{new Date(check.checked_at).toLocaleString()}
        </> : t("No check recorded for this revision", "本次提交暂无核对记录")}
      </p>;
    })}
  </details>;
}

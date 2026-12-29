import { useState } from "react";
import { Layers } from "lucide-react";
import { HubIcon } from "./hub-icon";
import { postJSON } from "./post-json";
import { t } from "./pwa-language";

type Option = { ID: string; Name: string; Member: boolean; Documents: number; CharterSource: boolean };
type Selection = { Origin: string; Space: string };
type Change = Selection & { Commit: string; Time: string; State: string };
type Catalog = {
  Commit: string;
  Spaces: Option[];
  Before: string[];
  Writable: boolean;
  History: Change[];
};
type Preview = Selection & { Preview: string; Commit: string; After: string[] };
type Write = Preview & { RequestID: string };

export function MemorySpaces({ project, csrf }: { project: string; csrf: string }) {
  const [catalog, setCatalog] = useState<Catalog>();
  const [origin, leave] = useState("");
  const [space, join] = useState("");
  const [preview, show] = useState<Preview>();
  const [pending, keep] = useState<Write>();
  const [busy, wait] = useState(false);
  const [disabled, locked] = useState(false);
  const [message, say] = useState("");
  const [failed, fail] = useState(false);
  const options = catalog?.Spaces ?? [];
  const label = (id: string) => options.find(s => s.ID === id)?.Name || id;
  const names = (ids: string[]) => ids.map(label).join(" · ") || t("None", "无");
  const latest = catalog?.History[0];
  const undo = latest && latest.State === "indexed" && latest.Commit === catalog?.Commit &&
    !options.some(s => s.ID === latest.Space && s.CharterSource);

  function notify() {
    const channel = new BroadcastChannel("witchup-memory-scope");
    channel.postMessage(project);
    channel.close();
  }

  async function send(Action: string, fields: object = {}) {
    const url = Action === "enable" ? "/app/board/memory" : "/owner/personal-memory";
    const response = await postJSON(url, csrf, { Project: project, Action, ...fields });
    if (!response.ok) throw response.status;
    return response.status === 204 ? undefined : response.json();
  }

  async function run(task: "load" | "enable" | "preview" | "apply", from = origin, to = space) {
    if (busy) return;
    wait(true);
    fail(false);
    say("");
    let writing = false;
    try {
      if (task === "enable") {
        await send("enable");
        notify();
      }
      if (task === "preview" && catalog) {
        const choice = { Origin: from, Space: to, Commit: catalog.Commit };
        const { After, Preview } = await send("space_preview", choice);
        leave(from);
        join(to);
        show({ ...choice, After, Preview });
        return;
      }
      if (task === "apply" && (pending || preview)) {
        const request = pending ?? { ...preview!, RequestID: crypto.randomUUID() };
        setCatalog(undefined);
        keep(request);
        writing = true;
        const { Origin, Space, Commit, Preview, RequestID } = request;
        const result = await send("space_apply", { Origin, Space, Commit, Preview, RequestID, Decision: "explicit", Confirm: true });
        notify();
        if (result.Status !== "searchable") {
          say(t("Saved. Check again when indexing finishes.", "已保存，等待索引生效。请核对原请求。"));
          return;
        }
        writing = false;
        keep(undefined);
        say(t("Membership updated.", "空间归属已更新。"));
      }
      show(undefined);
      leave("");
      join("");
      const data: Catalog = await send("space_list");
      setCatalog(data);
      locked(false);
    } catch (status) {
      show(undefined);
      setCatalog(undefined);
      locked(status === 403);
      fail(true);
      if (writing && [400, 409].includes(Number(status))) keep(undefined);
      if (!writing && task === "apply") {
        say(t("Saved. Refresh to check current membership.", "变更已保存，请刷新核对当前归属。"));
        return;
      }
      say(status === 403 ? t("Project memory access required.", "需要本次会话的项目记忆读取权限。") :
        status === 401 ? t("Sign in again.", "会话已过期，请重新登录。") :
        status === 409 || status === 400 ? t("Refresh and preview the current version.", "归属或版本已变化，请刷新后重新预览。") :
        writing ? t("Result unknown. Retry with the original request.", "结果未确认，请核对原请求。") :
        t("Can't read the local library. Check the connection and index.", "无法读取本地记忆库，请检查连接和索引。"));
    } finally {
      wait(false);
    }
  }

  return <details className="memory-spaces" onToggle={e => {
    if (e.currentTarget.open && !pending && !busy) void run("load");
  }}>
    <summary><Layers size={18} aria-hidden />{t("Memory spaces", "记忆空间")}
      <small>{catalog ? names(catalog.Before) : "Memory"}</small><HubIcon name="ChevronDown" />
    </summary>
    <div className="project-option-fields" aria-busy={busy}>
      {message && <div className="full-field" role={failed ? "alert" : "status"}>{message}</div>}
      {busy && <div className="full-field" role="status">{t("Checking…", "正在核对…")}</div>}
      {catalog && <div className="full-field">{t("Current spaces", "当前归属")} · {names(catalog.Before)}</div>}
      {catalog && !catalog.Writable && <div className="full-field">{t("Read only. Check pending writes and library settings.", "当前只读，请检查待处理写入和记忆库设置。")}</div>}
      {catalog && !options.length && <div className="full-field">{t("No spaces registered.", "记忆库尚未登记空间。")}</div>}
      {catalog?.Writable && !!options.length && !pending && !preview && <>
        <label>{t("Leave", "迁出空间")}
          <select disabled={busy} value={origin} onChange={e => leave(e.target.value)}>
            <option value="">{t("Keep all", "保留所有归属")}</option>
            {options.filter(s => s.Member).map(s => <option key={s.ID} value={s.ID} disabled={s.CharterSource}>{s.Name} · {s.ID}{s.CharterSource && t(" (charter source)", "（宪章来源）")}</option>)}
          </select>
        </label>
        <label>{t("Join", "加入空间")}
          <select disabled={busy} value={space} onChange={e => join(e.target.value)}>
            <option value="">{t("None", "不加入")}</option>
            {options.filter(s => !s.Member).map(s => <option key={s.ID} value={s.ID}>{s.Name} · {s.ID}</option>)}
          </select>
        </label>
      </>}
      {preview && !pending && <div className="full-field space-impact">
        <strong>{t("After confirmation", "确认后归属")} · {names(preview.After)}</strong>
        {options.filter(s => [preview.Origin, preview.Space].includes(s.ID)).map(s =>
          <div key={s.ID}>{s.Member ? t("Lose access", "失去访问") : t("Gain access", "获得访问")} · {s.Name} · {s.Documents} {t("shared documents", "份共享文档")}</div>)}
        <div>{t("Space charters and shared knowledge follow membership. Project identity, private records and separate document grants stay unchanged.", "共享宪章和知识随归属生效。项目身份、私有记录与单独授权的文档保持不变。")}</div>
      </div>}
      {latest && <div className="full-field space-last">{t("Last change", "最近变更")} · {new Date(latest.Time).toLocaleString()} · {label(latest.Origin) || "—"} → {label(latest.Space) || "—"} · {latest.Commit.slice(0, 8)}{latest.State === "pending" && t(" (pending)", "（待生效）")}</div>}
      <div className="full-field space-actions">
        {disabled ? <button type="button" disabled={busy} onClick={() => run("enable")}>{t("Allow reading for this session", "允许本次会话读取")}</button> :
          pending ? <button type="button" disabled={busy} onClick={() => run("apply")}>{t("Check original request", "核对原请求")}</button> :
          preview ? <>
            <button type="button" disabled={busy} onClick={() => show(undefined)}>{t("Cancel", "取消")}</button>
            <button type="button" className="primary" disabled={busy} onClick={() => run("apply")}>{t("Confirm change", "确认变更")}</button>
          </> : <>
            <button type="button" disabled={busy} onClick={() => run("load")}>{t("Refresh", "刷新")}</button>
            {catalog?.Writable && !!options.length && <>
              {undo && <button type="button" disabled={busy} onClick={() => run("preview", latest.Space, latest.Origin)}>{t("Preview undo", "预览撤销")}</button>}
              <button type="button" className="primary" disabled={busy || (!origin && !space)} onClick={() => run("preview")}>{t("Preview change", "预览影响")}</button>
            </>}
          </>}
      </div>
    </div>
  </details>;
}

import { useState } from "react";
import { FoundationSources } from "./foundation-sources";
import { Layers } from "lucide-react";
import { HubIcon } from "./hub-icon";
import { postJSON } from "./post-json";
import { t } from "./pwa-language";

type Option = { ID: string; Name: string; Member: boolean; Documents: number; CharterSource: boolean };
type Selection = { Origin: string; Space: string };
type Change = Selection & { Commit: string; Time: string; State: string };
type Catalog = {
  SetupSpace?: string;
  Commit: string;
  Spaces: Option[];
  Before: string[];
  Writable: boolean;
  History: Change[];
};
type Preview = Selection & { Preview: string; Commit: string; After: string[] };
type Write = Preview & { RequestID: string };

export function SpacePicker({projects,csrf,choose,selected,template}:{
  projects:{id:string;name:string;archived:boolean}[];csrf:string;
  choose:(id:string)=>void; selected:string;template:string;
}) {
  const available=projects.filter(p=>!p.archived);
  const [source,selectSource]=useState(available[0]?.id??"");
  const [catalog,set]=useState<Catalog>();
  const [message,warn]=useState("");
  const [busy,wait]=useState(false);
  const [locked,requestAccess]=useState(false);
  async function load(enable=false){
    wait(true);
    warn("");
    try {
      if(enable){
        const access=await postJSON("/app/board/memory",csrf,{Project:source,Action:"enable"});
        if(!access.ok)throw access.status;
      }
      const res=await postJSON("/owner/personal-memory",csrf,{Project:source,Action:"space_list"});
      if(!res.ok)throw res.status;
      const data:Catalog=await res.json();
      if(selected&&!data.Spaces.some(s=>s.ID===selected))choose("");
      set(data);
      requestAccess(false);
    }catch(status){
      set(undefined);
      if(selected)choose("");
      requestAccess(status===403);
      warn(status===403?t("Choose a project with Memory access in this session.","请选择本次会话已允许读取记忆的项目。"):
        t("Cannot check spaces. Retry or start independently.","暂时无法核对空间，可重试或独立建项。"));
    }finally{wait(false)}
  }
  if(!available.length)return null;
  const target=catalog?.Spaces.find(s=>s.ID===selected);
  return <details className="full-field">
    <summary>{t("Start from a space","从空间建项")} · {target?.Name||t("Optional","选填")}</summary>
    <div className="project-option-fields">
      <label>{t("Read the space list through","通过已有项目读取空间列表")}
        <select value={source} disabled={busy} onChange={e=>{
          selectSource(e.target.value);set(undefined);if(selected)choose("");warn("");requestAccess(false);
        }}>{available.map(p=><option key={p.id} value={p.id}>{p.name}</option>)}</select>
      </label>
      <button type="button" disabled={busy} onClick={()=>load(locked)}>{locked?t("Allow reading this project for this session","允许本次会话读取所选项目记忆"):t("Check spaces","查看空间")}</button>
      {message&&<p role="alert">{message}</p>}
      {catalog&&<label>{t("New project membership","新项目归属")}
        <select value={selected} onChange={e=>choose(e.target.value)}>
          <option value="">{t("Independent","独立项目")}</option>
          {catalog.Spaces.map(s=><option key={s.ID} value={s.ID}>{s.Name} · {s.ID}</option>)}
        </select>
      </label>}
      {target&&<div role="status" className="full-field">
        <p>{t("Template","预选模板")} · {template} · {t("No documents or permissions copied.","不复制文档和权限。")}</p>
        <p>{t("Only the new project joins after confirmation.","建项后另行确认，仅新项目加入。")}
          {target.Documents} {t("shared documents become accessible. Only adopted charters apply. Add project differences as needed.","份共享文档将可读，只有已采用的宪章会生效。按需补充项目差异。")}</p>
        {!catalog?.Writable&&<p>{t("Read only. You can finish joining later.","当前只读，可在建项后继续加入。")}</p>}
      </div>}
    </div>
  </details>;
}

export type SpaceSetup={review:boolean;pending?:string};
export function MemorySpaces({ project, csrf, setup: initial, draft }: {
  project:string;csrf:string;setup?:SpaceSetup;draft?:()=>void;
}) {
  // A live refresh may clear the server's pending flag as soon as the
  // index advances. Keep this project's confirmation visible until exit.
  const [setup]=useState(initial);
  const [catalog, setCatalog] = useState<Catalog>();
  const [origin, leave] = useState("");
  const [space, join] = useState("");
  const [preview, show] = useState<Preview>();
  const [receipt,check]=useState(setup?.pending);
  const [pending, keep] = useState<Write>();
  const [busy, wait] = useState(false);
  const [disabled, locked] = useState(false);
  const [message, say] = useState("");
  const [failed, fail] = useState(false);
  const options = catalog?.Spaces ?? [];
  const label = (id: string) => options.find(s => s.ID === id)?.Name || id;
  const names = (ids: string[]) => ids.map(label).join(" · ") || t("None", "无");
  const latest = catalog?.History[0];
  const target=setup&&catalog?.SetupSpace;
  const joined=target&&catalog?.Before.includes(target);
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
      if(receipt){
        const result=await send("receipt",{Receipt:receipt});
        if(result.Status!=="searchable"){
          say(t("Saved. Check again when indexing finishes.","已保存，等待索引生效。请核对原请求。"));
          return;
        }
        check(undefined);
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
      if(setup&&data.SetupSpace&&data.Spaces.some(s=>s.ID===data.SetupSpace&&!s.Member))join(data.SetupSpace);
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

  return <details className="memory-spaces" open={!!setup} onToggle={e => {
    if (e.currentTarget.open && !pending && !busy) void run("load");
  }}>
    <summary><Layers size={18} aria-hidden />{t("Memory spaces", "记忆空间")}
      <small>{catalog ? names(catalog.Before) : "Memory"}</small><HubIcon name="ChevronDown" />
    </summary>
    <div className="project-option-fields" aria-busy={busy}>
      {setup&&<div className="full-field">
        {t("Project saved","项目已保存")} · <code>{project}</code>
        {joined?<><p role="status">{t("Membership verified","已核实成员归属")} · {target} · {catalog?.Commit.slice(0,10)}</p>
          <FoundationSources key={catalog?.Commit} project={project} csrf={csrf}/></>:
          <p>{t("Space setup incomplete. Check membership before relying on shared rules.","空间加入尚未核实，请先核对归属再采用共享规则。")} {target}</p>}
        {draft&&<button type="button" disabled={busy} onClick={draft}>{setup.review?t("Continue to collaboration draft","继续整理协作草稿"):t("Add project differences","补充项目差异")}</button>}
      </div>}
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
          receipt ? <button type="button" disabled={busy} onClick={()=>run("load")}>{t("Check saved request","核对已保存的请求")}</button> :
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

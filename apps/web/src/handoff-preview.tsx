import { useId, useLayoutEffect, useRef, useState } from "react";
import { type Card, readBoard, url } from "./board-client";
import { t } from "./pwa-language";
import "./handoff-preview.css";

type Target = {
  project: string;
  ticket: string;
  ticketKey: string;
  csrf: string;
  version: number;
  session?: string;
  manual?: (card:Card) => string | undefined;
};
type Block = {
  id:string;
  text:string;
  kind:string;
  authority:string;
  state?:string;
  refs:{ source:string; object_id:string; version:string; locator:string }[];
};
type Package = {
  schema:string;
  mode:string;
  status:string;
  basis:{ project_id:string; ticket_id:string; row_version:number; state:string };
  restrictions:string[];
  content_id:string;
  payload:Block[];
  missing:{kind:string;reason:string}[];
  omitted:string[];
};
type Reply = {
  preview:Package;
  pointer:Package;
  generated_at:string;
  session_availability:string;
  unknown:string[];
};
const availability: Record<string,string> = {
  none:t("No linked session", "暂无关联会话"),
  multiple:t("Multiple sessions linked", "已关联多个会话"),
  ended:t("Session ended", "原会话已结束"),
  linked:t("Session linked. Local availability unknown.", "已关联原会话，本机可用性未知。"),
  unavailable:t("Session unavailable", "原会话不可访问"),
};
const authority: Record<string,string> = {
  verified:t("Verified","已核验"),
  requirement:t("Requirement","要求"),
  policy:t("Rule","规则"),
  reported:t("Reported","自报"),
  background:t("Background","背景"),
  suggestion:t("Suggestion","建议"),
};
const state:Record<string,string> = {
  todo:t("To do","待办"),backlog:t("Backlog","待整理"),in_progress:t("In progress","进行中"),
  blocked:t("Blocked","受阻"),done:t("Done","已完结"),cancelled:t("Cancelled","已取消")
};
const changed=t("The ticket or session changed. Refresh the preview.","工单或会话已变化，请刷新预览。");
const denied=t("Access lost. Sign in again to check access.","已失去访问权限，请重新登录并核对权限。");
const unavailable=t("Preview unavailable. Check the current ticket manually.","无法预览，请手动核对当前票面。");
const unsupported=t("Preview unavailable on this Hub. Manual notes only use the ticket and linked session.","此 Hub 暂无预览或工单不可用。手动交接说明仅依据票面与关联会话。");
const revoked="wumode:preview-denied";
const schema="witchup.context-package/1";
const names:Record<string,string>={
  merge:t("merge","合并"),delivery:t("delivery","交付"),deployment:t("deployment","部署"),
  acceptance:t("acceptance","验收"),checks:t("checks","检查"),runtime:t("runtime","运行状态"),
  block:t("blocker","阻塞原因"),definition:t("requirements","要求"),instruction:t("instructions","项目指令"),
  spec:t("spec","规格"),ancestor:t("parent","上级工单"),ticket:t("ticket","工单"),goal:t("goal","目标"),
  snapshot:t("snapshot","正式快照"),progress:t("progress","进展")
};
const reasons:Record<string,string>={
  not_materialized:t("not created","未生成"),not_recorded:t("not recorded","无记录"),
  missing_reference:t("reference missing","缺少引用"),required_unavailable:t("unavailable","不可读取"),
  redacted:t("hidden","已隐藏")
};

function copyText(data:Reply, target:Target) {
  const {preview:p,pointer:q}=data;
  const valid=(r:Package)=>r.schema===schema && !!r.content_id && r.basis.project_id===target.project &&
    r.restrictions.includes("no_egress") && r.restrictions.includes("requires_fresh_context");
  if (!valid(p) || p.mode!=="preview" || p.status!=="partial" || !p.restrictions.includes("preview_only") ||
      p.basis.ticket_id!==target.ticket || (target.version && p.basis.row_version!==target.version) ||
      !valid(q) || q.mode!=="pointer" || q.status!=="complete" || q.basis.ticket_id!==target.ticketKey ||
      q.payload.length!==1 || q.payload[0].kind!=="pointer" ||
      q.payload[0].text!==target.project+" · "+target.ticketKey+" · handoff · 请按自身权限读取当前 context。" ||
      !availability[data.session_availability] || (target.session && ["none","multiple"].includes(data.session_availability)) ||
      !Number.isFinite(Date.parse(data.generated_at)) || !Array.isArray(data.unknown) ||
      !Array.isArray(p.payload) || !p.payload.every(b=>b.refs?.length)) throw Error(changed);
  return q.payload[0].text;
}

async function read(target:Target,signal:AbortSignal){
  const res=await fetch(url+"/context-preview",{
    method:"POST",cache:"no-store",redirect:"error",signal,
    headers:{"Content-Type":"application/json","X-CSRF-Token":target.csrf},
    body:JSON.stringify({Project:target.project,Ticket:target.ticket,Session:target.session,Purpose:"handoff"}),
  });
  if(!res.ok) throw Error(String(res.status));
  const data:Reply=await res.json();
  return {data,text:copyText(data,target)};
}

export function HandoffPreview(props:Target) {
  return <Reader key={[props.project,props.ticket,props.ticketKey,props.version,props.session,props.csrf].join("/")} {...props}/>;
}

function Reader(target:Target) {
  const [open,show]=useState(false);
  const [busy,wait]=useState(false);
  const [blocked,block]=useState(false);
  const [notice,set]=useState("");
  const [view,display]=useState<Awaited<ReturnType<typeof read>>>();
  const request=useRef<AbortController|null>(null);
  const button=useRef<HTMLButtonElement>(null);
  const id=useId();
  function clear(){
    request.current?.abort();
    request.current=null;
    display(undefined);
    show(false);
    wait(false);
    set("");
  }
  useLayoutEffect(()=>{
    function reset(){clear()}
    function hide(){if(document.hidden)clear()}
    function deny(){clear(); block(true); set(denied)}
    window.addEventListener("pagehide",reset);
    window.addEventListener("offline",reset);
    document.addEventListener("visibilitychange",hide);
    window.addEventListener(revoked,deny);
    return ()=>{
      request.current?.abort();
      window.removeEventListener("pagehide",reset);
      window.removeEventListener("offline",reset);
      document.removeEventListener("visibilitychange",hide);
      window.removeEventListener(revoked,deny);
    };
  },[]);
  async function run(action:"open"|"pointer"|"manual"){
    if(blocked)return;
    request.current?.abort();
    const op=new AbortController();
    request.current=op;
    const valid=()=>request.current===op && !op.signal.aborted && !document.hidden;
    set("");
    wait(true);
    if(action==="open")show(true);
    try{
      let text:string|undefined;
      if(action==="manual"){
        // Explicit legacy path. Never fall back to a cached card or session.
        const [card]:Card[]=await readBoard("/"+target.project+"/"+target.ticket,op.signal,()=>{});
        if(!valid())return;
        if(card?.ID!==target.ticket || card.Key!==target.ticketKey || card.Version!==target.version) throw Error(changed);
        text=target.manual?.(card);
        if(!text)throw Error(changed);
      }else{
        const next=await read(target,op.signal);
        if(!valid())return;
        if(action==="open"){display(next);return}
        if(!view || view.data.preview.content_id!==next.data.preview.content_id ||
           view.data.session_availability!==next.data.session_availability || next.text!==view.text) throw Error(changed);
        text=next.text;
      }
      try{
        await navigator.clipboard.writeText(text);
        if(valid())set(t("Copied to clipboard.","已复制到剪贴板。"));
      }catch{
        if(valid())set(t("Clipboard unavailable. Allow clipboard access and retry.","无法写入剪贴板，请允许访问后重试。"));
      }
    }catch(error){
      if(!valid())return;
      const code=error instanceof Error ? error.message : "";
      if(code==="401" || code==="403"){window.dispatchEvent(new Event(revoked));return}
      display(undefined);
      set(code===changed || code==="409" ? changed : code==="404" || code==="405" ? unsupported : unavailable);
    }finally{
      if(valid())wait(false);
    }
  }
  return <div className="handoff-tools" onKeyDown={e=>{
    if(open && e.key==="Escape"){e.stopPropagation();clear();button.current?.focus()}
  }}>
    <button ref={button} type="button" aria-expanded={open} aria-controls={open?id:undefined} disabled={blocked}
      onClick={()=>open?clear():run("open")}>{open?t("Close preview","关闭预览"):t("Handoff preview","交接预览")}</button>
    {!open && target.manual && !blocked && <details>
      <summary>{t("Manual handoff","手动交接")}</summary>
      <small>{t("Uses the ticket and session only. May include local paths.","仅依据票面与关联会话，可能包含本机路径。")}</small>
      <button type="button" disabled={busy} onClick={()=>run("manual")}>{t("Copy Handoff Note","复制交接说明")}</button>
    </details>}
    {open && <div id={id} className="handoff-content" aria-busy={busy}>
      {view?<><Preview data={view.data}/>
        <strong>{t("Text to copy","将复制以下内容")}</strong>
        <code>{view.text}</code>
        <button type="button" disabled={busy} onClick={()=>run("pointer")}>{t("Copy ticket pointer only","仅复制票号指引")}</button>
      </>:!busy && <button type="button" onClick={()=>run("open")}>{t("Refresh preview","刷新预览")}</button>}
    </div>}
    <span role="status">{busy?t("Checking access and version…","正在核对权限和版本…"):notice}</span>
  </div>;
}

function Preview({data}:{data:Reply}){
  const p=data.preview;
  const blocks=p.payload.filter(b=>!["status","advice","execution","instruction","spec","ancestor"].includes(b.kind));
  const unknown=data.unknown;
  const gaps=p.missing.filter(g=>!["workspace","memory","requirements"].includes(g.kind));
  return <>
    <strong>{state[p.basis.state]||p.basis.state} · {availability[data.session_availability]}</strong>
    <small>{t("Generated","生成于")} {new Date(data.generated_at).toLocaleString()}</small>
    {blocks.map(b=><div key={b.id}><b>{authority[b.authority]}{b.state==="historical" && t(" · Historical"," · 历史")}</b> {summary(b)}</div>)}
    <p>{t("Hub preview only. Requirements are references. Local workspace and Memory were not read.","仅作 Hub 预览，要求仅列引用。未读取本机现场，未加入 Memory。")}</p>
    {!!unknown.length && <small>{t("Unknown","未知")} · {unknown.map(k=>names[k]||k).join(" · ")}</small>}
    {!!gaps.length && <small>{t("Gaps","缺口")} · {gaps.map(g=>(names[g.kind]||g.kind)+" / "+(reasons[g.reason]||g.reason)).join(" · ")}</small>}
    {!!p.omitted.length && <small>{t("Omitted for size","因长度省略")} · {p.omitted.length}</small>}
    <details>
      <summary>{t("Sources and evidence","来源与证据")} · {p.payload.length}</summary>
      {p.payload.map(b=><div key={b.id}>
        <b>{authority[b.authority]} · {b.id}</b>
        <div>{b.text}</div>
        {b.refs.map((r,i)=><small key={i}>{r.source} · {r.object_id} · {r.version} · {r.locator}</small>)}
      </div>)}
    </details>
  </>;
}

// Keep the full source wording in the evidence list. In the short summary,
// localize only the fixed report prefix, never user-supplied content.
function summary(block:Block){
  if(!["progress","block"].includes(block.kind))return block.text;
  const prefix=(block.state==="historical"?"historical ":"")+block.kind+" agent_report unknown ";
  if(!block.text.startsWith(prefix))return block.text;
  const text=block.text.slice(prefix.length);
  return names[block.kind]+" · "+(text==="[omitted]"?t("Text withheld","正文已省略"):text);
}

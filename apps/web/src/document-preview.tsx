import { useEffect, useRef, useState } from "react";
import { postJSON } from "./post-json";
import { t } from "./pwa-language";

type Item = {role:string; why:string; via:string; source:string; title?:string; path?:string;
  id:string; commit?:string; published?:number; draft?:number; kind:string};
type Preview = {project:string; branch?:string; status:Record<string,string>;
  plan:{state:string;question?:string;items:Item[];unknown:string[]}};

export function DocumentPreview({project,csrf,onDraft,disabled}:{project:string;csrf:string;onDraft?:(id:string,version:number)=>void;disabled?:boolean}) {
  const [query,setQuery]=useState("");
  const [result,setResult]=useState<Preview>();
  const [state,setState]=useState<"idle"|"loading"|"error">("idle");
  const pending=useRef<AbortController|null>(null);
  useEffect(()=>()=>pending.current?.abort(),[]);
  const reset=()=>{
    pending.current?.abort();
    setResult(undefined);
    setState("idle");
  };
  async function search(){
    if(!query.trim())return;
    reset();
    const controller=new AbortController();
    pending.current=controller;
    setState("loading");
    try {
      const res=await postJSON("/app/board/document-sources",csrf,
        {project_id:project,task:{intent:query}},controller.signal);
      if(!res.ok)throw Error();
      const data:Preview=await res.json();
      if(data.project!==project||!data.plan)throw Error();
      if(controller.signal.aborted)return;
      setResult(data);
      setState("idle");
    }catch{
      if(!controller.signal.aborted)setState("error");
    }
  }
  const why:Record<string,string>={
    shared_architecture:t("Shared architecture","共享架构"),project_rules:t("Project rules","项目规则"),
    shared_charter:t("Charter text","共享宪章正文"),charter_entry:t("Charter link","宪章入口"),
    shared_design:t("Shared design","共享设计"),local_design:t("Project design","项目设计"),
    implementation:t("Implementation","实现引用"),interaction:t("Interaction rules","交互规范"),
    reading_copy:t("Generated copy","生成副本"),chapter:t("Chapter source","章节原件"),
    exact_path:t("Explicit path","指定路径"),possible_match:t("Multiple matches","多处匹配"),
    single_match:t("One matching source","唯一匹配")
  };
  const plan=result?.plan;
  const roles:Record<string,string>={primary:t("Edit","主改"),review:t("Review","复核"),generated:t("Regenerate","重新生成"),candidate:t("Possible match","候选")};
  const action:Record<string,string>={draft:t("Hub draft","Hub 草稿"),managed_memory:t("Managed Memory","受管 Memory"),pull_request:"Git PR",regenerate:t("Rebuild from source","从原件重建")};
  return <section aria-label={t("Document preview","文档定位预览")} style={{overflowWrap:"anywhere",minWidth:0}}>
    <label>{t("What would you like to update?","想更新什么？")}
      <input value={query} maxLength={500} placeholder={t("Project instructions or a file path","例如共享架构、项目指令或文件路径")}
        onChange={e=>{reset();setQuery(e.target.value)}}
        onKeyDown={e=>{if(e.key==="Enter"&&!e.nativeEvent.isComposing){e.preventDefault();void search()}}}/>
    </label>
    <button type="button" disabled={!query.trim()||state==="loading"} onClick={search}>{t("Preview changes","预览修改位置")}</button>
    {state==="loading"&&<span role="status">{t("Checking sources…","正在核对来源…")}</span>}
    {state==="error"&&<p role="alert">{t("Could not verify access or sources. Your input is preserved. Retry.","暂时无法核实权限或来源。已保留输入，请重试。")}</p>}
    {result&&plan&&<div role="status">
      <strong>{plan.state==="clarify"?(plan.question==="section"?t("Which section?","要修改哪一章？"):t("Which scope or path?","要改共享基线、项目特例，还是指定路径？")):
        plan.state==="unavailable"?t("Source unavailable. Check access and retry.","无法核实原件，请检查权限与连接后重试。"):t("Read-only preview","只读预览")}</strong>
      {plan.items.map(x=><p key={[x.source,x.kind,x.id].join(":")}>
        <b>{roles[x.role]}</b> · {x.path||x.title||x.kind} · {action[x.via]}
        <br/><small>{x.source==="git"?result.branch+" · ":""}{x.commit?.slice(0,12)||
          t("Draft ","草稿 ")+x.draft+t(" · Published "," · 发布版 ")+(x.published||"—")} · {why[x.why]??x.why}</small>
        {plan.state==="preview"&&x.source==="hub"&&x.role==="primary"&&onDraft&&x.draft&&
          <button type="button" disabled={disabled} onClick={()=>onDraft(x.id,x.draft!)}>{t("Open original draft","打开原草稿")}</button>}
      </p>)}
      {Object.entries(result.status).filter(([,v])=>v!=="ready").map(([k,v])=><p key={k}>{k} · {v==="restricted"?t("Access required","需授权"):v==="stale"?t("Index behind","索引未追平"):v==="conflict"?t("Conflicting sources","来源冲突"):t("Unavailable","暂不可用")}</p>)}
      <small>{t("No writes. External references may be missing.","没有写入。外部引用可能未覆盖。")}{plan.unknown.length>1?t(" Some sources need verification."," 还有来源待核实。"):""}</small>
    </div>}
  </section>;
}

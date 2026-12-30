import {useEffect,useState} from "react";
import {loadJSON} from "./get-json";
import {postJSON} from "./post-json";
import {t} from "./pwa-language";

type Charter={document_id:string;source_project:string;revision:number;title:string;body:string;space_id?:string;slot:string};
type Basis={sources:{document_id:string;revision:number}[];review:number[];conflicts:{decision:string;scope:string;sources:number[]}[];overrides?:{decision:string;scope:string;reason:string}[]};
type Reference={snapshot:string;shared_charter:{document_id:string;commit:string;status:string}};

// Keep source bodies outside the editable draft, including during reconciliation.
export function FoundationSources({project,csrf}:{project:string;csrf:string}){
  const [generation,refresh]=useState(0);
  return <section>
    <div className="foundation-actions">
      <strong>{t("Inherited rules · read only","已采用的宪章 · 只读")}</strong>
      <button type="button" onClick={()=>refresh(n=>n+1)}>{t("Refresh sources","重新核对来源")}</button>
    </div>
    <Sources key={project+":"+generation} project={project} csrf={csrf}/>
  </section>;
}

function Sources({project,csrf}:{project:string;csrf:string}){
  const [basis,explain]=useState<Basis>();
  const [items,set]=useState<Charter[]|null>();
  const [memory,show]=useState<Reference>();
  const [message,notify]=useState("");
  const [open,read]=useState(false);
  const [text,display]=useState<string>();
  useEffect(()=>loadJSON<{Principles:Charter[];rule_basis?:Basis}>("/app/board/workspace/overview/"+project,
    v=>{set(Array.isArray(v.Principles)?v.Principles:null);explain(v.rule_basis)},()=>set(null)),[project]);
  useEffect(()=>{
    if(memory&&!open)return;
    const controller=new AbortController();
    const {signal}=controller;
    const payload=open&&memory?{Action:"document",Document:memory.shared_charter.document_id,Snapshot:memory.snapshot}:{Action:"charter"};
    postJSON("/app/board/memory",csrf,{Project:project,...payload},signal).then(async response=>{
      if(signal.aborted)return;
      if(!response.ok){
        notify(response.status===403?t("Check project Memory access in this browser.","请在项目记忆中核对当前浏览器的读取授权。"):
          response.status===409?t("Memory changed. Refresh sources.","记忆版本已变更，请重新核对来源。"):
          t("Shared Memory unavailable. Continue editing local differences.","暂时无法核对共享记忆，可继续编辑本项目差异。"));
        return;
      }
      const data=await response.json();
      if(signal.aborted)return;
      if(open){
        if(data.snapshot!==memory?.snapshot||data.commit!==memory?.shared_charter.commit||typeof data.markdown!=="string")throw Error();
        display(data.markdown);
      }else if(data.shared_charter?.status==="verified")show(data);
      else if(data.shared_charter?.status==="unconfigured")notify(t("No shared Memory charter configured.","未配置共享记忆宪章。"));
      else throw Error();
    }).catch(()=>{if(!signal.aborted)notify(t("Cannot verify Memory. Refresh sources.","暂时无法核对记忆，请重新核对来源。"))});
    return ()=>controller.abort();
  },[project,csrf,open,memory]);
  const unique=new Map<string,Charter[]>();
  for(const item of items??[]){
    const id=[item.source_project,item.document_id,item.revision].join("/");
    unique.set(id,[...(unique.get(id)??[]),item]);
  }
  return <>
    {basis?.conflicts.map((rule,i)=><p role="status" key={"conflict-"+i}>
      {t("Check conflicting rules before this step","只在相关操作前核对冲突")} · {rule.scope} / {rule.decision} · {rule.sources.map(j=>basis.sources[j]).filter(Boolean).map(s=>s.document_id+" v"+s.revision).join(" / ")}
    </p>)}
    {basis?.overrides?.map((rule,i)=><p key={"override-"+i}>{t("Local exception","项目例外")} · {rule.scope} / {rule.decision} · {rule.reason}</p>)}
    {!!basis?.review.length&&<p>{t("Review unstructured text at its source.","未结构化的条款仍需核对原文。")}</p>}
    {items===null&&<p role="status">{t("Hub sources unavailable. Refresh to retry.","暂时无法读取 Hub 宪章，请重新核对来源。")}</p>}
    {items?.length===0&&<p>{t("No Hub charters adopted.","尚未采用 Hub 宪章。")}</p>}
    {[...unique].map(([id,group])=>{
      const item=group[0];
      return <details key={id}><summary>{item.title} · v{item.revision} · {group.map(x=>x.space_id?
        t("Follows ","跟随 ")+x.space_id:x.slot==="local"?t("Local pin","本地固定"):t("Inherited pin","继承固定")).join(" / ")}</summary>
        <p>{t("Edit the source Spec. Manage adoption under Project charter.","在来源项目的 Spec 修改正文，在项目宪章中调整采用范围。")} {id}</p>
        <pre>{item.body}</pre></details>;
    })}
    {message?<p role="status">{message}</p>:memory?<details onToggle={e=>{read(e.currentTarget.open);display(undefined)}}>
      <summary>{t("Shared Memory","共享记忆")} · {memory.shared_charter.commit.slice(0,10)}</summary>
      <p>{t("Review via memory local-charter. Authorized changes affect following projects.","通过 memory local-charter 核对和维护原文。获准发布后影响跟随项目。")}</p>
      <code>{memory.shared_charter.document_id} · {memory.shared_charter.commit}</code>
      <pre>{text??t("Loading…","正在读取…")}</pre>
    </details>:<p role="status">{t("Checking Memory…","正在核对共享记忆…")}</p>}
  </>;
}

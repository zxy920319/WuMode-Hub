import { useEffect, useState } from "react";
import { postJSON } from "./post-json";
import { language, t } from "./pwa-language";
import { usePersonalMemory, usePersonalOpen } from "./personal-access";
import "./record-preview.css";

export type Preview = { id:string; title:string; saved_at:string; external?:boolean; origin?:string };
export async function noteTitles(csrf:string,query:string,signal:AbortSignal):Promise<Preview[]> {
  const response=await postJSON("/owner/personal-memory",csrf,{Action:"note_titles",Query:query},signal);
  if (!response.ok) throw Error(String(response.status));
  return response.json();
}

export function RecordPreview({csrf,project,notes=false}:{csrf:string;project?:string;notes?:boolean}) {
  const memory=usePersonalMemory();
  const editing=usePersonalOpen();
  const paused=notes && editing;
  const [rows,setRows]=useState<Preview[]>();
  const [error,fail]=useState(false);
  const [attempt,retry]=useState(0);
  const label=notes?t("Notes","笔记"):t("Ideas","想法");
  useEffect(()=>{
    // The notebook serializes reads and writes. Never race its post-save list
    // refresh. Re-read the preview when the editor closes, including imports.
    if(paused)return;
    const ctrl=new AbortController();
    const {signal}=ctrl;
    setRows(undefined);fail(false);
    const timer=setTimeout(async()=>{
      try{
        const result=notes?await noteTitles(csrf,"",signal):await (async()=>{
          const res=await postJSON("/app/board/ideas",csrf,{kind:"idea_recent",task:{project}},signal);
          if(!res.ok)throw Error();
          return res.json();
        })();
        if (!Array.isArray(result)) throw Error();
        if (!signal.aborted) setRows(result.slice(0,notes?2:project?3:1));
      }catch{if(!signal.aborted)fail(true)}
    },project || attempt?0:450);
    return ()=>{clearTimeout(timer);ctrl.abort()};
  },[csrf,project,notes,attempt,paused]);
  if(paused)return null;
  return <div className="record-preview">
    {error ? <small role="alert">{label} · {t("Could not load","读取失败")} <button onClick={()=>retry(x=>x+1)}>{t("Retry","重试")}</button></small> :
      !rows ? <small role="status">{label} · {t("Loading…","正在读取…")}</small> :
      !rows.length ? <small>{project?t("No ideas linked yet","还没有关联想法"):notes?t("No notes yet","还没有笔记"):t("No ideas yet","还没有想法")}</small> :
      rows.map(row=>{
        const text=<><span>{row.title?.trim() || t("Untitled · open to name","未命名 · 打开后命名")}</span>
          <small>{[label,row.external?t("Assistant","助手写入"):"",row.origin,new Date(row.saved_at).toLocaleString(language(),{dateStyle:"short",timeStyle:"short"})].filter(Boolean).join(" · ")}</small></>;
        return notes?<button key={row.id} disabled={!memory} onClick={e=>memory?.(e.currentTarget,false,row.id)}>{text}</button> :
          <a key={row.id} href={"#ideas?"+new URLSearchParams({...(project?{project}:{}),id:row.id})}>{text}</a>;
      })}
  </div>;
}

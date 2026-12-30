import {useEffect,useState} from "react";
import {useFinderSession} from "./personal-access";
import {enabled} from "./ia-features";
import {postJSON} from "./post-json";
import {t} from "./pwa-language";

export type Hit={id:string;title:string;project:string;name:string;state:string;key:string};
type Reply={term:string;items:Hit[];failure?:string};
export function useLookup(query:string){
  const csrf=useFinderSession();
  const term=query.trim();
  const exact=enabled("search") && /^[a-z][a-z0-9]{1,15}-[0-9]{1,32}$/i.test(term);
  const [reply,set]=useState<Reply>();
  useEffect(()=>{
    set(undefined);
    if(!exact || !csrf)return;
    const controller=new AbortController();
    const {signal}=controller;
    const timer=setTimeout(async()=>{
      try{
        const r=await postJSON("/app/board/find",csrf,{query:term},signal);
        if(!r.ok)throw Error(String(r.status));
        const items=await r.json();
        if(!Array.isArray(items) || items.some(x=>!x.project||!x.id||!x.key))throw Error();
        if(!signal.aborted)set({term,items});
      }catch(e){
        if(!signal.aborted)set({term,items:[],failure:e instanceof Error && ["401","403"].includes(e.message)?
          t("Access denied","无权查询"):t("Ticket lookup failed","任务查询失败")});
      }
    },100);
    return ()=>{clearTimeout(timer);controller.abort()};
  },[term,csrf,exact]);
  const current=exact && reply?.term===term ? reply : undefined;
  const items=current?.items||[];
  const pending=exact && !!csrf && !current;
  const status=!exact?"":!csrf?t("Offline · unable to verify","离线 · 无法核实编号"):
    pending?t("Looking up ticket…","正在核实编号…"):current?.failure || (items.length?t("Verified ticket","已核实任务"):t("No matching ticket","没有匹配的任务编号"));
  return {items,pending,exact,status};
}

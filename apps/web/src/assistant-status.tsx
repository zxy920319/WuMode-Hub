import {useEffect,useRef,useState} from "react";
import {Bot} from "lucide-react";
import {t} from "./pwa-language";
import {AssistantReview} from "./assistant-review";
import "./assistant-status.css";

import { presenceRows, type Row } from "./assistant-presence";
export function AssistantStatus({csrf,project,manage,onPresence}:{onPresence?:(rows:Row[]|null)=>void;csrf?:string;project?:string;manage?:()=>void}){
 const [rows,setRows]=useState<Row[]|null>(null);
 const [open,setOpen]=useState(false);
 const dialog=useRef<HTMLDialogElement>(null);
 useEffect(()=>{
   let active=true,timer:number,polling=false;
   async function load(){
     if(!active)return;
     if(!csrf || !navigator.onLine){clearTimeout(timer);setRows(null);return}
     if(polling)return;
     clearTimeout(timer);
     polling=true;
     try{
       const res=await fetch("/owner/assistant",{method:"POST",headers:{"X-CSRF-Token":csrf,"Content-Type":"application/json"},body:JSON.stringify({action:"presence"}),signal:AbortSignal.timeout(5000)});
       if(!res.ok)throw Error();
       const data=await res.json();
       if(active)setRows(navigator.onLine ? presenceRows(data) : null);
     }catch{if(active)setRows(null)}
     finally{polling=false;if(active)timer=window.setTimeout(load,5000)}
   }
   void load();
   const events=["online","offline","focus","assistant-changed"];
   events.forEach(name=>window.addEventListener(name,load));
   return ()=>{active=false;clearTimeout(timer);events.forEach(name=>window.removeEventListener(name,load))};
 },[csrf]);
 useEffect(()=>onPresence?.(rows),[rows,onPresence]);
 const scope=project?rows?.filter(r=>r.project===project):rows;
 const selected=scope?.find(r=>{try{return localStorage.getItem("assistant-device:"+r.project)===r.device}catch{return false}});
 const online=project&&selected?selected.online:scope?.some(r=>r.online);
 const ready=project&&selected?selected.online&&selected.model:scope?.some(r=>r.online&&r.model);
 const needs=[...new Map(scope?.flatMap(row=>(row.needs??[]).map(key=>[row.project+"/"+key,{project:row.project,key}] as const))).values()];
 const label=needs.length?t("Needs you","需要你处理")+" · "+needs.length:!scope?t("Unknown","状态未知"):!scope.length?t("No Assistant linked","未连接助手"):!online?t("Offline","离线"):!ready?t("Model not ready","模型未就绪"):project&&!selected&&scope.length>1?t("Online · select","在线 · 未选择"):t("Connected","已连接");
 return <>
   <button type="button" className="wa-presence" data-state={needs.length?"waiting":ready?"ready":online?"waiting":"off"} title={scope?.length===0?t("No Assistant linked in this view. Check the device connection in WuMode settings.","当前范围没有已连接的助手。请在 WuMode 设置中检查设备连接。"):"Assistant · "+label} aria-label={"Assistant · "+label} onClick={()=>{
     if(needs.length){setOpen(true);dialog.current?.showModal();return}
     if(manage){manage();return}
     setOpen(true);dialog.current?.showModal()
   }}>
     <Bot size={17} aria-hidden="true"/><span>Assistant</span><i/><small>{label}</small>
   </button>
   {(!manage||open||needs.length>0)&&<dialog closedby="any" className="wa-devices" ref={dialog} onClose={()=>setOpen(false)} aria-label="Assistant">
     <header><strong>Assistant</strong><button type="button" onClick={()=>dialog.current?.close()}>{t("Close","关闭")}</button></header>
     {needs.map(item=><p key={item.project+item.key}><a href={"#board?project="+encodeURIComponent(item.project)+"&ticket="+encodeURIComponent(item.key)} onClick={()=>dialog.current?.close()}>{t("Needs you","需要你处理")} · {item.key}</a></p>)}
     {!rows?<p>{t("Status unavailable","暂时无法获取状态")}</p>:!rows.length?<p>{t("Check the device connection in WuMode settings. This list only shows Assistant devices.","请在 WuMode 设置中检查设备连接。这里只显示助手设备，无法判断桌面应用是否已启动。")}</p>:open&&Array.from(new Map(rows.map(r=>[r.project,r.name]))).map(([id,name])=><section key={id}><h3>{name}</h3><AssistantReview project={id} csrf={csrf||""}/></section>)}
   </dialog>}
 </>
}

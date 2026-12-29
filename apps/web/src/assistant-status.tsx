import {useEffect,useRef,useState} from "react";
import {Monitor,Search,X,Folder,ChevronDown} from "lucide-react";
import {t} from "./pwa-language";
import {AssistantReview} from "./assistant-review";
import {DeckHandoff} from "./deck-handoff";
import "./assistant-status.css";

import { presenceRows, type Row } from "./assistant-presence";
export function DeckHeader({close}:{close:()=>void}){
 return <header><strong><Monitor size={21} aria-hidden/>WuMode Deck</strong><button type="button" aria-label={t("Close","关闭")} onClick={close}><X size={20} aria-hidden/></button></header>
}
export function AssistantStatus({csrf,project,manage,onPresence}:{onPresence?:(rows:Row[]|null)=>void;csrf?:string;project?:string;manage?:()=>void}){
 const [rows,setRows]=useState<Row[]|null>(null);
 const [open,setOpen]=useState(false);
 const [manual,keepManual]=useState(false);
 const [browsing,browse]=useState(false);
 const [query,search]=useState("");
 const [chosen,choose]=useState("");
 const projectList=useRef<HTMLDivElement>(null);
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
 useEffect(()=>{
   if(!open)keepManual(false);
   else if(scope?.length===0)keepManual(true);
 },[open,scope?.length]);
 const selected=scope?.find(r=>{try{return localStorage.getItem("assistant-device:"+r.project)===r.device}catch{return false}});
 const online=project&&selected?selected.online:scope?.some(r=>r.online);
 const ready=project&&selected?selected.online&&selected.model:scope?.some(r=>r.online&&r.model);
 const needs=[...new Map(scope?.flatMap(row=>(row.needs??[]).map(key=>[row.project+"/"+key,{project:row.project,key}] as const))).values()];
 const projects=Array.from(new Map(scope?.map(row=>[row.project,row.name])).entries());
 const filtered=projects.filter(([,name])=>name.toLowerCase().includes(query.trim().toLowerCase()));
 const active=projects.find(([id])=>id===chosen)??projects.find(([id])=>id===needs[0]?.project)??projects[0];
 useEffect(()=>{if(open&&active&&chosen!==active[0])choose(active[0])},[open,chosen,active?.[0]]);
 useEffect(()=>{if(open)projectList.current?.querySelector('[aria-pressed=true]')?.scrollIntoView({block:"nearest"})},[open,query,browsing,active?.[0]]);
 const label=needs.length?t("Needs you","需要你处理")+" · "+needs.length:!scope?t("Unknown","状态未知"):!scope.length?t("Not connected","未连接"):!online?t("Offline","离线"):!ready?t("Model not ready","模型未就绪"):project&&!selected&&scope.length>1?t("Online · select","在线 · 未选择"):t("Connected","已连接");
 return <>
   <button type="button" className="wa-presence" data-state={needs.length?"waiting":ready?"ready":online?"waiting":"off"} title={scope?.length===0?t("Check Device connection in WuMode Deck settings.","请在 WuMode Deck 设置中检查设备连接。"):"WuMode Deck · "+label} aria-haspopup="dialog" aria-label={"WuMode Deck · "+label} onClick={()=>{
     if(needs.length){setOpen(true);dialog.current?.showModal();return}
     if(manage){manage();return}
     setOpen(true);dialog.current?.showModal()
   }}>
     <Monitor size={17} aria-hidden="true"/><span>WuMode Deck</span><i/><small>{label}</small><ChevronDown size={14} aria-hidden/>
   </button>
   {(!manage||open||needs.length>0)&&<dialog closedby="any" className="wa-devices deck-dialog" ref={dialog} onClose={()=>{setOpen(false);browse(false);search("");choose("")}} aria-label="WuMode Deck">
     <DeckHeader close={()=>dialog.current?.close()}/>
     {open&&manual&&scope&&<DeckHandoff empty={!scope.length} project={project} refresh={()=>window.dispatchEvent(new Event("assistant-changed"))}/>}
     {!scope?<p role="status">{t("Status unavailable","暂时无法获取状态")}</p>:scope.length>0&&open&&
     <div className="deck-body" data-browsing={browsing}>
       <button className="deck-switch-project" type="button" aria-expanded={browsing} onClick={()=>browse(!browsing)}>
         <Folder size={17} aria-hidden/><strong>{active?.[1]}</strong><span>{browsing?t("Back","返回"):t("Switch","切换")}</span><ChevronDown size={16} aria-hidden/>
       </button>
       <div className="deck-browser">
         <label><Search size={16} aria-hidden/><input type="search" aria-label={t("Find project","搜索项目")} placeholder={t("Find project","搜索项目")} value={query} onChange={e=>search(e.target.value)}/></label>
         <small>{t("Projects","项目")} · {filtered.length} / {projects.length}</small>
         <div className="deck-projects" ref={projectList}>
          {filtered.map(([id,name])=>{
           const count=needs.filter(n=>n.project===id).length;
           return <button type="button" key={id} aria-pressed={id===active?.[0]} onClick={()=>{choose(id);browse(false)}}><Folder size={16} aria-hidden/><span>{name}</span>{count>0&&<b>{count}</b>}</button>
          })}
          {!filtered.length&&<p role="status">{t("No matching projects","没有匹配的项目")}</p>}
         </div>
       </div>
       {active&&<section key={active[0]} className="deck-detail">
         <h3>{active[1]}</h3>
         {needs.filter(n=>n.project===active[0]).map(item=><p key={item.key}><a href={"#board?project="+encodeURIComponent(item.project)+"&ticket="+encodeURIComponent(item.key)} onClick={()=>dialog.current?.close()}>{t("Needs you","需要你处理")} · {item.key}</a></p>)}
         <AssistantReview project={active[0]} csrf={csrf||""}/>
       </section>}
     </div>}
   </dialog>}
 </>
}

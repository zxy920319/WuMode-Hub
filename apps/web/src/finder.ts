import {useEffect,useState} from "react";
import {useFinderSession} from "./personal-access";
import {enabled} from "./ia-features";
import {postJSON} from "./post-json";
import {noteTitles} from "./record-preview";
import {t} from "./pwa-language";

type Source="board"|"ideas"|"notes";
type Hit={kind:"ticket"|"project"|"idea"|"note";id:string;title:string;project?:string;name?:string;state?:string;key?:string;projects?:string[];origin?:string};
type Reply={term:string;items:Hit[];failure?:string};

async function readSource(source:Source,term:string,csrf:string,signal:AbortSignal):Promise<Hit[]>{
  if(source==="notes")return (await noteTitles(csrf,term,signal)).slice(0,8).map(x=>({...x,kind:"note"}));
  const ideas=source==="ideas";
  const r=await postJSON(ideas?"/app/board/ideas":"/app/board/find",csrf,
    ideas?{kind:"idea_search",task:{Query:term,Limit:8}}:{query:term},signal);
  if(!r.ok)throw Error(String(r.status));
  const data=await r.json();
  const items=ideas?data.items:data;
  if(!Array.isArray(items) || items.some(x=>!x?.id||(!ideas&&(!x.project||!x.key))))throw Error();
  return items.slice(0,ideas?8:16).map(x=>({...x,kind:ideas?"idea":x.kind==="project"?"project":"ticket"}));
}

export function useLookup(query:string){
  const csrf=useFinderSession();
  const term=query.trim();
  const active=!!term && enabled("search");
  const exact=active && /^[a-z][a-z0-9]{1,15}-[0-9]{1,32}$/i.test(term);
  const notes=enabled("memory");
  const sources:Source[]=exact?["board"]:notes?["board","ideas","notes"]:["board","ideas"];
  const [results,set]=useState<Partial<Record<Source,Reply>>>({});
  const allowed=active && !!csrf && Array.from(term).length<=200;
  useEffect(()=>{
    set({});
    if(!allowed || !csrf)return;
    const controller=new AbortController();
    const {signal}=controller;
    const timer=setTimeout(()=>{
      for(const source of sources){
        const deliver=(reply:Reply)=>{if(!signal.aborted)set(prev=>({...prev,[source]:reply}))};
        readSource(source,term,csrf,signal).then(items=>deliver({term,items})).catch(e=>deliver({term,items:[],
          failure:["401","403"].includes(e?.message)?t("Access denied","无权查询"):
            exact?t("Ticket lookup failed","任务查询失败"):t("Unavailable","读取失败")}));
      }
    },exact?100:180);
    return ()=>{clearTimeout(timer);controller.abort()};
  },[term,csrf,allowed,exact,notes]);
  const names={board:exact?t("Ticket","任务"):t("Projects & tickets","项目与任务"),ideas:t("Ideas","想法"),notes:t("Notes","笔记")};
  const items:Hit[]=[],seen=new Set<string>(),errors:string[]=[];
  let pending=false;
  if(allowed)for(const source of sources){
    const reply=results[source];
    if(reply?.term!==term){pending=true;continue}
    if(reply.failure)errors.push(names[source]+" · "+reply.failure);
    for(const item of reply.items){
      const k=item.kind+":"+item.id;
      if(item.id && !seen.has(k)){items.push(item);seen.add(k)}
    }
  }
  const rank=(hit:Hit)=>hit.title?.toLowerCase()===term.toLowerCase()?0:1;
  items.sort((a,b)=>rank(a)-rank(b));
  const status=!active?"":!csrf?t("Offline · unable to verify","离线 · 无法核实"):
    !allowed?t("Use up to 200 characters","最多输入 200 个字符"):
    [pending?t("Searching…","正在查询…"):"",...errors,
      exact?(items.length?t("Verified ticket","已核实任务"):!pending&&!errors.length?t("No matching ticket","没有匹配的任务编号"):""):
        sources.map(s=>names[s]).join(" / ")+t(" · Top matches"," · 仅列前几项")].filter(Boolean).join(" · ");
  return {items,pending,active,exact,status,complete:allowed && !pending && !errors.length};
}

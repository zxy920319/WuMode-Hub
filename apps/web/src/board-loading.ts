import { useEffect, useState } from "react";
import { readBoard, type Card } from "./board-client";

export function useBoardSearch(project:string, query:string, synced:number, logout:()=>void, offline:boolean) {
  const term = query.trim();
  const key = JSON.stringify([project,term,synced]);
  const [result,set] = useState<{key:string;project:string;ids?:Set<string>;failed?:boolean}>();
  useEffect(()=>{
    if (!term || !project) { set(undefined); return; }
    if (offline) return;
    const controller = new AbortController();
    const timer = setTimeout(async()=>{
      try {
        const ids:string[] = await readBoard("/"+project+"?index=1&q="+encodeURIComponent(term),controller.signal,logout);
        if (!controller.signal.aborted) set({key,project,ids:new Set(ids)});
      } catch {
        if (!controller.signal.aborted) set(old=>({key,project,failed:true,ids:old?.project===project?old.ids:undefined}));
      }
    },250);
    return ()=>{clearTimeout(timer);controller.abort()};
  },[key,offline]);
  const current = result?.key===key ? result : undefined;
  return {ids:term && result?.project===project ? result.ids : undefined,pending:!!term && !offline && !current,failed:!!current?.failed};
}

type Preview = NonNullable<Card["Preview"]>;

export function useDonePage(project:string,scope:string,lane:Card[],custom:boolean,synced:number,logout:()=>void,offline:boolean) {
  const [limit,show] = useState(10);
  useEffect(()=>show(10),[project,scope]);
  const ordered = custom ? lane : [...lane].sort((a,b)=>
    (Date.parse(b.CompletedAt || "") || 0)-(Date.parse(a.CompletedAt || "") || 0));
  const visible = custom ? ordered : ordered.filter(c=>c.State==="done").slice(0,limit)
    .concat(ordered.filter(c=>c.State!=="done"));
  const batch = JSON.stringify(visible.filter(c=>!c.Preview).map(c=>c.ID));
  const [extra,set] = useState<{project:string;synced:number;data:Map<string,Preview>;failed?:boolean}>();
  const current = extra?.project===project && extra.synced===synced ? extra : undefined;
  useEffect(()=>{
    if (!project || offline) return;
    const controller = new AbortController();
    const data = new Map(current?.data);
    const missing:string[] = JSON.parse(batch).filter((id:string)=>!data.has(id));
    async function fetchPages(){
      try {
        for(let i=0;i<missing.length;i+=10){
          const page = missing.slice(i,i+10);
          const previews:Preview[] = await readBoard("/"+project+"?index=1&page="+page.join(","),controller.signal,logout);
          if(controller.signal.aborted) return;
          for(const row of previews) data.set(row.ID,row);
          set({project,synced,data:new Map(data)});
        }
      } catch {
        if(!controller.signal.aborted) set({project,synced,data,failed:true});
      }
    }
    void fetchPages();
    return ()=>controller.abort();
  },[project,synced,batch,offline]);
  return {
    cards:visible.map(c=>({...c,Preview:c.Preview || current?.data.get(c.ID)})),
    more:visible.length<lane.length, next:()=>show(n=>n+10), failed:current?.failed
  };
}

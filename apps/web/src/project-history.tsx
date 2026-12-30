import { useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import { ArrowDownUp, X } from "lucide-react";
import { getJSON } from "./get-json";
import { mergeDate } from "./merge-date";
import { t, zh } from "./pwa-language";
import type { Merge, Page } from "./change-timeline";
import { appendMerges, groupMerges } from "./history-pages";
import "./project-history.css";

type Props = { project: string; close: () => void };
const london = (iso: string) => mergeDate(iso,zh);

export function ProjectHistory({project,close}: Props) {
  const panel = useRef<HTMLElement>(null);
  const base = "/app/board/workspace/changes/"+encodeURIComponent(project);
  useLayoutEffect(()=>{
    panel.current?.focus({preventScroll:true});
    panel.current?.scrollIntoView({block:"start"});
  },[]);
  return <section id="project-history" className="project-history" ref={panel} tabIndex={-1}
    aria-labelledby="history-heading">
    <header>
      <h2 id="history-heading">{t("Project history","项目历程")}</h2>
      <button onClick={close} aria-label={t("Close history","关闭历程")}><X aria-hidden size={18}/></button>
    </header>
    <Merges base={base}/>
  </section>;
}

function Merges({base}:{base:string}) {
  const [items,setItems] = useState<Merge[]>([]);
  const [next,setNext] = useState<number>();
  const [offset,load] = useState(0);
  const [attempt,retry] = useState(0);
  const [state,setState] = useState<"reading"|"failed"|"ready">("reading");
  const [oldest,sort] = useState(false);
  const [day,select] = useState("");
  useEffect(()=>{
    const controller = new AbortController();
    const args = new URLSearchParams({view:"merges",offset:String(offset)});
    setState("reading");
    getJSON<Page>(base+"?"+args,controller.signal).then(data=>{
      if (controller.signal.aborted) return;
      if (!Array.isArray(data.items)) throw Error();
      const page = appendMerges([],data.items);
      setItems(old=>appendMerges(old,page));
      setNext(data.next_offset && data.next_offset>offset ? data.next_offset : undefined);
      setState("ready");
    }).catch(()=>{if (!controller.signal.aborted) setState("failed");});
    return ()=>controller.abort();
  },[base,offset,attempt]);
  const days = useMemo(()=>groupMerges(items,oldest,london),[items,oldest]);
  const range = days.length>1 ? [days[0][0],days[days.length-1][0]] : days.map(([date])=>date);
  return <>
    {items.length>0 && <>
      <div className="history-summary">
        <p role="status">{t("Loaded "+items.length+" merges","已载入 "+items.length+" 条合并记录")}
          {" · "}{(oldest?range:range.reverse()).join(" – ")}{t(" · London dates"," · 伦敦日期")}</p>
        <button onClick={()=>sort(!oldest)}><ArrowDownUp size={16} aria-hidden />
          {oldest?t("Newest first","改为最新在前"):t("Oldest first","从最早看")}</button>
      </div>
      <div className="history-days" role="group" aria-label={t("Filter loaded dates","筛选已载入日期")}>
        <button aria-pressed={!day} onClick={()=>select("")}>{t("All dates","全部日期")}</button>
        {days.map(([date,rows])=><button key={date} aria-pressed={day===date}
          onClick={()=>select(date===day?"":date)}>{date}<b>{rows.length}</b></button>)}
      </div>
      {days.filter(([date])=>!day || day===date).map(([date,rows])=>
        <section className="history-group" key={date}>
          <h3>{date} · {rows.length}</h3>
          {rows.map(item=><article key={item.id}>
            <strong>{item.merge.summary?.trim() || t("Change merged · see source","一项变更已合并 · 查看来源")}</strong>
            <a href={item.merge.url} rel="noreferrer" target="_blank">PR #{item.merge.pr} ↗</a>
          </article>)}
        </section>)}
    </>}
    {state==="reading" && <p role="status">{t("Reading changes…","正在读取变更…")}</p>}
    {state==="failed" && <p role="alert">{t("Could not read changes.","暂时没能读取变更。")}
      <button onClick={()=>retry(x=>x+1)}>{t("Retry","重新加载")}</button></p>}
    {state==="ready" && !items.length && <p role="status">{t("No merge records","暂无合并记录")}</p>}
    {state==="ready" && next!==undefined && <button onClick={()=>load(next)}>{t("Load earlier","查看更早")}</button>}
  </>;
}

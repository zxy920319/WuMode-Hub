import type { Card } from "./board-client";
import type { Change } from "./delivery-facts";
import { loadJSON } from "./get-json";
import { useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import { ArrowDownUp, X } from "lucide-react";
import { getJSON } from "./get-json";
import { mergeDate } from "./merge-date";
import { t, zh } from "./pwa-language";
import { kinds, type Merge, type Page, type RecordRow } from "./change-timeline";
import { appendMerges, changeSearch, groupMerges, readableChange } from "./history-pages";
import "./project-history.css";

type Tasks = { cards: Card[]; show: (card:Card)=>void };
type Props = Tasks & { activity: () => void; project: string; close: () => void };
const london = (iso: string) => mergeDate(iso,zh);

export function ProjectHistory({project,close,cards,show,activity}: Props) {
  const [query,search] = useState("");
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
    <DeliveryHistory base={base} activity={activity}/>
    <h3>{t("Merged changes","合并变更")}</h3>
    <form className="history-search" onSubmit={e=>{
      e.preventDefault();
      search(String(new FormData(e.currentTarget).get("q") || "").trim());
    }}>
      <input type="search" name="q" maxLength={80} aria-label={t("Search merge history","查找合并记录")}
        placeholder={t("Summary, ticket or PR number","合并摘要、任务编号或 PR 编号")}/>
      <button>{t("Search","查询")}</button>
      {query && <button type="reset" onClick={()=>search("")}>{t("Clear","清除")}</button>}
    </form>
    <Merges key={query} {...{base,query,cards,show}}/>
  </section>;
}

function DeliveryHistory({base,activity}:{base:string;activity:()=>void}) {
  const [records,display] = useState<RecordRow[]>([]);
  const [offset,load] = useState(0);
  const [attempt,retry] = useState(0);
  const [status,setStatus] = useState<"reading"|"failed"|"more"|"end">("reading");
  useEffect(()=>{
    setStatus("reading");
    return loadJSON<Page>(base+"?view=evidence&offset="+offset, data=>{
      if (!data || !Array.isArray(data.records) && !(data.records===null && data.more===false)) {
        setStatus("failed");
        return;
      }
      display(previous=>[...new Map([...previous,...(data.records || [])].map(r=>[r.Revision,r])).values()]);
      setStatus(data.more ? "more" : "end");
    },()=>setStatus("failed"));
  },[base,offset,attempt]);
  return <section className="history-evidence">
    <details>
      <summary>{t("Delivery and rollback evidence","交付与回滚证据")}
        {records.length>0 && t(" · Loaded "+records.length," · 已载入 "+records.length)}</summary>
      <small>{t("Local time · each entry verifies only its own step and environment.",
        "本地时间 · 每条记录只证明对应环境的这一步。")}</small>
      {records.map(r=><article key={r.Revision}>
        <time dateTime={r.At}>{new Date(r.At).toLocaleString()}</time>
        <strong>{[r.Product || r.Release,kinds[r.Action] || r.Action,r.Stage].filter(Boolean).join(" · ")}</strong>
        <span>{[r.Environment || t("Environment unknown","环境未注明"),r.Version].filter(Boolean).join(" · ")}</span>
        <pre>{r.Evidence}</pre>
      </article>)}
      {status==="end" && !records.length && <p>{t("No delivery evidence recorded","暂无交付证据")}</p>}
      {status==="more" && <button onClick={()=>load(offset+20)}>{t("Earlier evidence","更早的交付证据")}</button>}
    </details>
    {status==="reading" && <small role="status">{t("Reading evidence…","正在读取交付证据…")}</small>}
    {status==="failed" && <p role="alert">{t("Evidence unavailable.","交付证据暂不可用。")}
      <button onClick={()=>retry(x=>x+1)}>{t("Retry","重试")}</button></p>}
    <button type="button" onClick={activity}>{t("Recent project activity","查看最近项目动态")}</button>
    <small>{t("Latest 500 events · local time, not deliveries","最近 500 条 · 本地时间，操作不计为交付")}</small>
  </section>;
}

function Source({base,item}:{base:string;item:Merge}) {
  const [record,set] = useState<Change>();
  const [failed,fail] = useState(false);
  const [attempt,retry] = useState(0);
  useEffect(()=>{
    fail(false);
    return loadJSON<Change[]|null>(base+"?"+new URLSearchParams({view:"manage",id:item.id,offset:"0"}), rows=>{
      const match = rows?.find(row=>row.ID===item.id);
      if (match) set(match);
      else fail(true);
    },()=>fail(true));
  },[base,item.id,attempt]);
  return failed ? <p role="alert">{t("Source unavailable","来源暂不可用")}
    <button onClick={()=>retry(x=>x+1)}>{t("Retry","重试")}</button></p> :
    !record ? <p role="status">{t("Reading…","正在读取…")}</p> : <>
      <strong>{record.Data.Title}</strong>
      {record.Data.Body && <pre>{record.Data.Body}</pre>}
      {record.Notes?.map((note,i)=><pre key={i}>{note.Body}</pre>)}
    </>;
}

function Merges({base,query,cards,show}:Tasks & {base:string;query:string}) {
  const [detail,inspect] = useState("");
  const byKey = useMemo(()=>new Map(cards.map(c=>[c.Key,c])),[cards]);
  const {field,term}=changeSearch(query);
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
    if (term) args.set(field,term);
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
  },[base,offset,attempt,field,term]);
  const days = useMemo(()=>groupMerges(items,oldest,london),[items,oldest]);
  const range = days.length>1 ? [days[0][0],days[days.length-1][0]] : days.map(([date])=>date);
  return <>
    {term && <p>{field==="ticket" ? t("Ticket","任务编号") : field==="pr" ? "PR" : t("Merge summary","合并摘要")} · {term}</p>}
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
            <button type="button" className="history-subject" aria-expanded={detail===item.id}
              onClick={()=>inspect(detail===item.id?"":item.id)}>
              {readableChange(item.merge.summary,item.linked?.map(key=>byKey.get(key)?.Title).find(Boolean))
                || t("Change merged · see source","一项变更已合并 · 查看来源")}
            </button>
            <a href={item.merge.url} rel="noreferrer" target="_blank">PR #{item.merge.pr} ↗</a>
            {detail===item.id && <div className="history-detail">
              <small>{t("Merged into","已合并至")} {item.merge.target} · {item.merge.sha.slice(0,9)}</small>
              {!item.evidence?.some(e=>e.kind==="deployment" && e.sha && e.sha===item.merge.sha) &&
                <p>{t("Deployment not confirmed","部署情况未知")}</p>}
              {item.evidence?.filter(e=>kinds[e.kind] && e.sha && e.sha===item.merge.sha).map(e=>
                <p key={e.id}>{kinds[e.kind]} · {e.coverage || t("Scope unknown","范围未知")} · {new Date(e.at).toLocaleString()} {t("local","本地时间")}</p>)}
              <Source base={base} item={item}/>
              {item.linked?.map(key=>{
                const card = byKey.get(key);
                return card && !card.Archived ? <button type="button" key={key} onClick={e=>{e.currentTarget.focus({preventScroll:true});show(card)}}>
                  {t("Open task","打开任务")} · {key} {card.Title}</button> :
                  <p key={key}>{key} · {t("Task unavailable","任务暂不可用")}</p>;
              })}
              {!!item.mentioned?.length && <p>{t("Author mentions","作者提及")} · {item.mentioned.join("、")}</p>}
            </div>}
          </article>)}
        </section>)}
    </>}
    {state==="reading" && <p role="status">{t("Reading changes…","正在读取变更…")}</p>}
    {state==="failed" && <p role="alert">{t("Could not read changes.","暂时没能读取变更。")}
      <button onClick={()=>retry(x=>x+1)}>{t("Retry","重新加载")}</button></p>}
    {state==="ready" && !items.length && <p role="status">{query ? t("No matching merges","没有匹配的合并记录") : t("No merge records","暂无合并记录")}</p>}
    {state==="ready" && next!==undefined && <button onClick={()=>load(next)}>{t("Load earlier","查看更早")}</button>}
  </>;
}

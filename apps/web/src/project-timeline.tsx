import { loadJSON } from "./get-json";
import {useEffect, useRef, useState} from "react";
import {useLive} from "./live";
import {t} from "./pwa-language";

type EventRow = {
  at: string; actor: string; role: string; action: string; ticket: string;
  subject: string; sid: string; key: string;
  props?: Record<string, unknown>; previous?: Record<string, unknown>;
};

export function ProjectTimeline({project, close, locate, label}: {
  project: string; close(): void; locate(id: string): void; label(id: string): string | undefined;
}) {
  const ref = useRef<HTMLDialogElement>(null);
  const [rows, setRows] = useState<EventRow[]>();
  const [revision, refresh] = useState(0);
  const [failed, fail] = useState(false);
  const [date, day] = useState("");
  const [actor, who] = useState("");
  const [action, what] = useState("");
  const [query, search] = useState("");
  useLive("board projects", () => refresh(x => x + 1));
  useEffect(() => { ref.current?.showModal(); }, []);
  useEffect(() => {
    return loadJSON<EventRow[]>(
      "/app/board/workspace/timeline/" + project,
      data => { setRows(data); fail(false); },
      () => fail(true),
    );
  }, [project, revision]);
  const author = (e: EventRow) => e.role + (e.actor ? " · " + e.actor : "");
  const filtered = rows?.filter(e =>
    (!date || new Date(e.at).toLocaleDateString("sv-SE") === date) &&
    (!actor || author(e) === actor) && (!action || e.action === action) &&
    (!query || [e.key,label(e.ticket)].join(" ").toLowerCase().includes(query.trim().toLowerCase())));
  return <dialog closedby="any" className="settings-dialog activity-dialog" ref={ref} onClose={close} aria-labelledby="project-events">
    <header><h2 id="project-events">{t("Project activity","项目动态")}</h2>
      <button onClick={close}>{t("Close","关闭")}</button></header>
    <small>{t("Latest 500 events · local time","最近 500 条动态 · 本地时间")}</small>
    <div className="activity-filters">
      <input type="date" aria-label={t("Date","日期")} value={date} onChange={e=>day(e.target.value)}/>
      <select aria-label={t("Actor","操作者")} value={actor} onChange={e=>who(e.target.value)}>
        <option value="">{t("All actors","全部操作者")}</option>
        {[...new Set(rows?.map(author))].map(x=><option key={x}>{x}</option>)}
      </select>
      <select aria-label={t("Event","事件")} value={action} onChange={e=>what(e.target.value)}>
        <option value="">{t("All events","全部事件")}</option>
        {[...new Set(rows?.map(e=>e.action))].map(x=><option key={x}>{x}</option>)}
      </select>
      <input type="search" aria-label={t("Task key or title","任务编号或标题")} placeholder={t("Task key or title","任务编号或标题")} value={query} onChange={e=>search(e.target.value)}/>
    </div>
    {failed && <p role="alert">{t("Refresh failed. Any results below are from the previous read.","刷新失败，下方仅保留上次读取的结果。")} <button onClick={()=>refresh(x=>x+1)}>{t("Retry","重试")}</button></p>}
    {!filtered ? !failed && <p role="status">{t("Loading…","加载中…")}</p> : !filtered.length ? <p role="status">{t("No match in the latest 500 events. Earlier events cannot be searched here.","最近 500 条中没有匹配项。这里无法查询更早的动态。")}</p> :
      <ol className="activity-log">{filtered.map((e,i)=><li key={e.at+e.subject+e.action+i}>
        <span><time>{new Date(e.at).toLocaleString()}</time> · {e.role} · {e.action}</span>
        {e.key && <button disabled={!label(e.ticket)} onClick={()=>locate(e.ticket)}>{e.key} {label(e.ticket)}</button>}
        {e.previous && Object.entries(e.props || {}).map(([k,v])=>{
          const before=JSON.stringify(e.previous?.[k]), after=JSON.stringify(v);
          return before!==after && <p key={k}>{k} · {before} → {after}</p>;
        })}
        <details><summary>{t("Technical details","技术详情")}</summary>
          <code>{[e.subject,e.actor,e.sid].filter(Boolean).join(" · ")}</code>
        </details>
      </li>)}</ol>}
  </dialog>;
}

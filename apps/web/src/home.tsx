import { postJSON } from "./post-json";
import { savedCapture } from "./capture";
import { ArrowRight, CalendarDays, Lightbulb, Plus, ScrollText, WandSparkles } from "lucide-react";
import { overviewLink } from "./board-route";
import { collect, unresolved, Pending, Caption, pendingLink } from "./pending";
import type { Row } from "./assistant-presence";
import {useLive} from "./live";
import { readSession } from "./board-drafts";

import { HubIcon } from "./hub-icon";
import { useEffect, useLayoutEffect, useRef, useState } from "react";
import { type Card, type Project, readBoard, url } from "./board-client";
import { t, language } from "./pwa-language";
import { HubRail } from "./hub-rail";
import { NoticeSummary,type NoticeStatus } from "./inbox";
import "./home.css";
import { ControlCenter } from "./control-center";
import { PersonalMemory } from "./personal-memory";

import {useReleases,ReleaseGroups} from "./release-home";
import { needsAction } from "./pending-action";
type Summary = Pick<Card,"ID"|"Key"|"Title"|"State"|"Due">;
type Item = { p: Project; c: Summary };
type Visit = { project: string; ticket: string };
type EventRow = {
  ID: string;
  Occurrence: string | null;
  ProjectID: string | null;
  ProjectName: string;
  Start: string;
  End: string;
  Title: string;
  Status: string;
  AllDay: boolean;
  Kind: string;
};
function visits(session: string): Visit[] {
  try {
    const rows = JSON.parse(
      sessionStorage.getItem("wu-recent:" + session) || "[]",
    );
    return rows.filter((x: Visit) => x?.project);
  } catch {
    return [];
  }
}
export function remember(session: string, project: string, ticket: string) {
  try {
    const rows = visits(session).filter(
      (v) => v.project !== project || v.ticket !== ticket,
    );
    sessionStorage.setItem(
      "wu-recent:" + session,
      JSON.stringify([{ project, ticket }, ...rows].slice(0, 12)),
    );
  } catch {
    /* Optional history */
  }
}
const link = (p: string, id = "") =>
  "#board?project=" +
  encodeURIComponent(p) +
  (id ? "&ticket=" + encodeURIComponent(id) : "");
export function Home({
  pendingPage,
  session,
  csrf,
  logout,
  offline,
  today,
}: {
  pendingPage: boolean;
  session: string;
  csrf: string;
  logout: () => void;
  offline: boolean;
  today: string;
}) {
  const [presence, report]=useState<Row[]|null>(null);
  const drafts=useRef(new Map<string,string>());
  const [personal, showPersonal] = useState(false);
  const [pendingNotices,attention]=useState<NoticeStatus>({});
  const [projects, list] = useState<Project[]>([]),
    [items, set] = useState<Item[]>([]),
    [events, agenda] = useState<EventRow[]>([]);
  const [loading, wait] = useState(true),
    [agendaLoading, waitAgenda]=useState(true),
    [agendaFailed, failAgenda]=useState(false),
    [failed, fail] = useState(false),
    [revision, reload] = useState(0);
  const storageKey = "witchup-draft::" + session + ":home";
  const [saved] = useState(() => {
    const row = readSession(storageKey, session);
    return row && typeof row.title === "string" && typeof row.project === "string" &&
      typeof row.pending === "string" ? row : null;
  });
  const [project, select] = useState<string>(saved?.project || ""),
    [title, edit] = useState<string>(saved?.title || ""),
    [operation, setOperation] = useState<"save" | "check" | null>(null),
    [notice, say] = useState("");
  const busy = operation !== null;
  const [pending, hold] = useState<string>(saved?.pending || "");
  const [runningAll, showRunning] = useState(false);
  const recent = visits(session);
  function persist(project: string, title: string, pending: string) {
    try {
      if (!title) sessionStorage.removeItem(storageKey);
      else if (sessionStorage.getItem("witchup-active-session") !== session) return;
      else sessionStorage.setItem(storageKey, JSON.stringify({sessionID: session, project, title, pending}));
    } catch { /* Keep the editable in-memory copy if storage is disabled. */ }
  }
  useEffect(() => {
    persist(project, title, pending);
  }, [project, title, pending, storageKey]);
  useLive("calendar board projects", () => reload(v => v + 1), busy, !offline);
  useEffect(() => {
    const refresh = () => reload(v => v + 1);
    window.addEventListener("focus", refresh);
    return () => window.removeEventListener("focus", refresh);
  }, []);
  useEffect(() => {
    if (offline) return;
    const ctrl = new AbortController(),
      signal = ctrl.signal;
    const error = () => {
      if (!signal.aborted) fail(true);
    };
    if (!projects.length || failed) wait(true);
    if (!events.length || agendaFailed) waitAgenda(true);
    fail(false); failAgenda(false);
    async function boards() {
      const ids = recent.map(v => v.ticket).filter(id =>
        typeof id === "string" && /^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$/i.test(id)
      ).slice(0,12);
      const ps: (Project & {Cards: Summary[]})[] = await readBoard(
        "/home/" + today + (ids.length ? "/" + ids.join(",") : ""), signal, logout,
      );
      if (signal.aborted) return;
      const rows = ps.flatMap(({Cards, ...p}) => Cards.map(c => ({p,c})));
      list(ps.map(({ID,Name}) => ({ID,Name})));
      set(rows);
    }
    async function calendar() {

      const r = await fetch("/app/data/agenda/" + today, {
        signal,
        cache: "no-store",
      });
      if (r.status === 401) return logout();
      if (!r.ok) throw Error();
      const data: EventRow[] = await r.json();
      if (!signal.aborted)
        agenda(
          data
            .filter(
              (e) =>
                e.Kind !== "ticket" &&
                e.Start &&
                e.Start.slice(0, 10) <= today &&
                (e.Start.startsWith(today) || e.End > today + "T00:00:00") &&
                !["completed", "skipped", "cancelled"].includes(e.Status),
            )
            .sort((a, b) => a.Start.localeCompare(b.Start)),
        );
    }
    void calendar().catch(()=>{if(!signal.aborted)failAgenda(true)}).finally(()=>{
      if(!signal.aborted) waitAgenda(false);
    });
    void boards().catch(error).finally(() => {
      if (!signal.aborted) wait(false);
    });
    return () => ctrl.abort();
  }, [offline, revision, today]);
  const available = projects.some((p) => p.ID === project);
  const projectStep=useRef<HTMLDialogElement>(null);
  useEffect(()=>{
    // Never redirect an existing draft or an unconfirmed write to another project.
    if(!project && !pending && projects.length===1 && !failed && !offline)select(projects[0].ID);
  },[project,pending,projects,failed,offline]);
  const fullEditor = useRef<HTMLButtonElement>(null);
  function fullTask(){
    if(busy || pending || offline)return;
    if(!available){projectStep.current?.showModal();return}
    persist(project,title,"");
    if(title && readSession(storageKey,session)?.title!==title){
      projectStep.current?.close();
      say(t("Draft storage unavailable. Copy the title first.","无法暂存，请先复制标题。"));return;
    }
    window.history.replaceState({
      ...window.history.state, homeList: {runningAll, scroll: window.scrollY, capture: true}
    }, "", location.href);
    window.history.pushState({fromCapture:{project,session,id:crypto.randomUUID()}},"",link(project));
    window.dispatchEvent(new HashChangeEvent("hashchange"));
  }
  async function save(checkOnly = false) {
    if (busy || offline || (!available && !checkOnly) || !title.trim()) return;
    setOperation(checkOnly ? "check" : "save");
    say("");
    const id = pending || crypto.randomUUID();
    let submitted = !!pending;
    try {
      const current: Project[] = await readBoard("", new AbortController().signal, logout);
      list(current);
      if (!current.some(p => p.ID === project)) {
        say(t("Original project unavailable. Your title is kept.", "原项目已不可用，标题已保留。"));
        return;
      }
      const data = {ID: id, Project: project, Title: title.trim()};
      let saved = pending ? await savedCapture(data, logout) : undefined;
      if (!saved) {
        if (checkOnly) {
          say(t("Not found. No new request sent.", "暂未查到记录，未重新提交。"));
          return;
        }
        persist(project, title, id);
        submitted = true;
        const res = await postJSON(url, csrf, data);
        if (res.status === 401) {
          hold(id);
          return logout();
        }
        if (!pending && [400, 403, 409].includes(res.status)) {
          persist(project, title, "");
          reload(v => v + 1);
          say(
            t("Check access, project and title.", "请检查权限、项目和标题。"),
          );
          return;
        }
        saved = await savedCapture(data, logout, res);
        if (!saved) throw Error();
      }
      persist(project, "", "");
      remember(session, project, id);
      edit("");
      hold("");
      say([t("Task added", "已添加任务"), saved.Key].filter(Boolean).join(" · "));
      reload((v) => v + 1);
    } catch (error) {
      if (!submitted) {
        say(t("Could not verify project. Nothing sent.", "无法核对项目，未提交。"));
        return;
      }
      hold(id);
      if (error instanceof Error && error.message === "changed")
        return say(t("Title changed. Check the original task.", "标题已变化，请核对原任务。"));
      say(pending ? t("Could not verify the previous save.", "暂时无法核对上次保存结果。") : "");
    } finally {
      setOperation(null);
    }
  }
  const running = pendingPage ? [] : items.filter(
    (x) => x.c.State === "in_progress" && (!x.c.Due || x.c.Due > today),
  );
  const row = ({ c, p }: Item) => (
    <a className="wh-row" key={p.ID + c.ID} href={link(p.ID, c.ID)}>
      <span>
        <b>{c.Key && c.Key + " · "}{c.Title}</b>
        <small>{p.Name}</small>
      </span>
      <em
        className={
          c.State !== "blocked" && (!c.Due || c.Due > today) ? "quiet" : ""
        }
      >
        {c.State === "blocked"
          ? t("Blocked", "受阻")
          : c.Due && c.Due < today
            ? t("Overdue", "逾期") + " · " + c.Due
            : c.Due === today
              ? t("Today", "今天到期")
              : <HubIcon name="ArrowUpRight" />}
      </em>
    </a>
  );
  const returnTo=useRef(window.history.state?.homeList);
  useLayoutEffect(()=>{
    if(loading || !returnTo.current)return;
    const {scroll, capture, runningAll: expanded} = returnTo.current;
    showRunning(!!expanded);
    returnTo.current=null;
    if (capture) {
      window.history.replaceState({...window.history.state, homeList: {runningAll: expanded, scroll}}, "", location.href);
      if (document.activeElement === document.body) {
        const trigger = fullEditor.current;
        if (trigger && !trigger.disabled) trigger.focus({preventScroll: true});
        else document.querySelector<HTMLButtonElement>(".next-capture")?.focus({preventScroll: true});
      }
    }
    requestAnimationFrame(()=>window.scrollTo(0,scroll));
  },[loading]);
  const queue=collect(items,presence,today);
  const releases=useReleases(projects,revision,!offline&&!failed,logout);
  const lastBoard=recent.map(v=>projects.find(p=>p.ID===v.project)).find(Boolean);
  const navigation=<HubRail page={pendingPage?"pending":"home"} csrf={offline?undefined:csrf} attention={attention} presence={report}
    recentBoard={lastBoard?{label:lastBoard.Name,href:link(lastBoard.ID)}:undefined}
    links={[...projects.map(p=>({label:p.Name,href:link(p.ID)})),...items.map(({p,c})=>({label:[c.Key,c.Title].filter(Boolean).join(" · "),context:p.Name,ticketKey:c.Key,href:link(p.ID,c.ID)}))]}/>;
  if(pendingPage)return <div className="hub-shell">
    {navigation}
    {offline?<p role="status">{t("Offline. Reconnect to check requests.","已离线，联网后可核对请求。")}</p>:
    <Pending releases={releases.needed} items={queue} presence={presence} projects={projects} csrf={csrf} failed={failed} loading={loading}
      reload={()=>reload(v=>v+1)} notices={pendingNotices} drafts={drafts.current}/>}
  </div>;
  const history = recent.flatMap((v) => {
    const p = projects.find((p) => p.ID === v.project);
    const item = v.ticket && items.find((x) => x.p.ID === v.project && x.c.ID === v.ticket);
    return p && (!v.ticket || item)
      ? [
          <a
            className="wh-row"
            key={link(v.project, v.ticket)}
            href={link(v.project, v.ticket)}
          >
            <span>
              {item ? [item.c.Key, item.c.Title].filter(Boolean).join(" · ") : p.Name}
              {item && <small>{p.Name}</small>}
            </span>
            <HubIcon name="ArrowUpRight" />
          </a>,
        ]
      : [];
  });
  const actionable=queue.filter(needsAction);
  const totalQueue=releases.needed.length+actionable.length+unresolved(presence,queue).length;
  function status(label:string,waiting:boolean,unavailable:boolean){
    if(offline) return <small>{t("Offline · last results","离线 · 仅显示上次结果")}</small>;
    if(waiting) return <small role="status">{label} · {t("Loading…","正在读取…")}</small>;
    if(unavailable) return <div role="status">{label} · {t("Refresh failed","刷新失败")} <button onClick={()=>reload(v=>v+1)}>{t("Retry","重试")}</button></div>;
    return null;
  }
  return (
    <div className="hub-shell">
      {navigation}
      <main className="wh" onClickCapture={e=>{
        if((e.target as Element).closest("a[href]"))window.history.replaceState({...window.history.state,homeList:{runningAll,scroll:window.scrollY}},"",location.href);
      }}>
        <div className="wh-body">

          <div className="next-heading">
            <h1>{t("Today","今天")}</h1>
            <a href={"#calendar?view=0&day="+today}><CalendarDays size={16}/>{new Date(today+"T12:00").toLocaleDateString(language(),{month:"long",day:"numeric",weekday:"short"})}</a>
            <button type="button" className="next-capture" onClick={()=>document.getElementById("quick-task")?.focus()}><Plus size={17}/>{t("Quick task","快速记任务")}</button>
          </div>
          <form className="home-capture"
            onSubmit={(e) => {
              e.preventDefault();
              void save();
            }}
          >
            <input
              id="quick-task" aria-label={t("New task", "新任务")}
              onKeyDown={e=>{
                if(e.key==="Enter" && !e.nativeEvent.isComposing && !available && !pending){
                  e.preventDefault();
                  say(t("Select a project first. Your title is kept.","请先选择项目，标题已保留。"));
                  e.currentTarget.form?.querySelector("select")?.focus();
                }
              }}
              placeholder={t("Capture a task…", "记下一项任务…")}
              maxLength={200}
              value={title}
              readOnly={busy || !!pending}
              onChange={(e) => { edit(e.target.value); say(""); }}
            />
            <select
              aria-label={t("Project", "项目")}
              aria-required="true"
              value={available ? project : ""}
              disabled={busy || !!pending}
              onChange={(e) => { select(e.target.value); say(""); }}
            >
              {!available && <option value="" disabled>{t("Project (required)", "项目（必选）")}</option>}
              {projects.map((p) => (
                <option key={p.ID} value={p.ID}>
                  {p.Name}
                </option>
              ))}
            </select>
            <button disabled={!title.trim() || offline || busy || !available}
              aria-busy={operation === "save"} aria-live="polite">
              {operation === "save" ? t("Saving…", "保存中…") : pending ? t("Retry", "重试") : t("Add", "添加")}
            </button>
          </form>
          <div className="capture-options">
            <a href="#ideas">{t("Save an idea without a project","记想法，无需项目")}</a>
            <button ref={fullEditor} type="button" disabled={!projects.length || busy || !!pending || offline} onClick={fullTask}>{t("Full task editor","完整新建任务")}</button>
          </div>
          <dialog className="settings-dialog capture-project" ref={projectStep} aria-labelledby="capture-project-title">
            <h2 id="capture-project-title">{t("New task","新建任务")}</h2>
            <label>{t("Title","标题")}<input value={title} maxLength={200} onChange={e=>edit(e.target.value)}/></label>
            <label>{t("Project (required)","项目（必选）")}
              <select value={available?project:""} required onChange={e=>{select(e.target.value);say("")}}>
                <option disabled value="">{t("Choose a project","请选择项目")}</option>
                {projects.map(p=><option key={p.ID} value={p.ID}>{p.Name}</option>)}
              </select>
            </label>
            <p>{t("Choose the project to load its task fields.","选择项目后继续填写该项目的任务字段。")}</p>
            <button type="button" onClick={()=>projectStep.current?.close()}>{t("Back","返回")}</button>
            <button type="button" disabled={!available || offline} onClick={fullTask}>{t("Continue editing","继续填写")}</button>
          </dialog>
          {!loading && !!title && !available && !notice && (
            <p>{pending
              ? t("The original project is unavailable. Check again or stop retrying before choosing another project.", "原项目不可用，请核对或放弃重试后再选择其他项目。")
              : t("Choose an available project to save this task.", "请选择可用项目后再保存，标题已保留。")}</p>
          )}
          {pending && <div className="wh-pending">
            <strong role="status">{t("Save not confirmed. Use “Check only” before retrying.","保存结果未知，请先点「仅核对」再重试。")}</strong>
            <details><summary>{t("Original request","原请求")}</summary><small>{projects.find(p=>p.ID===project)?.Name || project} · {pending}</small></details>
            <button disabled={busy || offline} onClick={() => void save(true)} aria-live="polite">
              {operation === "check" ? t("Checking…", "核对中…") : t("Check only", "仅核对")}
            </button>
            <button onClick={async () => {
              try { await navigator.clipboard.writeText(title); say(t("Title copied", "已复制标题")); }
              catch { say(t("Select and copy the title manually.", "请选中标题手动复制。")); }
            }}>{t("Copy title", "复制标题")}</button>
            <button disabled={busy} onClick={() => {
              if (!confirm(t("The previous save may have succeeded. Stop retrying and keep the title?", "上次保存可能已成功。放弃重试并保留标题？"))) return;
              hold(""); select(""); say("");
            }}>{t("Stop retrying", "放弃重试")}</button>
          </div>}
          <div role="status">
            {notice}{" "}
            {offline ? (
              t("Offline · data may be stale", "离线 · 内容可能已过期")
            ) : null}
          </div>
          <ControlCenter projects={projects} items={items} csrf={csrf} logout={logout}
            available={!offline && !loading && !failed} />
          {releases.error&&!offline&&<p role="status">{t("Release data unavailable","发布信息暂不可用")} <button onClick={()=>reload(v=>v+1)}>{t("Retry releases","重试读取发布")}</button></p>}
          <ReleaseGroups groups={releases.groups}/>
          <div className="wh-grid">
            <div>
              <section className="next-needs">
                <h2><a href="#pending">{t("Needs my attention","需要我处理")} <small>{t("Project items","项目事项")} {loading || failed || offline ? "—":totalQueue}</small><ArrowRight size={17}/></a></h2>
                {status(t("Pending","待处理"),loading,failed)}
                {!presence&&<small>{t("Assistant status unavailable","暂未取得助手状态")}</small>}
                {releases.needed.map(({project,attention})=><a className="wh-row" key={project.ID} href={"#board?project="+project.ID+"&release="}>{project.Name} · {attention.join(" · ")}</a>)}
                {actionable.slice(0,3).map(item=><a key={item.key} className="wh-row" href={item.question?pendingLink(item):link(item.p.ID,item.c.ID)}><Caption item={item}/><ArrowRight size={16}/></a>)}
                {!offline&&<NoticeSummary status={pendingNotices}/>}
              </section>
              <section className="next-projects">
                <h2>{t("Projects", "项目")}</h2>
                {status(t("Projects","项目"),loading,failed)}
                {projects.map((p) => <div className="wh-row" key={p.ID}><a href={link(p.ID)}><b>{p.Name}</b></a><a href={overviewLink(p.ID)}>{t("Overview","概况")} <HubIcon name="ArrowUpRight" /></a></div>)}
                {!projects.length && !loading && !offline && !failed && (
                  <a href="#board">
                    {t("Open board to get started", "打开看板开始使用")} <HubIcon name="ArrowRight" />
                  </a>
                )}
              </section>
              {!!running.length && (
                <section>
                  <h2>
                    {t("Continue working","继续工作")} ·{" "}
                    {running.length}
                  </h2>
                  {running.slice(0, runningAll ? undefined : 5).map(row)}
                  {running.length > 5 && (
                    <button onClick={() => showRunning(!runningAll)}>
                      {runningAll
                        ? t("Show less", "收起")
                        : t("View all", "查看全部")}
                    </button>
                  )}
                </section>
              )}
            </div>
            <div>
              <section>
                <h2>
                  <a href={"#calendar?view=0&day="+today}>{t("Today · personal and all projects", "今日 · 个人与全部项目")} <HubIcon name="ArrowUpRight" /></a>
                </h2>
                {status(t("Today","今日"),agendaLoading,agendaFailed)}
                {events.map((e) => (
                  <a key={e.Occurrence || e.ID} href={"#calendar?" + new URLSearchParams({
                    day: today, entry: e.ID, ...(e.ProjectID ? {project:e.ProjectID} : {}),
                    ...(e.Occurrence ? {occurrence:e.Occurrence} : {}),
                  })} className="wh-row">
                    <time>
                      {e.AllDay ? t("All day", "全天") : e.Start.slice(11, 16)}
                    </time>
                    <span><span>{e.Title}</span> <small>{t("View entry","查看日程")}</small><small>{e.ProjectName || t("Personal", "个人")}</small></span>
                  </a>
                ))}
                {!events.length && !agendaFailed && !agendaLoading && !offline && (
                  <small>{t("No plans today", "今天暂无日程")}</small>
                )}
              </section>
              <section className="personal-entry">
                <button disabled={offline} onClick={() => showPersonal(true)}>
                  {t("My memories", "我的记忆")}<HubIcon name="ArrowUpRight" />
                </button>
                <small>{t("Preferences, habits, goals and notes", "偏好、习惯、目标与笔记")}</small>
              </section>
              {!!history.length && (
                <section>
                  <h2>{t("Recent", "最近访问")}</h2>
                  {history.slice(0, 5)}
                </section>
              )}
            </div>
          </div>
          <nav className="next-highlights" aria-label={t("Shortcuts","快捷入口")}>
            <a href="#ideas"><Lightbulb/><span><b>{t("Ideas","想法")}</b><small>{t("Capture or continue","记录灵感，继续思考")}</small></span><ArrowRight/></a>
            <a href="#board?reviews=1"><ScrollText/><span><b>{t("Reviews","复盘")}</b><small>{t("Revisit work and evidence","回顾成果与证据")}</small></span><ArrowRight/></a>
            <a href="#waza"><WandSparkles/><span><b>{t("Prompt library","提示词库")}</b><small>{t("Waza and combos","招式与组合技")}</small></span><ArrowRight/></a>
          </nav>
        </div>
      </main>
      {personal && !offline && <PersonalMemory csrf={csrf} close={() => showPersonal(false)} logout={logout} />}
    </div>
  );
}

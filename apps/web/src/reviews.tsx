import {ClipSelection} from "./note-excerpt";
import { postJSON } from "./post-json";
import { useEffect, useId, useRef, useState } from "react";
import { useDraftGuard } from "./use-draft-guard";
import { TaskFrom } from "./task-from";
import { ReviewExcerpt } from "./review-excerpt";
import { PromptFromReview } from "./review-prompt";
import type { Card, Project } from "./board-client";
import { boardRoute } from "./board-route";
import { t } from "./pwa-language";
import "./reviews.css";

type Report = {
  id: string;
  project: string;
  title: string;
  body: string;
  kind: string | null;
  ticket: string | null;
  key?: string;
  revision: number;
  at: string;
  runs?: {
    execution: string;
    snapshot: string;
    checkout?: string;
    branch?: string;
    base?: string;
    started: string;
    state: string;
    merges?: { pr: number; result?: string }[];
    evidence?: Record<string, string>;
  }[];
};
const base = "/app/board/workspace";
const kinds: Record<string, string> = {
  success: t("Success", "成功"),
  failure: t("Failure", "失败"),
  comparison: t("Comparison", "对比"),
};

export function useReviews(
  project: string,
  projects: Project[],
  cards: Card[],
  scope: string,
  csrf: string,
  ready: boolean,
  panel: boolean,
  openTicket: (c: Card) => void,
) {
  const headingId = useId();
  const clipArea=useRef<HTMLTextAreaElement>(null);
  const dialog = useRef<HTMLDialogElement>(null);
  const [global, setGlobal] = useState(() =>
    new URLSearchParams(location.hash.split("?")[1]).has("reviews"),
  );
  const [destination,chooseProject]=useState("");
  const [rows, setRows] = useState<Report[]>([]);
  const [draft, edit] = useState<Report>();
  const [slot, setSlot] = useState("");
  const [changed, mark] = useState(false);
  const [retained, retain] = useState(false);
  const [conflict, setConflict] = useState(false);
  const [copyMessage, setCopyMessage] = useState("");
  const [filter, filterBy] = useState(""),
    [kind, byKind] = useState(""),
    [query, search] = useState("");
  const [error, warn] = useState(""),
    [busy, wait] = useState(false),
    [refresh, reload] = useState(0);
  const [loaded, setLoaded] = useState("");
  const title = t("Retrospectives", "复盘");
  const source = global ? "all" : project;
  useEffect(() => {
    if (!ready || panel) return;
    const ctrl = new AbortController();
    setLoaded("");
    warn("");
    fetch(base + "/retrospectives" + (global ? "" : "/" + project), {
      cache: "no-store",
      signal: ctrl.signal,
    })
      .then((res) => {
        if (!res.ok) throw Error();
        return res.json();
      })
      .then((data) => {
        if (!ctrl.signal.aborted) {
          setRows(data);
          setLoaded(source);
        }
      })
      .catch(() => {
        if (!ctrl.signal.aborted)
          warn(t("Could not load reports", "加载复盘失败"));
      });
    return () => ctrl.abort();
  }, [source, ready, refresh, panel]);
  useEffect(() => {
    if (!global && draft) dialog.current?.showModal();
  }, [global, draft?.id]);
  const latest = new Map<string, Report>();
  for (const r of rows) {
    const key = r.project + r.id;
    if ((latest.get(key)?.revision ?? 0) < r.revision) latest.set(key, r);
  }
  const entries = [...latest.values()];
  const parent = new Map(cards.map((c) => [c.ID, c.Parent]));
  const visible = entries.filter((r) => {
    if (r.project !== project) return false;
    if (!scope) return true;
    for (
      let id = r.ticket, n = 0;
      id && n <= cards.length;
      n++, id = parent.get(id) ?? null
    )
      if (id === scope) return true;
    return false;
  });
  const active = ready && loaded === source;
  // One draft per existing report or new-report entry point. The shared
  // logout handler wipes this session prefix. Never persist execution evidence.
  function begin(report: Report, exact = false) {
    const session = window.witchupDrafts.current();
    const key = session ? "witchup-draft::" + session + ":review:" + report.project + ":" +
      (report.revision ? report.id : "new:" + (report.ticket || "project")) : "";
    setSlot(key);
    setConflict(false);
    setCopyMessage("");
    let saved: Report | undefined;
    try {
      const row = key && sessionStorage.getItem(key);
      if (row) saved = JSON.parse(row);
    } catch { /* continuing in memory only */ }
    if (!exact && saved && saved.project === report.project && (!report.revision || saved.id === report.id)) {
      edit({ ...report, ...saved });
      mark(true);
      retain(true);
    } else {
      edit(report);
      mark(false);
      retain(false);
    }
  }
  const sourceLink=useRef(new URLSearchParams(location.hash.split("?")[1]));
  useEffect(()=>{
    const params=sourceLink.current;
    const id=params.get("review");
    if(!id || !active || !global || draft)return;
    const report=rows.find(r=>r.id===id && r.project===params.get("project") && r.revision===Number(params.get("revision")));
    params.delete("review");
    if(report)begin(report,true);
    else warn(t("Review revision unavailable.","复盘版本不可用。"));
  },[active,global,rows,draft]);
  function update(next: Report) {
    edit(next);
    mark(true);
    setCopyMessage("");
    const {id, project, revision, title, kind, body, ticket} = next;
    try {
      if (slot) sessionStorage.setItem(slot, JSON.stringify({id, project, revision, title, kind, body, ticket}));
      retain(!!slot);
    } catch { retain(false); }
  }
  function forget() {
    try { if (slot) sessionStorage.removeItem(slot); } catch { /* storage disabled */ }
    mark(false);
    retain(false);
    setConflict(false);
    setCopyMessage("");
  }
  function canLeave() {
    if (busy) return false;
    if (!changed || retained) return true;
    if (!confirm(t("Storage unavailable. Discard this draft?", "草稿未能暂存，仍要放弃并离开？"))) return false;
    forget();
    return true;
  }
  function leave() {
    if (canLeave()) { edit(undefined); mark(false); }
  }
  useDraftGuard(busy || (changed && !retained), canLeave);
  function start(card?: Card,target=project) {
    if(!target||global&&!projects.some(p=>p.ID===target))return;
    const existing =
      card &&
      entries.find((r) => r.project === project && r.ticket === card.ID);
    begin(
      existing || {
        project:target,
        id: crypto.randomUUID(),
        title: card?.Title || "",
        body: "",
        kind: null,
        ticket: card?.ID || null,
        key: card?.Key,
        revision: 0,
        at: "",
      },
    );
  }
  const versions = draft
    ? rows
        .filter((r) => r.id === draft.id && r.project === draft.project)
        .sort((a, b) => b.revision - a.revision)
    : [];
  // A concurrent first report for the same ticket may use another ID.
  const competing = draft && !draft.revision && draft.ticket
    ? entries.find(r => r.project === draft.project && r.ticket === draft.ticket && r.id !== draft.id)
    : undefined;
  const old =
    !!draft && !!versions.length && draft.revision < versions[0].revision;
  async function save() {
    if (!draft || busy || old || conflict || competing) return;
    wait(true);
    warn("");
    try {
      const res = await postJSON(base, csrf, {
        Action: "retro",
        Project: draft.project,
        ID: draft.id,
        TicketID: draft.ticket,
        RetroKind: draft.kind,
        Title: draft.title,
        Body: draft.body,
        Version: draft.revision,
      });
      if (res.status === 409) {
        update(draft);
        setConflict(true);
        reload(v => v + 1);
        return;
      }
      if (!res.ok) throw Error();
      forget();
      closeReview();
      reload((v) => v + 1);
      const channel=new BroadcastChannel("witchup-memory-scope");channel.postMessage(draft.project);channel.close();
    } catch {
      warn(
        t("Save failed. Your draft is still here.", "保存失败，草稿已保留。"),
      );
    } finally {
      wait(false);
    }
  }
  const name = (id: string) => projects.find((p) => p.ID === id)?.Name;
  function list(items: Report[]) {
    if (!active) return error?<p role="alert">{error} <button type="button" onClick={()=>reload(v=>v+1)}>{t("Retry","重试")}</button></p>:<p>{t("Loading…", "加载中…")}</p>;
    return items.length ? (
      items.map((r) => (
        <button
          type="button"
          className="review-item"
          key={r.project + r.id}
          onClick={() => begin(r)}
        >
          <small>
            {global && name(r.project) + " · "}
            {r.key || kinds[r.kind || ""] || t("Project", "项目")} · v
            {r.revision}
          </small>
          <strong>{r.title}</strong>
          <span>{r.body}</span>
        </button>
      ))
    ) : (
      global&&entries.length ? <div className="empty" role="status">
        <p>{t("No matching reports","没有符合筛选条件的复盘")} · {filter?name(filter)||t("Unavailable project","项目不可用"):t("All projects","全部项目")} · {kinds[kind]||t("All types","全部类型")} {query.trim()}</p>
        <button type="button" onClick={()=>{filterBy("");byKind("");search("")}}>{t("Clear filters","清除筛选")}</button>
      </div>:<p className="empty">{global?t("Write your first review to record what worked and what to change.","还没有复盘。写下第一篇，记录哪些做法有效、下次如何改进。"):t("No reviews in this scope","当前范围内暂无复盘")}</p>
    );
  }
  const options = Object.entries(kinds).map(([v, label]) => (
    <option key={v} value={v}>
      {label}
    </option>
  ));
  const original =
    draft?.project === project && cards.find((c) => c.ID === draft.ticket);
  const bound = versions[0]?.ticket;
  function resetPage(open:boolean){
    edit(undefined);mark(false);setConflict(false);warn("");chooseProject("");
    setGlobal(open);
  }
  function closeReview(){
    if(!global){dialog.current?.close();return}
    if(history.state?.reviewReturn)history.back();
    else {
      history.replaceState({},"",boardRoute(project,{}));
      resetPage(false);
    }
  }
  useEffect(()=>{
    if(!global)return;
    const escape=(event:KeyboardEvent)=>{
      if(event.key==="Escape"&&!event.defaultPrevented&&!document.querySelector("dialog[open]")&&canLeave())closeReview();
    };
    window.addEventListener("keydown",escape);
    return ()=>window.removeEventListener("keydown",escape);
  });
  const content=<>
        <header>
          <h2 id={headingId}>{draft ? name(draft.project) + " · " + title : title}</h2>
          <button disabled={busy} onClick={() => { if (canLeave()) closeReview(); }}>
            {t("Close", "关闭")}
          </button>
        </header>
        {draft ? (
          <fieldset disabled={busy}>
            {global && (
              <button type="button" onClick={leave}>
                ← {t("All reports", "全部复盘")}
              </button>
            )}
            {changed && <div className="review-recovery">
              <p role="status">{retained
                ? t("Draft kept in this tab until sign-out", "草稿已暂存，可在此标签页重新打开，退出登录后清除")
                : t("Storage unavailable. Copy before leaving.", "暂存不可用，请在离开前复制草稿。")}</p>
              <button type="button" onClick={async()=>{
                try {
                  await navigator.clipboard.writeText(draft.title + "\n\n" + draft.body);
                  setCopyMessage(t("Copied", "已复制"));
                } catch { setCopyMessage(t("Select and copy the text manually", "请选中正文手动复制")); }
              }}>{t("Copy draft","复制草稿")}</button>
              <button type="button" onClick={()=>{
                if (!confirm(t("Discard draft?", "放弃这份草稿？"))) return;
                forget();
                if (versions[0]) edit(versions[0]);
                else if (global) edit(undefined);
                else dialog.current?.close();
              }}>{t("Discard draft","放弃草稿")}</button>
              <span role="status">{copyMessage}</span>
            </div>}
            {competing && <section className="review-recovery">
              <strong role="alert">{t("A report exists for this ticket. Copy your draft or choose another source.", "原票已有复盘，请复制草稿或改选来源。")}</strong>
              <details><summary>{competing.title}</summary><p>{competing.body}</p></details>
            </section>}
            {(conflict || (old && changed)) && <section className="review-recovery">
              <strong role="alert">{t("Version conflict. Check the latest report before saving.", "版本冲突，请先核对最新复盘。")}</strong>
              {versions[0] && <details open><summary>{t("Server revision","服务端版本")} v{versions[0].revision} · {versions[0].title}</summary>
                <p style={{whiteSpace:"pre-wrap"}}>{versions[0].body}</p>
              </details>}
              {old && active && versions[0] && <button type="button" onClick={()=>{
                const current = versions[0];
                update({...current, body:draft.body, title:draft.title, kind:draft.kind || current.kind, ticket:current.ticket || draft.ticket});
                setConflict(false);
              }}>{t("Continue editing against latest", "按最新版继续编辑草稿")}</button>}
              <button type="button" onClick={()=>reload(v=>v+1)}>{t("Check latest", "重新核对")}</button>
            </section>}
            {draft.revision>0 && !changed && !old && !conflict &&
              <ReviewExcerpt key={"excerpt-"+draft.project+draft.id+draft.revision} project={draft.project} id={draft.id} revision={draft.revision} csrf={csrf} ready={active}/>}
            {draft.revision>0&&<ReviewActions key={draft.project+draft.id+draft.revision} report={draft}/>}
            {draft.revision>0&&<div className="next-review-actions">
              <small>{changed||old||conflict?t("Save or reconcile edits before using this revision.","请先保存或核对冲突再引用此复盘。"):t("Use saved revision","引用已保存版本")+" v"+draft.revision}</small>
              {!changed && !old && !conflict && <>
              <TaskFrom csrf={csrf} label={t("Follow-up task","跟进任务")} title={draft.title}
                project={draft.project} description={async()=>draft.body+"\n\n"+t("Review","复盘")+" · "+draft.id+" · v"+draft.revision}/>
              <PromptFromReview key={draft.id+":"+draft.revision} csrf={csrf} title={draft.title} body={draft.body}/></>}
            </div>}
            {draft.ticket &&
              (original&&!global ? (
                <button
                  type="button"
                  onClick={() => {
                    if (!canLeave()) return;
                    dialog.current?.close();
                    openTicket(original);
                  }}
                >
                  {original.Key} · {original.Title} ↗
                </button>
              ) : (
                <a
                  href={boardRoute(draft.project, { ticket: draft.ticket })}
                  target="_blank"
                  rel="noopener"
                >
                  {draft.key || draft.ticket} ↗
                </a>
              ))}
            {!bound && draft.project === project && !old && (
              <label>
                {t("Source ticket", "原票")}
                <select
                  value={draft.ticket || ""}
                  onChange={(e) =>
                    { setConflict(false); update({ ...draft, ticket: e.target.value || null }); }
                  }
                >
                  <option value="">{t("Project only", "仅项目")}</option>
                  {cards
                    .filter(
                      (c) =>
                        !entries.some(
                          (r) => r.project === project && r.ticket === c.ID,
                        ),
                    )
                    .map((c) => (
                      <option key={c.ID} value={c.ID}>
                        {c.Key} · {c.Title}
                      </option>
                    ))}
                </select>
              </label>
            )}
            {versions.length > 0 && (
              <label>
                {t("Revision", "版本")}
                <select
                  disabled={changed}
                  value={draft.revision}
                  onChange={(e) =>
                    edit(
                      versions.find(
                        (v) => v.revision === Number(e.target.value),
                      ),
                    )
                  }
                >
                  {versions.map((v) => (
                    <option key={v.revision} value={v.revision}>
                      v{v.revision} · {new Date(v.at).toLocaleString()}
                    </option>
                  ))}
                </select>
              </label>
            )}
            <label>
              {t("Title", "标题")}
              <input
                value={draft.title}
                maxLength={200}
                readOnly={old}
                onChange={(e) => update({ ...draft, title: e.target.value })}
              />
            </label>
            <label>
              {t("Type", "类型")}
              <select
                value={draft.kind || ""}
                disabled={old}
                onChange={(e) => update({ ...draft, kind: e.target.value })}
              >
                <option disabled={!!versions[0]?.kind} value="">
                  {t("General", "一般")}
                </option>
                {options}
              </select>
            </label>
            <label>
              {t("Findings", "复盘内容")}
              <textarea ref={clipArea}
                rows={8}
                readOnly={old}
                value={draft.body}
                onChange={(e) => update({ ...draft, body: e.target.value })}
              />
            </label>
            {active&&draft.revision>0&&!changed&&!conflict&&<ClipSelection key={draft.id+draft.revision} area={clipArea} source={{Kind:"review",Target:draft.id,Project:draft.project,Revision:draft.revision}}/>}
            {draft.runs?.map((run) => (
              <details key={run.execution}>
                <summary>
                  {new Date(run.started).toLocaleString()} · {run.state}{" "}
                  {run.merges?.map((m) => " #" + m.pr)}
                </summary>
                <small>
                  {[run.checkout, run.branch, run.base].filter(Boolean).join(" · ") || t("Environment not recorded", "未记录执行环境")}
                  <br />
                  {t("Run", "执行")} {run.execution} · {t("Snapshot", "快照")} {run.snapshot}
                </small>
                {run.merges?.map((m) => (
                  <p key={m.pr}>
                    #{m.pr} {m.result}
                  </p>
                ))}
                {Object.entries(run.evidence || {}).map(([key, v]) => (
                  <p key={key}>
                    {key} · {String(v)}
                  </p>
                ))}
              </details>
            ))}
            {versions
              .filter((v) => v.revision === draft.revision - 1)
              .map((v) => (
                <details key={v.revision}>
                  <summary>
                    {t("Compare with", "对照")} v{v.revision} · {v.title}
                  </summary>
                  <p style={{ whiteSpace: "pre-wrap" }}>{v.body}</p>
                </details>
              ))}
            {error && <p role="alert">{error}</p>}
            {!old && (
              <button
                type="button"
                className="review-save"
                disabled={!active || conflict || !!competing || !draft.title.trim() || !draft.body.trim()}
                onClick={save}
              >
                {t("Save retrospective", "保存复盘")}
              </button>
            )}
          </fieldset>
        ) : (
          global && (
            <>
              {active&&<div className="review-create">
                <label>{t("Destination project (required)","复盘归属项目（必选）")}
                  <select value={destination} onChange={e=>chooseProject(e.target.value)}>
                    <option value="">{t("Select a project","请选择项目")}</option>
                    {projects.map(p=><option key={p.ID} value={p.ID}>{p.Name}</option>)}
                  </select>
                </label>
                <button type="button" className="review-new" disabled={!name(destination)} onClick={()=>start(undefined,destination)}>
                  ＋ {t("Write review","写复盘")}{name(destination)&&" · "+name(destination)}
                </button>
              </div>}
              <input
                type="search"
                aria-label={t("Search reports", "搜索复盘")}
                placeholder={t(
                  "Search title, text or ticket",
                  "搜索标题、内容或票号",
                )}
                value={query}
                onChange={(e) => search(e.target.value)}
              />
              <div className="review-filters">
                <select
                  aria-label={t("Filter reports by project", "按项目筛选复盘")}
                  value={filter}
                  onChange={(e) => filterBy(e.target.value)}
                >
                  <option value="">{t("All projects", "全部项目")}</option>
                  {projects.map((p) => (
                    <option key={p.ID} value={p.ID}>
                      {p.Name}
                    </option>
                  ))}
                </select>
                <select
                  aria-label={t("Type", "类型")}
                  value={kind}
                  onChange={(e) => byKind(e.target.value)}
                >
                  <option value="">{t("All types", "全部类型")}</option>
                  {options}
                </select>
              </div>
              {list(
                entries.filter(
                  (r) =>
                    (!filter || r.project === filter) &&
                    (!kind || r.kind === kind) &&
                    [r.title, r.body, r.key]
                      .join(" ")
                      .toLowerCase()
                      .includes(query.trim().toLowerCase()),
                ),
              )}
            </>
          )
        )}
  </>;
  return {
    global, title, resetPage, canLeave,
    count: active ? visible.length : "—",
    start,
    active,
    browse: (id="") => {
      if(global)return;
      history.pushState({reviewReturn:true},"",boardRoute(project,{reviews:true}));
      filterBy(id);byKind("");search("");resetPage(true);
    },
    column: (
      <>
        <header>
          <i className="stage-dot" />
          <h3>{title}</h3>
          <span className="badge">{active ? visible.length : "—"}</span>
        </header>
        <button
          type="button"
          className="review-new"
          disabled={!active}
          onClick={() => start(cards.find((c) => c.ID === scope))}
        >
          ＋ {t("Retrospective", "复盘")}
        </button>
        {ready && list(visible)}
      </>
    ),
    modal: global?<section className="review-dialog review-page" aria-labelledby={headingId}>{content}</section>:(
      <dialog
        ref={dialog}
        closedby={busy?"closerequest":"any"} aria-busy={busy}
        className="review-dialog"
        aria-labelledby={headingId}
        onCancel={(e) => {
          if (!canLeave()) e.preventDefault();
        }}
        onClose={() => {
          edit(undefined);
          mark(false);
          setConflict(false);

          setGlobal(false);
          warn("");
          if (error) reload((v) => v + 1);
        }}
      >
        {content}
      </dialog>
    ),
  };
}
type ActionRecord={id:string;kind:string;source:string;title:string;version:number};
function ReviewActions({report}:{report:Report}){
  const [data,set]=useState<{items:ActionRecord[];tasks:{id:string;title:string;state:string}[]}>();
  const [failed,fail]=useState(false),[revision,retry]=useState(0);
  useEffect(()=>{
    const controller=new AbortController();
    fail(false);
    fetch(base+"/records/"+report.project,{cache:"no-store",redirect:"error",signal:controller.signal})
      .then(async r=>{if(!r.ok)throw Error();const v=await r.json();if(!controller.signal.aborted && Array.isArray(v.items))set(v);else throw Error()})
      .catch(()=>{if(!controller.signal.aborted)fail(true)});
    return ()=>controller.abort();
  },[report.project,revision]);
  const proposals=data?.items.filter(x=>x.kind==="candidate" && x.source.startsWith(report.id+"@"))||[];
  const actions=data?.items.filter(x=>x.kind==="action" && proposals.some(p=>p.id===x.id))||[];
  return <section>
    <strong>{t("Review actions","复盘行动")} · {data?actions.length:"—"}</strong>
    {failed && <button type="button" onClick={()=>retry(v=>v+1)}>{t("Cannot read actions · retry","未能读取行动 · 重试")}</button>}
    {actions.map(a=>{
      const task=data?.tasks.find(x=>x.id===a.source);
      return <p key={a.id}><a target="_blank" rel="noopener" href={boardRoute(report.project,{ticket:a.source})}>
        {task?.title||a.title} · {task?.state||a.source} ↗</a> · v{proposals.find(p=>p.id===a.id)?.source.split("@")[1]}</p>
    })}
    <small>{t("Actions are optional. Creating a task does not approve a proposal or verify an outcome.","可不创建行动。创建任务不代表提案已批准或效果已验证。")}</small>
  </section>
}

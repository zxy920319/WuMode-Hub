import {ClipSelection} from "./note-excerpt";
import { NoteLinks } from "./note-links";
import { boardRoute, overviewLink } from "./board-route";
import { enabled } from "./ia-features";
import {CopyButton} from "./copy-button";
import { useEffect, useRef, useState } from "react";
import { useDraftGuard } from "./use-draft-guard";
import { TaskFrom } from "./task-from";
import Markdown from "react-markdown";
import { Artifacts } from "./artifact-panel";
import { ideasApi, label, problem, states, type Idea } from "./ideas";
import { readBoard, type Card, type Project } from "./board-client";
import { t } from "./pwa-language";

type Note = {
  section: string;
  kind: string;
  text: string;
  version: number;
  attribution: string;
  source?: string;
  unverified?: boolean;
  corrects?: number;
};
type Full = Idea & { original: string; context: Note[] | null };
type Entry = {
  version: number;
  kind: string;
  note?: Note;
  actor_id: string;
  attribution: string;
  recorded_at: string;
};
type Link = {
  src: string;
  target: string;
  kind: string;
  label: string;
  address: string;
};
const relationNames: Record<string,string> = {
  related:t("Related idea","相关想法"), derived:t("Derived from","来自"), part:t("Part of","组成部分"),
  project:t("Project","项目"), outcome:t("Outcome","成果"), spec:t("Spec","规格"),
  ticket:t("Task","任务"), conversation:t("Conversation","会话"), source:t("Source","来源"),
};
const sections = [
  "resume",
  "questions",
  "origin",
  "understanding",
  "decisions",
  "insights",
];
const names = [
  t("Resume point", "续谈点"),
  t("Open questions", "未决问题"),
  t("Origin", "动机"),
  t("Understanding", "当前认识"),
  t("Decisions", "有效决定"),
  t("Insights", "发现与分歧"),
];
const tabs = [
  t("Context", "上下文"),
  t("Timeline", "时间线"),
  t("Related", "关联"),
  t("Sources", "来源"),
];
const kinds = [
  "thought",
  "fact",
  "hypothesis",
  "suggestion",
  "dissent",
  "feedback",
  "candidate",
];
const kindLabel=(kind:string)=>t(kind,({thought:"想法",fact:"事实",hypothesis:"假设",suggestion:"建议",dissent:"不同意见",feedback:"反馈",candidate:"候选方案",decision:"决定",withdraw:"撤回"} as Record<string,string>)[kind]||kind);
const empty = {
  section: "insights",
  kind: "thought",
  text: "",
  source: "",
  corrects: 0,
  unverified: false,
};
function Safe({ text }: { text: string }) {
  return (
    <Markdown skipHtml disallowedElements={["img", "a"]} unwrapDisallowed>
      {text}
    </Markdown>
  );
}
function summary(v: Full) {
  return [
    v.title,
    v.status,
    v.summary,
    v.tags.join(", "),
    ...(v.context || []).map(
      (n) => n.section + " · " + n.kind + " · " + n.text,
    ),
  ].join("\n");
}

export function IdeaDetail({
  id,
  csrf,
  projects, catalogReady,
  project,
  open,
  close,
}: {
  id: string;
  csrf: string;
  projects: Project[]; catalogReady: boolean;
  project: string;
  open: (id: string) => void;
  close: () => void;
}) {
  const clipArea=useRef<HTMLPreElement>(null);
  const dialog = useRef<HTMLDialogElement>(null);
  const [v, set] = useState<Full>(),
    [tab, show] = useState<number>(history.state?.ideaReturn?.id === id ? history.state.ideaReturn.tab : 0),
    [links, relations] = useState<Link[]>([]),
    [events, timeline] = useState<Entry[]>([]),
    [old, compare] = useState<Full>(),
    [fresh, conflict] = useState<Full>();
  const [draft, edit] = useState(empty),
    [busy, wait] = useState(false),
    [message, say] = useState(""),
    [scope, select] = useState(project),
    [relation, choose] = useState("related"),
    [target, point] = useState(""),
    [caption, name] = useState(""),
    [address, url] = useState("");
  const [keys, setKeys] = useState<Record<string,string>>({});
  const [checking, check] = useState("");
  useEffect(() => {
    if (tab < 2 || !projects.some((p,i) => projects.some((q,j) => i !== j && p.Name === q.Name))) return;
    const controller = new AbortController();
    readBoard("/workspace/catalog",controller.signal,()=>location.reload()).then(rows => {
      if (!controller.signal.aborted && Array.isArray(rows))
        setKeys(Object.fromEntries(rows.filter(r=>!r.archived).map(r=>[r.id,r.project_key])));
    }).catch(()=>{ /* The verified project ID remains available for disambiguation. */ });
    return () => controller.abort();
  }, [projects,tab]);
  function displayProject(p: Project) {
    return projects.some(q=>q.ID!==p.ID && q.Name===p.Name) ? p.Name+" · "+(keys[p.ID] || p.ID) : p.Name;
  }
  const [targets,options]=useState<{id:string;name:string}[]>([]);
  const [lookup,find]=useState(""), [unavailable,fail]=useState(false);
  useEffect(()=>{
    const controller=new AbortController();
    const signal=controller.signal;
    options([]);fail(false);
    const timer=setTimeout(async()=>{
      try{
        let data:{id:string;name:string}[]=[];
        if(relation==="ticket" && scope){
          const cards:Card[]=await readBoard("/"+scope+"?index=1",signal,()=>location.reload());
          data=cards.map(c=>({id:c.ID,name:c.Key+" · "+c.Title}));
        }else if(relation==="spec" && scope){
          const docs:{id:string;title:string}[]=await readBoard("/workspace/specs/"+scope,signal,()=>location.reload());
          data=docs.map(d=>({id:d.id,name:d.title}));
        }else if(["related","derived","part"].includes(relation) && lookup.trim()){
          const result=await ideasApi<{items:Idea[]}>(csrf,{kind:"idea_search",task:{query:lookup,project:scope||null,oldest:false,status:"",tag:""},offset:0},signal);
          data=result.items.filter(x=>x.id!==id).map(x=>({id:x.id,name:x.title}));
        }
        if(!signal.aborted)options(data);
      }catch{if(!signal.aborted)fail(true)}
    },200);
    return ()=>{clearTimeout(timer);controller.abort()}
  },[scope,relation,lookup,csrf,id]);
  const [count, reload] = useState(0);
  const input = useRef<HTMLTextAreaElement>(null);
  type Metadata = { title: string; tags: string; status: string; summary: string };
  const [changes, change] = useState<Partial<Metadata>>({});
  const original = {title:v?.title ?? "", tags:v?.tags.join(", ") ?? "", status:v?.status ?? "", summary:v?.summary ?? ""};
  const meta = { ...original, ...changes };
  const [retry, pending] = useState<{ task: object; manualLink: boolean; request: object }>();
  const noteDirty = JSON.stringify(draft) !== JSON.stringify(empty);
  const dirty = noteDirty || !!(caption || address || target || retry || fresh) ||
    relation !== "related" || scope !== project ||
    (Object.keys(changes) as (keyof Metadata)[]).some(k => meta[k] !== original[k]);
  function canLeave() {
    return !busy && (!dirty || confirm(retry
      ? t("Save unconfirmed. Leave without the retry information?", "保存结果未知，确认放弃重试信息并离开？")
      : t("Discard unsaved changes?", "放弃未保存的修改？")));
  }
  function remember() {
    history.replaceState({...history.state,ideaReturn:{id,tab,scroll:dialog.current?.scrollTop}}, "");
  }
  function follow(e: React.MouseEvent<HTMLAnchorElement>) {
    if (e.ctrlKey || e.metaKey || e.shiftKey || e.altKey) return;
    if (!canLeave()) return e.preventDefault();
    remember();
    closing.current = true;
  }
  async function visitTicket(target: string) {
    if (!scope || checking || !canLeave()) return;
    check(target);
    try {
      const rows: Card[] = await readBoard("/"+scope+"/"+target, new AbortController().signal,()=>location.reload());
      if (!dialog.current?.open) return;
      if (!rows.some(row=>row.ID===target && !row.Archived)) throw Error();
      remember();
      closing.current = true;
      location.hash = boardRoute(scope,{ticket:target});
    } catch {
      say(t("Task unavailable. Check the reference project or read the original.","无法确认任务，请核对引用项目或返回原话。"));
    } finally { check(""); }
  }
  const closing=useRef(false);
  useDraftGuard(busy || dirty, ()=>closing.current || canLeave());
  function exit() {
    if(!canLeave()) return;
    closing.current=true;
    close();
  }
  function read<T>(kind: string, extra: object = {}) {
    return ideasApi<T>(csrf, {
      kind,
      object_id: id,
      project_id: scope || undefined,
      ...extra,
    });
  }
  useEffect(() => {
    const d = dialog.current!;
    d.showModal();
    return () => d.close();
  }, []);
  useEffect(() => {
    let active = true;
    relations([]);
    Promise.all([
      read<Full>("idea_get"),
      read<Link[]>("idea_links"),
      read<Entry[]>("idea_history"),
    ])
      .then(([a, b, c]) => {
        if (active) {
          set(a);
          relations(b);
          timeline(c);
        }
      })
      .catch((e) => {
        if (active) say(problem(e));
      });
    return () => {
      active = false;
    };
  }, [id, count, scope]);
  async function save(task: object, p = scope, again = false, manualLink = false) {
    if (!v || busy || fresh || (retry && !again)) return;
    const request = again
      ? retry?.request
      : {
          kind: "idea_write",
          object_id: id,
          row_version: v.version,
          request_id: crypto.randomUUID(),
          project_id: p || undefined,
          task,
        };
    if (!request) return;
    wait(true);
    say("");
    try {
      const result = await ideasApi<Full>(csrf, request);
      set(result);
      pending(undefined);
      const saved = again && retry ? retry.task : task;
      if ("note" in saved) edit(empty);
      if ("title" in saved) change({});
      if (again ? retry?.manualLink : manualLink) {
        point(""); name(""); url(""); choose("related");
      }
      reload((x) => x + 1);
      say(t("Saved", "已保存"));
      return true;
    } catch (e) {
      say(problem(e));
      if ((e as Error).message === "409") {
        pending(undefined);
        try {
          conflict(await read<Full>("idea_get"));
        } catch (err) {
          say(problem(err));
        }
      } else if (!["400", "403", "401", "404"].includes((e as Error).message))
        pending(retry ?? {request, task, manualLink});
      else if ((e as Error).message === "400")
        say(t("Check fields and linked object.", "请检查字段与关联对象。"));
    } finally {
      wait(false);
    }
  }
  async function share(copy: boolean) {
    if (!v) return;
    try {
      const { markdown } = await read<{ markdown: string }>("idea_export", {
        exact_revision: v.version,
      });
      if (copy) {
        await navigator.clipboard.writeText(markdown);
        say(t("Copied", "已复制"));
        return;
      }
      const a = document.createElement("a");
      a.href = URL.createObjectURL(
        new Blob([markdown], { type: "text/markdown;charset=utf-8" }),
      );
      a.download = "idea-" + id + "-v" + v.version + ".md";
      a.click();
      setTimeout(() => URL.revokeObjectURL(a.href), 1000);
    } catch (e) {
      say(problem(e));
    }
  }
  const disabled = busy || !!fresh || !!retry || !!checking;
  const projectCount = new Set(links.filter(l=>l.kind==="project" && l.src===id).map(l=>l.target)).size;
  useEffect(()=>{
    const saved=history.state?.ideaReturn;
    if (!v || !projects.length || saved?.id!==id || !dialog.current) return;
    dialog.current.scrollTop=saved.scroll || 0;
    const {ideaReturn,...rest}=history.state;
    history.replaceState(rest,"");
  },[v,projects,id]);
  const notes = v?.context || [];
  function start(n: Note, withdraw = false) {
    if (disabled || (noteDirty && !confirm(t("Replace the current note?", "替换当前未保存的内容？")))) return;
    edit({
      section: n.section,
      kind: withdraw ? "withdraw" : n.kind,
      text: withdraw ? "" : n.text,
      source: n.source || "",
      corrects: n.version,
      unverified: !!n.unverified,
    });
    input.current?.focus();
  }
  return (
    <dialog closedby="any"
      className="idea-detail"
      ref={dialog}
      onCancel={(event) => {
        event.preventDefault();
        exit();
      }}
      aria-label={v?.title || "Idea"}
    >
      <header>
        <button disabled={busy} onClick={exit}>{t("Close", "关闭")}</button>
        <details><summary>{t("Copy options","复制选项")}</summary>
        <CopyButton manual label={t("Copy idea ID","复制想法编号")} read={()=>id}/>
        <button onClick={() => share(true)}>{t("Copy", "复制")}</button>
        </details>
        <button onClick={() => share(false)}>{t("Download Markdown","下载 Markdown")}</button>
      </header>
      <div role="status">{message}</div>
      {retry && (
        <button onClick={() => save({}, scope, true)}>
          {t("Retry same request", "按原请求重试")}
        </button>
      )}
      {v && fresh && (
        <section>
          <h3>
            {t("Concurrent edit · draft retained", "并发变更 · 草稿已保留")}
          </h3>
          {[v, fresh].map((x) => (
            <pre key={x.version}>
              v{x.version}
              {"\n"}
              {summary(x)}
            </pre>
          ))}
          <button
            onClick={() => {
              set(fresh);
              conflict(undefined);
              reload((x) => x + 1);
              say("");
            }}
          >
            {t("Review draft against latest", "使用最新版继续核对草稿")}
          </button>
        </section>
      )}
      {!v ? (
        message ? (
          <button onClick={() => reload((x) => x + 1)}>
            {t("Retry", "重试")}
          </button>
        ) : (
          t("Loading…", "加载中…")
        )
      ) : (
        <>
          <h2>{v.title}</h2>
          {enabled("projects") && <button className="idea-related" onClick={()=>show(2)}>
            {projectCount>0 && t("Projects: "+projectCount+" · ","关联了 "+projectCount+" 个项目 · ")}
            {t("View links","查看关联")}
          </button>}
          <strong>{t("Original","原话")}</strong>
          <pre ref={clipArea}>{v.original}</pre>
          {v.status!=="Archived"&&<ClipSelection area={clipArea} source={{Kind:"idea",Target:v.id,Revision:v.version}}/>}
          <NoteLinks key={id} idea={id} csrf={csrf}/>
          <TaskFrom csrf={csrf} label={t("Create task","转为任务")} disabled={busy||!!retry||!!fresh}
            title={v.title} project={scope} sourceVersion={v.version}
            description={async()=>[...new Set([v.original,v.summary].map(x=>x?.trim()).filter(x=>x&&x!==v.title.trim()))].join("\n\n")}
            origin={id} link={async(card,dest)=>{
                const current=await read<Link[]>("idea_links",{project_id:dest});
                if(current.some(l=>l.kind==="ticket"&&l.target===card.ID))return true;
                return !!await save({link:{kind:"ticket",target:card.ID,label:card.Key+" · "+card.Title,address:""}},dest);
              }}/>

          <small> · v{v.version}</small>
          <nav>
            {tabs.map((x, i) => (
              <button key={x} aria-pressed={tab === i} onClick={() => show(i)}>
                {x}
              </button>
            ))}
          </nav>
          {tab === 0 && (
            <>
              <fieldset disabled={busy || !!retry} className="idea-edit-fields">
              <form
                onSubmit={(e) => {
                  e.preventDefault();
                  save({ note: { ...draft, attribution: "user" } });
                }}
              >
                <label>{t("Add a thought","补充想法")}
                <textarea
                  ref={input}
                  aria-label={t("Note", "内容")}
                  placeholder={
                    draft.kind === "withdraw"
                      ? t("Reason", "撤回原因")
                      : t("Add a thought…", "追加想法…")
                  }
                  value={draft.text}
                  onChange={(e) => edit({ ...draft, text: e.target.value })}
                />
                </label>
                <details>
                  <summary>{t("Advanced","高级选项")} · {kindLabel(draft.kind)}</summary>
                <footer>
                  <select
                    aria-label={t("Section", "分区")}
                    disabled={!!draft.corrects}
                    value={draft.section}
                    onChange={(e) =>
                      edit({
                        ...draft,
                        section: e.target.value,
                        kind:
                          e.target.value === "decisions"
                            ? "decision"
                            : "thought",
                      })
                    }
                  >
                    {sections.map((s, i) => (
                      <option key={s} value={s}>
                        {names[i]}
                      </option>
                    ))}
                  </select>
                  <select
                    aria-label={t("Kind", "类型")}
                    disabled={
                      draft.section === "decisions" || draft.kind === "withdraw"
                    }
                    value={draft.kind}
                    onChange={(e) => edit({ ...draft, kind: e.target.value })}
                  >
                    {(draft.kind === "withdraw" || draft.section === "decisions"
                      ? [draft.kind]
                      : kinds
                    ).map((x) => (
                      <option key={x} value={x}>{kindLabel(x)}</option>
                    ))}
                  </select>
                </footer>
                <input
                  aria-label={t("Source", "依据")}
                  onInvalid={e=>e.currentTarget.closest("details")!.open=true}
                  placeholder={t(
                    "Shared evidence · required for decisions",
                    "共享依据，确认决定必填",
                  )}
                  required={draft.kind === "decision"}
                  value={draft.source}
                  onChange={(e) => edit({ ...draft, source: e.target.value })}
                />
                </details>
                <footer>
                  {!!draft.corrects && (
                    <button type="button" onClick={() => edit(empty)}>
                      {t("Cancel correction", "取消更正")} v{draft.corrects}
                    </button>
                  )}
                  <button
                    disabled={disabled || !draft.text.trim()}
                    className="primary"
                  >
                    {t("Save note", "保存内容")}
                  </button>
                </footer>
              </form>
              <details>
                <summary>
                  {t("Metadata", "基本信息")}
                </summary>
                <form
                  onSubmit={(e) => {
                    e.preventDefault();
                    const d = new FormData(e.currentTarget);
                    save({
                      title: d.get("title"),
                      summary: d.get("summary"),
                      tags: String(d.get("tags"))
                        .split(",")
                        .map((x) => x.trim())
                        .filter(Boolean),
                      status: d.get("status"),
                    });
                  }}
                >
                  <label>
                    {t("Title", "标题")}
                    <input name="title" value={meta.title} onChange={e => change({...changes, title:e.target.value})} required />
                  </label>
                  <label>
                    {t("Summary", "摘要")}
                    <textarea name="summary" value={meta.summary} onChange={e => change({...changes, summary:e.target.value})} />
                  </label>
                  <label>
                    {t("Tags", "标签")}
                    <input name="tags" value={meta.tags} onChange={e => change({...changes, tags:e.target.value})} />
                  </label>
                  <select
                    name="status"
                    aria-label="Status"
                    value={meta.status} onChange={e => change({...changes, status:e.target.value})}
                  >
                    {states.map((x) => (
                      <option value={x} key={x}>
                        {label(x)}
                      </option>
                    ))}
                  </select>
                  <button disabled={disabled}>{t("Save", "保存")}</button>
                </form>
              </details>
              </fieldset>
              <Artifacts csrf={csrf} project={scope} idea={id} />
              {sections.map((s, i) => (
                <section key={s}>
                  <h3>{names[i]}</h3>
                  {i < 2 && !notes.some(n => n.section === s) && t("Unknown", "未知")}
                  {notes
                    .filter((n) => n.section === s)
                    .map((n) => (
                      <div key={n.version}>
                        <small>
                          {kindLabel(n.kind)} · {n.attribution} · v{n.version}
                        </small>
                        <Safe text={n.text} />
                        <footer>
                          <button onClick={() => start(n)}>
                            {t("Correct", "更正")}
                          </button>
                          <button onClick={() => start(n, true)}>
                            {t("Withdraw", "撤回")}
                          </button>
                        </footer>
                      </div>
                    ))}
                </section>
              ))}
            </>
          )}
          {tab === 1 && (
            <>
              {old && (
                <section>
                  {[old, v].map((x, i) => (
                    <pre key={i}>
                      v{x.version}
                      {"\n"}
                      {summary(x)}
                    </pre>
                  ))}
                </section>
              )}
              {events.map((x) => (
                <section key={x.version}>
                  <small>
                    {x.recorded_at} · {x.attribution} · {x.actor_id}
                  </small>
                  <p>
                    v{x.version} · {x.kind} {x.note?.text}
                  </p>
                  <button
                    onClick={() =>
                      read<Full>("idea_version", { exact_revision: x.version })
                        .then(compare)
                        .catch((e) => say(problem(e)))
                    }
                  >
                    {t("Compare", "比较")}
                  </button>
                </section>
              ))}
              {events.length > 0 && events[events.length - 1].version > 1 && (
                <button
                  onClick={() =>
                    read<Entry[]>("idea_history", {
                      before_revision: events[events.length - 1].version,
                    })
                      .then((x) => timeline([...events, ...x]))
                      .catch((e) => say(problem(e)))
                  }
                >
                  {t("Older", "更早记录")}
                </button>
              )}
            </>
          )}
          {tab === 3 &&
            notes.map((n) => (
              <p key={n.version}>
                v{n.version} ·{" "}
                {n.unverified || !n.source ? t("Unknown", "未知") : n.source}
              </p>
            ))}
          {tab >= 2 && (
            <>
              <select
                aria-label={t("Reference project", "引用项目")}
                value={scope}
                disabled={disabled}
                onChange={e=>{
                      if(target && !confirm(t("Clear current target and change scope?","切换项目并清除当前关联对象？")))return;
                      select(e.target.value);point("");find("");options([]);
                    }}
              >
                <option value="">{t("Default project", "默认项目")}</option>
                {projects.map((p) => (
                  <option key={p.ID} value={p.ID}>
                    {displayProject(p)}
                  </option>
                ))}
              </select>
              {links
                .filter(
                  (l) =>
                    (tab === 3) ===
                    ["spec", "ticket", "conversation", "source"].includes(
                      l.kind,
                    ),
                )
                .map((l) => {
                  const other = l.src === id ? l.target : l.src;
                  const linked = l.kind === "project" && projects.find(p=>p.ID===other);
                  const text = linked ? displayProject(linked) : l.label || t("Reference","引用记录");
                  const kind = relationNames[l.kind] || t("Reference","引用");
                  return (
                    <section key={l.kind + l.src + l.target}>
                      <strong>{kind} · {text}</strong>
                      {enabled("projects") && l.kind==="project" && (linked ?
                        <div className="idea-jumps">
                          <a onClick={follow} href={overviewLink(linked.ID)}>{t("Open overview","打开概况")}</a>
                          <a onClick={follow} href={boardRoute(linked.ID,{})}>{t("Open board","打开看板")}</a>
                        </div> : <p>{!catalogReady ? t("Looking up project…","正在核对项目…") : t("Project unavailable. Check this link.","项目暂不可用，请核对关联。")}</p>)}
                      {enabled("projects") && l.kind==="ticket" && (scope && projects.some(p=>p.ID===scope)
                        ? <button type="button" disabled={disabled} onClick={()=>void visitTicket(other)}>
                            {checking===other ? t("Checking…","正在核对…") : t("Open task","打开任务")}
                          </button>
                        : <small>{t("Select the reference project to check this task.","请先选择引用项目核对任务。")}</small>)}
                      {["related", "part", "derived"].includes(l.kind) && (
                        <button onClick={() => { if (canLeave()) open(other); }}>
                          {t("Open", "打开")}
                        </button>
                      )}
                      {l.address && /^https?:\/\//i.test(l.address) && (
                        <a rel="noreferrer" target="_blank" href={l.address}>
                          {l.address}
                        </a>
                      )}
                      {l.src === id && (
                        <button
                          disabled={disabled}
                          onClick={() =>
                            confirm([kind,text,t("Remove only this link? The original is unchanged.","仅解除关联？不会删除原件。")].join(" · ")) && save(
                              {
                                link: {
                                  kind: l.kind,
                                  target: l.target,
                                  remove: true,
                                },
                              },
                              l.kind === "project" ? l.target : scope,
                            )
                          }
                        >
                          {t("Unlink", "解除关联")}
                        </button>
                      )}
                    </section>
                  );
                })}
              <fieldset className="idea-edit-fields" disabled={busy || !!retry}>
              <form
                onSubmit={(e) => {
                  e.preventDefault();
                  save({
                    link: {
                      kind: relation,
                      target:
                        relation === "project"
                          ? scope
                          : target || crypto.randomUUID(),
                      label: caption,
                      address,
                    },
                  }, scope, false, true);
                }}
              >
                <select
                  aria-label={t("Relation", "关系")}
                  value={relation}
                  onChange={(e) => {
                    if(target && !confirm(t("Clear the current target?", "清除当前关联对象？"))) return;
                    choose(e.target.value);
                    point("");
                  }}
                >
                  {[
                    "related",
                    "derived",
                    "part",
                    "project",
                    "outcome",
                    "spec",
                    "ticket",
                    "conversation",
                    "source",
                  ].map((x,i) => (
                    <option key={x} value={x}>{t(["Related idea","Derived idea","Part of","Project","Outcome","Spec","Task","Conversation","Source"][i],["相关想法","衍生想法","组成部分","项目","成果","规格","任务","会话","来源"][i])} · {x}</option>
                  ))}
                </select>
                {["ticket","spec","related","derived","part"].includes(relation) && <>
                    <label>{t("Find by name or number","按名称或编号查找")} · {relation} · {projects.find(p=>p.ID===scope)?.Name||t("Default project","默认项目")}
                      <input type="search" value={lookup} onChange={e=>find(e.target.value)}/>
                    </label>
                    {unavailable && <p role="alert">{t("Lookup unavailable. Check project access or enter the ID.","无法查找，请核对项目权限或手动输入编号。")}</p>}
                    {!scope && ["ticket","spec"].includes(relation) && <small>{t("Choose a reference project first","请先选择引用项目")}</small>}
                    {targets.filter(x=>x.name.toLowerCase().includes(lookup.toLowerCase())).slice(0,12).map(x=>
                      <button type="button" key={x.id} aria-pressed={x.id===target} onClick={()=>{point(x.id);name(x.name.slice(0,160))}}>{x.name}</button>)}
                  </>}
                  {!["project", "source", "outcome"].includes(relation) && (
                  <input
                    required
                    placeholder="UUID"
                    aria-label="UUID"
                    value={target}
                    onChange={(e) => point(e.target.value)}
                  />
                )}
                <input
                  placeholder={t("Description", "说明")}
                  aria-label={t("Description", "说明")}
                  value={caption}
                  required={["source", "outcome"].includes(relation)}
                  onChange={(e) => name(e.target.value)}
                />
                <input
                  type="url"
                  aria-label="URL"
                  placeholder="https://"
                  value={address}
                  onChange={(e) => url(e.target.value)}
                />
                <button
                  disabled={disabled || (relation === "project" && !scope)}
                >
                  {t("Link", "添加关联")}
                </button>
              </form>
              </fieldset>
            </>
          )}
        </>
      )}
    </dialog>
  );
}

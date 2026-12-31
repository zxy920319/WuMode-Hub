import { postJSON } from "./post-json";
import { useRef, useEffect, useState } from "react";
import { Lightbulb, Pin, PinOff, Plus } from "lucide-react";
import { HubRail } from "./hub-rail";
import { t } from "./pwa-language";
import type { Project } from "./board-client";
import "./ideas.css";
import { IdeaDetail } from "./idea-detail";

export type Idea = {
  id: string;
  title: string;
  version: number;
  status: string;
  summary: string;
  updated_at: string;
  projects: string[];
  tags: string[];
  pinned: boolean;
};
type Result = { items: Idea[]; total: number };
export const states = ["Inbox", "Active", "Parked", "Realized", "Archived"];
export const label = (s: string) =>
  t(
    s,
    ["最近捕捉", "继续思考", "暂缓", "已实现", "已归档"][states.indexOf(s)] ||
      s,
  );
export async function ideasApi<T>(
  csrf: string,
  body: object,
  signal?: AbortSignal,
): Promise<T> {
  const res = await postJSON("/app/board/ideas", csrf, body, signal);
  if (!res.ok) throw new Error(String(res.status));
  return res.json();
}
export function problem(e: unknown) {
  const code = (e as Error).message;
  return code === "409"
    ? t(
        "Changed elsewhere. Refresh before editing.",
        "内容已变化，请刷新后比较。",
      )
    : ["401", "403"].includes(code)
      ? t("Access denied. Check project permissions.", "无权访问，请核对项目权限。")
      : t("Could not confirm. Retry.", "未能确认结果，请重试。");
}
export function Ideas({
  session,
  csrf,
  offline,
  initial,
}: {
  session: string;
  csrf: string;
  offline: boolean;
  initial: string;
}) {
  const saved=history.state?.ideas;
  const prior=saved?.session===session?saved:undefined;
  const source = history.state?.fromOverview;
  const position=useRef<number|undefined>(prior?.scroll);
  const selected=new URLSearchParams(location.hash.split("?")[1]).get("id") || "";
  const [project,setProject]=useState<string>(prior?.project ?? initial),
    [destination,setDestination]=useState<string>(prior?.destination ?? (prior?.attach === false ? "" : prior?.project ?? initial)),
    [projects,setProjects]=useState<Project[]>([]);
  const keyFor=(id:string)=>"ideas:"+session+":"+id;
  const storage=keyFor(destination);
  const localDrafts=useRef(new Map<string,string>());
  function readDraft(key:string){
    if(localDrafts.current.has(key)) return localDrafts.current.get(key)!;
    try{return sessionStorage.getItem(key)||""}catch{return ""}
  }
  const [draft,setDraft]=useState(()=>readDraft(storage));
  const composer = useRef<HTMLTextAreaElement>(null);
  useEffect(() => {
    const input = composer.current;
    if (!input) return;
    const viewport = window.visualViewport;
    function fitComposer() {
      if (!input?.form || document.activeElement !== input || (viewport && viewport.scale !== 1)) return;
      const bottom = document.querySelector(".next-bottom")?.getBoundingClientRect();
      if (!bottom?.height) return;
      const visibleEnd = Math.min(bottom.top, viewport ? viewport.offsetTop + viewport.height : innerHeight);
      const visibleStart = Math.max(viewport?.offsetTop || 0, document.querySelector(".next-bar")?.getBoundingClientRect().bottom || 0);
      // Scroll just enough for Capture. Keep the text visible on short screens.
      const overflow = input.form.getBoundingClientRect().bottom - visibleEnd + 4;
      const room = input.getBoundingClientRect().top - visibleStart - 8;
      if (overflow > 0 && room > 0) window.scrollBy(0, Math.min(overflow, room));
    }
    input.addEventListener("focus", fitComposer);
    viewport?.addEventListener("resize", fitComposer);
    return () => {
      input.removeEventListener("focus", fitComposer);
      viewport?.removeEventListener("resize", fitComposer);
    };
  }, []);
  function changeTarget(id:string){
    const target=keyFor(id);
    if(target!==storage && draft && !confirm(t("Keep this draft with its original project and switch drafts?", "保留草稿原归属并切换到另一份草稿？")))return;
    if(target!==storage) {
      setDraft(readDraft(target));
      say("");
    }
    setDestination(id);
  }
  const [query, search]=useState<string>(prior?.query ?? new URLSearchParams(location.hash.split("?")[1]).get("q") ?? ""),
    [status,filter]=useState<string>(prior?.status || ""),
    [tag,setTag]=useState<string>(prior?.tag || ""),
    [offset,page]=useState<number>(prior?.offset || 0);
  const [catalogReady, ready] = useState(false);
  const destinationName = destination
    ? projects.find(p=>p.ID===destination)?.Name ?? t("original project","原项目")
    : t("Independent idea","独立想法");
  const [created,track]=useState("");
  const [data, setData] = useState<Result>(),
    [revision, reload] = useState(0),
    [busy, setBusy] = useState(false),
    [error, setError] = useState(""),
    [message, say] = useState("");
  const [pending, retry] = useState<object>(),
    [oldest, sort] = useState<boolean>(!!prior?.oldest);
  useEffect(()=>{
    // Restore the two independent choices even after leaving via the rail.
    history.replaceState({...history.state,ideas:{...history.state?.ideas,
      session,project,destination,query,status,tag,offset,oldest}}, "");
  },[session,project,destination,query,status,tag,offset,oldest]);
  function openIdea(id:string){
    const ideas={session,project,destination,query,status,tag,offset,oldest,focus:id,scroll:window.scrollY};
    history.replaceState({...history.state,ideas},"",location.href);
    const params=new URLSearchParams(location.hash.split("?")[1]);
    if(id) params.set("id",id);else params.delete("id");
    const hash="#ideas"+(params.size?"?"+params:"");
    if(id)history.pushState({ideas,ideaDetail:true,fromOverview:source},"",hash);
    else history.replaceState({...history.state,ideas},"",hash);
    window.dispatchEvent(new HashChangeEvent("hashchange"));
  }
  useEffect(()=>{
    if(data && !selected && position.current!==undefined){
      if (prior?.focus) document.getElementById("idea-"+prior.focus)?.focus({preventScroll:true});
      window.scrollTo(0,position.current);
      position.current=undefined;
    }
  },[data,selected]);
  const name = (id: string) => projects.find((p) => p.ID === id)?.Name || t("Unavailable project","暂不可用的项目");
  useEffect(() => {
    try {
      localDrafts.current.set(storage,draft);
      sessionStorage.setItem(storage, draft);
    } catch {}
  }, [draft, storage]);
  useEffect(() => {
    if (offline) return;
    const ctrl = new AbortController();
    setError("");
    setData(undefined);
    const timer = setTimeout(async () => {
      try {
        const r = await fetch("/app/board", {
          signal: ctrl.signal,
          cache: "no-store",
        });
        if (!r.ok) throw Error(String(r.status));
        const catalog = await r.json();
        if (ctrl.signal.aborted) return;
        setProjects(catalog);
        ready(true);
        const result = await ideasApi<Result>(
          csrf,
          {
            kind: "idea_search",
            task: { query, status, tag, project: project || null, oldest },
            offset,
          },
          ctrl.signal,
        );
        if (ctrl.signal.aborted)return;
        if(offset && offset>=result.total) page(Math.max(0,Math.floor((result.total-1)/25)*25));
        else setData(result);
      } catch (e) {
        if (!ctrl.signal.aborted) setError(problem(e));
      }
    }, 180);
    return () => {
      clearTimeout(timer);
      ctrl.abort();
    };
  }, [csrf, offline, revision, query, status, tag, project, offset, oldest]);
  async function save(body: object, create = false) {
    setBusy(true);
    say("");
    try {
      await ideasApi(csrf, body);
      if (create) {
        setDraft("");
        retry(undefined);
        track((body as {object_id:string}).object_id);
      }
      say(t("Saved", "已保存"));
      reload((v) => v + 1);
    } catch (e) {
      say(problem(e));
      if (create) retry(body);
      else reload((v) => v + 1);
    } finally {
      setBusy(false);
    }
  }
  const update = (i: Idea, task: object) =>
    save({
      kind: "idea_write",
      object_id: i.id,
      row_version: i.version,
      request_id: crypto.randomUUID(),
      task,
    });
  return (
    <div className="hub-shell">
      <HubRail
        page="ideas"
        csrf={offline ? undefined : csrf}
        project={project}
      />
      <main className="pocket">
        <header>
          <Lightbulb aria-hidden size={29} />
          <h1>{t("Ideas","想法")}</h1>
          {source && <button type="button" onClick={()=>history.back()}>{t("Back to overview","返回项目概况")}</button>}
          {project && <a href={"#board?project=" + project}>{name(project)}</a>}
        </header>
        <form
          onSubmit={(e) => {
            e.preventDefault();
            if (!draft.trim() || busy || offline) return;
            save(
              pending || {
                kind: "idea_write",
                object_id: crypto.randomUUID(),
                request_id: crypto.randomUUID(),
                project_id: destination || undefined,
                task: {
                  original: draft,
                  link:
                    destination
                      ? { kind: "project", target: destination }
                      : undefined,
                },
              },
              true,
            );
          }}
        >
          <div className="idea-destination" id="idea-destination">
            <label>
              {t("Save to", "保存到")}
              <select value={destination} disabled={busy || !!pending}
                onChange={e => changeTarget(e.target.value)}>
                <option value="">{t("Independent idea","独立想法")}</option>
                {destination && !projects.some(p=>p.ID===destination) &&
                  <option value={destination}>{t("Original project","原项目")}</option>}
                {projects.map(p=><option key={p.ID} value={p.ID}>{p.Name}</option>)}
              </select>
            </label>
            {!!draft.trim() && <span>{pending ? t("Unconfirmed", "待核对") : t("Draft", "草稿")}</span>}
          </div>
          <textarea
            ref={composer}
            aria-describedby="idea-destination"
            aria-label={t("New idea", "新想法")}
            placeholder={t(
              "What would you like to pick up later?",
              "有什么想法想留到下次继续？",
            )}
            value={draft}
            disabled={busy || !!pending}
            onChange={(e) => { setDraft(e.target.value); say(""); }}
            onKeyDown={(e) => {
              if (e.nativeEvent.isComposing || e.nativeEvent.keyCode === 229) return;
              if (e.key === "Enter" && (e.ctrlKey || e.metaKey)) {
                e.preventDefault();
                e.currentTarget.form?.requestSubmit();
              }
            }}
          />
          <small>{t("Ctrl or ⌘ + Enter to save. Filtering the list keeps this destination.", "Ctrl 或 ⌘ + Enter 保存。筛选列表不会改变保存位置。")}</small>
          <footer>
            {pending && (
              <button
                type="button"
                onClick={() => {
                  retry(undefined);
                  say("");
                  requestAnimationFrame(() => composer.current?.focus());
                }}
                disabled={busy}
              >
                {t("Edit draft", "编辑草稿")}
              </button>
            )}
            <button
              className="primary"
              disabled={!draft.trim() || busy || offline}
            >
              <Plus size={16} />
              {pending ? t("Retry", "重试") : destination
                ? t("Save to ", "记到 ") + destinationName
                : t("Save independent idea", "记录独立想法")}
            </button>
          </footer>
        </form>
        <div role="status">
          {offline
            ? t("Offline · draft only", "当前离线，草稿未同步")
            : busy
              ? t("Saving…", "保存中…")
              : message}
        </div>
        <nav>
          {["", "Active", "Inbox", "Parked", "Realized", "Archived"].map(
            (s) => (
              <button
                key={s}
                aria-pressed={status === s}
                onClick={() => {
                  filter(s);
                  page(0);
                }}
              >
                {s ? label(s) : t("All", "全部")}
              </button>
            ),
          )}
        </nav>
        <div className="filters">
          <input
            type="search"
            placeholder={t("Search ideas", "搜索想法")}
            aria-label={t("Search ideas", "搜索想法")}
            value={query}
            onChange={(e) => {
              search(e.target.value);
              page(0);
            }}
          />
          <select
            aria-label={t("Project", "项目")}
            value={project}
            disabled={busy || !!pending}
            onChange={(e) => {
              setProject(e.target.value);
              page(0);
            }}
          >
            <option value="">{t("All projects", "所有项目")}</option>
            {projects.map((p) => (
              <option key={p.ID} value={p.ID}>
                {p.Name}
              </option>
            ))}
          </select>
          <input
            aria-label={t("Tag", "标签")}
            placeholder={t("Tag", "标签")}
            value={tag}
            onChange={(e) => {
              setTag(e.target.value);
              page(0);
            }}
          />
          <button
            onClick={() => {
              sort(!oldest);
              page(0);
            }}
          >
            {oldest
              ? t("Oldest first", "最早更新 ↑")
              : t("Latest first", "最近更新 ↓")}
          </button>
        </div>
        <small className="idea-range">
          {t("Viewing: ","正在看 · ")}{project ? name(project) : t("All projects","所有项目")}
          {" · "}{t("Saving to: ","保存到 · ")}{destinationName}
        </small>
        {!offline &&
          (error ? (
            <p role="alert">{error} <button onClick={() => reload((v) => v + 1)}>{t("Retry","重试")}</button></p>
          ) : !data ? (
            <p role="status">{t("Loading…", "加载中…")}</p>
          ) : (
            <>
              {created && <p role="status">{data.items.some(i=>i.id===created)
                ? t("Saved idea is on this page","新想法在当前页")
                : t("Saved idea is outside this page or filter","新想法不在当前页或筛选范围内")}
                <button onClick={()=>openIdea(created)}>{t("Open saved idea","打开新想法")}</button></p>}
              {!data.total && (
                <p>
                  {project || tag || status || query
                    ? t(
                        "No matches. Try fewer filters.",
                        "没有匹配项，请放宽筛选条件。",
                      )
                    : t(
                        "Write your first idea above.",
                        "在上方写下第一条想法。",
                      )}
                </p>
              )}
              {data.items.map((i) => (
                <article key={i.id}>
                  <button
                    disabled={busy}
                    aria-label={
                      i.pinned ? t("Unpin", "取消置顶") : t("Pin", "置顶")
                    }
                    onClick={() => update(i, { pinned: !i.pinned })}
                  >
                    {i.pinned ? <PinOff size={17} /> : <Pin size={17} />}
                  </button>
                  <div>
                    <button
                      id={"idea-"+i.id} className="idea-title"
                      onClick={() => openIdea(i.id)}
                    >
                      {i.title}
                    </button>
                    {i.summary && <p>{i.summary}</p>}
                    <small>
                      {[
                        ...i.projects.map(name),
                        ...i.tags.map((x) => "#" + x),
                        new Date(i.updated_at).toLocaleString(),
                      ].join(" · ")}
                    </small>
                  </div>
                  <select
                    aria-label={t("Status", "状态") + " " + i.title}
                    disabled={busy}
                    value={i.status}
                    onChange={(e) => update(i, { status: e.target.value })}
                  >
                    {states.map((s) => (
                      <option key={s} value={s}>
                        {label(s)}
                      </option>
                    ))}
                  </select>
                </article>
              ))}
              {data.total > 25 && (
                <footer>
                  <button aria-label={t("Previous page","上一页")} disabled={!offset} onClick={() => page(offset - 25)}>
                    ←
                  </button>
                  {offset + 1}–{offset + data.items.length} / {data.total}
                  <button
                    aria-label={t("Next page","下一页")} disabled={offset + 25 >= data.total}
                    onClick={() => page(offset + 25)}
                  >
                    →
                  </button>
                </footer>
              )}
            </>
          ))}
        {selected && (
          <IdeaDetail catalogReady={catalogReady || !!error}
            key={selected}
            id={selected}
            csrf={csrf}
            projects={projects}
            project={project}
            open={openIdea}
            close={() => {
              if(history.state?.ideaDetail)history.back();else openIdea("");
            }}
          />
        )}
      </main>
    </div>
  );
}

import { readVisits } from "./recent-visits";
import { enabled } from "./ia-features";
import { boardRoute, overviewLink } from "./board-route";
import {useLive} from "./live";
import { useState, useEffect, useRef } from "react";
import { HubIcon } from "./hub-icon";
import { HubRail } from "./hub-rail";
import { WorkspacePanel } from "./workspace-panel";
import { Wishes } from "./wishes";
import { WorkspaceSetup } from "./workspace-setup";
import { t } from "./pwa-language";
import { readBoard } from "./board-client";
import "./projects.css";
import "./collection.css";
import { Archive, LayoutGrid, List, Pin, Search, Star, Ellipsis } from "lucide-react";

type Item = {
  id: string;
  name: string;
  project_key: string;
  description: string;
  category: string;
  background: string;
  dimming: number;
  default_ticket_type: string;
  archived: boolean;
  running: number;
  attention: number;
  agents: number;
  updated: string;
};
type Style = { color?: string; icon?: string; star?: boolean; pin?: boolean };
type Pref = {
  styles: Record<string, Style>;
  order: string[];
  list: boolean;
  sort: string;
};
const empty = { styles: {}, order: [], list: false, sort: "custom" };
function prefs(session: string): Pref {
  try {
    return (
      JSON.parse(localStorage.getItem("wu-projects:" + session) || "null") ||
      empty
    );
  } catch {
    return empty;
  }
}
export function recent(session: string): string[] {
  return [...new Set(readVisits(session,enabled("recent")).rows.map(v=>v.project))];
}
export function ProjectSearch({
  current,
  session,
  projects,
  disabled,
  choose,
}: {
  current?: string;
  session: string;
  projects: { ID: string; Name: string; Category?: string }[];
  disabled: boolean;
  choose: (id: string) => void;
}) {
  const [query, search] = useState("");
  const styles = prefs(session).styles,
    history = recent(session);
  const score = (id: string) =>
    styles[id]?.star
      ? -2
      : history.includes(id)
        ? history.indexOf(id)
        : Infinity;
  const [open, setOpen] = useState(false);
  const title = projects.find(p=>p.ID===current)?.Name || t("Project board", "项目看板");
  const picker = useRef<HTMLDivElement>(null);
  const trigger = useRef<HTMLButtonElement>(null);
  const input = useRef<HTMLInputElement>(null);
  function close() {
    setOpen(false);
    search("");
  }
  useEffect(()=>{
    if (!open) return;
    input.current?.focus({preventScroll:true});
    function outside(e:Event) {
      if(e.target instanceof Node && !picker.current?.contains(e.target)) close();
    }
    document.addEventListener("pointerdown",outside);
    document.addEventListener("focusin",outside);
    return ()=>{
      document.removeEventListener("pointerdown",outside);
      document.removeEventListener("focusin",outside);
    };
  },[open]);
  const matches = projects.filter(p =>
    (p.Name + " " + (p.Category || "")).toLowerCase().includes(query.trim().toLowerCase())
  ).sort((a,b)=>score(a.ID)-score(b.ID));
  const results = <>
    <input ref={input} type="search" aria-label={t("Search projects","搜索项目")}
      placeholder={t("Search projects","搜索项目")} value={query} onChange={e=>search(e.target.value)} />
    {matches.map(p=><button key={p.ID} disabled={disabled}
      aria-current={p.ID===current ? "true":undefined}
      onClick={()=>{
        close();
        trigger.current?.focus();
        choose(p.ID);
      }}>
      {styles[p.ID]?.star && <Star size={16} aria-label={t("Favorite","收藏")} fill="currentColor" />}
      <span>{p.Name}</span>
      {p.Category && <small>{p.Category}</small>}
      {p.ID===current ? <HubIcon name="Check"/> : history.includes(p.ID) ? t(" · Recent"," · 最近") : ""}
    </button>)}
    {!matches.length && <p role="status">{t("No matching projects", "没有匹配的项目")}</p>}
    <a href="#projects">{t("All projects", "全部项目")}</a>
  </>;
  return <div className="project-picker" ref={picker} onKeyDown={e=>{
    if (!open || e.nativeEvent.isComposing || e.nativeEvent.keyCode === 229) return;
    const buttons = Array.from(e.currentTarget.querySelectorAll<HTMLButtonElement>("#project-options button:enabled"));
    if(e.key==="Escape") {
      e.preventDefault();
      close();
      trigger.current?.focus();
    } else if (e.key==="Enter" && e.target===input.current && buttons.length) {
      e.preventDefault();
      buttons[0].click();
    } else if (e.key==="ArrowDown" || e.key==="ArrowUp") {
      e.preventDefault();
      const i = buttons.indexOf(e.target as HTMLButtonElement);
      const next = e.key==="ArrowDown" ? i+1 : i<0 ? buttons.length-1 : i-1;
      (buttons[next] || input.current)?.focus();
    }
  }}>
    <h1>
      <button ref={trigger} title={title} aria-expanded={open} aria-controls={open?"project-options":undefined}
        disabled={disabled} onClick={()=>open?close():setOpen(true)}>
        <span>{title}</span><HubIcon name="ChevronDown"/>
      </button>
    </h1>
    {open && <div id="project-options" role="group" aria-label={t("Switch project","切换项目")}>{results}</div>}
  </div>;
}
export function Projects({
  session,
  csrf,
  offline,
}: {
  session: string;
  csrf: string;
  offline: boolean;
}) {
  const remembered=window.history.state?.catalog;
  const prior=remembered?.session===session ? remembered : undefined;
  const [expired,expire]=useState(false);
  const [localOnly, setLocalOnly] = useState(false);
  const [rows, load] = useState<Item[]>(),
    [error, warn] = useState(false),
    [version, reload] = useState(0);
  const [pref, update] = useState(() => prefs(session)),
    [query, search] = useState<string>(prior?.query || ""),
    [category, filter] = useState<string>(prior?.category || ""),
    [archive, showArchive] = useState<boolean>(prior?.archive || false);
  useEffect(()=>{
    if(location.hash==="#projects") window.history.replaceState({...window.history.state,catalog:{session,query,category,archive}},"",location.href);
  },[session,query,category,archive]);
  const [panel, show] = useState<{
      id: string;
      source?: Item;
      create?: boolean;
    }>(),
    [template, setTemplate] = useState("");
  useLive("projects board", () => reload(v => v + 1), !!panel, !offline);
  useEffect(() => {
    const ctrl = new AbortController();
    if (offline) load(undefined);
    warn(false);
    if (!offline)
      readBoard("/workspace/catalog", ctrl.signal, () => {if(!ctrl.signal.aborted){expire(true);load(undefined)}})
        .then((data) => {
          if (!ctrl.signal.aborted) {expire(false);load(data)}
        })
        .catch(() => {
          if (!ctrl.signal.aborted) warn(true);
        });
    return () => ctrl.abort();
  }, [offline, version]);
  function save(change: Partial<Pref>) {
    const next = { ...pref, ...change };
    update(next);
    try {
      localStorage.setItem("wu-projects:" + session, JSON.stringify(next));
      setLocalOnly(false);
    } catch {
      setLocalOnly(true);
    }
  }
  function style(id: string, patch: Style) {
    save({
      styles: { ...pref.styles, [id]: { ...pref.styles[id], ...patch } },
    });
  }
  const all = offline ? [] : rows || [],
    active = all.filter((p) => !p.archived),
    history = recent(session);
  const known=new Set(all.map(p=>p.id));
  const order = [...new Set([...pref.order.filter(id=>known.has(id)), ...known])];
  const visible = all
    .filter(
      (p) =>
        p.archived === archive &&
        (!category || p.category === category) &&
        [p.name, p.description, p.project_key]
          .join(" ")
          .toLowerCase()
          .includes(query.trim().toLowerCase()),
    )
    .sort(
      (a, b) =>
        Number(!!pref.styles[b.id]?.pin) - Number(!!pref.styles[a.id]?.pin) ||
        (pref.sort === "name"
          ? a.name.localeCompare(b.name)
          : pref.sort === "updated"
            ? Date.parse(b.updated) - Date.parse(a.updated)
            : order.indexOf(a.id) - order.indexOf(b.id)),
    );
  function move(id: string, delta: number) {
    const neighbor = visible[visible.findIndex((x) => x.id === id) + delta];
    if (!neighbor) return;
    const i = order.indexOf(id),
      j = order.indexOf(neighbor.id);
    [order[i], order[j]] = [order[j], order[i]];
    save({ order: [...order] });
  }
  const open = (p: Item) => boardRoute(p.id, {});
  function strip(title: string, items: Item[]) {
    if (!items.length) return null;
    return (
      <section>
        <h2>
          {title} · {items.length}
        </h2>
        <div className="project-links">
            {items.map((p) => (
              <a key={p.id} href={open(p)}>
                {p.name}
              </a>
            ))}
        </div>
      </section>
    );
  }
  function close() {
    show(undefined);
    reload((v) => v + 1);
  }
  const title = t("Projects", "项目");
  return (
    <div className="hub-shell collection-shell">
      <HubRail links={active.map(p=>({label:p.name,href:open(p)}))} page="projects" csrf={offline?undefined:csrf}
        recentBoard={history.map(id=>active.find(p=>p.id===id)).map(p=>p&&({label:p.name,href:open(p)})).find(Boolean)} />
      <main className="library">
        <header>
          <div>
            <h1>{title}</h1>
          </div>
          {!expired&&<Wishes key={session} projects={all} csrf={csrf} offline={offline||!rows}/>}
          <button
            className="new-project"
            disabled={offline || !rows}
            onClick={() => show({ id: "", create: true })}
          >
            <HubIcon name="Plus" /> {t("New project", "新建项目")}
          </button>
        </header>
        {offline ? (
          <p role="status">{t("Reconnect to see projects", "联网后查看项目")}</p>
        ) : expired ? (
          <p role="alert">{t("Session expired. Sign in, then retry.","登录已失效，请重新登录后重试。")}
            <a href="/owner/" target="_blank" rel="noopener">{t("Sign in","登录")}</a>
            <button onClick={()=>reload(v=>v+1)}>{t("Retry","重试")}</button>
          </p>
        ) : error ? (
          <p role="alert">
            {rows ? t("Refresh failed. Showing the previous project list.","更新失败，当前显示上次加载的项目。") : t("Could not load projects.","无法读取项目列表。")}
            <button onClick={() => reload(v => v + 1)}>{t("Reload", "重新加载")}</button>
          </p>
        ) : !rows ? (
          <p role="status">{t("Loading projects…", "正在读取项目…")}</p>
        ) : null}
        {!offline && (rows || location.hash==="#projects?settings=services") &&
          <WorkspaceSetup projects={all.filter(p=>!p.archived)} session={session} csrf={csrf} empty={!!rows&&!all.length} changed={() => reload(v => v + 1)} />}
        {rows && !offline && (
          <>
            <div className="project-tools catalog-filters">
              <Search aria-hidden size={17} />
              <input
                type="search"
                aria-label={t("Search projects", "搜索项目")}
                placeholder={t(
                  "Search name, key or description",
                  "搜索名称、项目键或简介",
                )}
                value={query}
                onChange={(e) => search(e.target.value)}
              />
              <select
                aria-label={t("Category", "分类")}
                value={category}
                onChange={(e) => filter(e.target.value)}
              >
                <option value="">{t("All categories", "全部分类")}</option>
                {[...new Set(all.map((p) => p.category).filter(Boolean))].map(
                  (x) => (
                    <option key={x}>{x}</option>
                  ),
                )}
              </select>
              <select
                aria-label={t("Sort", "排序")}
                value={pref.sort}
                onChange={(e) => save({ sort: e.target.value })}
              >
                <option value="custom">
                  {t("Custom order", "自定义顺序")}
                </option>
                <option value="name">{t("Name", "名称")}</option>
                <option value="updated">{t("Last updated", "最近更新")}</option>
              </select>
              <button onClick={() => save({ list: !pref.list })}>
                {pref.list ? <LayoutGrid aria-hidden size={16}/> : <List aria-hidden size={16}/>}
                {pref.list ? t("Cards", "卡片") : t("List", "列表")}
              </button>
              <button
                aria-label={t("Show archived projects","显示已归档项目")} aria-pressed={archive}
                onClick={() => showArchive(!archive)}
              >
                <Archive aria-hidden size={16}/>
                {archive
                  ? t("Active projects", "活跃项目")
                  : t("Archived", "已归档") +
                    " · " +
                    (all.length - active.length)}
              </button>
            </div>
            {localOnly && <p role="alert">{t("These preferences are only applied until you leave this page. Check browser storage.", "偏好设置仅在当前页面生效，请检查浏览器存储。")}</p>}
            <small role="status">{archive?t("Archived projects","已归档项目"):t("Active projects","活跃项目")} · {visible.length}
              {pref.sort==="custom" && (category || query.trim()) && t(" · Moves swap matching projects only. Hidden positions stay fixed."," · 仅交换匹配的项目，隐藏项目位置不变。")}
            </small>
            {!archive && (
              <>
                {strip(
                  t("Favorites", "收藏"),
                  visible.filter((p) => pref.styles[p.id]?.star),
                )}
                {strip(
                  t("Recently visited", "最近访问"),
                  history
                    .flatMap((id) => visible.filter((p) => p.id === id))
                    .slice(0, 6),
                )}
              </>
            )}
            <h2>
              {archive
                ? t("Archived", "已归档")
                : t("All projects", "全部项目")}{" "}
              · {visible.length}
            </h2>
            {!visible.length && (
              <p>
                {!all.length
                  ? t(
                      "Create your first project to get started.",
                      "新建第一个项目，开始管理任务。",
                    )
                  : query.trim() || category ? t("No matching projects", "没有匹配的项目")
                    : archive ? t("No archived projects.", "暂无已归档项目。") : t("No active projects.", "暂无活跃项目。")}
                {(query.trim() || category) && <button type="button" onClick={()=>{search("");filter("")}}>{t("Clear filters","清除筛选")}</button>}
              </p>
            )}
            <div
              className={pref.list ? "project-grid as-list" : "project-grid"}
            >
              {visible.map((p, index) => {
                const s = pref.styles[p.id] || {};
                const cover = p.background || "";
                return (
                  <article key={p.id}>
                    <div
                      className={
                        "project-cover " +
                        (cover.startsWith("data:") ? "photo" : cover)
                      }
                      style={{
                        backgroundColor: s.color || "#66509f",
                        backgroundImage: cover.startsWith("data:image/")
                          ? "url(" + cover + ")"
                          : undefined,
                      }}
                    >
                      <span>{s.icon || p.project_key.slice(0, 2)}</span>
                      <small>
                        {s.pin && <Pin size={14} aria-label={t("Pinned","已置顶")}/>}
                        {p.project_key}
                      </small>
                      {!archive && (
                        <button
                          aria-label={t("Favorite ", "收藏 ") + p.name}
                          aria-pressed={!!s.star}
                          onClick={() => style(p.id, { star: !s.star })}
                        >
                          <Star size={19} aria-hidden fill={s.star ? "currentColor" : "none"}/>
                        </button>
                      )}
                    </div>
                    <div className="project-info">
                      <h3>
                        {archive ? p.name : <a href={open(p)} title={p.name + t(" · Board", " · 看板")}>{p.name}</a>}
                      </h3>
                      {(p.description || p.category) && <p>{p.description || p.category}</p>}
                      <div className="project-stats">
                        <span>
                          {t("In progress", "进行中")} {p.running}
                        </span>
                        <span>AI {p.agents}</span>
                        <span className={p.attention ? "needs-owner" : undefined}>
                          {t("Needs you", "需介入")} {p.attention}
                        </span>
                      </div>
                      <small className="catalog-date" title={new Date(p.updated).toLocaleString()}>
                        {t("Updated", "更新")}{" "}
                        {new Date(p.updated).toLocaleString(t("en-GB","zh-CN"), {
                          year: "numeric", month: "short", day: "numeric", hour: "2-digit", minute: "2-digit"
                        })}
                      </small>
                      <div className="project-tools">
                        {!archive&&<a className="next-board-link" href={overviewLink(p.id)}><LayoutGrid size={15} aria-hidden/>{t("Overview","概况")}</a>}
                        <ProjectActions name={p.name} compact={!archive}>
                          <button onClick={() => show({ id: p.id })}>
                            {archive
                              ? t("Manage / restore", "管理与恢复")
                              : t("Edit / archive", "编辑与归档")}
                          </button>
                          {!archive && (
                            <>
                              <button
                                onClick={() =>
                                  show({ id: "", create: true, source: p })
                                }
                              >
                                {t("Copy", "复制")}
                              </button>
                              <button
                                onClick={() => style(p.id, { pin: !s.pin })}
                              >
                                {s.pin
                                  ? t("Unpin", "取消置顶")
                                  : t("Pin", "置顶")}
                              </button>
                            </>
                          )}
                        </ProjectActions>
                      </div>
                      {!archive && (
                        <details className="project-appearance">
                          <summary>
                            {t("Appearance & order", "外观与顺序")}
                          </summary>
                          <div className="project-tools">
                            <label>
                              {t("Color", "颜色")}{" "}
                              <input
                                type="color"
                                value={s.color || "#66509f"}
                                onChange={(e) =>
                                  style(p.id, { color: e.target.value })
                                }
                              />
                            </label>
                            <input
                              aria-label={t("Icon", "图标")}
                              size={4}
                              maxLength={6}
                              placeholder="✦"
                              value={s.icon || ""}
                              onChange={(e) =>
                                style(p.id, { icon: e.target.value })
                              }
                            />
                            {pref.sort === "custom" &&
                              [-1, 1].map((d) => (
                                <button
                                  key={d}
                                  disabled={
                                    !visible[index + d] ||
                                    !!pref.styles[visible[index + d].id]
                                      ?.pin !== !!s.pin
                                  }
                                  onClick={() => move(p.id, d)}
                                >
                                  {d < 0
                                    ? t("Earlier", "前移")
                                    : t("Later", "后移")}
                                </button>
                              ))}
                          </div>
                        </details>
                      )}
                    </div>
                  </article>
                );
              })}
            </div>
            {!!active.length && (
              <section className="project-tools">
                <select
                  aria-label={t("Template project", "模板项目")}
                  value={template}
                  onChange={(e) => setTemplate(e.target.value)}
                >
                  <option value="">
                    {t("Choose a project as template", "选择项目作为模板")}
                  </option>
                  {active.map((p) => (
                    <option key={p.id} value={p.id}>
                      {p.name}
                    </option>
                  ))}
                </select>
                <button
                  disabled={!active.some((p) => p.id === template)}
                  onClick={() =>
                    show({
                      id: "",
                      create: true,
                      source: active.find((p) => p.id === template),
                    })
                  }
                >
                  {t("Create from template", "从模板创建")}
                </button>
                <small>
                  {t(
                    "Copies only basic information, appearance and settings.",
                    "仅复制基础信息、外观和设置。",
                  )}
                </small>
              </section>
            )}
          </>
        )}
        {panel && !offline && (
          <WorkspacePanel
            csrf={csrf}
            project={panel.id}
            close={close}
            seed={
              panel.create
                ? {
                    name: panel.source
                      ? panel.source.name.slice(0, 190) + t(" copy", " 副本")
                      : "",
                    description: panel.source?.description || "",
                    category: panel.source?.category,
                    background: panel.source?.background,
                    dimming: panel.source?.dimming,
                    default_ticket_type:
                      panel.source?.default_ticket_type || "general",
                  }
                : undefined
            }
            created={(id) => {
              if (panel.source) {
                const { color, icon } = pref.styles[panel.source.id] || {};
                style(id, { color, icon });
              }
              close();
              return !panel.source ? boardRoute(id, {}) : undefined;
            }}
          />
        )}
      </main>
    </div>
  );
}

function ProjectActions({ name, compact, children }: {
  name: string; compact: boolean; children: React.ReactNode;
}) {
  const panel = useRef<HTMLDetailsElement>(null);
  const [open, setOpen] = useState(false);
  useEffect(() => {
    if (!open) return;
    function dismiss(event: PointerEvent) {
      if (panel.current && !panel.current.contains(event.target as Node))
        panel.current.open = false;
    }
    document.addEventListener("pointerdown", dismiss);
    return () => document.removeEventListener("pointerdown", dismiss);
  }, [open]);
  if (!compact) return <>{children}</>;
  return (
    <details ref={panel} className="catalog-actions"
      onToggle={event => setOpen(event.currentTarget.open)}
      onBlur={event => {
        if (event.relatedTarget && !event.currentTarget.contains(event.relatedTarget))
          event.currentTarget.open = false;
      }}
      onKeyDown={event => {
        if (event.key === "Escape") {
          event.currentTarget.open = false;
          event.currentTarget.querySelector("summary")?.focus();
        }
      }}>
      <summary aria-label={t("Manage ", "管理项目 ") + name}>
        <Ellipsis size={19} aria-hidden/>
      </summary>
      <div onClick={() => { if (panel.current) panel.current.open = false; }}>
        {children}
      </div>
    </details>
  );
}

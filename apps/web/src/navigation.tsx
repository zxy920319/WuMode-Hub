import { useEffect, useRef, useState, type ReactNode } from "react";
import {
  BookOpen,
  Folder,
  Ticket,
  CornerDownLeft,
  Columns3,
  ChevronRight,
  PanelLeft,
  CalendarDays,
  Ellipsis,
  House,
  Inbox,
  Layers,
  Lightbulb,
  Search,
  ScrollText,
  Workflow,
  WandSparkles,
  ShieldCheck,
  Settings,
  X,
} from "lucide-react";
import { t } from "./pwa-language";
import { useLookup } from "./finder";
import { boardRoute, overviewLink } from "./board-route";
import { usePersonalMemory } from "./personal-access";
import { enabled } from "./ia-features";
import logo from "./assets/wumode.svg";

type Page =
  | "home"
  | "pending"
  | "projects"
  | "ideas"
  | "reviews"
  | "automation"
  | "waza"
  | "calendar"
  | "board";
export type Destination = {
  label: string;
  href: string;
  context?: string;
  ticketKey?: string;
};
type Result = Destination & { action?: () => void; group: string; icon: typeof House };
// Project changes can reload the shell. Keep search text out of URLs and browser history.
let lastQuery="";
function rememberQuery(value:string){
  lastQuery=value;
  try {sessionStorage.setItem("wu-finder:"+sessionStorage.getItem("witchup-active-session"),value)}catch{}
}
function takeQuery(){
  try{
    const key="wu-finder:"+sessionStorage.getItem("witchup-active-session");
    lastQuery=sessionStorage.getItem(key)||lastQuery;
    sessionStorage.removeItem(key);
  }catch{}
  const query=lastQuery;lastQuery="";
  return query;
}
const accessLabel = t("Access management", "访问管理");

function matches(query: string, pages: Result[], links: Destination[]) {
  const projects = t("Projects", "项目");
  const tasks = t("Tickets", "任务");
  const exact: Result[] = [], other: Result[] = [];
  const seen = new Set<string>();
  const words = query.toLowerCase().trim().split(/\s+/);
  function add(item: Result) {
    if (seen.has(item.href)) return;
    const label = [item.label, item.context, item.ticketKey].join(" ").toLowerCase();
    if (!words.every(word => label.includes(word))) return;
    seen.add(item.href);
    const keyMatch = item.ticketKey && item.ticketKey.toLowerCase() === query.toLowerCase().trim();
    (keyMatch ? exact : other).push(item);
  }
  pages.forEach(add);
  for (const link of links) {
    const fields = new URLSearchParams(link.href.split("?")[1]);
    if (fields.has("ticket")) {
      add({ ...link, group: tasks, icon: Ticket });
    } else if (fields.has("project") && link.href.startsWith("#board?")) {
      add({ ...link, label: link.label + t(" · Board", " · 看板"), group: projects, icon: Columns3 });
      add({ ...link, label: link.label + t(" · Overview", " · 概况"), group: projects, icon: Folder,
        href: overviewLink(fields.get("project")!) });
    } else {
      add({ ...link, group: projects, icon: Folder });
    }
  }
  return exact.concat(other);
}
export function Navigation({
  page,
  project,
  projectName,
  section,
  recentBoard,
  rail,
  children,
  links = [],
  review,
  knowledge,
  board,
}: {
  page: Page;
  project?: string;
  projectName?: string;
  section?:string;
  recentBoard?:Destination;
  rail?: { expanded: boolean; toggle: () => void; recent: ReactNode };
  children: ReactNode;
  links?: Destination[];
  board?: () => void;
  review?: () => void;
  knowledge?: () => void;
}) {
  const [query, search] = useState("");
  const [searching, setSearching] = useState(false);
  const lookup=useLookup(searching?query:"");
  const [queued,queue]=useState("");
  const [picked, pick] = useState<string>();
  const input = useRef<HTMLInputElement>(null);
  const finder = useRef<HTMLDialogElement>(null);
  const more = useRef<HTMLDialogElement>(null);
  const memory = usePersonalMemory();
  const memoryEnabled = enabled("memory");
  const moreButton = useRef<HTMLButtonElement>(null);
  const searchButton = useRef<HTMLButtonElement>(null);
  const params = project ? "?project=" + encodeURIComponent(project) : "";
  const destinations = [
    ["home", t("Home", "首页"), House, "#home"],
    ["pending", t("Pending", "待处理"), Inbox, "#pending"],
    ["projects", t("Projects", "项目"), Layers, "#projects"],
    ["ideas", t("Ideas", "想法"), Lightbulb, "#ideas" + params],
    ["reviews", t("Reviews", "复盘"), ScrollText, "#board?reviews=1"],
    ["waza", t("Prompt library","提示词库"), WandSparkles, "#waza"],
    ["automation", t("Automation","自动化"), Workflow, "#automation"],
    ["calendar", t("Calendar", "日历"), CalendarDays, "#calendar" + params],
    ["board", recentBoard?t("Recent board","最近看板"):t("Board", "看板"), Columns3, recentBoard?.href||"#board" + params],
  ] as const;
  const close = () => {
    finder.current?.close();
    more.current?.close();
  };
  const find = () => {
    search("");
    pick(undefined);
    setSearching(true);
  };
  useEffect(() => {
    if (searching) {
      finder.current?.showModal();
      input.current?.focus({preventScroll: true});
    }
  }, [searching]);
  useEffect(() => {
    const keys = (event: KeyboardEvent) => {
      if (
        (event.metaKey || event.ctrlKey) &&
        event.key.toLowerCase() === "k" &&
        !document.querySelector("dialog[open]")
      ) {
        event.preventDefault();
        find();
      }
    };
    // Mark only the source entry. Native Back restores its filters and scroll.
    function restore() {
      const prior=history.state?.finderReturn;
      if(!prior || prior.hash!==location.hash)return;
      const source=new URLSearchParams(location.hash.split("?")[1]).get("project");
      if(location.hash.startsWith("#board") && (page!=="board" || source && source!==project))return;
      history.replaceState({...history.state,finderReturn:undefined},"");
      const term=takeQuery();if(!term)return;search(term);pick(undefined);setSearching(true);
    }
    let timer=setTimeout(restore,0);
    const back=()=>{clearTimeout(timer);timer=setTimeout(restore,0)};
    window.addEventListener("hashchange",back);
    window.addEventListener("keydown", keys);
    window.addEventListener("hashchange", close);
    return () => {
      clearTimeout(timer);
      window.removeEventListener("hashchange",back);
      window.removeEventListener("keydown", keys);
      window.removeEventListener("hashchange", close);
    };
  }, [page,project]);
  function showMemory(trigger: HTMLElement) {
    close();
    memory?.(trigger);
  }
  const memoryButton = memoryEnabled && <button type="button" key="memory"
    className="personal-shortcut" disabled={!memory} aria-haspopup="dialog"
    onClick={e => showMemory(more.current?.open ? moreButton.current! : e.currentTarget)}>
    <BookOpen size={18} strokeWidth={1.75} aria-hidden />{t("My memories","我的记忆")}
  </button>;
  const list = new Map(destinations.map(([id, label, Icon, href]) => [id, (
    <a
      key={id}
      href={href}
      data-dest={id}
      aria-current={(section&&page==="board" ? "projects" : page) === id ? "page" : undefined}
      title={id==="board"?recentBoard?.label:undefined}
      onClick={(event) => {
        close();
        const open =
          id === "reviews" ? review : id === "board" ? board : undefined;
        if (open && !event.ctrlKey && !event.metaKey && !event.shiftKey) {
          event.preventDefault();
          open();
        }
      }}
    >
      <Icon aria-hidden size={18} strokeWidth={1.75} />
      {id==="board"&&recentBoard?<span className="recent-target">{label}<small>{recentBoard.label}</small></span>:label}
    </a>
  )] as const));
  const account = (
    <>
    <a href="#projects?settings=services" onClick={close}>
      <Settings size={18} aria-hidden />{t("Workspace settings","工作区设置")}
    </a>
    <a href="/owner/" onClick={close}>
      <ShieldCheck size={18} aria-hidden />
      {accessLabel}
    </a>
    </>
  );
  const group = t("Pages", "页面");
  const local = searching ? matches(query, [
    ...destinations.map(([id, label, icon, href]) => ({
      label, href, icon, group, context:id === "board" ? projectName : undefined,
    })),
    { label: accessLabel, href: "/owner/", icon: ShieldCheck, group },
  ], links) : [];
  const projectNames=new Map(links.filter(l=>!l.ticketKey).map(l=>[new URLSearchParams(l.href.split("?")[1]).get("project"),l.label]));
  const remote:Result[]=lookup.items.map(hit=>{
    const label=hit.title || t("Untitled","未命名");
    if(hit.kind==="note")return {href:"note:"+hit.id,label,context:hit.origin||t("My memories","我的记忆"),
      group:t("Notes","笔记"),icon:BookOpen,action:()=>{
        close();
        memory?.(searchButton.current!,false,hit.id,()=>setSearching(true));
      }};
    if(hit.kind==="idea")return {href:"#ideas?"+new URLSearchParams({id:hit.id}),label,
      context:hit.projects?.map(id=>projectNames.get(id)||id).join(" · ") || t("Idea pocket","想法箱"),
      group:t("Ideas","想法"),icon:Lightbulb};
    if(hit.kind==="project")return {href:boardRoute(hit.id,{}),label:label+t(" · Board"," · 看板"),
      context:hit.key,group:t("Projects","项目"),icon:Columns3};
    return {href:boardRoute(hit.project!,{ticket:hit.id}),label:hit.key+" · "+label,
      context:hit.name+" · "+hit.state,group:t("Tickets","任务"),icon:Ticket};
  });
  const results=lookup.exact?remote:remote.concat(local.filter(link=>
    !remote.some(item=>item.href===link.href) && (!lookup.active || link.icon!==Ticket)));
  useEffect(()=>{
    if(queued && !lookup.pending){
      queue("");
      if(searching && queued===query && (lookup.exact?lookup.items.length===1:lookup.items.length>0) && finder.current?.open)
        finder.current.querySelector<HTMLElement>("[data-enter]")?.click();
    }
  },[queued,searching,query,lookup.pending,lookup.items.length]);
  const actions: Result[] = [];
  const needle = query.trim().toLowerCase();
  const actionGroup = t("Actions","操作");
  const memoryLabel = t("Open My memories", "打开我的记忆");
  if (memoryEnabled && memory && (memoryLabel + " Memory").toLowerCase().includes(needle)) {
    actions.push({href:"personal",label:memoryLabel,icon:BookOpen,group:actionGroup,
      action:()=>showMemory(searchButton.current!)});
  }
  const library = t("Project knowledge","项目知识库");
  if (knowledge && enabled("projects") && (library + " Memory").toLowerCase().includes(needle)) {
    actions.push({href:"knowledge",label:library,icon:BookOpen,group:actionGroup,
      action:()=>{close(); knowledge();}});
  }
  const visible = results.slice(0,40-actions.length).concat(actions);
  const total = results.length + actions.length;
  const selected = Math.max(0, visible.findIndex(item => item.href === picked));
  useEffect(() => {
    if (!searching) return;
    if (selected === 0) finder.current?.querySelector("#finder-results")?.scrollTo(0,0);
    else finder.current?.querySelector("[data-enter]")?.scrollIntoView({block:"nearest"});
  }, [selected, searching, query]);
  const dismiss = (
    <button type="button" aria-label={t("Close", "关闭")} onClick={close}>
      <X size={20} />
    </button>
  );
  const inMore=["ideas","reviews","waza","automation"].includes(page);
  return (
    <>
      <nav
        id={rail ? "board-sidebar" : undefined}
        aria-label="WuMode Hub"
        className={"hub-rail next-rail" + (rail ? " rail" : "")}
      >
        <strong className="hub-brand">
          <img src={logo} alt="" />
          <span className="hub-name">WuMode <span>Hub</span></span>
        </strong>
        {destinations.flatMap(([id]) => id === "ideas" ? [list.get(id), memoryButton] : [list.get(id)])}
        {rail?.recent}
        <div className="next-foot">
          {account}
        </div>
      </nav>
      <div className="next-bar">
        {rail ? (
          <nav className="board-location" aria-label={t("Breadcrumb", "面包屑")}>
            {rail && <button className="sidebar-switch" onClick={rail.toggle}
              aria-label={rail.expanded ? t("Collapse sidebar","收起侧栏") : t("Expand sidebar","展开侧栏")}
              aria-expanded={rail.expanded} aria-controls="board-sidebar"><PanelLeft size={18} aria-hidden /></button>}
            <img src={logo} alt="" />
            {page==="reviews"?<b aria-current="page">{t("Reviews","复盘")}</b>:<a href="#projects">{t("Projects", "项目")}</a>}
            {projectName && <>
              <ChevronRight size={15} aria-hidden />
              <span title={projectName}>{projectName}</span>
              <ChevronRight size={15} aria-hidden />
              <b aria-current="page">{section||t("Board","看板")}</b>
            </>}
          </nav>
        ) : <strong>
          <img src={logo} alt="" />
          {destinations.find((d) => d[0] === page)?.[1]}
        </strong>}
        <button
          ref={searchButton} className="next-find"
          type="button"
          aria-label={t("Search or jump", "搜索或跳转")}
          onClick={find}
        >
          <Search size={18} />
          <span>{t("Search or jump", "搜索或跳转")}</span>
          <kbd>{/Mac|iPhone|iPad/.test(navigator.platform) ? "⌘ K" : "Ctrl K"}</kbd>
        </button>
        {children}
      </div>
      <nav className="next-bottom" aria-label={t("Main navigation", "主导航")}>
        {list.get("home")}
        {list.get("pending")}
        <a href="#projects" aria-current={page==="projects"||page==="board"?"page":undefined}>
          <Layers aria-hidden size={18}/>{t("Projects","项目")}
        </a>
        {list.get("calendar")}
        <button ref={moreButton} type="button" aria-haspopup="dialog" data-active={inMore} aria-current={inMore?"page":undefined}
          onClick={() => more.current?.showModal()}>
          <Ellipsis size={20} />
          {t("More", "更多")}
        </button>
      </nav>
      <dialog className="next-dialog" closedby="any" aria-label={t("More","更多")} ref={more}>
        <div>
          <strong>{t("More", "更多")}</strong>
          {dismiss}
        </div>
        {list.get("ideas")}{memoryButton}
        {list.get("reviews")}{list.get("waza")}{list.get("automation")}
        {account}
      </dialog>
      {searching && (
        <dialog
          className="next-dialog next-finder"
          closedby="any"
          aria-labelledby="finder-title"
          ref={finder}
          onClose={() => {queue("");setSearching(false)}}
        >
          <div>
            <strong id="finder-title">{t("Jump to", "快速跳转")}</strong>
            {dismiss}
          </div>
          <input
            ref={input}
            role="combobox"
            aria-expanded="true"
            aria-haspopup="listbox"
            aria-label={t("Search or jump", "搜索或跳转")}
            type="search"
            value={query}
            aria-describedby="finder-status"
            aria-controls="finder-results"
            aria-activedescendant={visible.length ? "jump-"+selected : undefined}
            onChange={(e) => {queue("");search(e.target.value); pick(undefined);}}
            placeholder={enabled("search") ? t("Ticket number, title or text","任务编号、标题或正文") :
              links.length
                ? t("Pages and loaded items", "搜索页面和已加载的内容")
                : t("Search pages", "搜索页面")
            }
            onKeyDown={(e) => {
              if (e.nativeEvent.isComposing || e.nativeEvent.keyCode === 229) return;
              if(e.key==="Escape"){e.preventDefault();close();return}
              if(e.key==="Enter" && lookup.pending && (lookup.exact || !visible.length)){e.preventDefault();queue(query);return}
              if(!visible.length)return;
              if (e.key === "ArrowDown" || e.key === "ArrowUp") {
                e.preventDefault();
                const delta = e.key === "ArrowDown" ? 1 : -1;
                pick(visible[(selected + delta + visible.length) % visible.length].href);
              } else if (e.key === "Enter") {
                e.preventDefault();
                finder.current?.querySelector<HTMLElement>("[data-enter]")?.click();
              }
            }}
          />
          <small id="finder-status" role="status">
            {lookup.status || (links.length ? t("Pages and loaded items only","仅搜索页面和已加载的内容") : t("Pages only", "仅搜索页面"))}
            {" · "}{visible.length} / {total}
            {total > 40 && t(" · Narrow your search", " · 请补充关键词缩小范围")}
          </small>
          <section role="listbox" id="finder-results" aria-label={t("Results","搜索结果")}>
            {visible.map(({label, href, action, group, icon: Icon, context}, index) => (
              <div role="presentation" key={href}>
                {visible[index-1]?.group !== group && <h3 aria-hidden>{group}</h3>}
                {action ? <button type="button" role="option" aria-selected={index === selected} id={"jump-"+index}
                  data-enter={index === selected || undefined} onClick={action}>
                  <Icon size={18} aria-hidden /><span>{label}{context && <small>{context}</small>}</span>
                </button> : <a role="option" aria-selected={index === selected} id={"jump-"+index} data-enter={index === selected || undefined}
                  href={href}
                  onClick={(e) => {
                    close();
                    if (e.ctrlKey || e.metaKey || e.shiftKey) return;
                    if(lookup.active && href!==location.hash && remote.some(r=>r.href===href)){
                      rememberQuery(query);
                      history.replaceState({...history.state,finderReturn:{hash:location.hash}},"");
                      e.preventDefault();
                      history.pushState(href.includes("ticket=")?{boardDetail:true,taskDepth:1}:href.startsWith("#ideas")?{ideaDetail:true}:{},"",href);
                      window.dispatchEvent(new PopStateEvent("popstate",{state:history.state}));
                      window.dispatchEvent(new HashChangeEvent("hashchange"));
                      return;
                    }
                    const open = href === "#board"+params ? board : href === "#board?reviews=1" ? review : undefined;
                    if (open) { e.preventDefault(); open(); }
                  }}>
                  <Icon size={18} aria-hidden />
                  <span>{label}{context && <small>{context}</small>}</span>
                  {index === selected && <CornerDownLeft size={16} aria-hidden />}
                </a>}
              </div>
            ))}
          </section>
          {!visible.length && (!lookup.status || (lookup.complete && !lookup.exact)) && <p role="status">{t("No matches here","当前范围无匹配项")}</p>}
          {lookup.active && !lookup.exact && memoryEnabled && memory && !actions.some(a=>a.href==="personal") &&
            <button type="button" className="directory-link" onClick={()=>showMemory(searchButton.current!)}><BookOpen size={18} aria-hidden/>{memoryLabel}</button>}
          {memoryEnabled && query.trim() && <a className="directory-link" onClick={close}
            href={"#ideas?"+new URLSearchParams({...project?{project}:{},q:query.trim()})}>
            <Lightbulb size={18} aria-hidden/>{t("Search in Ideas","去想法中查")}
          </a>}
          {page!=="board" && query.trim() && <a className="directory-link" onClick={close}
            href={"#board?"+new URLSearchParams({...project?{project}:{},q:query})}>
            <Columns3 size={18} aria-hidden/>
            <span style={{overflowWrap:"anywhere"}}>{t("Search board for “"+query+"”","在看板查找「"+query+"」")}</span>
          </a>}
          {(!results.length || total > 40) && <a className="directory-link" href="#projects" onClick={close}>
              <Layers size={18} aria-hidden />{t("Search project directory","到项目目录查找")}
            </a>}
        </dialog>
      )}
    </>
  );
}

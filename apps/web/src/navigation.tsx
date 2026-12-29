import { useEffect, useRef, useState, type ReactNode } from "react";
import {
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
import { overviewLink } from "./board-route";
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
type Result = Destination & { group: string; icon: typeof House };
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
}) {
  const [query, search] = useState("");
  const [searching, setSearching] = useState(false);
  const [picked, pick] = useState("");
  const input = useRef<HTMLInputElement>(null);
  const finder = useRef<HTMLDialogElement>(null);
  const more = useRef<HTMLDialogElement>(null);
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
    pick("");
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
    window.addEventListener("keydown", keys);
    window.addEventListener("hashchange", close);
    return () => {
      window.removeEventListener("keydown", keys);
      window.removeEventListener("hashchange", close);
    };
  }, []);
  const list = destinations.map(([id, label, Icon, href]) => (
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
  ));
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
  const results = searching ? matches(query, [
    ...destinations.map(([id, label, icon, href]) => ({
      label, href, icon, group, context:id === "board" ? projectName : undefined,
    })),
    { label: accessLabel, href: "/owner/", icon: ShieldCheck, group },
  ], links) : [];
  const visible = results.slice(0, 40);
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
        {list}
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
          className="next-find"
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
        {list[0]}
        {list[1]}
        <a href="#projects" aria-current={page==="projects"||page==="board"?"page":undefined}>
          <Layers aria-hidden size={18}/>{t("Projects","项目")}
        </a>
        {list[7]}
        <button type="button" aria-haspopup="dialog" data-active={inMore} aria-current={inMore?"page":undefined}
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
        {list.slice(3,7)}
        {account}
      </dialog>
      {searching && (
        <dialog
          className="next-dialog next-finder"
          closedby="any"
          aria-labelledby="finder-title"
          ref={finder}
          onClose={() => setSearching(false)}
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
            onChange={(e) => {search(e.target.value); pick("");}}
            placeholder={
              links.length
                ? t("Pages and loaded items", "搜索页面和已加载的内容")
                : t("Search pages", "搜索页面")
            }
            onKeyDown={(e) => {
              if (!visible.length || e.nativeEvent.isComposing || e.nativeEvent.keyCode === 229) return;
              if (e.key === "ArrowDown" || e.key === "ArrowUp") {
                e.preventDefault();
                const delta = e.key === "ArrowDown" ? 1 : -1;
                pick(visible[(selected + delta + visible.length) % visible.length].href);
              } else if (e.key === "Enter") {
                e.preventDefault();
                finder.current?.querySelector<HTMLAnchorElement>("[data-enter]")?.click();
              }
            }}
          />
          <small id="finder-status" role="status">
            {links.length ? t("Pages and loaded items only","仅搜索页面和已加载的内容") : t("Pages only", "仅搜索页面")}
            {" · "}{visible.length} / {results.length}
            {results.length > 40 && t(" · Narrow your search", " · 请补充关键词缩小范围")}
          </small>
          <section role="listbox" id="finder-results" aria-label={t("Results","搜索结果")}>
            {visible.map(({label, href, group, icon: Icon, context}, index) => (
              <div role="presentation" key={href}>
                {visible[index-1]?.group !== group && <h3 aria-hidden>{group}</h3>}
                <a role="option" aria-selected={index === selected} id={"jump-"+index} data-enter={index === selected || undefined}
                  href={href}
                  onClick={(e) => {
                    close();
                    if (e.ctrlKey || e.metaKey || e.shiftKey) return;
                    const open = href === "#board"+params ? board : href === "#board?reviews=1" ? review : undefined;
                    if (open) { e.preventDefault(); open(); }
                  }}>
                  <Icon size={18} aria-hidden />
                  <span>{label}{context && <small>{context}</small>}</span>
                  {index === selected && <CornerDownLeft size={16} aria-hidden />}
                </a>
              </div>
            ))}
          </section>
          {!results.length && <p role="status">{t("No matches here","当前范围无匹配项")}</p>}
          {page!=="board" && query.trim() && <a className="directory-link" onClick={close}
            href={"#board?"+new URLSearchParams({...project?{project}:{},q:query})}>
            <Columns3 size={18} aria-hidden/>
            <span style={{overflowWrap:"anywhere"}}>{t("Search board for “"+query+"”","在看板查找「"+query+"」")}</span>
          </a>}
          {(!results.length || results.length > 40) && <a className="directory-link" href="#projects" onClick={close}>
              <Layers size={18} aria-hidden />{t("Search project directory","到项目目录查找")}
            </a>}
        </dialog>
      )}
    </>
  );
}

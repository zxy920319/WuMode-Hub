import { useEffect, useRef, useState, type ReactNode } from "react";
import {
  ArrowUpRight,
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
  X,
} from "lucide-react";
import { t } from "./pwa-language";
import { comparePath, modern } from "./experience";
import logo from "./assets/wumode.svg";

export function Compare({ hash = location.hash }: { hash?: string }) {
  const name = modern
    ? t("Classic view", "旧版网站")
    : t("New view", "新版网站");
  return (
    <a
      className="view-swap"
      target="_blank"
      rel="noopener"
      href={comparePath(hash)}
      title={t(
        "Compare in another tab. Both views edit the same data.",
        "另开标签页对照，两版共用真实数据。",
      )}
    >
      {name} <ArrowUpRight size={15} aria-hidden />
    </a>
  );
}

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
export type Destination = { label: string; href: string };
export function Navigation({
  page,
  project,
  projectName,
  rail,
  children,
  links = [],
  review,
  board,
  hash,
}: {
  page: Page;
  project?: string;
  projectName?: string;
  rail?: { expanded: boolean; toggle: () => void; recent: ReactNode };
  children: ReactNode;
  links?: Destination[];
  board?: () => void;
  review?: () => void;
  hash?: string;
}) {
  const [query, search] = useState("");
  const [searching, setSearching] = useState(false);
  const finder = useRef<HTMLDialogElement>(null);
  const more = useRef<HTMLDialogElement>(null);
  const params = project ? "?project=" + encodeURIComponent(project) : "";
  const destinations = [
    ["home", t("Home", "首页"), House, "#home"],
    ["pending", t("Pending", "待处理"), Inbox, "#pending"],
    ["projects", t("Projects", "项目"), Layers, "#projects"],
    ["ideas", t("Ideas", "想法"), Lightbulb, "#ideas" + params],
    ["reviews", t("Reviews", "复盘"), ScrollText, "#board?reviews=1"],
    ["waza", t("Waza", "招式"), WandSparkles, "#waza"],
    ["automation", t("Automation","自动化"), Workflow, "#automation"],
    ["calendar", t("Calendar", "日历"), CalendarDays, "#calendar" + params],
    ["board", t("Board", "看板"), Columns3, "#board" + params],
  ] as const;
  const close = () => {
    finder.current?.close();
    more.current?.close();
  };
  const find = () => {
    search("");
    setSearching(true);
  };
  useEffect(() => {
    if (searching) finder.current?.showModal();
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
      aria-current={page === id ? "page" : undefined}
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
      {label}
    </a>
  ));
  const account = (
    <a href="/owner/">
      <ShieldCheck size={18} aria-hidden />
      {t("Access management", "访问管理")}
    </a>
  );
  const results = [
    ...destinations.map(([, label, , href]) => ({ label, href })),
    ...links.flatMap(link=>{
      if(!link.href.startsWith("#board?"))return [link];
      const fields=new URLSearchParams(link.href.split("?")[1]);
      if(!fields.has("overview") || !fields.has("project"))return [link];
      return [
        {...link,label:link.label+t(" · Overview"," · 概况")},
        {label:link.label+t(" · Board"," · 看板"),href:"#board?"+new URLSearchParams({project:fields.get("project")!})},
      ];
    }),
  ].filter((x) => x.label.toLowerCase().includes(query.toLowerCase().trim()));
  const dismiss = (
    <button type="button" aria-label={t("Close", "关闭")} onClick={close}>
      <X size={20} />
    </button>
  );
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
          <Compare hash={hash} />
        </div>
      </nav>
      <div className="next-bar">
        {rail ? (
          <nav className="board-location" aria-label={t("Breadcrumb", "面包屑")}>
            {rail && <button className="sidebar-switch" onClick={rail.toggle}
              aria-label={rail.expanded ? t("Collapse sidebar","收起侧栏") : t("Expand sidebar","展开侧栏")}
              aria-expanded={rail.expanded} aria-controls="board-sidebar"><PanelLeft size={18} aria-hidden /></button>}
            <img src={logo} alt="" />
            <a href="#projects">{t("Projects", "项目")}</a>
            {projectName && <>
              <ChevronRight size={15} aria-hidden />
              <span aria-current="page" title={projectName}>{projectName}</span>
            </>}
          </nav>
        ) : <strong>
          <img src={logo} alt="" />
          {destinations.find((d) => d[0] === page)?.[1]}
        </strong>}
        <div className="next-mobile-links">
          {list[3]}
          {list[5]}
        </div>
        <button
          className="next-find"
          type="button"
          aria-label={t("Search or jump", "搜索或跳转")}
          onClick={find}
        >
          <Search size={18} />
          <span>{t("Search or jump", "搜索或跳转")}</span>
          <kbd>Ctrl K</kbd>
        </button>
        {children}
      </div>
      <nav className="next-bottom" aria-label={t("Main navigation", "主导航")}>
        {list[0]}
        {list[1]}
        {page === "board" ? list[8] : list[2]}
        {page === "calendar" ? list[7] : list[4]}
        <button type="button" aria-haspopup="dialog" data-active={page === "automation"}
          onClick={() => more.current?.showModal()}>
          <Ellipsis size={20} />
          {t("More", "更多")}
        </button>
      </nav>
      <dialog className="next-dialog" ref={more}>
        <div>
          <strong>{t("More", "更多")}</strong>
          {dismiss}
        </div>
        {page==="board" && list[2]}
        {page==="calendar" && list[4]}
        {list.slice(6)}
        {account}
        <Compare hash={hash} />
      </dialog>
      {searching && (
        <dialog
          className="next-dialog next-finder"
          ref={finder}
          onClose={() => setSearching(false)}
        >
          <div>
            <strong>{t("Jump to", "快速跳转")}</strong>
            {dismiss}
          </div>
          <input
            autoFocus
            aria-label={t("Search or jump", "搜索或跳转")}
            type="search"
            value={query}
            onChange={(e) => search(e.target.value)}
            placeholder={
              links.length
                ? t("Pages and loaded items", "搜索页面和已加载的内容")
                : t("Search pages", "搜索页面")
            }
            onKeyDown={(e) => {
              if (e.key === "Enter" && results.length && !e.nativeEvent.isComposing && e.nativeEvent.keyCode!==229) {
                // Closing restores focus. Don't let Enter also activate the underlying control.
                e.preventDefault();
                finder.current?.querySelector("a")?.click();
              }
            }}
          />
          <small role="status">{t("Pages and loaded items only","仅搜索页面和已加载的内容")} · {Math.min(results.length,40)} / {results.length}
            {results.length>40 && t(" · Type more to narrow results"," · 请补充关键词缩小范围")}
          </small>
          {results.slice(0, 40).map(({ label, href }, index) => (
            <a
              data-enter={index === 0 || undefined}
              aria-label={label}
              href={href}
              key={href}
              onClick={(e) => {
                close();
                if (href === "#board" + params && board) {
                  e.preventDefault();
                  board();
                }
                if (href === "#board?reviews=1" && review) {
                  e.preventDefault();
                  review();
                }
              }}
            >
              {label}
            </a>
          ))}
          {!results.length && <p>{t("No matches here","当前范围无匹配项")}</p>}
          {(!results.length || results.length>40) && <a href="#projects" onClick={close}>{t("Search project directory","到项目目录查找")}</a>}
        </dialog>
      )}
    </>
  );
}

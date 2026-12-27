/// <reference types="vite/client" />
import { applyDue } from "./board-delta";
import { savedCapture } from "./capture";
import {SessionObservations} from "./activity-panel";
import {blankCard} from "./task-from";
import {classic,modern} from "./experience";
import {Compare,Navigation} from "./navigation";
import {ProjectOverview} from "./project-overview";
import {useBoardSearch,useDonePage} from "./board-loading";
import "./board-loading.css";
import { ProjectTimeline } from "./project-timeline";
import {TaskMemory,MemoryDialog} from "./memory";
import { TaskLink } from "./task-link";
import { Modal } from "./modal";
import { Artifacts } from "./artifact-panel";
import { FileLibrary, FileCover } from "./file-library";
import {Inbox} from "./inbox";
import {ProjectSearch, recent} from "./projects";
import { TicketSession } from "./ticket-sessions";
import { HandoffPreview } from "./handoff-preview";
import { AutomationRuns } from "./automation-runs";
import {releaseNeeds} from "./release-home";
import { useDelivery, DeliverySummary, DeliveryDetail } from "./delivery";
import { OutcomeHistory } from "./outcome-history";
import {useLive} from "./live";
import {useReviews} from "./reviews";
import { HubIcon } from "./hub-icon";
import "./owner-board.css";
import "./project-surface.css";
import { TaskLayout, ActivityLog } from "./task-layout";
import { Archive, Bot, BookOpen, CircleCheck, Download, Ellipsis, FileText, FolderCog, History, Info, ListTree, Settings2, Tags, TextCursorInput, Database } from "lucide-react";
import { ResultReviews } from "./result-reviews";
import { ExecutionReview } from "./execution-review";
import { TicketContributions } from "./delivery-facts";
import { PullLinks } from "./pull-links";
import { WorkspacePanel } from "./workspace-panel";
import { Devices } from "./vault";
import { VaultHistory } from "./vault-history";
import {AssistantStatus} from "./assistant-status";
import { AssistantReview } from "./assistant-review";
import { WorkEstimate } from "./work-estimate";
import mark from "./assets/wumode.svg?raw";
import { childIndex, groupSnapshot, stages, unfinishedParents } from "./board-model";
import { boardScope } from "./board-scope.js";
import { Fragment, useEffect, useLayoutEffect, useRef, useState, useMemo } from "react";

import { t, language } from "./pwa-language";
import {
  confirmReopen,
  type Card,
  type Project,
  url,
  labels,
  readBoard,
} from "./board-client";
import { GoalReference } from "./goal-reference";
import { useProperties, PropertiesPanel, CardFields, FieldFilter } from "./board-properties";
import { EditTicket } from "./ticket-editor";
import { boardRoute } from "./board-route";
type Prompt = Event & { prompt(): Promise<void> };
let promptEvent: Prompt | undefined;
if (modern||classic) {
  window.addEventListener("beforeinstallprompt", (event) => {
    event.preventDefault();
    promptEvent = event as Prompt;
  });
}

export function Install({ onPrompt }: { onPrompt?: () => void } = {}) {
  const [open, show] = useState(location.hash === "#install");
  const [done, finish] = useState(false);
  useEffect(() => {
    function complete() {
      finish(true);
    }
    window.addEventListener("appinstalled", complete);
    return () => window.removeEventListener("appinstalled", complete);
  }, []);
  if (
    done ||
    matchMedia("(display-mode: standalone)").matches ||
    (navigator as Navigator & { standalone?: boolean }).standalone
  )
    return null;
  const ios =
    /iPhone|iPad|iPod/.test(navigator.userAgent) ||
    (navigator.platform === "MacIntel" && navigator.maxTouchPoints > 1);
  return (
    <>
      <button
        type="button"
        aria-expanded={open}
        onClick={async () => {
          if (promptEvent) {
            const event = promptEvent;
            promptEvent = undefined;
            try {
              await event.prompt();
              onPrompt?.();
              return;
            } catch {
              show(true);
              return;
            }
          }
          show(!open);
        }}
      >
        {t("Install WuMode Hub", "安装 WuMode Hub")}
      </button>
      {open && (
        <p className="steps" role="status">
          {ios
            ? t(
                "In Safari, tap Share → Add to Home Screen. Turn on Open as Web App if shown, then tap Add.",
                "用 Safari 打开，点分享 → 添加到主屏幕。如果看到“作为网页 App 打开”，请开启，再点添加。",
              )
            : t(
                "Open the Chrome or Edge menu and choose Install WuMode Hub or Add to Home screen. If missing, open this page in the full browser and check whether WuMode Hub is already installed.",
                "在 Chrome 或 Edge 菜单里选择“安装 WuMode Hub”或“添加到主屏幕”。找不到时，请用系统浏览器打开，并检查是否已安装。",
              )}
        </p>
      )}
    </>
  );
}

const columns = [
  ["todo", "backlog"],
  ["in_progress", "blocked"],
  ["done", "cancelled"],
];

import { remember } from "./home";
import { draftKey, readSession, creations } from "./board-drafts";
export function OwnerBoard({
  sessionID,
  csrf,
  offline,
  logout,
}: {
  csrf: string;
  offline: boolean;
  logout: () => void;
  sessionID: string;
}) {
  const [projects, list] = useState<Project[]>([]);
  const [project, select] = useState("");
  const initial = useRef(new URLSearchParams(location.hash.split("?")[1]));
  const [reviewPanel, viewReviews]=useState(modern && initial.current.has("reviewPanel"));
  const [overview, overviewMode]=useState(modern&&initial.current.has("overview")&&!initial.current.has("ticket"));
  const [requested, choose] = useState(() => {
    const id = initial.current.get("project") || "";
    return /^[0-9a-f-]{36}$/i.test(id) ? id : "";
  });
  const savedView = useRef(window.history.state?.boardView);
  const handoff = useRef(crypto.randomUUID());
  const fromCapture=useRef(window.history.state?.fromCapture);
  const hydrated = useRef("");
  const quick = draftKey(sessionID, project, "quick");
  const last = useRef(
    readSession(draftKey(sessionID, requested, "quick"), sessionID) ??
      readSession("witchup-board-draft", sessionID),
  );
  const [state, setState] = useState(
    Object.hasOwn(labels, initial.current.get("state") || "")
      ? initial.current.get("state") || ""
      : "",
  );
  const [synced, sync] = useState(0);
  const [draft, newDraft] = useState<Card | null>(null);
  const [memory,openMemory]=useState(false);
  const [timeline, setTimeline] = useState(false);
  const [section, setSection]=useState("");
  const [panel, manage] = useState(initial.current.has("change"));
  const [outline, tree] = useState(initial.current.has("tree"));
  const [dense, compact] = useState(initial.current.has("compact"));
  const [fold, collapse] = useState<string[]>([]);
  function create(parent: string | null, id = crypto.randomUUID() as string) {
    toggle(false);
    const next=blankCard(id,parent,projects.find(p=>p.ID===project)?.DefaultType||"general");
    newDraft(next);
    show(next);
    setEditing(true);
  }
  const cache = useRef(new Map<string, Card[]>());
  const [cards, display] = useState<Card[]>([]);
  const [query, search] = useState("");
  const beforeSearch = useRef<{stage:number;scroll:number;lanes:number[]} | null>(null);
  const [laterEdit, setLaterEdit] = useState("");
  const [activityOpen, setActivityOpen] = useState(true);
  const [editing, setEditing] = useState(false);
  const [moving, chooseMove] = useState<Card | null>(null);
  const [focus, inspect] = useState("");
  const [title, edit] = useState<string>(() =>
    last.current?.project === requested ? last.current.title : "",
  );
  const [busy, lock] = useState(false);
  const [loading, wait] = useState(true);
  const [notice, notify] = useState("");
  useEffect(()=>{
    if(!notice) return;
    const timeout=setTimeout(()=>notify(""),6000);
    return ()=>clearTimeout(timeout);
  },[notice]);
  const [readError, readWarn] = useState("");
  const [error, warn] = useState("");
  const [dragActive, drag] = useState(false);
  const readingIndex = useRef(false);
  const [updates, background] = useState(0);
  const props = useProperties(project,offline?"":csrf,updates);
  const [revision, reload] = useState(0);
  useEffect(()=>{
    cache.current.clear();
  },[sessionID,csrf,revision,updates,offline]);
  const delivery = useDelivery(project, revision + updates, csrf);
  const pending = useRef<{
    ID: string;
    Project: string;
    Title: string;
    Reopen?: Record<string, number>;
    Parent?: string;
    Request?: string;
    Create?: boolean;
    Version?: number;
    Move?: boolean;
    Tags?: string[];
  } | null>(last.current?.project === requested ? last.current.pending : null);
  const [retry, uncertain] = useState(!!pending.current);
  useEffect(() => {
    if (!project || loading || hydrated.current !== project || readError)
      return;
    try {
      if (title)
        sessionStorage.setItem(
          quick,
          JSON.stringify({
            sessionID,
            parent: scope,
            project,
            title,
            pending: pending.current,
          }),
        );
      else if (readSession(quick, sessionID)?.project === project)
        sessionStorage.removeItem(quick);
    } catch {
      notify(
        t(
          "Keep this tab open. Draft storage is unavailable.",
          "无法暂存，请保留当前页面。",
        ),
      );
    }
  }, [title, busy, retry, project, loading]);
  const editor = useRef<{ canDismiss: () => boolean }>(null);
  const detail = useRef<HTMLDialogElement>(null);
  useEffect(() => {
    if (offline) return;
    const controller = new AbortController();
    const read = (path: string) =>
      readBoard(path, controller.signal, logout);
    readingIndex.current = true;
    const candidate = requested || project;
    const cacheKey = sessionID + "/" + candidate;
    const cached = cache.current.get(cacheKey);
    if (!synced || (requested && requested !== project)) {
      if (cached) display(cached);
      wait(!cached);
    }
    (async () => {
      const load = (id:string) => read("/"+id+"?index=1");
      // Settle speculative reads even if a project has just been archived.
      const [rows, first]: [Project[], {items?:Card[];error?:Error}] = await Promise.all([
        read(""), candidate ? load(candidate).then(items=>({items}),error=>({error})) : Promise.resolve({}),
      ]);
      if (controller.signal.aborted) return;
      const previous = requested || project;
      const missing = !!previous && !rows.some((p) => p.ID === previous);
      if (missing) {
        cache.current.delete(cacheKey);
        display([]);
        list(rows);
        reset();
        notify(
          t(
            "Project archived or no longer visible. Showing the next available project.",
            "项目已归档或不可见，已尝试切换到其他可用项目。",
          ),
        );
        if (input.current?.value || pending.current) {
          notify("");
          readWarn(
            t(
              "Project archived or unavailable. Copy or discard your draft before switching.",
              "项目已归档或不可见，请复制或放弃草稿后再切换。",
            ),
          );
          return;
        }
      }
      const id = missing ? rows[0]?.ID || "" : previous || rows[0]?.ID || "";
      if (missing) {
        select(id);
        if (requested && requested !== id) {
          choose(id);
          return;
        }
      }
      if (id === candidate && first.error) throw first.error;
      const items: Card[] = !id ? [] : id === candidate && first.items ? first.items : await load(id);
      if (controller.signal.aborted) return;
      if (id && hydrated.current !== id) {
        const saved =
          readSession(draftKey(sessionID, id, "quick"), sessionID) ??
          (last.current?.project === id ? last.current : null);
        hydrated.current = id;
        pending.current = saved?.pending ?? null;
        uncertain(!!pending.current);
        edit(saved?.title ?? "");
        if (
          saved?.title &&
          saved.parent !== undefined &&
          (!saved.parent || items.some((c) => c.ID === saved.parent))
        )
          setScope(saved.parent);
      }
      readWarn("");
      list(rows);
      const key = sessionID + "/" + id;
      cache.current.delete(key);
      cache.current.set(key,items);
      if (cache.current.size>5) cache.current.delete(cache.current.keys().next().value!);
      display(items);
      sync(Date.now());
      select(id);
    })()
      .catch((e) => {
        if (controller.signal.aborted) return;
        cache.current.clear();
        if (e.message==="403" || e.message==="401") display([]);
        readWarn(
            e.message === "401"
              ? t(
                  "Session expired. Copy your draft before signing in again.",
                  "登录已过期，请复制草稿后重新登录。",
                )
              : e.message === "403"
                ? t("Access denied", "无权读取项目")
                : t(
                    "Unable to load board. Try refresh.",
                    "看板加载失败，请刷新。",
                  ),
          );
      })
      .finally(() => {
        if (!controller.signal.aborted) { readingIndex.current = false; wait(false); }
      });
    return () => controller.abort();
  }, [requested, offline, revision, updates, csrf, sessionID]);
  function abandon() {
    if (
      !window.confirm(
        retry
          ? t(
              "Stop checking? The task may already exist. Check the board before creating it again.",
              "停止核对？任务可能已经保存，重新创建前请先查看看板。",
            )
          : t("Discard this title?", "放弃这个标题？"),
      )
    )
      return;
    pending.current = null;
    uncertain(false);
    setCapturing(false);
    edit("");
    warn("");
    reload((n) => n + 1);
  }
  const [recorded, setRecorded] = useState("");
  useEffect(()=>{if(!overview)setRecorded("")},[overview,project]);
  async function save() {
    if (!ready || busy || !title.trim()) return;
    const Reopen = pending.current ? undefined : confirmReopen(cards, scope);
    if (Reopen === null) return;
    const data = pending.current ?? {
      Reopen,
      ID: crypto.randomUUID(),
      Project: project,
      Title: title.trim(),
      ...(scope
        ? {
            Parent: scope,
            Move: true,
            Create: true,
            Request: crypto.randomUUID(),
            Version: 1,
            Tags: [],
          }
        : {}),
    };
    pending.current = data;
    lock(true);
    warn("");
    try {
      async function reconcile(response?: Response) {
        const saved = await savedCapture(data, logout, response);
        if (!saved) return false;
        reload(v=>v+1);
        pending.current = null;
        uncertain(false);
        edit("");
        setCapturing(false);
        notify(t("Task added", "已添加任务") + " · " + saved.Key);
        if (overview) setRecorded(saved.ID);
        return true;
      }
      if (retry && (await reconcile())) return;
      const res = await fetch(data.Create ? url + "/edit" : url, {
        method: "POST",
        cache: "no-store",
        redirect: "error",
        headers: { "Content-Type": "application/json", "X-CSRF-Token": csrf },
        body: JSON.stringify(data),
      });
      if (res.status === 401) logout();
      if (res.status === 401 || res.status === 403) {
        if (!retry) pending.current = null;
        warn(
          t(
            "Access denied. Copy your title before signing in again.",
            "授权失效或权限不足，请复制标题后重新登录。",
          ),
        );
        return;
      }
      if (res.status === 400 || res.status === 409) {
        pending.current = null;
        uncertain(false);
        warn(
          t(
            "Check the project and title, then try again.",
            "请刷新并核对父卡状态、项目和标题后重试。",
          ),
        );
        return;
      }
      if (res.status !== 204 || !(await reconcile(res))) throw Error();
    } catch (e) {
      uncertain(true);
      if (e instanceof Error && e.message === "changed")
        return warn(t("Title changed. Check the original task.", "标题已变化，请核对原任务。"));
      if (e instanceof Error && e.message === "denied") {
        warn(
          t(
            "Access denied. Keep your draft until the save is verified.",
            "无权核对，请保留标题，等待确认保存结果。",
          ),
        );
        return;
      }
      warn(
        t(
          "Save unconfirmed. Retry this same request.",
          "保存结果尚未确认，请重试原请求。",
        ),
      );
    } finally {
      lock(false);
    }
  }
  const [stage, setStage] = useState(0),
    [owner, setOwner] = useState(""),
    [tag, setTag] = useState(initial.current.get("tag") || ""),
    [priority, setPriority] = useState(initial.current.get("priority") || "");
  const [scope, setScope] = useState(() => initial.current.get("scope") || ""),
    [history, setHistory] = useState(initial.current.has("history")),
    [all, setAll] = useState(initial.current.has("all"));
  // Keep private filters on this history entry. A comparison tab may request
  // a copy from its live source, without persisting search text in the URL.
  const view={project,sessionID,query,owner,stage,field:props.field,match:props.match,tags:props.tags};
  function restoreView(value:typeof view) {
    if(value?.project!==project || value.sessionID!==sessionID) return;
    search(value.query);setOwner(value.owner);setStage(value.stage);
    props.sort(value.field);props.filter(value.match);props.filterTags(value.tags);
  }
  useEffect(()=>{
    if(!project || !synced) return;
    restoreView(savedView.current);
    savedView.current=null;
    const source=initial.current.get("compare");
    initial.current.delete("compare");
    if(!source || !window.BroadcastChannel) return;
    const channel=new BroadcastChannel("board:"+source);
    channel.onmessage=e=>{restoreView(e.data);channel.close()};
    channel.postMessage("view");
    const timer=setTimeout(()=>channel.close(),3000);
    return ()=>{clearTimeout(timer);channel.close()};
  },[project,!!synced]);
  useEffect(()=>{
    if(!project || !synced || loading || readError || !location.hash.startsWith("#board")) return;
    window.history.replaceState({...window.history.state,boardView:view},"",location.href);
    if(!window.BroadcastChannel) return;
    const channel=new BroadcastChannel("board:"+handoff.current);
    channel.onmessage=e=>{if(e.data==="view") channel.postMessage(view)};
    return ()=>channel.close();
  },[project,synced,loading,readError,query,owner,stage,props.field,props.match,props.tags,focus,scope]);
  const [sidebar, setSidebar] = useState(true);
  const menuButton = useRef<HTMLButtonElement>(null);
  const menuPanel = useRef<HTMLDivElement>(null);
  const [menu, setMenu] = useState(false),
    [expanded, expand] = useState(true);
  function toggle(open: boolean) {
    if (!open && menuPanel.current?.contains(document.activeElement))
      menuButton.current?.focus({preventScroll: true});
    setMenu(open);
  }
  const input = useRef<HTMLInputElement>(null),
    finder = useRef<HTMLInputElement>(null);
  const trigger = useRef<HTMLElement | null>(null);
  const activeProject = projects.find((p) => p.ID === project);
  const projectName = activeProject?.Name;
  const bg = activeProject?.Background || "";
  const picture = bg.startsWith("data:image/")
    ? 'url("' + bg + '")'
    : (
        {
          mist: "linear-gradient(130deg,#d9e7f2,#eeeaf6)",
          dusk: "linear-gradient(130deg,#ffdfbe,#ecbdc8)",
          forest: "linear-gradient(130deg,#d7e6d3,#aecfc8)",
        } as Record<string, string>
      )[bg];
  const shade = "rgba(0,0,0," + (activeProject?.Dimming || 0) / 100 + ")";
  useEffect(() => {
    const old = document.title;
    document.title =
      (projectName || t("Project board", "项目看板")) + " · WuMode Hub";
    function key(e: KeyboardEvent) {
      if (e.key === "Escape" && menuPanel.current && !document.querySelector("dialog[open]")) {
        toggle(false);
        menuButton.current?.focus({preventScroll:true});
      }
      if (
        e.key !== "/" ||
        e.ctrlKey ||
        e.altKey ||
        e.metaKey ||
        detail.current?.open ||
        (e.target as HTMLElement)?.closest(
          "input,textarea,select,[contenteditable]",
        )
      )
        return;
      e.preventDefault();
      finder.current?.focus();
    }
    function dismiss(event: Event) {
      if (event.target instanceof Element && !event.target.closest(".menu-anchor"))
        setMenu(false);
    }
    window.addEventListener("pointerdown", dismiss);
    window.addEventListener("focusin", dismiss);
    window.addEventListener("keydown", key);
    return () => {
      window.removeEventListener("pointerdown", dismiss);
      window.removeEventListener("focusin", dismiss);
      window.removeEventListener("keydown", key);
      document.title = old;
    };
  }, [projectName]);
  function reset() {
    props.clear();
    beforeSearch.current = null;
    setCapturing(false);
    setState("");
    tree(false);
    setOwner("");
    setTag("");
    setPriority("");
    search("");
    setAll(false);
    setScope("");
    setHistory(false);
    setStage(0);
  }
  const [capturing, setCapturing] = useState(false);
  function capture(parent = scope) {
    viewReviews(false);
    overviewMode(false);
    setCapturing(true);
    if(modern)tree(false);
    setScope(parent);
    toggle(false);
    requestAnimationFrame(() => {
      input.current?.focus();
      input.current?.scrollIntoView({ block: "nearest" });
    });
  }
  const byID = useMemo(() => new Map(cards.map((c) => [c.ID, c])), [cards]);
  const childrenByParent = useMemo(() => childIndex(cards), [cards]);
  const blockedParents = useMemo(() => {
    const parents = new Set<string>();
    for (const card of cards) {
      if (card.State !== "blocked" || card.Archived) continue;
      let id = card.Parent;
      while (id && !parents.has(id)) {
        const parent = byID.get(id);
        if (!parent || parent.Archived || ["done", "cancelled"].includes(parent.State)) break;
        parents.add(id);
        id = parent.Parent;
      }
    }
    return parents;
  }, [cards, byID]);
  function ticketLabel(id: string) {
    const card = byID.get(id);
    return card ? card.Key + " · " + card.Title : id;
  }
  const [record, setRecord] = useState<Card | null>(null);
  const indexed = byID.get(focus);
  useEffect(()=>{
    document.title=[indexed?.Key,indexed?.Title,projectName || t("Project board","项目看板"),"WuMode Hub"].filter(Boolean).join(" · ");
  },[indexed,projectName]);
  const loaded = record && record.ID === focus && record.Version === indexed?.Version ? record : null;
  // Index rows omit Criteria and may omit Tags. Never edit from that stub.
  const current = draft || loaded || (editing && record?.ID === focus ? record : null) || indexed;
  const trail:Card[]=[];
  const seen=new Set<string>();
  for(let node=byID.get(scope);node&&!seen.has(node.ID);node=byID.get(node.Parent||"")){
    seen.add(node.ID);
    trail.unshift(node);
  }
  function switchProject(id:string){
    viewReviews(false);
    overviewMode(modern);
    reset();
    display(cache.current.get(sessionID+"/"+id) ?? []);
    wait(!cache.current.has(sessionID+"/"+id));
    notify("");
    select(id);
    choose(id);
  }
  useEffect(() => {
    if (project && synced && !loading && !readError && !draft)
      remember(sessionID, project, focus);
  }, [project, synced, loading, readError, draft, sessionID, focus]);
  useEffect(() => {
    if (!project || loading || readError || !synced || !location.hash.startsWith("#board")) return;
    const handoff=fromCapture.current;
    if(handoff && handoff.project===project && handoff.session===sessionID){
      fromCapture.current=null;
      const saved=readSession("witchup-draft::"+sessionID+":home",sessionID);
      const next=blankCard(handoff.id,null,projects.find(p=>p.ID===project)?.DefaultType||"general");
      if(saved?.project===project && !saved.pending) next.Title=saved.title;
      window.history.replaceState({boardDetail:true,taskDepth:1,fromCapture:handoff},"",location.href);
      newDraft(next);show(next,true);setEditing(true);
      return;
    }
    if (initial.current.has("ticket")) {
      const ref = initial.current.get("ticket")!;
      const target = byID.get(ref) ?? cards.find((c) => c.Key === ref.toUpperCase());
      initial.current.delete("ticket");
      if (target) {
        show(target, true);
        return;
      }
      notify(t("Task unavailable", "任务不可用"));
    }
    if (scope && !byID.has(scope)) {
      setScope("");
      return;
    }
    window.history.replaceState(
      window.history.state,
      "",
      boardRoute(project, {
        release: initial.current.get("project")===project&&initial.current.has("release")?(initial.current.get("release")||"all"):undefined,
        overview: overview&&!focus,
        reviewPanel,
        reviews: window.history.state?.reviewReturn,
        change:
          panel && initial.current.get("project") === project
            ? initial.current.get("change") || undefined
            : undefined,
        scope,
        history,
        all,
        compact: dense,
        tree: outline,
        state,
        priority,
        tag,
        ticket: !draft ? focus || undefined : undefined,
      }),
    );
  }, [
    project,
    overview,
    reviewPanel,
    focus,
    loading,
    synced,
    draft,
    scope,
    state,
    all,
    dense,
    history,
    outline,
    priority,
    tag,
  ]);
  useLive("board projects", delta => {
    const next = delta && !readingIndex.current && !readError && project
      ? applyDue(cards, project, delta) : undefined;
    if (!next) return background(v => v + 1);
    cache.current.delete(sessionID + "/" + delta!.split(":")[1]);
    if (next !== cards) display(next);
  },
    !!(editing || draft || title || busy || loading || menu || moving || panel || dragActive), !offline);


  const [ideaPage, setIdeaPage] = useState({ticket:"",offset:0});
  const ideaOffset = ideaPage.ticket === focus ? ideaPage.offset : 0;
  const [failed, setFailed] = useState(false);
  useEffect(() => {
    if (draft || !focus || !project || offline) { setRecord(null); return; }
    const controller = new AbortController();
    setFailed(false);
    setRecord(old => old?.ID === focus ? old : null);
    async function readEvidence() {
      const res = await fetch(
        url + "/" + project + "/" + encodeURIComponent(focus) + (ideaOffset ? "/ideas/"+ideaOffset : ""),
        { cache: "no-store", redirect: "error", signal: controller.signal },
      );
      if (!res.ok) throw Error();
      const rows: Card[] = await res.json();
      if (rows.length !== 1 || rows[0].ID !== focus) throw Error();
      if (!controller.signal.aborted) setRecord(rows[0]);
    }
    readEvidence().catch(() => {
      if (!controller.signal.aborted) setFailed(true);
    });
    return () => controller.abort();
  }, [project, focus, offline, revision, updates, ideaOffset, indexed?.Version]);
  useEffect(() => {
    if (!title) return;
    const guard = (e: BeforeUnloadEvent) => {
      e.preventDefault();
      e.returnValue = true;
    };
    window.addEventListener("beforeunload", guard);
    return () => window.removeEventListener("beforeunload", guard);
  }, [title]);
  const children = (id: string) => childrenByParent.get(id) ?? [];
  const directChildren = current ? children(current.ID) : [];
  const completedChildren = directChildren.filter(child => child.State === "done").length;

  // Preserve the source entry, including filters that aren't encoded in the URL.
  // Pushing a separate board entry lets Back and Up share the same restore path.
  function openSubboard(parent: Card) {
    const kids = children(parent.ID);
    const nav = window.history;
    const source = {
      ...view, ticket: parent.ID, scope, tag, priority, state, history, all,
      outline, dense, stage, activityOpen, scroll: window.scrollY,
      modalScroll: detail.current?.querySelector(".modal-content")?.scrollTop ?? 0,
      mainScroll: detail.current?.querySelector(".task-main")?.scrollTop ?? 0,
      activityScroll: detail.current?.querySelector(".task-activity")?.scrollTop ?? 0,
    };
    nav.replaceState({ ...nav.state, source }, "", location.href);
    const includeHistory = parent.Archived || parent.State === "cancelled" ||
      kids.some(child => child.Archived || child.State === "cancelled");
    nav.pushState({ subboard: parent.ID }, "", boardRoute(project, {
      scope: parent.ID, history: includeHistory,
    }));
    reset();
    setHistory(includeHistory);
    viewReviews(false);
    overviewMode(false);
    setScope(parent.ID);
    const first = columns.findIndex(group => kids.some(c => group.includes(c.State)));
    setStage(Math.max(first, 0));
    inspect("");
    trigger.current = null;
    detail.current?.close();
    requestAnimationFrame(() => {
      document.querySelector<HTMLButtonElement>(".work .scope-up")?.focus({ preventScroll: true });
      jump("work");
    });
  }

  function upOneLevel() {
    if (window.history.state?.subboard === scope) window.history.back();
    else setScope(byID.get(scope)?.Parent || "");
  }

  // Popstate may fire before React has committed the restored task panes.
  const restorePanes = useRef<(() => void) | null>(null);
  useLayoutEffect(() => {
    if (!focus || !detail.current?.open) return;
    const restore = restorePanes.current;
    restorePanes.current = null;
    restore?.();
  }, [focus]);

  const chain: Card[] = [];
  for (let c = current; c?.Parent && byID.has(c.Parent); ) {
    c = byID.get(c.Parent);
    if (!c || chain.includes(c)) break;
    chain.unshift(c);
  }
  useEffect(() => {
    const origin=location.href;
    const entry=window.history.state;
    function navigate(event:PopStateEvent) {
      if (!location.hash.startsWith("#board")) {
        if (detail.current?.open && editing && !editor.current?.canDismiss()) {
          event.stopImmediatePropagation();
          window.history.pushState(entry,"",origin);
        }
        return;
      }
      const params = new URLSearchParams(location.hash.split("?")[1]);
      const id = params.get("ticket");
      if(params.get("project") && params.get("project")!==project) {
        if(editing && !editor.current?.canDismiss()) {
          window.history.pushState(entry,"",origin);
          return;
        }
        location.reload();
        return;
      }
      const source = window.history.state?.source;
      const subboard = window.history.state?.subboard;
      if (!id && !detail.current?.open && source?.project === project && source.ticket === scope) {
        setScope(source.scope);
        restoreView(source);
        setOwner(source.owner);
        setTag(source.tag);
        setPriority(source.priority);
        setState(source.state);
        setHistory(source.history);
        setAll(source.all);
        tree(source.outline);
        compact(source.dense);
        setStage(source.stage);
        requestAnimationFrame(() => {
          document.querySelector<HTMLButtonElement>('.card[data-card="'+CSS.escape(source.ticket)+'"]')?.focus({preventScroll:true});
          window.scrollTo(0,source.scroll);
        });
      } else if (!id && !detail.current?.open && subboard && params.get("scope") === subboard) {
        reset();
        setScope(subboard);
        setHistory(params.has("history"));
        setStage(Math.max(0, columns.findIndex(group => children(subboard).some(c => group.includes(c.State)))));
      } else if (!id && detail.current?.open) {
        if (!dismissDetail()) {
          window.history.pushState(
            entry, "", origin,
          );
          return;
        }
        // Browser Forward from a restored parent to its subboard.
        if (subboard && subboard === focus && params.get("scope") === subboard) {
          reset();
          setScope(subboard);
          setHistory(params.has("history"));
          const first = columns.findIndex(group => children(subboard).some(c => group.includes(c.State)));
          setStage(Math.max(first, 0));
        }
      } else if (id && (!detail.current?.open || id!==focus)) {
        if(editing && !editor.current?.canDismiss()){
          window.history.pushState(entry,"",origin);
          return;
        }
        const card = cards.find((c) => c.ID === id || c.Key === id.toUpperCase());
        if (!card) {
          notify(t("Task unavailable. Return to the board.","任务不可用，请返回看板。"));
          if(detail.current?.open)detail.current.close();
          return;
        }
        show(card, true);
        const panes=window.history.state?.panes;
        if(panes)restorePanes.current=()=>{
          detail.current?.querySelectorAll(".modal-content,.task-main,.task-activity,.reader-body").forEach((el,i)=>el.scrollTop=panes[i]||0);
        };
        if (source?.project === project && source.ticket === card.ID) {
          setScope(source.scope);
          restoreView(source);
          setOwner(source.owner);
          setTag(source.tag);
          setPriority(source.priority);
          setState(source.state);
          setHistory(source.history);
          setAll(source.all);
          tree(source.outline);
          compact(source.dense);
          setStage(source.stage);
          setActivityOpen(source.activityOpen);
          restorePanes.current = () => {
            if (!detail.current?.open) return;
            window.scrollTo(0, source.scroll);
            trigger.current = document.querySelector<HTMLButtonElement>(
              '[data-card="' + CSS.escape(card.ID) + '"]',
            );
            detail.current.querySelector(".modal-content")?.scrollTo(0, source.modalScroll);
            detail.current.querySelector(".task-main")?.scrollTo(0, source.mainScroll);
            detail.current.querySelector(".task-activity")?.scrollTo(0, source.activityScroll);
            detail.current.querySelector<HTMLButtonElement>(".subboard-link")?.focus({ preventScroll: true });
          };
        }
      }
    }
    window.addEventListener("popstate", navigate);
    return () => window.removeEventListener("popstate", navigate);
  });
  function dismissDetail() {
    if (editing && !editor.current?.canDismiss()) return false;
    detail.current?.close();
    return true;
  }
  function show(c: Card, restoring = false) {
    const nav=window.history;
    if(detail.current?.open && !restoring && focus && focus!==c.ID){
      if(editing && !editor.current?.canDismiss())return;
      const panes=Array.from(detail.current.querySelectorAll(".modal-content,.task-main,.task-activity,.reader-body"),el=>el.scrollTop);
      const depth=nav.state?.taskDepth || 1;
      if(!nav.state?.boardDetail){
        nav.replaceState({boardView:view},"",boardRoute(project,{scope,history,all,compact:dense,tree:outline,state,priority,tag}));
        nav.pushState({boardDetail:true,taskDepth:1},"",boardRoute(project,{scope,ticket:focus}));
      }
      nav.replaceState({...nav.state,panes},"",location.href);
      nav.pushState({boardDetail:true,taskDepth:depth+1,boardView:view},"",boardRoute(project,{scope,ticket:c.ID}));
    }
    setEditing(false);
    if (!detail.current?.open) {
      if (!restoring)
        window.history.pushState({ boardDetail: true, taskDepth:1, boardView:view }, "", location.href);
      trigger.current = document.activeElement?.closest(".pop")
        ? document.querySelector<HTMLButtonElement>(".board-page button[aria-expanded].icon-button")
        : document.activeElement as HTMLElement;
      detail.current?.showModal();
    }
    setActivityOpen(true);
    inspect(c.ID);
    detail.current?.querySelectorAll(".modal-content, .task-main, .task-activity").forEach(el => el.scrollTo(0, 0));
  }
  const name = (c: Card) =>
    c.Assignee === "Owner"
      ? t("Owner", "本人")
      : c.Assignee === undefined
        ? t("Unavailable", "不可用")
        : c.Assignee === "Agent"
          ? t("Unknown agent", "未知 Agent")
          : c.Assignee
            ? (c.Historical ? t("Previous · ", "曾由 ") : "") + c.Assignee
            : t("Unassigned", "未分配");
  const needs = t("Project attention", "本项目待处理"),
    board = t("Board", "看板");
  const unfinished = unfinishedParents(
    cards,
    (c) => c.State,
    (c) => c.Parent,
  );
  function reason(c: Card) {
    return [otherReason(c), delivery.reason(c)].filter(Boolean).join(" · ");
  }
  function otherReason(c: Card) {
    if (c.Archived || ["done", "cancelled"].includes(c.State)) return "";
    if (c.State === "blocked") return labels.blocked;
    if (c.Attention === "connection" && !c.Historical)
      return t("Connection issue", "连接异常");
    if (c.Attention === "decision" && !c.Historical)
      return t("Decision needed", "等待决定");
    if (
      c.Attention === "awaiting_human" &&
      !c.Historical &&
      !unfinished.has(c.ID)
    )
      return t("Ready for review", "等待人工验收");
    return "";
  }
  const reminders=releaseNeeds(delivery.book?.Inventory);
  const queue = cards.filter(delivery.book?.ProjectStage?otherReason:reason);
  const [fullQueue, showQueue] = useState(false);
  useEffect(() => showQueue(false), [project]);
  const exact = cards.find((c) => c.Key === query.trim().toUpperCase());
  const results = useBoardSearch(project,exact ? "" : query,synced,logout,offline);
  const searched=!!exact || !!results.ids;
  const scoped = boardScope(
    cards.map((c) => ({
      ...c,
      id: c.ID,
      parent_ticket_id: c.Parent,
      state: c.State,
      archived: c.Archived,
    })),
    [],
    {
      parentId: scope || null,
      history,
      view:
        outline || state || all || searched || owner || priority || tag || props.tags.length || props.match
          ? "aggregate"
          : "level",
    },
  );
  // Exact ticket keys are already indexed, including unloaded history.
  const visible = exact ? [exact] : scoped.filter(
    (c) =>
      (!state || c.State === state) &&
      (!owner || name(c) === owner) &&
      props.accepts(c) && (!tag || c.Tags?.includes(tag)) &&
      (!priority || priority === c.Priority) &&
      (!query.trim() || (results.ids ? results.ids.has(c.ID) : results.pending || results.failed)),
  );
  if(props.field) visible.sort(props.compare);
  const filterCount = [
    ...props.tags, props.match,
    query.trim(),
    owner,
    priority,
    tag,
    state,
    history,
    all,
  ].filter(Boolean).length;
  function clearFilters() {
    props.clear();
    search("");
    setOwner("");
    setTag("");
    setPriority("");
    setState("");
    setHistory(false);
    setAll(false);
  }
  const dragging = useRef("");
  const pressedCard = useRef("");
  const suppressClick = useRef(0);
  const [drop, setDrop] = useState("");
  const [moveFilter, filterMove]=useState("");
  const [activeMove, movingID]=useState("");
  const [pendingMove, retryMove]=useState<{project:string;source:Card;lane:number;at:string;body:string}>();
  const movedFocus=useRef("");
  useEffect(()=>{
    if(loading || !movedFocus.current) return;
    const card = document.querySelector<HTMLElement>('[data-card="'+CSS.escape(movedFocus.current)+'"]');
    if (card?.getClientRects().length) card.focus();
    else {
      document.querySelector<HTMLElement>(".column[data-active] h3")?.focus();
      notify(old=>old+" · "+t("Task outside this view","任务不在当前视图中"));
    }
    movedFocus.current="";
  },[loading,cards]);
  const [moveError, explain] = useState("");
  const [moveRejected, rejectMove] = useState(false);

  const [destination, setDestination] = useState(0);
  const [anchor, setAnchor] = useState("");
  const settings = useRef<HTMLDialogElement>(null);
  const assistantPanel=useRef<HTMLDialogElement>(null);
  const [assistantOpen,setAssistantOpen]=useState(false);
  const [pairing,setPairing]=useState("");
  useEffect(()=>{
    const request=initial.current.get("assistant");
    const devices=initial.current.get("devices")==="1";
    if((!request && !devices) || !projectName || project!==initial.current.get("project") || !csrf || offline)return;
    initial.current.delete("assistant");
    initial.current.delete("devices");
    setPairing(request || "");
    setAssistantOpen(true);
    assistantPanel.current?.showModal();
  },[project,projectName,csrf,offline]);
  const [settingsOpen, showSettings] = useState(false);
  const dialog = useRef<HTMLDialogElement>(null);
  const movable = !busy && !loading && !offline && !readError;
  const laneOf = (card: Card) =>
    columns.findIndex((states) => states.includes(card.State));
  function finishDrag() {
    pressedCard.current = "";
    dragging.current = ""; drag(false);
    setDrop("");
  }
  function destinationAt(el: Element | null, y: number) {
    const column = el?.closest<HTMLElement>("[data-lane]");
    if (!column) return;
    const i = Number(column.dataset.lane);
    const target = el?.closest(".card-actions")?.querySelector<HTMLElement>("[data-card]") ?? el?.closest<HTMLElement>("[data-card]");
    const rect = target?.getBoundingClientRect();
    const after = rect && y > rect.top + rect.height / 2;
    const id = target?.dataset.card;
    return { i, at: id ? (after ? "after:" : "before:") + id : "" };
  }
  function point(el: Element | null, y: number, release: boolean) {
    const source = byID.get(dragging.current);
    const d = destinationAt(el, y);
    if (release) finishDrag();
    if (!source || !d || d.at.endsWith(source.ID)) {
      setDrop("");
      return;
    }
    if (!release) {
      setDrop(d.at || String(d.i));
      return;
    }
    requestMove(source, d.i, d.at);
  }
  function openMove(c: Card, i: number, at: string, reason = "") {
    rejectMove(false);
    filterMove("");
    chooseMove(c);
    setDestination(i);
    setAnchor(at);
    explain(reason);
    if (!dialog.current?.open) dialog.current?.showModal();
  }
  function requestMove(c: Card, i: number, at: string) {
    void reorder(c, i, at);
  }
  async function reorder(source: Card, i: number, at: string, original?:string) {
    if (pendingMove?.project===project && !original) {
      if(pendingMove.source.ID===source.ID && pendingMove.lane===i && pendingMove.at===at)
        return void reorder(pendingMove.source,i,at,pendingMove.body);
      if(!confirm(t("Start a different move? Check the previous result first.", "上次移动结果未确认。已核对看板，确定另行移动？"))) return;
      retryMove(undefined);
    }
    if (!movable || i < 0 || !stages[i] || (moving && moveRejected)) return;
    const from = laneOf(source);
    if (from < 0) return;
    const [where, id] = at.split(":");
    const snapshot = i === 2 && from !== i ? groupSnapshot(cards, source.ID) : null;
    const placement = {
      Lane: stages[i],
      SourceLane: stages[from],
      Expected: cards.filter((c) => laneOf(c) === i).map((c) => c.ID),
      Anchor: id,
      After: where === "after",
      Descendants: snapshot?.versions,
    };
    let body="";
    movingID(source.ID);
    lock(true);
    explain("");
    notify("");
    try {
      const submit = (ConfirmedWarnings?: string[]) => {
      body=original && !ConfirmedWarnings ? original : JSON.stringify({ID:source.ID, Project:project, Request:crypto.randomUUID(), Version:source.Version, Placement:{...placement,ConfirmedWarnings}});
      return fetch(url + "/edit", {
        method: "POST",
        cache: "no-store",
        redirect: "error",
        headers: { "Content-Type": "application/json", "X-CSRF-Token": csrf },
        body,
      });
      };
      let response = await submit();
      if(response.status < 500) retryMove(undefined);
      if (response.status === 422 && response.headers.get("content-type")?.includes("application/json")) {
        const { Warnings, delivery } = await response.json();
        if (!Array.isArray(Warnings) || !Warnings.length) {
          openMove(source, i, at, delivery || t("Move failed", "移动未保存"));
          return;
        }
        const reasons: Record<string, string> = {
          archived: t("The archive flag will remain.", "任务仍会保留归档标记。"),
          parent: t("An ancestor is closed or archived.", "上级任务已关闭或归档。"),
          assigned: t("Moving will not stop the assigned agent.", "已有 Agent 认领，移动不会停止外部进程。"),
          active_descendants: t(
            "Subtasks are still in progress. Moving this parent to To do leaves them running.",
            "仍有子任务进行中。将父卡退回待办不会停止子任务或改变其状态。",
          ),
          group: t("Subtasks keep their states.", "只移动父卡，子任务状态不变。"),
          cancelled: t("Reactivate a cancelled task.", "将恢复已取消的任务。"),
          reopen: t("Reopen a completed task.", "将重新打开已完成的任务。"),
          lifecycle: t("Existing execution and review records are preserved.", "将保留已有的执行和验收记录。"),
          gate: t("Closing does not verify delivery or merge.", "手动完成不会确认交付或合并。"),
          checks: t("Closing does not mark checks as passed.", "手动完成不会将验收项标为通过。"),
          dependencies: t("Prerequisites lack valid results.", "依赖尚未完成或缺少有效成果。"),
          subtasks: t("Also close " + snapshot?.pending + " open subtasks.", "将同时关闭 " + snapshot?.pending + " 个未完成的子任务（含多级子任务）。"),
        };
        const lines = Warnings.map((warning: string) => {
          const [id, code, dependency, seq] = warning.split(":");
          if (code === "reopen_ancestor") {
            const card = byID.get(id);
            const label = card ? card.Title + " · " + (card.Key || id) : id;
            return "• " + label + " v" + dependency + " · " + t(
              "Returns to In progress. Previous acceptance becomes historical.",
              "将恢复为进行中。原验收将失效，历史记录保留。",
            );
          }
          const reason = code === "defect"
            ? t("Unresolved dependency defect", "依赖存在未复核缺陷") + " · " + (ticketLabel(dependency)) + " #" + seq
            : reasons[code] || code;
          return "• " + (ticketLabel(id)) + " · " + reason;
        });
        if (!confirm([source.Key+" · "+source.Title,t("Move to ", "确认移动到") + labels[stages[i]] + "?", ...lines].join("\n"))) return;
        response = await submit(Warnings);
      }
      if(response.status>=500) throw Error();
      if (response.status === 401) return logout();
      if (response.status === 422) {
        const message = t("Move conditions changed. Try again.", "移动条件已变化，请重新移动。");
        explain(message);
        notify(message);
        return;
      }
      if (response.status !== 204) {
        const text =
          response.status === 409
            ? t(
                "Board changed. Refreshing before a new move.",
                "看板已变化，正在刷新，请核对后重新移动。",
              )
            : response.status === 403 || response.status === 401
              ? t(
                  "Access denied. Check your session.",
                  "权限不足或登录失效，移动未保存。",
                )
              : t(
                  "Move not confirmed. Refreshing to verify.",
                  "移动结果未确认，正在重新读取看板。",
                );
        rejectMove(true);
        explain(text);
        notify(text);
        return;
      }
      dialog.current?.close();
      chooseMove(null);
      if (detail.current?.open) detail.current.close();
      movedFocus.current=source.ID;
      setCapturing(false);
      setStage(i);
      notify(
        from === i
          ? t("Order updated", "排序已更新")
          : t("Moved to ", "已移动到") +
              labels[stages[i]] +
              (filterCount
                ? t(" · Filters remain active", " · 当前筛选仍生效")
                : ""),
      );
    } catch {
      retryMove({project,source,lane:i,at,body});
      const text = t(
        "Connection lost. Verify the refreshed order before retrying.",
        "连接中断，保存结果未知，请核对刷新后的看板。",
      );
      explain(text);
      notify(text);
    } finally {
      movingID("");
      lock(false);
      reload((v) => v + 1);
    }
  }
  const hierarchy: Card[] = [];
  if (outline) {
    const groups = new Map<string, Card[]>(),
      seen = new Set<string>();
    for (const c of cards) {
      const key = c.Parent || "";
      const list = groups.get(key) || [];
      list.push(c);
      groups.set(key, list);
    }
    const selected = new Set(visible.map((c) => c.ID));
    const stack = [...(groups.get(scope) || [])].reverse();
    while (stack.length) {
      const c = stack.pop()!;
      if (seen.has(c.ID)) continue;
      seen.add(c.ID);
      if (selected.has(c.ID)) hierarchy.push(c);
      if (!fold.includes(c.ID) || !selected.has(c.ID))
        stack.push(...[...(groups.get(c.ID) || [])].reverse());
    }
  }
  const lanes = columns.map((group) =>
    visible.filter((c) => group.includes(c.State)),
  );
  const donePage = useDonePage(project,scope,lanes[2],searched || !!props.field, synced,logout,offline);
  useLayoutEffect(()=>{
    const saved = beforeSearch.current;
    if (query.trim() || !saved) return;
    beforeSearch.current = null;
    setStage(saved.stage);
    const frame = requestAnimationFrame(()=>{
      document.querySelectorAll(".project-board .column .cards").forEach((el,i)=>el.scrollTop=saved.lanes[i] || 0);
      window.scrollTo(0,saved.scroll);
    });
    return ()=>cancelAnimationFrame(frame);
  },[query]);
  function filter(
    label: string,
    values: string[],
    value: string,
    change: (v: string) => void,
  ) {
    return (
      <select
        aria-label={label}
        value={value}
        onChange={(e) => change(e.target.value)}
      >
        <option value="">{label}</option>
        {[...new Set(values.filter(Boolean))].sort().map((v) => (
          <option key={v} value={v}>
            {change === setPriority ? priorityLabel(v) : v}
          </option>
        ))}
      </select>
    );
  }
  useEffect(() => {
    if (!query.trim() && !owner && !priority && !tag && !state) return;
    const first = lanes.findIndex((lane) => lane.length > 0);
    if (first >= 0 && stage<3 && !lanes[stage].length) setStage(first);
  }, [query, results.ids, owner, priority, tag, scope, all, history, state]);
  const ready = !offline && !loading && !!project && !readError;
  const reviews=useReviews(project,projects,cards,scope,csrf,ready,panel,show);
  const reviewLink=<a aria-current={reviews.global?"page":undefined} href="#board?reviews=1" onClick={e=>{e.preventDefault();reviews.browse()}}><HubIcon name="AlignLeft"/>{reviews.title}</a>;
  const compareHash=boardRoute(project,{scope,history,all,compact:dense,tree:outline,state,priority,tag,ticket:!draft?focus:undefined,compare:handoff.current});
  const sectionPanel=(area:string)=>{setSection(area);manage(true)};
  const openAssistant=()=>{setAssistantOpen(true);assistantPanel.current?.showModal()};
  const count = ready ? queue.length+Number(!!reminders.length) : "—";
  const logo = (prefix: string) => (
    <span
      aria-hidden="true"
      dangerouslySetInnerHTML={{
        __html: mark
          .replaceAll('id="', 'id="' + prefix)
          .replaceAll("url(#", "url(#" + prefix)
          .replace('aria-labelledby="logo-title"', ""),
      }}
    />
  );
  const calendar = (
      <a
        className="calendar-link"
        aria-label={t("Calendar", "日历")}
        href={project ? "#calendar?project=" + project : "#calendar"}
        onClick={(e) => {
          if (
            title &&
            !window.confirm(
              t(
                "Leave the board with an unsaved draft?",
                "标题尚未提交，离开看板？",
              ),
            )
          )
            e.preventDefault();
        }}
      >
        <HubIcon name="CalendarDays" />{t("Calendar", "日历")}
      </a>
    ),
    account = <a href="/owner/">{t("Access management", "访问管理")}</a>;
  function jump(id: string) {
    document.getElementById(id)?.scrollIntoView({ block: "start" });
  }
  function priorityLabel(value: string) {
    return (
      (
        {
          high: t("High", "高"),
          medium: t("Medium", "中"),
          low: t("Low", "低"),
          urgent: t("Urgent", "紧急"),
        } as Record<string, string>
      )[value.toLowerCase()] ?? value
    );
  }
  function dueLabel(c: Card) {
    if (!c.Due) return "";
    const now = new Date();
    const day = new Date(now.getTime() - now.getTimezoneOffset() * 60000)
      .toISOString()
      .slice(0, 10);
    const active = !["done", "cancelled"].includes(c.State);
    return (
      (active && c.Due < day
        ? t("Overdue", "已逾期")
        : active && c.Due === day
          ? t("Due today", "今天到期")
          : t("Due", "截止")) +
      " · " +
      c.Due
    );
  }
  function meta(c: Card, list = true) {
    const kids = children(c.ID);
    return (
      <span className="card-meta">
        <span className="assignee">
          <span className={"avatar " + (!c.Assignee ? "unassigned" : "")}>
            {(c.Assignee || t("U", "未"))[0].toUpperCase()}
          </span>
          {name(c)}
        </span>
        {(!modern || list || editing) && <span
          className={
            "badge card-state " + (!stages.some(state=>state===c.State) ? "exception " : "") +
            (c.State === "blocked"
              ? "blocked"
              : c.State === "done"
                ? "complete"
                : "")
          }
        >
          {modern && list && c.State==="done" && <CircleCheck size={16} aria-hidden />}
          <span className={modern && list && stages.some(state=>state===c.State) ? "board-sr" : undefined}>{labels[c.State] || c.State}</span>
        </span>}
        {blockedParents.has(c.ID) && (
          <span className="badge blocked">{t("Blocked subtask", "子任务受阻")}</span>
        )}
        {(!modern || list || editing || delivery.changes.has(c.ID)) && delivery.badge(c) && <span className="badge">{delivery.badge(c)}</span>}
        {c.Tags?.map((tag) => (
          <span key={tag} className="badge" title={props.data.Labels.find(x=>x.Name===tag)?.Description}
            style={{borderLeft:"5px solid "+(props.data.Labels.find(x=>x.Name===tag)?.Color||"#64748b")}}>
            {tag}
          </span>
        ))}
        {props.data.Fields.map(f=>{
          const v=props.data.Values[c.ID]?.[f.Name];
          return v&&<span key={f.Name}>{f.Name} · {v.replaceAll("\n",", ")}</span>
        })}
        {c.Priority && <span>{priorityLabel(c.Priority)}</span>}
        {c.Archived && <span>{t("Archived", "已归档")}</span>}
        {list && !modern && !!kids.length && (
          <span>
            {t("Ended", "已结束")}{" "}
            {kids.filter((k) => ["done", "cancelled"].includes(k.State)).length}
            /{kids.length}
            {" · "}
            {t("Completed", "成功完成")}{" "}
            {kids.filter((k) => k.State === "done").length}
            {" · "}
            {t("Cancelled", "取消")}{" "}
            {
              kids.filter((k) => k.State === "cancelled" && !k.ClosedAsIs)
                .length
            }
            {" · "}
            {t("Closed as-is", "按现状关闭")}{" "}
            {kids.filter((k) => k.ClosedAsIs).length}
          </span>
        )}
      </span>
    );
  }
  const activeFilters = (filterCount > 0 || props.field) && (
    <div className="board-filters" role="group" aria-label={t("Active filters and order","当前筛选和排序")}>
      {modern && !offline && (results.pending || results.failed) && (
        <span className="search-context" role="status">
          {results.ids ? t("Previous results", "上次搜索结果") : t("Search not applied", "尚未应用搜索")}
        </span>
      )}
      {modern && !offline && results.failed &&
        <button className="search-retry" onClick={()=>reload(v=>v+1)}>{t("Retry search", "重试搜索")}</button>}
      {([
        [labels[state],()=>setState("")],
        [priority && priorityLabel(priority),()=>setPriority("")],
        [tag && "#"+tag,()=>setTag("")],
        [owner,()=>setOwner("")],
        [query.trim(),()=>search("")],
        [history && t("History","历史"),()=>setHistory(false)],
        [all && t("Descendants","含下级"),()=>setAll(false)],
        [props.field && t("Order by ","排序 · ")+props.field,()=>{props.sort("");props.filter("")}],
        [props.match && props.field+" ∋ "+props.match,()=>props.filter("")],
        ...props.tags.map(x=>["#"+x,()=>props.filterTags(props.tags.filter(y=>y!==x))]),
      ] as [string | false,()=>void][]).map(([label,remove],i)=>label && (
        <button key={i} aria-label={t("Remove ","移除 ")+label} onClick={remove}>{label} <HubIcon name="X"/></button>
      ))}
      {filterCount>0 && <button onClick={clearFilters}>{t("Clear filters","清除筛选")} ({filterCount})</button>}
    </div>
  );
  const projectUpdates = <>
              <DeliverySummary key={project} d={delivery} cards={cards} open={show} />
              <section className="attention" id="queue">
                <div className="attention-heading">
                  <span className="attention-icon">
                    <HubIcon name="Inbox" />
                  </span>
                  <h2
                    title={t(
                      "Blockers and requests in this project",
                      "本项目受阻、决定、连接和验收提醒",
                    )}
                  >
                    {needs}
                  </h2>
                  <span className="badge attention-count">{count}</span>
                  {expanded && queue.length > 3 && (
                    <button
                      className="queue-more"
                      onClick={() => showQueue(!fullQueue)}
                    >
                      {fullQueue
                        ? t("Show less", "收起列表")
                        : t("Show all", "查看全部") + " " + queue.length}
                    </button>
                  )}
                  <button
                    className="collapse icon-button"
                    aria-label={needs}
                    aria-expanded={expanded}
                    onClick={() => expand(!expanded)}
                  >
                    <HubIcon name="ChevronDown" />
                  </button>
                </div>
                {ready && expanded && (
                  <div className={fullQueue ? "queue full" : "queue"}>
                    {retry && (
                      <button className="queue-row" onClick={() => capture()}>
                        <HubIcon name="TriangleAlert" /><strong>{t("Save unconfirmed", "保存待核对")}</strong>
                        {t("Retry", "重试")}
                      </button>
                    )}
                    {!!reminders.length&&<button type="button" className="queue-row" onClick={()=>{
                      const panel=document.querySelector<HTMLDetailsElement>(".project-board .delivery-summary");
                      if(panel){panel.open=true;panel.scrollIntoView({block:"start"});panel.querySelector("summary")?.focus()}
                    }}>{t("Project release","项目发布")} · {reminders.join(" · ")}</button>}
                    {queue.map((c) => (
                      <button
                        key={c.ID}
                        className="queue-row"
                        onClick={() => show(c)}
                      >
                        <span
                          className={
                            "queue-symbol " +
                            (c.State === "blocked" ? "blocked" : "")
                          }
                        >
                          {c.State === "blocked" ? <HubIcon name="TriangleAlert" /> : <HubIcon name="Check" />}
                        </span>
                        <span className="queue-text">
                          <strong>{c.Title}</strong>
                          <small>
                            {reason(c)} · {c.Reason || c.Key}
                          </small>
                        </span>
                        <span className="queue-action">
                          {c.State === "blocked"
                            ? t("Review blocker", "查看阻塞")
                            : t("Review evidence", "查看依据")}{" "}
                          <HubIcon name="ChevronRight" />
                        </span>
                      </button>
                    ))}
                  </div>
                )}
              </section>
  </>;
  const recentProjects = modern ? recent(sessionID)
    .flatMap(id=>projects.filter(p=>p.ID===id)).slice(0,3) : [];
  const projectPicker = !modern && (
            <select
              aria-label={t("Project", "项目")}
              value={project}
              disabled={loading || busy || retry || !!title || offline}
              onChange={(e) => switchProject(e.target.value)}
            >
              {project && !projects.some((p) => p.ID === project) && (
                <option value={project}>{t("Unavailable", "不可用")}</option>
              )}
              {projects.map((p) => (
                <option key={p.ID} value={p.ID}>
                  {p.Category ? p.Category + " · " : ""}
                  {p.Name}
                </option>
              ))}
            </select>
  );
  const projectSearch = (
            <ProjectSearch current={modern ? project : undefined} session={sessionID} projects={projects} choose={switchProject} disabled={loading||busy||retry||!!title||offline}/>
  );
  const actions = (
          <div className="actions">
            {!modern&&<AssistantStatus csrf={offline?undefined:csrf} project={project} manage={openAssistant}/>}
            {!modern&&!offline&&<Inbox csrf={csrf}/>}
            {!modern && <button
              className="change-shortcut"
              disabled={!project || busy || offline || loading || !!title}
              onClick={() => manage(true)}
            >
              {t("Change log", "交付记录")}
            </button>}
            <button
              className="board-refresh"
              aria-label={t("Refresh", "刷新")} title={t("Refresh", "刷新")}
              disabled={busy || offline || loading}
              onClick={() => reload((v) => v + 1)}
            >
              {modern ? <HubIcon name="RefreshCw" /> : t("Refresh", "刷新")}
            </button>
            <div className="menu-anchor">
            <button
              ref={menuButton}
              title={t("Project menu", "项目菜单")}
              aria-controls={menu ? "project-menu" : undefined}
              className="icon-button"
              aria-label={t("Menu", "菜单")}
              aria-expanded={menu}
              onClick={() => toggle(!menu)}
            >
              {modern ? <Ellipsis size={20} aria-hidden /> : <HubIcon name="Menu" />}
            </button>
            {menu && (
              <div className="pop" ref={menuPanel} id="project-menu" role="group" aria-label={t("Project menu", "项目菜单")}>
                <div className="menu-caption">
                  <strong>{t("Project menu", "项目菜单")}</strong>
                  <button aria-label={t("Close","关闭")} onClick={()=>toggle(false)}><HubIcon name="X" /></button>
                </div>
                {modern && <>
                  <button disabled={!ready||!!title||busy} onClick={()=>{toggle(false);sectionPanel("settings")}}>
                    <FolderCog aria-hidden />{t("Project settings","项目设置")}
                  </button>
                  <button disabled={!project || offline || busy || !!title} onClick={()=>{toggle(false);sectionPanel("about")}}>
                    <Info aria-hidden />{t("About this project","关于此项目")}
                  </button>
                  <button className="change-shortcut" disabled={!ready || busy || !!title} onClick={()=>{toggle(false);sectionPanel("changes")}}>
                    <History aria-hidden />{t("Change log","交付记录")}
                  </button>
                </>}
                {!modern && <button
                  disabled={!project || offline || loading}
                  onClick={() => {
                    toggle(false);
                    showSettings(true);
                    settings.current?.showModal();
                  }}
                >
                  {t("Settings", "设置")}
                </button>}
                <button disabled={!ready||!!title||busy} onClick={()=>{toggle(false);location.hash="automation?project="+encodeURIComponent(project)}}>
                  {modern&&<Bot aria-hidden/>}{t("Automation","自动化")}
                </button>
                <small>{t("Board", "看板")}</small>
                {(["labels","fields","archive"] as const).map(mode=><button key={mode} disabled={!ready||!!title}
                  onClick={()=>{toggle(false);props.open(mode)}}>
                  {modern && (mode==="labels"?<Tags aria-hidden />:mode==="fields"?<TextCursorInput aria-hidden />:<Archive aria-hidden />)}
                  {mode==="labels"?t("Labels","标签管理"):mode==="fields"?t("Custom fields","自定义字段"):t("Archived items","已归档内容")}
                </button>)}
                <button disabled={!project || offline || busy || !!title}
                  onClick={() => { toggle(false); setTimeline(true); }}>
                  {modern&&<HubIcon name="Activity" />}{t("Project activity", "项目动态")}
                </button>
                {!modern && <button
                  disabled={!project || offline || busy || !!title}
                  onClick={() => {
                    toggle(false);
                    setSection("about");
                    manage(true);
                  }}
                >
                  {t("About this project", "关于此项目")}
                </button>}
                <button
                  disabled={offline || busy || !!title}
                  onClick={() => {
                    toggle(false);
                    manage(true);
                  }}
                >
                  {modern&&<BookOpen aria-hidden />}{t("Projects & documents", "项目与文档")}
                </button>
                <button
                  disabled={!ready || !!title}
                  onClick={() => create(scope || null)}
                >
                  {modern&&<HubIcon name="Plus" />}{t("New task with details", "完整新建任务")}
                </button>
                {creations(sessionID, project).map((item) => (
                  <button
                    key={item.id}
                    disabled={busy || !!title}
                    onClick={() => create(item.parent || null, item.id)}
                  >
                    {t("Resume draft", "继续草稿")} ·{" "}
                    {item.title || item.id.slice(0, 8)}
                  </button>
                ))}
                {modern && <>
                  <small>{t("Resources","资料")}</small>
                  <button disabled={!ready||busy||!!title} onClick={()=>{toggle(false);sectionPanel("docs")}}><FileText aria-hidden />Instructions · Spec</button>
                  <button disabled={!ready} onClick={()=>{toggle(false);openMemory(true)}}><Database aria-hidden />Memory</button>
                  <button disabled={!ready} onClick={()=>{toggle(false);openAssistant()}}><Bot aria-hidden />Assistant</button>
                  <button disabled={!project || offline || loading} onClick={()=>{toggle(false);showSettings(true);settings.current?.showModal()}}>
                    <Settings2 aria-hidden />{t("Settings", "设置")}
                  </button>
                </>}
                <small>{t("Filters", "筛选")}</small>
                <select
                  aria-label={t("Status", "状态")}
                  value={state}
                  onChange={(e) => {
                    setState(e.target.value);
                    if (e.target.value === "cancelled") setHistory(true);
                  }}
                >
                  <option value="">{t("All states", "全部状态")}</option>
                  {Object.entries(labels).map(([v, n]) => (
                    <option key={v} value={v}>
                      {n}
                    </option>
                  ))}
                </select>
                {filter(
                  t("All priorities", "所有优先级"),
                  cards.map((c) => c.Priority),
                  priority,
                  setPriority,
                )}
                <FieldFilter m={props}/>
                {filter(
                  t("All tags", "所有标签"),
                  cards.flatMap((c) => c.Tags ?? []),
                  tag,
                  setTag,
                )}
                <label>
                  <input
                    type="checkbox"
                    checked={history}
                    onChange={(e) => setHistory(e.target.checked)}
                  />
                  {t("Archived & cancelled", "含归档与取消")}
                </label>
                <label>
                  <input
                    type="checkbox"
                    checked={all}
                    onChange={(e) => setAll(e.target.checked)}
                  />
                  {t("Include descendants", "包含下级")}
                </label>
                <small>{t("View", "视图")}</small>
                <label>
                  <input
                    type="checkbox"
                    checked={outline}
                    onChange={(e) => tree(e.target.checked)}
                  />
                  {t("Task tree", "任务树")}
                </label>
                <label>
                  <input
                    type="checkbox"
                    checked={dense}
                    onChange={(e) => compact(e.target.checked)}
                  />
                  {t("Compact", "紧凑显示")}
                </label>
                <button
                  onClick={() => {
                    const blob = URL.createObjectURL(
                      new Blob(
                        [
                          JSON.stringify(
                            { project: projectName, cards },
                            null,
                            2,
                          ),
                        ],
                        { type: "application/json" },
                      ),
                    );
                    const a = document.createElement("a");
                    a.href = blob;
                    a.download = "wumode-board.json";
                    a.click();
                    setTimeout(() => URL.revokeObjectURL(blob), 1000);
                  }}
                  disabled={!ready}
                >
                  {modern && <Download aria-hidden />}{t("Export board JSON", "导出看板 JSON")}
                </button>
                {synced > 0 && (
                  <small>
                    {t("Synced ", "上次同步 ")}
                    {new Date(synced).toLocaleTimeString()}
                  </small>
                )}
                <select
                  aria-label={t("Language", "语言")}
                  value={language().startsWith("zh") ? "zh" : "en"}
                  disabled={!!title || busy}
                  onChange={(e) => {
                    try{
                      localStorage.setItem("witchup-language",e.target.value);
                      location.reload();
                    }catch{notify(t("Cannot save language. Your input is unchanged.","无法保存语言设置，输入已保留。"))}
                  }}
                >
                  <option value="zh">简体中文</option>
                  <option value="en">English</option>
                </select>
                <Install onPrompt={() => toggle(false)} />
                <button
                  onClick={() => {
                    clearFilters();
                    toggle(false);
                  }}
                >
                  {t("Reset filters", "重置筛选")}
                </button>
              </div>
            )}
            </div>
          </div>
  );
  return (
    <div
      className="project-board"
      data-sidebar={sidebar}
      data-dense={dense}
      style={
        picture
          ? {
              backgroundImage:
                "linear-gradient(" + shade + "," + shade + ")," + picture,
              backgroundSize: "cover",
              backgroundPosition: "center",
            }
          : undefined
      }
    >
      {modern?<Navigation page={reviewPanel || reviews.global ? "reviews" : "board"} projectName={projectName}
        rail={{expanded:sidebar, toggle:()=>setSidebar(v=>!v),
          recent: recentProjects.length>0 && <div className="recent-boards">
            <small>{t("Recent projects","最近项目")}</small>
            {recentProjects.map(p=><button key={p.ID} title={p.Name}
              disabled={loading||busy||retry||!!title||offline}
              onClick={()=>{if(p.ID===project){viewReviews(false);overviewMode(true)}else switchProject(p.ID)}}>
              <span>{p.Name}</span>
            </button>)}
          </div>}}
        board={()=>{viewReviews(false);overviewMode(false)}} project={project} review={()=>reviews.browse()} hash={compareHash}
        links={cards.map(c=>({label:c.Key+" · "+c.Title,href:boardRoute(project,{ticket:c.ID})}))}>
        <AssistantStatus csrf={offline?undefined:csrf} project={project} manage={openAssistant}/>
        {!offline&&<Inbox csrf={csrf}/>}
      </Navigation>:<aside className="rail">
        <div className="brand">{logo("rail")}WuMode Hub</div>
        <div className="rail-content">
          <div className="workspace">
            <span className="workspace-icon"><HubIcon name="Layers" /></span>
            <div>
              {t("Personal workspace", "个人工作区")}
              <small>WuMode Hub</small>
            </div>
          </div>
          <nav>
            <a href="#home"><HubIcon name="House" />{t("Home", "首页")}</a>
            <a href="#projects"><HubIcon name="Layers" />{t("Projects","项目")}</a>
            <p>{t("Project", "项目")}</p>
            <a href={"#ideas?project="+project}><HubIcon name="Lightbulb"/>{t("Ideas","想法")}</a>
            {reviewLink}<a href="#waza"><HubIcon name="AlignLeft"/>{t("Waza","招式")}</a>
            <a
              className="selected"
              aria-current={reviews.global?undefined:"page"}
              href="#board"
              onClick={(e) => {
                e.preventDefault();
                jump("work");
              }}
            >
              <HubIcon name="Columns3" />{board}
            </a>
            <a
              href="#board"
              onClick={(e) => {
                e.preventDefault();
                expand(true);
                jump("queue");
              }}
            >
              <HubIcon name="Inbox" />{needs}
              <span className="rail-count">{count}</span>
            </a>
            {calendar}
            <p>{t("Project tools","项目工具")}</p>
            <button type="button" className="project-shortcut" disabled={!project||offline} onClick={()=>{setAssistantOpen(true);assistantPanel.current?.showModal()}}>Assistant</button>
            <button type="button" className="project-shortcut" disabled={!project||offline} onClick={()=>openMemory(true)}>Memory</button>
            {[[t("Overview","概览"),"overview"],["Spec","docs"],["Instructions","docs"],[t("Activity","活动记录"),"activity"],[t("Settings","设置"),"settings"]].map(([label,id])=><button type="button" className="project-shortcut" key={label} disabled={!project||offline||busy||!!title} onClick={()=>{setSection(id);manage(true)}}>{label}</button>)}
          </nav>
        </div>
        <Compare hash={compareHash}/>
        <div className="rail-bottom">
          <span className="avatar owner">O</span>
          <div>
            Owner<small>{account}</small>
          </div>
        </div>
      </aside>}
      <section>
        {!modern&&<nav className="mobile-hub">
          <a href="#projects">{t("Projects","项目")}</a>
          <a href={"#ideas?project="+project}>{t("Ideas","想法")}</a>
          {reviewLink}<a href="#waza">{t("Waza","招式")}</a>
          <a href="#home">{t("Home", "首页")}</a>
          <a
            href="#board"
            aria-current={reviews.global?undefined:"page"}
            onClick={(e) => {
              e.preventDefault();
              jump("work");
            }}
          >
            {t("Board", "看板")}
          </a>
          {calendar}
          {account}<Compare hash={compareHash}/>
        </nav>}
        {!modern && <div className="topbar">
          <strong className="mobile-brand">{logo("mob")}WuMode Hub</strong>
          <div className="crumb">
            <span>{t("Personal workspace", "个人工作区")} <HubIcon name="ChevronRight" /> <a href="#projects">{t("Projects","项目")}</a> <HubIcon name="ChevronRight" /></span>
            {projectPicker}
            {projectSearch}
          </div>
          {actions}
        </div>}
        <div className="content">
          <div className="heading">
            {modern ? <>
              <div className="project-title">
                <span className="project-symbol"><HubIcon name="Layers" /></span>
                {projectSearch}
              </div>
              {actions}
            </> : <h1>{t("Project board", "项目看板")}</h1>}
            <button
              className="primary"
              aria-label={t("Add task", "添加任务")}
              disabled={!ready}
              onClick={() => capture()}
            >
              <HubIcon name="Plus" /> <span>{t("Add task", "添加任务")}</span>
            </button>
          </div>
          {modern&&project&&<nav className="next-tabs" aria-label={t("Project sections","项目分区")}>
            <button aria-pressed={overview&&!reviewPanel} disabled={!!title||busy} onClick={()=>{viewReviews(false);overviewMode(true)}}>{t("Overview","概况")}</button>
            <button aria-pressed={!overview&&!reviewPanel} onClick={()=>{viewReviews(false);overviewMode(false)}}>{t("Board","看板")}</button>
            <button aria-pressed={reviewPanel} disabled={!ready||!!title} onClick={()=>viewReviews(true)}>{t("Reviews","复盘")}</button>
            <button disabled={!ready} onClick={()=>setTimeline(true)}>{t("Activity","活动")}</button>
            <button disabled={!ready||!!title||busy} onClick={e=>{
              const trigger=e.currentTarget;
              const summary=document.querySelector<HTMLDetailsElement>(".project-board .delivery-summary");
              if (!summary) {
                notify(delivery.error || t("Loading delivery records…","交付记录读取中…"));
                return;
              }
              summary.open=true;
              summary.querySelector("summary")?.focus();
              summary.scrollIntoView({block:"start"});
              summary.ontoggle=()=>{
                if(!summary.open){ trigger.focus();summary.ontoggle=null; }
              };
            }}>{t("Delivery","交付")}</button>
            <button disabled={!ready||!!title||busy} onClick={()=>sectionPanel("docs")}>{t("Resources","资料")}</button>
            {modern && ready && <button className="queue-link"
              title={needs} aria-label={needs + " · " + count}
              onClick={() => {expand(true); jump("queue"); document.querySelector<HTMLButtonElement>("#queue .collapse")?.focus({preventScroll:true})}}>
              <HubIcon name="Inbox" /><span className="queue-name">{needs}</span><span>{count}</span>
            </button>}
          </nav>}
          {reviewPanel&&ready&&<section className="next-reviews"><button className="review-all" onClick={()=>reviews.browse(project)}>{t("Search project reviews","搜索项目复盘")}</button>{reviews.column}</section>}
          {modern&&overview&&!reviewPanel&&ready&&<ProjectOverview key={project} project={project} cards={cards}
            csrf={csrf} recorded={recorded} description={projects.find(p=>p.ID===project)?.Description} code={projects.find(p=>p.ID===project)?.DefaultType==="code"}
            capture={scope ? <button onClick={()=>create(null)}>{t("Record a goal","记录目标")}</button> :
              <form className="goal-entry" onSubmit={e=>{e.preventDefault();void save()}}>
                <input aria-label={t("Work goal","工作目标")} maxLength={200} value={title} readOnly={busy||retry}
                  placeholder={t("What do you want to get done?","写下这次想完成的事")} onChange={e=>{warn("");edit(e.target.value)}}/>
                <button disabled={busy||!title.trim()}>{retry?t("Verify and retry","核对并重试"):t("Record goal","记录目标")}</button>
              </form>}
            board={()=>overviewMode(false)} about={()=>sectionPanel("about")} activity={()=>setTimeline(true)} show={show} logout={logout}/>}
          {offline && (
            <p role="status">
              {t(
                "Offline. Reconnect to load the board.",
                "当前离线，联网后可查看看板。",
              )}
            </p>
          )}
          {loading && !offline && (
            <div className="board-skeleton" role="status" aria-label={t("Loading…","加载中…")}>
              <span/><span/><span/>
            </div>
          )}
          {!modern && results.pending && <p role="status">{t("Searching…","搜索中…")}</p>}
          {((!modern && results.failed) || donePage.failed) && <button onClick={()=>reload(v=>v+1)}>{t("Retry loading","重试加载")}</button>}
          {notice && !moving && !readError && !offline && <p role="status">{notice}</p>}
          {pendingMove?.project===project && <div role="alert">
            {pendingMove.source.Key} · {t("Verify the refreshed order before retrying.", "请核对刷新后的顺序。")}
            <button disabled={!movable} onClick={()=>void reorder(pendingMove.source,pendingMove.lane,pendingMove.at,pendingMove.body)}>{t("Retry same move","按原请求重试移动")}</button>
            <button disabled={!movable} onClick={()=>retryMove(undefined)}>{t("Checked","已核对")}</button>
          </div>}
          {readError && <div><p role="alert">{readError}</p><button disabled={loading||offline} onClick={()=>reload(v=>v+1)}>{t("Retry loading","重试加载")}</button> <a href="#projects">{t("View projects","查看项目")}</a></div>}
          {!project && !loading && !readError && (
            <p>{t("No active projects", "没有可用项目")}</p>
          )}
          {project && (
            <>
              {!modern && projectUpdates}
              <section className="work" id="work" hidden={overview||reviewPanel}
                data-dragging={dragActive || undefined}
                onDragLeave={e => {
                  if (!modern || !dragging.current) return;
                  const lane = (e.target as Element).closest("[data-lane]");
                  if (lane && !(e.relatedTarget instanceof Node && lane.contains(e.relatedTarget))) setDrop("");
                }}>
                {scope && <nav className="project-path" aria-label={t("Project path","项目路径")}>
                  {!modern && <><span>{t("Personal workspace","个人工作区")}</span> / <a href="#projects">{t("Projects","项目")}</a> / </>}
                  <button aria-current={!scope?"page":undefined} onClick={()=>setScope("")}>{projects.find(p=>p.ID===project)?.Name}</button>
                  {trail.map(node=><span key={node.ID}>{modern ? <HubIcon name="ChevronRight"/> : " / "}<button aria-current={node.ID===scope?"page":undefined} onClick={()=>setScope(node.ID)}>{node.Title}</button></span>)}
                </nav>}
                {scope && (
                  <button
                    className="scope-up"
                    onClick={upOneLevel}
                  >
                    <HubIcon name="ArrowUp" /> {t("Up one level", "返回上一级")}{!modern && " · "}
                    {!modern && byID.get(scope)?.Title}
                  </button>
                )}
                {!modern && activeFilters}
                <div className="board-toolbar">
                  <div className="board-label">
                    {modern?<div className="next-view">
                      <button aria-pressed={!outline} onClick={()=>tree(false)}><HubIcon name="Columns3"/>{t("Columns","三列")}</button>
                      <button aria-pressed={outline} onClick={()=>tree(true)}><ListTree size={17} aria-hidden />{t("Task tree","任务树")}</button>
                    </div>:<h2>{board}</h2>}
                    <span id="board-count">
                      {ready ? visible.length : "—"} {t("tasks", "项")}
                    </span>
                  </div>
                  <div className="tools">
                    <label className="search">
                      <HubIcon name="Search" />
                      <input
                        type="search"
                        ref={finder}
                        aria-label={t("Search tickets", "搜索票据")}
                        placeholder={modern ? t("Search by task or key", "搜索任务或编号") : t("Find a task…", "搜索任务…")}
                        value={query}
                        onChange={(e) => {
                          if (!query.trim() && e.target.value.trim()) {
                            beforeSearch.current = {stage,scroll:window.scrollY,
                              lanes:Array.from(document.querySelectorAll(".project-board .column .cards"),el=>el.scrollTop)};
                          }
                          setCapturing(false);
                          search(e.target.value);
                        }}
                      />
                      {modern && !offline && (results.pending || results.failed)
                        ? <span className="search-state" role="status" data-failed={results.failed}>
                            {results.failed ? t("Search failed", "搜索失败") : t("Searching…","搜索中…")}
                          </span>
                        : <kbd>/</kbd>}
                    </label>
                    <div className="filter">
                      <span>
                        <HubIcon name="SlidersHorizontal" />
                      </span>
                      {filter(
                        t("All owners", "全部负责人"),
                        cards.map(name),
                        owner,
                        setOwner,
                      )}
                    </div>
                  </div>
                </div>
                {modern && activeFilters}
                {outline && (
                  <details className="outline" open onToggle={e=>{if(modern&&!e.currentTarget.open)tree(false)}}>
                    <summary>{t("Task tree navigation", "任务树导航")}</summary>
                    {!hierarchy.length && !results.pending && !results.failed && !offline && (
                      <p>{t("No matching tasks", "没有符合条件的任务")}</p>
                    )}
                    {hierarchy.map((c) => {
                      let p = c.Parent,
                        depth = 0;
                      const seen = new Set<string>();
                      while (p && byID.has(p) && !seen.has(p)) {
                        seen.add(p);
                        depth++;
                        p = byID.get(p)?.Parent || null;
                      }
                      return (
                        <div
                          key={c.ID}
                          style={{
                            paddingInlineStart: Math.min(depth, 6) * 12,
                          }}
                        >
                          {children(c.ID).length > 0 && (
                            <button
                              aria-label={t("Toggle subtasks", "展开或折叠子任务") + " " + c.Title}
                              aria-expanded={!fold.includes(c.ID)}
                              onClick={() =>
                                collapse(
                                  fold.includes(c.ID)
                                    ? fold.filter((id) => id !== c.ID)
                                    : [...fold, c.ID],
                                )
                              }
                            >
                              {fold.includes(c.ID) ? <HubIcon name="Plus" /> : <HubIcon name="Minus" />}
                            </button>
                          )}
                          <button onClick={() => show(c)}>
                            {c.Key} · {c.Title} · {labels[c.State]}
                          </button>
                        </div>
                      );
                    })}
                  </details>
                )}
                <div className="stages" role="group" aria-label={t("Board columns","看板分栏")}>
                  {stages.map((s, i) => (
                    <button
                      key={s}
                      data-lane={i}
                      data-end={drop === String(i) || undefined}
                      onDragOver={(e) => {
                        if (dragging.current) {
                          e.preventDefault();
                          setDrop(String(i));
                        }
                      }}
                      onDrop={(e) => {
                        e.preventDefault();
                        point(e.currentTarget, e.clientY, true);
                      }}
                      aria-label={labels[s]+" · "+(ready ? lanes[i].length : "—")+t(" tasks"," 项任务")}
                      aria-pressed={i === (capturing ? 0 : stage)}
                      onClick={() => {
                        setCapturing(false);
                        setStage(i);
                      }}
                    >
                      {labels[s]}{" "}
                      <span className="badge">
                        {ready ? lanes[i].length : "—"}
                      </span>
                    </button>
                  ))}
                <button aria-label={reviews.title+" · "+reviews.count+t(" reviews"," 条复盘")} aria-pressed={stage===3&&!capturing} onClick={()=>{setCapturing(false);setStage(3)}}>{reviews.title} <span className="badge">{reviews.count}</span></button></div>
                {lanes[1].some((c) => c.State === "blocked") && (
                  <small className="blocked-count">
                    {t(
                      "In progress includes blocked tasks: ",
                      "进行中含受阻任务 · ",
                    )}
                    {lanes[1].filter((c) => c.State === "blocked").length}
                  </small>
                )}
                {movable && <small id="move-help">{t("Select the grip to move. On a card, Alt + ↑/↓ reorders and Alt + ←/→ changes columns.", "点按卡片把手移动。聚焦卡片后，Alt + ↑/↓ 排序，Alt + ←/→ 换列。")}</small>}
                <div className="columns">
                  {lanes.map((lane, i) => (
                    <section
                      key={i}
                      className="column"
                      data-lane={i}
                      data-end={drop === String(i) || undefined}
                      onDragOver={(e) => {
                        if (dragging.current) {
                          e.preventDefault();
                          point(e.target as Element, e.clientY, false);
                        }
                      }}
                      onDrop={(e) => {
                        e.preventDefault();
                        point(e.target as Element, e.clientY, true);
                      }}
                      data-active={
                        (capturing ? 0 : stage) === i ? "" : undefined
                      }
                    >
                      <header>
                        <i
                          className={"stage-dot " + ["", "doing", "done"][i]}
                        />
                        <h3 tabIndex={-1}>{labels[stages[i]]}</h3>
                        {lane.some((c) => c.State === "blocked") && (
                          <small>
                            {t("Blocked", "受阻")}{" "}
                            {lane.filter((c) => c.State === "blocked").length}
                          </small>
                        )}
                        <span className="badge lane-size">
                          {ready ? lane.length : "—"}<span className="board-sr"> {t("tasks in this column","项任务")}</span>
                        </span>
                      </header>
                      {!i && (
                        <>
                          <form
                            className="capture" data-idle={modern && !capturing && !title && !retry}
                            onKeyDown={(e) => {
                              if (e.key === "Escape" && !busy) {
                                setCapturing(false);
                                input.current?.blur();
                              }
                            }}
                            onSubmit={(e) => {
                              e.preventDefault();
                              void save();
                            }}
                          >
                            <HubIcon name="Plus" />
                            <input
                              ref={input}
                              onFocus={()=>{if(modern)setCapturing(true)}}
                              onBlur={()=>{if(modern && !title)setCapturing(false)}}
                              aria-label={t("New ticket", "新建票据")}
                              placeholder={
                                scope
                                  ? t("Add a subtask…", "添加子任务…")
                                  : t("Add a task…", "记录待办…")
                              }
                              maxLength={200}
                              readOnly={busy || retry || loading || !!readError}
                              value={title}
                              onChange={(e) => {
                                warn("");
                                edit(e.target.value);
                              }}
                            />
                            <button
                              className="icon-button"
                              aria-label={
                                retry ? t("Retry", "重试") : t("Add", "添加")
                              }
                              disabled={!ready || busy || !title.trim()}
                            >
                              {retry ? t("Retry", "重试") : <HubIcon name="CornerDownLeft" />}
                            </button>
                          </form>
                          {capturing && (
                            <button
                              className="discard-title"
                              type="button"
                              disabled={busy}
                              onClick={() => setCapturing(false)}
                            >
                              {title
                                ? t("Keep draft and return", "保留草稿并返回")
                                : t("Cancel", "取消")}
                            </button>
                          )}
                          {(retry || (readError && title)) && (
                            <button
                              type="button"
                              className="discard-title"
                              disabled={busy}
                              onClick={abandon}
                            >
                              {t("Discard draft", "放弃草稿")}
                            </button>
                          )}
                          {error && (
                            <p className="capture-error" role="alert">
                              {error}
                            </p>
                          )}
                        </>
                      )}
                      <div className="cards">
                        {ready &&
                          (i===2 ? donePage.cards : lane).map((entry, index) => {
                            const c = {...entry,...entry.Preview};
                            const kids = modern ? children(c.ID) : [];
                            const completed = kids.filter(k=>k.State==="done").length;
                            const cancelled = kids.filter(k=>k.State==="cancelled").length;
                            const asIs = kids.filter(k=>k.State==="cancelled" && k.ClosedAsIs).length;
                            const ended = completed + cancelled;
                            const breakdown = [
                              t("Completed","已完成")+" "+completed+"/"+kids.length,
                              t("Cancelled","取消")+" "+(cancelled-asIs),
                              t("Closed as-is","按现状关闭")+" "+asIs,
                              t("Unfinished","未结束")+" "+(kids.length-ended),
                            ].join(" · ");
                            return (
                            <Fragment key={c.ID}>
                            <div className="card-actions">
                            <button
                              className="card"
                              draggable={movable}
                              aria-busy={activeMove===c.ID}
                              data-children={kids.length>0 || undefined}
                              aria-description={kids.length ? breakdown : undefined}
                              data-card={c.ID}
                              aria-keyshortcuts={movable ? "Alt+ArrowUp Alt+ArrowDown Alt+ArrowLeft Alt+ArrowRight" : undefined}
                              aria-describedby={movable ? "move-help" : undefined}
                              data-drop={
                                drop.endsWith(c.ID)
                                  ? drop.split(":")[0]
                                  : undefined
                              }
                              title={t(
                                "Drag to move · Alt + ↑/↓ to reorder",
                                "拖动移位 · Alt + ↑/↓ 排序",
                              )}
                              onPointerDownCapture={()=>{pressedCard.current=c.ID}}
                              onDragStart={(e) => {
                                // Scrolling between press and dragstart can put a different card under the pointer.
                                if (pressedCard.current !== c.ID) {
                                  e.preventDefault();
                                  finishDrag();
                                  return;
                                }
                                drag(true); dragging.current = c.ID;
                                e.dataTransfer.setData("text/plain", c.Key);
                                e.dataTransfer.effectAllowed = "move";
                              }}
                              onDragEnd={finishDrag}
                              onKeyDown={(e) => {
                                if (
                                  !e.altKey ||
                                  ![
                                    "ArrowUp",
                                    "ArrowDown",
                                    "ArrowLeft",
                                    "ArrowRight",
                                  ].includes(e.key)
                                )
                                  return;
                                e.preventDefault();
                                if (
                                  e.key === "ArrowLeft" ||
                                  e.key === "ArrowRight"
                                ) {
                                  const next =
                                    i + (e.key === "ArrowLeft" ? -1 : 1);
                                  if (stages[next]) requestMove(c, next, "");
                                  return;
                                }
                                const step = e.key === "ArrowUp" ? -1 : 1;
                                const target = (i===2 ? donePage.cards : lane)[index + step];
                                if (target)
                                  requestMove(
                                    c,
                                    i,
                                    (step < 0 ? "before:" : "after:") +
                                      target.ID,
                                  );
                              }}
                              aria-label={[
                                c.Key,
                                c.Title,
                                name(c),
                                labels[c.State],
                                ...(c.Tags || []),
                                priorityLabel(c.Priority || ""),
                                dueLabel(c),
                              ]
                                .filter(Boolean)
                                .join(" · ")}
                              onClick={() => show(c)}
                            >
                              <span className="task-key">{c.Key}</span>
                              {c.Due && (
                                <time
                                  dateTime={c.Due}
                                  className={
                                    new Date(c.Due + "T23:59:59") <
                                      new Date() && !["done","cancelled"].includes(c.State)
                                      ? "late"
                                      : ""
                                  }
                                >
                                  {dueLabel(c)}
                                </time>
                              )}
                              {c.Cover && <FileCover csrf={csrf} project={project} cover={c.Cover} />}
                              <strong className="card-title">{c.Title}</strong>
                              {modern && c.State === "blocked" && c.Reason?.trim() && (
                                <span className="card-reason">{c.Reason}</span>
                              )}
                              {!!c.FileCount && <small>{t("Attachments","附件")} · {c.FileCount}</small>}
                              {meta(c)}
                            </button>
                              <button type="button" disabled={!movable}
                                className="grip"
                                title={t(
                                  "Drag or click to move",
                                  "拖拽或点击移动",
                                )}
                                aria-label={t("Move","移动")+" "+c.Key}
                                onPointerDown={(e) => {
                                  if (e.pointerType === "mouse" || !movable)
                                    return;
                                  e.currentTarget.setPointerCapture(
                                    e.pointerId,
                                  );
                                  drag(true); dragging.current = c.ID;
                                }}
                                onPointerMove={(e) => {
                                  if (
                                    e.currentTarget.hasPointerCapture(
                                      e.pointerId,
                                    )
                                  )
                                    point(
                                      document.elementFromPoint(
                                        e.clientX,
                                        e.clientY,
                                      ),
                                      e.clientY,
                                      false,
                                    );
                                }}
                                onPointerUp={(e) => {
                                  if (
                                    e.currentTarget.hasPointerCapture(
                                      e.pointerId,
                                    )
                                  ) {
                                    if (drop)
                                      suppressClick.current = Date.now() + 500;
                                    point(
                                      document.elementFromPoint(
                                        e.clientX,
                                        e.clientY,
                                      ),
                                      e.clientY,
                                      true,
                                    );
                                  }
                                }}
                                onPointerCancel={()=>{suppressClick.current=Date.now()+500;finishDrag()}}
                                onClick={(e) => {
                                  e.stopPropagation();
                                  if (e.detail && Date.now() < suppressClick.current)
                                    return;
                                  if (!busy && !dialog.current?.open)
                                    openMove(c, i, "");
                                }}
                              >
                                <HubIcon name="GripVertical" />
                              </button>
                            </div>
                            {kids.length>0 && <button className="open-children" disabled={busy || !!title}
                              data-drop-after={drop === "after:" + c.ID || undefined}
                              title={breakdown} aria-label={[t("View subtasks","查看子任务"), c.Key, breakdown].join(" · ")} onClick={()=>openSubboard(c)}>
                              {t("Sub-board", "子看板")} {completed}/{kids.length}
                              <HubIcon name="ChevronRight"/>
                              {cancelled>0 && <small>{t("Cancelled","取消")} {cancelled-asIs} · {t("Closed as-is","按现状关闭")} {asIs}</small>}
                            </button>}
                            </Fragment>
                          );})}
                        {ready && i===2 && donePage.more && (
                          <button type="button" className="board-more" onClick={donePage.next}>
                            ··· {t("Load more","加载更多")} · {donePage.cards.length} / {lane.length}
                          </button>
                        )}
                        {ready && !lane.length && !results.pending && !results.failed && (
                          <p className="empty">
                            {filterCount
                              ? t("No matching tasks", "没有符合条件的任务")
                              : t("No tasks here", "此列暂无任务")}
                            {lanes.some((l) => l.length > 0) && (
                              <button
                                className="other-lane"
                                onClick={() =>
                                  setStage(lanes.findIndex((l) => l.length > 0))
                                }
                              >
                                {t("View", "查看")}{" "}
                                {
                                  labels[
                                    stages[lanes.findIndex((l) => l.length > 0)]
                                  ]
                                }{" "}
                                <HubIcon name="ArrowRight" />
                              </button>
                            )}
                          </p>
                        )}
                      </div>
                    </section>
                  ))}
                {!modern&&<section className="column review-column" data-active={stage===3&&!capturing?"":undefined}>{reviews.column}</section>}</div>
              </section>
              {modern && projectUpdates}
            </>
          )}
        </div>
      </section>
      {reviews.modal}
      {memory&&!offline&&<MemoryDialog key={project} project={project} csrf={csrf} projects={projects} close={()=>openMemory(false)}/>}
      {panel && (
        <WorkspacePanel
          section={section}
          csrf={csrf}
          project={project}
          close={() => {
            setSection("");manage(false);menuButton.current?.focus();
            reload((v) => v + 1);
          }}
        />
      )}
      <dialog closedby="any" className="settings-dialog" ref={assistantPanel} onClose={()=>{setAssistantOpen(false);setPairing("")}} aria-label="Assistant">
        <header><h2>{t("Assistant devices","Assistant 设备管理")}</h2><button type="button" onClick={()=>assistantPanel.current?.close()}>{t("Close","关闭")}</button></header>
        <strong>{projectName}</strong>
        {assistantOpen && <AssistantReview key={project} csrf={csrf} project={project} pairing={pairing}/>}
      </dialog>
      {props.mode&&!offline&&<PropertiesPanel key={project} m={props} project={project} csrf={csrf} cards={cards} refresh={()=>background(n=>n+1)}/>}
      {timeline && !offline && <ProjectTimeline key={project} project={project}
        close={() => setTimeline(false)}
        locate={id => { const card = byID.get(id); if (card) { setTimeline(false); show(card); } }}
        label={id => byID.get(id)?.Title} />}
      <dialog closedby="any" ref={settings}
        className="settings-dialog"
        aria-labelledby="board-settings-title"
        onClose={() => {showSettings(false); if(!document.querySelector("dialog[open]")) menuButton.current?.focus()}}
      >
        <header>
          <h2 id="board-settings-title">{t("Settings", "设置")}</h2>
          <button type="button" onClick={() => settings.current?.close()}>
            {t("Close", "关闭")}
          </button>
        </header>
        {!offline&&<button type="button" onClick={()=>{settings.current?.close();setAssistantOpen(true);assistantPanel.current?.showModal()}}>{t("Assistant devices","Assistant 设备管理")}</button>}
        {!offline&&<button type="button" onClick={()=>{settings.current?.close();window.dispatchEvent(new Event("witchup-notice-settings"))}}>{t("Notifications","通知")}</button>}
        {settingsOpen && <Devices key={project} csrf={csrf} project={project} />}
      </dialog>
      <dialog closedby="any"
        ref={dialog}
        aria-busy={busy}
        className="move-dialog"
        aria-labelledby="move-title"
        onCancel={(e) => {
          if (busy) e.preventDefault();
        }}
        onClose={() => chooseMove(null)}
      >
        {moving && (
          <form
            onSubmit={(e) => {
              e.preventDefault();
              void reorder(moving, destination, anchor);
            }}
          >
            <h2 id="move-title">{t("Move task", "移动任务")}</h2>
            <p>{moving.Title}</p>
            <label>
              {t("Destination", "目标列")}
              <select
                disabled={busy}
                value={destination}
                onChange={(e) => {
                  rejectMove(false);
                  setDestination(Number(e.target.value));
                  setAnchor("");
                  explain("");
                }}
              >
                {stages.map((v, i) => (
                  <option key={v} value={i}>
                    {labels[v]}
                  </option>
                ))}
              </select>
            </label>
            <label>
              {t("Find position by key or title (includes filtered tasks)","按编号或标题找位置（含已筛掉的任务）")}
              <input type="search" value={moveFilter} disabled={busy} onChange={e=>{filterMove(e.target.value); setAnchor("")}}/>
            </label>
            <label>
              {t("Position", "位置")}
              <select
                disabled={busy}
                value={anchor}
                onChange={(e) => setAnchor(e.target.value)}
              >
                <option value="">{t("End of column", "列末尾")}</option>
                {cards.filter(c=>laneOf(c)===destination && c.ID!==moving.ID &&
                    (c.Key+" "+c.Title).toLowerCase().includes(moveFilter.trim().toLowerCase()))
                  .flatMap((c) => [
                    <option key={"b" + c.ID} value={"before:" + c.ID}>
                      {t("Before ", "放在此前 · ")}
                      {c.Title}
                    </option>,
                    <option key={"a" + c.ID} value={"after:" + c.ID}>
                      {t("After ", "放在此后 · ")}
                      {c.Title}
                    </option>,
                  ])}
              </select>
            </label>
            {moveError && <p role="alert">{moveError}</p>}
            <footer>
              <button
                type="button"
                disabled={busy}
                onClick={() => dialog.current?.close()}
              >
                {moveRejected ? t("Close", "关闭") : t("Cancel", "取消")}
              </button>
              <button className="primary" disabled={!movable || moveRejected}>
                {t("Confirm move", "确认移动")}
              </button>
            </footer>
          </form>
        )}
      </dialog>
      <Modal
        dialog={detail}
        className={editing ? "detail" : modern ? "detail task-modal task-reader" : "detail task-modal"}
        labelledBy="board-detail-title"
        heading={
          <div className="task-path">
            {window.history.state?.taskDepth>1 && <button type="button" aria-label={t("Previous task","返回上一任务")} onClick={()=>window.history.back()}><HubIcon name="ArrowLeft"/></button>}
            <span>{projectName}</span>
            <HubIcon name="ChevronRight" />
            <strong title={draft ? undefined : current?.Key}>{draft ? t("New task", "新建任务") : current?.Key}</strong>
            {!draft && current?.Key && (
              <><TaskLink key={project + current.ID} project={project} ticket={current.Key} /><Compare hash={compareHash}/></>
            )}
          </div>
        }
        actions={!editing && current && (
          <div className="task-tools">

            {(current.Editable || current.Restorable) && (
              <button type="button" className="edit-open" disabled={!ready || !loaded}
                aria-label={t("Edit task", "编辑任务")} onClick={() => setEditing(true)}>
                <HubIcon name="Pencil" /><span>{t("Edit task", "编辑任务")}</span>
              </button>
            )}
            {modern ? (
              <button type="button" className="reader-review" disabled={!reviews.active}
                onClick={()=>reviews.start(current)}>{t("Retrospective", "复盘")}</button>
            ) : <button type="button" className="modal-icon activity-toggle"
              aria-expanded={activityOpen} aria-controls="task-activity"
              aria-label={t("Activity & execution", "活动与执行")}
              title={activityOpen ? t("Hide activity", "收起活动栏") : t("Show activity", "展开活动栏")}
              onClick={() => setActivityOpen(value => !value)}>
              <HubIcon name="PanelRight" />
            </button>}
          </div>
        )}
        busy={busy}
        onDismiss={dismissDetail}
        onClose={() => {
          if (window.history.state?.boardDetail) window.history.go(-(window.history.state.taskDepth || 1));
          setLaterEdit("");
          setEditing(false);
          inspect("");
          newDraft(null);
          if (!movedFocus.current && trigger.current) {
            const origin=trigger.current;
            const target=origin.isConnected ? origin : origin.dataset.card && document.querySelector<HTMLElement>('[data-card="'+CSS.escape(origin.dataset.card)+'"]');
            (target || menuButton.current)?.focus({preventScroll:true});
          }
        }}
      >
        {current && (
          <TaskLayout
            key={project + current.ID}
            card={current}
            projectName={projectName || ""}
            editing={editing}
            activityOpen={activityOpen}
            offline={offline}
            failed={failed}
            record={record?.ID === current.ID ? record : null}
            attention={otherReason(current)}
            shipment={delivery.overview(current)}
            deliveryError={delivery.error}
            parents={<>
            {!editing &&
              chain.map((c) => (
                <button key={c.ID} onClick={() => show(c)}>
                  <HubIcon name="ArrowUp" /> {c.Key} · {c.Title}
                </button>
              ))}
            </>}
            properties={<>
            {!draft && <div className="task-properties">
              {meta(current, false)}
              {!modern && !editing && <button type="button" disabled={!reviews.active} onClick={()=>reviews.start(current)}>{t("Retrospective","复盘")}</button>}
              {current.Due && <time dateTime={current.Due}><HubIcon name="CalendarDays" /> {dueLabel(current)}</time>}
            </div>}
            </>}
            childrenLink={<>
            {!editing && directChildren.length > 0 && (
              <button type="button" className="subboard-link" onClick={() => openSubboard(current)}>
                <HubIcon name="Columns3" />
                <strong>{t("Sub-board", "子看板")}</strong>
                <span className="subboard-count">
                  {completedChildren} / {directChildren.length} {t("completed", "已完成")}
                </span>
                <progress aria-hidden="true" value={completedChildren} max={directChildren.length} />
                <HubIcon name="ChevronRight" />
              </button>
            )}
            </>}
            editor={<>
            {editing ? (
              draft || loaded || record?.ID === current.ID ? (
              <EditTicket
                stashed={()=>notify(t("Draft saved in this session","草稿已暂存于当前会话"))}
                labelNames={props.data.Labels.map(x=>x.Name)}
                ref={editor}
                key={current.ID}
                sessionID={sessionID}
                card={current}
                cards={cards}
                creating={!!draft}
                project={project}
                csrf={csrf}
                cancel={() =>
                  draft ? detail.current?.close() : setEditing(false)
                }
                saved={(next, changedAgain) => {
                  if(draft && window.history.state?.fromCapture?.id===draft.ID){
                    try{sessionStorage.removeItem("witchup-draft::"+sessionID+":home")}catch{}
                    window.history.replaceState({},"",boardRoute(project,{}));
                  }
                  const update = changedAgain
                    ? t("Saved, then changed again. Showing the latest version.", "已保存，随后又有变更。当前显示最新版。")
                    : t("Changes saved","修改已保存");
                  if (
                    draft ||
                    next.Parent !== current.Parent ||
                    next.State !== current.State ||
                    next.Archived !== current.Archived ||
                    next.Rank !== current.Rank
                  ) {
                    // A move navigates to the destination. Do not let the
                    // dialog's deferred history.back() restore the old scope.
                    if (next.Parent !== current.Parent && window.history.state?.boardDetail) {
                      window.history.replaceState(
                        { ...window.history.state, boardDetail: false },
                        "",
                        boardRoute(project, { scope: next.Parent || undefined }),
                      );
                    }
                    detail.current?.close();
                    reset();
                    if (update) notify(update);
                    setScope(next.Parent || "");
                    setHistory(next.Archived || next.State === "cancelled");
                    setStage(next.State === "cancelled" ? 2 : 0);
                    reload((v) => v + 1);
                    return;
                  }
                  display((rows) =>
                    rows.map((c) => (c.ID === next.ID ? next : c)),
                  );
                  setLaterEdit(update);
                  setRecord(next);
                  setEditing(false);
                }}
              />
              ) : (
                <p role="status">{t("Loading task…", "正在加载任务…")}</p>
              )
            ) : null}
            </>}
            notice={<>
                {laterEdit && <p role="status">{laterEdit}</p>}
            </>}
            fields={<>
                {!offline&&<CardFields key={current.ID} model={props} id={current.ID}/>}
            </>}
            goal={<>
                <GoalReference card={current} cards={cards} />
                {current.Goal && <section className="task-description">
                  <h2>{t("Goal", "目标")}</h2>
                  <p>{current.Goal}</p>
                </section>}
            </>}
            description={<>
                {current.Description && <section className="task-description">
                  <h2><HubIcon name="AlignLeft" />{t("Description", "说明")}</h2>
                  <p>{current.Description}</p>
                </section>}
            </>}
            memory={<>
                {!offline&&<TaskMemory standalone={modern} key={"memory-"+project+current.ID} project={project} csrf={csrf} task={current}/>}
            </>}
            review={<>
                {current.CanStop && !current.Archived && !offline && ready && record?.ID===current.ID && (
                  <CloseAsIs key={"stop"+current.ID} ticket={record} csrf={csrf} project={project}
                    closed={next=>{
                      setRecord(next);
                      setHistory(true);
                      setLaterEdit(t("Closed as-is, not verified. See history for details.","已按现状关闭，未视为验收通过。可在历史中核对。"));
                      reload(v=>v+1);
                    }} />
                )}
                {current.State === "done" && !offline && (
                  <ResultReviews
                    key={"review-"+project+current.ID}
                    project={project}
                    ticket={current.ID}
                    csrf={csrf}
                  />
                )}
            </>}
            criteria={<>
                {!!current.Criteria?.length && (
                  <section className="detail-review">
                    <h2><HubIcon name="ListChecks" />{t("Acceptance criteria", "验收标准")}</h2>
                    <ol className="task-criteria">
                      {current.Criteria.map((x, i) => (
                        <li key={i}>{x}</li>
                      ))}
                    </ol>
                  </section>
                )}
                {!offline && !failed && record?.ID === focus && !!record?.Checks?.length && (
                  <section className="detail-review">
                    <h2>{t("Required verification", "约定的验证方式")}</h2>
                    {record.Checks.map((check) => <p key={check}>{check}</p>)}
                  </section>
                )}
                {offline || failed ? (
                  <p role="alert">
                    {t("Evidence unavailable", "暂时无法读取证据")}
                  </p>
                ) : record?.ID !== focus ? (
                  <p role="status">{t("Loading evidence…", "读取证据中…")}</p>
                ) : record.Evidence?.length ? (
                  <details open className="detail-review">
                    <summary>{t("Evidence by criterion", "逐项验收记录")}</summary>
                    {record.Evidence.map((line, i) => (
                      <p key={i}>{line}</p>
                    ))}
                  </details>
                ) : (
                  !!current.Criteria?.length && <p className="task-hint">{t("No criterion evidence on file", "暂无逐项验收记录")}</p>
                )}
            </>}
            files={<>
                {!draft && !offline && <Artifacts project={project} csrf={csrf} ticket={current.ID} />}
                {!draft && !offline && <FileLibrary key={"files-"+project+current.ID} csrf={csrf} project={project} target={current.ID} changed={()=>reload(n=>n+1)} />}
            </>}
            background={<>
                {record?.ID === current.ID && (record.Background || ideaOffset > 0) && (
                  <details className="detail-review" open>
                    <summary>{t("Idea background", "想法背景")} · {record.Background?.items.length || 0}{record.Background?.next_offset ? "+" : ""}</summary>
                    <p>{t("Ticket requirements take precedence. Check changes before relying on decisions.", "以正式票据要求为准。若版本有变，请核对决定是否已被更正。")}</p>
                    {record.Background?.items.map(item => <article key={item.id}>
                      <a href={"#ideas?project="+project+"&id="+item.id}>{item.title}</a> · v{item.linked_version}{item.content_version !== item.linked_version && <strong> → v{item.content_version}</strong>}
                      {item.status === "Archived" && t("Archived", "已归档")}
                      {Object.entries(item.sections || {}).map(([section, lines]) => <p key={section}><b>{t(section, ({origin:"动机",understanding:"当前认识",decisions:"决定",insights:"洞察",questions:"未决问题",resume:"续谈点",summary:"摘要"} as Record<string,string>)[section])}</b> {lines.join(" · ")}</p>)}
                      {item.truncated && <small>{t("Open the Idea for full history", "打开想法查看完整历史")}</small>}
                    </article>)}
                    {ideaOffset > 0 && <button type="button" onClick={()=>setIdeaPage({ticket:record.ID,offset:0})}>{t("First page","首页")}</button>}
                    {record.Background?.next_offset && <button type="button" onClick={()=>setIdeaPage({ticket:record.ID,offset:record.Background?.next_offset || 0})}>{t("More ideas","更多想法")}</button>}
                  </details>
                )}
            </>}
            move={<>
                  {!draft && !editing && (
                    <button
                      disabled={!movable}
                      onClick={() => openMove(current, laneOf(current), "")}
                    >
                      <HubIcon name="Move" />{t("Move / reorder", "移动或排序")}
                    </button>
                  )}
            </>}
            sibling={<>
                  <button
                    disabled={!ready || !!title}
                    onClick={() => create(current.Parent)}
                  >
                    <HubIcon name="GitBranch" />{t("Add sibling", "添加同级任务")}
                  </button>
            </>}
            actions={<>
                  {!current.Archived &&
                    (!current.Assignee || current.Historical) &&
                    ["todo", "backlog", "in_progress"].includes(
                      current.State,
                    ) && (
                      <button
                        disabled={!ready || !!title}
                        onClick={() => create(current.ID)}
                      >
                        <HubIcon name="Plus" />{t("Add subtask", "添加子任务")}
                      </button>
                    )}
                  <a href={"/owner/#" + project + "/" + current.ID}>
                    <HubIcon name="FileCheck2" />{t("Evidence", "证据链")}
                  </a>
            </>}
            delivery={<>
            <DeliveryDetail d={delivery} c={current} cards={cards} updated={() => { detail.current?.close(); reload(v => v + 1); }} />
            </>}
            warnings={<>
            {current.Attention && !reason(current) && (
              <p>
                {t("Imported notice", "迁移时的提示")} ·{" "}
                {current.Reason || current.Attention}
              </p>
            )}
            {reason(current) && (
              <section className="detail-review">
                <h2>{reason(current)}</h2>
                <p>{current.State === "blocked" ? current.Reason?.trim() || t("No reason recorded.","未记录受阻原因。") : current.Reason}</p>
              </section>
            )}
            </>}
            references={<>
            {!draft && current.Type === "code" && (
              <p>
                {t("Code", "代码")} · {current.WorkBranch || "…"} →{" "}
                {current.TargetBranch ||
                  t("Project integration branch", "项目整合分支")}
              </p>
            )}
            {!draft && current.Native && (
              <p>
                {current.Prepared
                  ? t(
                      "Task prepared. Claim depends on current documents, hierarchy and dependencies.",
                      "任务已准备，认领仍需满足最新文档、层级和依赖条件。",
                    )
                  : t("Unprepared task", "尚未准备执行")}
              </p>
            )}
            {current.Resources && (
              <section className="detail-review">
                <h2>{t("References", "参考资料")}</h2>
                {current.Resources.split("\n").map((v, i) => (
                  <p key={i}>
                    {/^https?:\/\/[^\s]+$/i.test(v) ? (
                      <a href={v} target="_blank" rel="noopener noreferrer">
                        {v}
                      </a>
                    ) : (
                      v
                    )}
                  </p>
                ))}
              </section>
            )}
            {current.Tools && (
              <section className="detail-review">
                <h2>Skills · MCP</h2>
                <p>{current.Tools}</p>
              </section>
            )}
            {!!current.Specs?.length && (
              <p>
                {t("Linked specs", "关联规格")} · {current.Specs.length}
              </p>
            )}
            {current.Dependencies?.map((id) => (
              <button
                key={id}
                disabled={editing || !byID.has(id)}
                onClick={() => show(byID.get(id)!)}
              >
                {t("Depends on", "依赖")} · {ticketLabel(id)} ·{" "}
                {labels[byID.get(id)?.State || ""]}
              </button>
            ))}
            </>}
            contributions={<>
            {!draft && current.Type === "code" && (
              <PullLinks key={current.ID} ticket={current.ID} project={project} csrf={csrf} />
            )}
            {!draft && (
              <TicketContributions
                key={"contributions-" + current.ID}
                ticket={current.ID}
                project={project}
              />
            )}
            </>}
            outcomes={<>
            {!draft && <VaultHistory key={"vault-" + current.ID} task={current.ID} csrf={csrf} />}
            {record?.ID === current.ID && record.Scope?.closed && (
              <section className="detail-review">
                <h2>{t("Closed as-is", "按现状关闭")}</h2>
                <p>
                  {t("Completed", "完成")}{" "}
                  {record.Scope.items.filter((x) => x.evidence).length} ·{" "}
                  {t("Removed from scope", "移出范围")}{" "}
                  {record.Scope.items.filter((x) => !x.evidence).length} ·{" "}
                  {t("To do", "待做")} 0
                </p>
                <ul>
                  {record.Scope.items.map((x) => (
                    <li key={x.id}>
                      {x.evidence ? x.text || x.id : <s>{x.text || x.id}</s>} ·{" "}
                      {x.evidence || t("Unverified", "未验证")}
                    </li>
                  ))}
                </ul>
              </section>
            )}
            {!offline && !failed && record?.ID === current.ID && record.Version === current.Version && (record.Outcomes?.length || record.Scope?.closed || (current.State==="done" && current.Criteria?.length)) ? (
              <OutcomeHistory card={record} />
            ) : null}
            {(current.Summary || current.Commit) && (
              <section className="detail-review">
                <h2>{t("Recorded evidence", "已记录的证据")}</h2>
                <p>{current.Summary}</p>
                <code>{current.Commit}</code>
              </section>
            )}
            </>}
            activity={<>
          {!editing && <aside id="task-activity" className="task-activity">
            <h2><HubIcon name="Activity" />{t("Activity & execution", "活动与执行")}</h2>
            {!offline && !draft && !failed && <ExecutionReview key={"review-"+project+current.ID} project={project} ticket={current.ID} logout={logout}/>}
            {!offline && !draft && !failed && <AutomationRuns key={project+current.ID} csrf={csrf} project={project} ticket={current.ID}/>}
            {!offline && !failed && record?.ID === current.ID && !current.Progress && !record.Activity?.length && (
              <p className="activity-empty">{t("No activity yet", "暂无活动记录")}</p>
            )}
            {!modern && current.Progress && (
              <>
                <h2>{t("Progress", "执行进度")}</h2>
                <p>{current.Progress}</p>
              </>
            )}
            {!offline && !failed && !draft && record?.ID === current.ID && record.Version === current.Version &&
              <HandoffPreview project={project} ticket={record.ID} ticketKey={record.Key} version={record.Version} csrf={csrf}/>}
            {!offline && !failed && record?.ID === current.ID && !!record.Sessions?.length && (
              <details className="detail-review session-list">
                <summary>{t("Linked sessions", "关联会话")} · {record.Sessions.length}</summary>
                <SessionObservations project={project}>{label=>record.Sessions!.map(session => (
                  <TicketSession observation={label(session.ID,session.Ended)} key={session.ID} session={session} card={record} project={project} csrf={csrf} />
                ))}</SessionObservations>
              </details>
            )}
            {record?.ID === current.ID && !!record.Activity?.length && (
              <ActivityLog lines={record.Activity} />
            )}
            {!offline && !failed && !current.Archived && current.State === "todo" &&
              record?.ID === current.ID && record.Version === current.Version &&
              <WorkEstimate key={current.ID} card={record} />}
            {!current.Archived && (
              <AssistantReview key={"assistant-"+project+current.ID} csrf={csrf} project={project} ticket={current.ID} />
            )}
          </aside>}
            </>}
          />
        )}
      </Modal>
    </div>
  );
}
function CloseAsIs({ticket,csrf,project,closed}:{ticket:Card;csrf:string;project:string;closed:(card:Card)=>void}) {
  const [note,write]=useState(""), [busy,wait]=useState(false), [error,warn]=useState("");
  const remaining=ticket.Scope?.items?.filter(x=>!x.evidence) ?? [];
  const [version]=useState(ticket.Version);
  async function stop(){
    if (busy || version!==ticket.Version) return;
    wait(true);warn("");
    try {
      const result=await fetch("/app/board/workspace",{
        method:"POST",headers:{"Content-Type":"application/json","X-CSRF-Token":csrf},
        body:JSON.stringify({Action:"stop",Project:project,ID:ticket.ID,Version:version,Note:note})
      }).catch(()=>null);
      const response=await fetch(url+"/"+project+"/"+ticket.ID,{cache:"no-store",redirect:"error"});
      if(!response.ok) throw Error();
      const [next]:Card[]=await response.json();
      if(next?.ID===ticket.ID && next.State==="cancelled" && next.Version>version){
        closed(next);return;
      }
      warn(result?.status===403?t("Access denied","无权关闭任务"):t("Task not closed. Check permissions and the latest version.","任务未关闭，请核对权限和最新版本。"));
    } catch { warn(t("Result unknown. Check the task before retrying.","关闭结果未知，重试前请核对任务。")); }
    finally {wait(false)}
  }
  return <details className="detail-review">
    <summary>{t("Close as-is","按现状关闭")}</summary>
    <strong>{ticket.Key} · {ticket.Title}</strong>
    <p>{t("Cancel this task only. Checks are preserved, not passed. Hub tracking stops, external processes may continue.","仅取消此任务，保留已有记录，不计为验收通过。仅停止 Hub 执行记录，外部进程可能仍在运行。")}</p>
    <p>{t("Still unverified","尚未核验")} · {remaining.length}</p>
    <ul>{remaining.map(x=><li key={x.id}>{x.text||x.id}</li>)}</ul>
    <label>{t("Note (optional)","说明（选填）")}<textarea value={note} disabled={busy} onChange={e=>write(e.target.value)}/></label>
    {error && <p role="alert">{error}</p>}
    {version!==ticket.Version && <p role="alert">{t("Changed. Reopen this task.","任务已变化，请重新打开详情。")}</p>}
    <button className="danger" disabled={busy || version!==ticket.Version} onClick={stop}>{busy?t("Checking…","核对中…"):t("Confirm closure","确认按现状关闭")}</button>
    <button disabled={busy} onClick={e=>e.currentTarget.closest("details")!.open=false}>{t("Cancel","取消")}</button>
  </details>
}

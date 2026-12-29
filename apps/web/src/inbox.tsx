import {useConnection} from "./live";
import { FileLibrary } from "./file-library";
import { useEffect, useLayoutEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { Bell, X, Settings, Inbox as InboxIcon, CircleAlert } from "lucide-react";
import { language, t } from "./pwa-language";
import { boardRoute } from "./board-route";
import { Preferences, type Pref } from "./notice-settings";
import "./centre.css";

export type Notice = {
  id: string;
  revision: number;
  source: string;
  title: string;
  message: string;
  type: string;
  priority: string;
  updated: number;
  read: number;
  acknowledged: number;
  dismissed: number;
  state: string;
  project?: string;
  ticket?: string;
  result?: boolean;
  actions: { id: string; label: string }[];
  outcome?: string;
  expires_at: string;
};
type Group = Notice & { members: Notice[] };
export type RequestJSON = (name: string, body?: unknown) => Promise<any>;
function grouped(items: Notice[]) {
  const result = new Map<string, Group>();
  for (const n of items) {
    const key =
      n.ticket && n.project && n.type.endsWith(".progress") && !n.actions.length
        ? JSON.stringify([n.source, n.project, n.ticket])
        : n.id;
    const existing = result.get(key);
    if (existing) existing.members.push(n);
    else result.set(key, { ...n, members: [n] });
  }
  return [...result.values()];
}
function pending(n: Notice) {
  return (
    !n.acknowledged &&
    (n.actions.length > 0 ||
      n.priority === "high" ||
      /block|approval|decision|acceptance|authorization/.test(n.type))
  );
}
const tabs = [
  t("All", "全部"),
  t("Unread", "未读"),
  t("Needs action", "待处理"),
  t("History", "历史"),
];
export type NoticeIssue = "disabled" | "expired" | "denied" | "unknown";
export type NoticeStatus = {count?:number; checked?:number; issue?:NoticeIssue; retry?:()=>void};
export function NoticeSummary({status}:{status:NoticeStatus}) {
  const {count,checked,issue,retry}=status;
  if(issue==="disabled")return null;
  if(issue==="unknown")return <div role="status">
    {t("Could not load notifications","通知未能加载")}{" "}
    <button onClick={retry}>{t("Retry notifications","重试通知")}</button>
    {checked && <small>{t("Last checked","上次核对")} · {new Date(checked).toLocaleString(language())} · {t("Needs action","待处理")} {count}</small>}
  </div>;
  if(issue)return <small>{noticeHint(issue)}</small>;
  return <button onClick={()=>window.dispatchEvent(new Event("witchup-pending"))}>
    {t("Actionable notices","待处理通知")} · {count ?? t("Checking…","正在核对…")}
  </button>;
}
export function noticeHint(issue:NoticeIssue) {
  switch(issue) {
    case "disabled": return t("Notifications are off. Use the board for tasks or ask the administrator to enable Messenger for reminders.","通知未启用。可在看板查看任务，需要提醒时请联系管理员启用 Messenger。");
    case "expired": return t("Session expired. Sign in to Hub again.","登录已过期，请重新登录 Hub。");
    case "denied": return t("No notification access. Check your account or contact the administrator.","没有通知访问权限，请核对账号或联系管理员授权。");
    default: return t("Notifications unavailable. Retry.", "通知暂不可用，请重试。");
  }
}
export function Inbox({
  csrf,
  attention,
}: {
  csrf: string;
  attention?: (status:NoticeStatus) => void;
}) {
  const connection=useConnection();
  const [loaded,mark]=useState(false),[batch,report]=useState(""), [failed,setRetry]=useState<{rows:Notice[];action:string;choice?:string|number}>();
  const settingsGuard = useRef<{ canDismiss: () => boolean }>(null);
  const canDismiss = () => !busy && (settingsGuard.current?.canDismiss() ?? true);
  const dialog = useRef<HTMLDialogElement>(null),
    bell = useRef<HTMLButtonElement>(null);
  const [active, set] = useState<Notice[]>([]),
    [past, history] = useState<Notice[]>([]),
    [tab, view] = useState(0),
    [settings, configure] = useState(false),
    [issue, warn] = useState<NoticeIssue>(),
    [busy, wait] = useState(false),
    [names, projects] = useState<Record<string, string>>({});
  const [initial, preferences] = useState<Pref>();
  const error = issue && noticeHint(issue);
  const [settingsError, settingsFailed] = useState(false);
  const [historyError, historyFailed] = useState(false);
  const [historyLoaded, historyReady] = useState(false);
  const [loadingHistory, readingHistory] = useState(false);
  const historyVersion = useRef(0);
  const lastChecked=useRef<NoticeStatus>({});
  const returnScroll = useRef<number | null>(null);
  // The dialog opens before its async rows exist. Restore once the drawer
  // has rendered the refreshed list, history and project names.
  useLayoutEffect(() => {
    if (returnScroll.current === null || !dialog.current?.open) return;
    dialog.current.scrollTop = returnScroll.current;
    returnScroll.current = null;
  }, [names]);
  const service=useRef<(issue?:NoticeIssue)=>void>(()=>{});
  const generation = useRef(0),
    popups = useRef(new Map<string, { rev: number; popup: Notification }>());
  const request: RequestJSON = async (name, body) => {
    const response = await fetch("/app/messenger/" + name, {
      method: body ? "POST" : "GET",
      signal: AbortSignal.timeout(8000),
      cache: "no-store",
      redirect: "error",
      ...(body
        ? {
            headers: {
              "X-CSRF-Token": csrf,
              "Content-Type": "application/json",
            },
            body: JSON.stringify(body),
          }
        : {}),
    });
    if (!response.ok) throw Error(response.status===503 && response.headers.get("X-WuMode-Messenger")==="disabled" ? "disabled" : String(response.status));
    return response.json();
  };
  async function loadHistory() {
    const version=++historyVersion.current;
    readingHistory(true);
    try {
      const archive=await request("history");
      if(version!==historyVersion.current)return;
      if(!Array.isArray(archive))throw Error();
      history(archive);
      historyReady(true);
      historyFailed(false);
    } catch {
      if(version===historyVersion.current){history([]);historyReady(false);historyFailed(true)}
    } finally {
      if(version===historyVersion.current)readingHistory(false);
    }
  }
  async function refresh(onlyActive=false) {
    const version = ++generation.current;
    try {
      const rows = await request("active");
      if (version !== generation.current) return;
      if (!Array.isArray(rows)) throw Error();
      service.current();
      set(rows);mark(true);
      lastChecked.current={count:grouped(rows.filter(pending)).length,checked:Date.now()};
      attention?.(lastChecked.current);
      warn(undefined);
      if (onlyActive) return;
      if (dialog.current?.open) {
        void loadHistory();
        void fetch("/app/board", { cache: "no-store" }).then(r=>r.ok?r.json():[])
          .then(available=>{
            if(version===generation.current)projects(Object.fromEntries(
              available.map((p: { ID: string; Name: string }) => [p.ID, p.Name]),
            ));
          }).catch(()=>{if(version===generation.current)projects({})});
      }
      if (globalThis.Notification?.permission === "granted") {
        const notices: Notice[] = await request("desktop").catch(()=>[]);
        if(!Array.isArray(notices))return;
        if (version !== generation.current) return;
        for (const [id, entry] of popups.current)
          if (!notices.some((n) => n.id === id && n.revision === entry.rev)) {
            entry.popup.close();
            popups.current.delete(id);
          }
        for (const n of notices)
          if (
            !popups.current.has(n.id) &&
            Date.parse(n.expires_at) > Date.now()
          ) {
            try {
              const popup = new Notification(n.title, {
                body: n.message,
                tag: "witchup_" + n.id,
              });
              popups.current.set(n.id, { rev: n.revision, popup });
            } catch {}
          }
      }
    } catch(e) {
      if(version!==generation.current)return;
      mark(false);
      const code=(e as Error).message;
      const reason=code==="401"?"expired":code==="403"?"denied":code==="disabled"?"disabled":"unknown";
      service.current(reason);
      if(reason!=="unknown"){
        historyVersion.current++;
        historyReady(false);readingHistory(false);historyFailed(false);
        set([]);history([]);projects({});setRetry(undefined);report("");
      }
      // A stream refresh can fail while preferences are being edited.
      // Keep that independent form mounted until the user dismisses it.
      if(reason!=="unknown")lastChecked.current={};
      attention?.({...lastChecked.current,issue:reason,retry:()=>void refresh(true)});
      warn(reason);
      for (const entry of popups.current.values()) entry.popup.close();
      popups.current.clear();
    }
  }
  function open(index = 0) {
    if (settingsGuard.current && !settingsGuard.current.canDismiss()) return false;
    configure(false);
    view(index);
    if (!dialog.current?.open) dialog.current?.showModal();
    void refresh();
    return true;
  }
  useEffect(() => {
    lastChecked.current={};
    mark(false);set([]);history([]);report("");setRetry(undefined);attention?.({});
    let stopped=false, socket: WebSocket | undefined, retry=0, handshake=0, failures=0, streamFailures=0;
    const visible=()=>!stopped && !document.hidden && navigator.onLine;
    function disconnect(){
      clearTimeout(retry);
      clearTimeout(handshake);
      const current=socket;
      socket=undefined;
      current?.close();
    }
    function backoff(stream=true){
      disconnect();
      if(!visible() || (!stream && failures>=3))return;
      const delay=3000 * 2**(stream?streamFailures++:failures++);
      retry=window.setTimeout(()=>{if(visible()) void refresh()},delay);
    }
    // Only a successful active read can authorize a subscription. Board
    // sync and its fallback polling never start a Messenger connection.
    service.current=(issue)=>{
      clearTimeout(retry);
      if(!visible() || issue){
        if(issue==="unknown")backoff(false);
        else disconnect();
        return;
      }
      failures=0;
      if(socket && socket.readyState<2)return;
      if(!window.WebSocket || streamFailures>=3){
        retry=window.setTimeout(()=>{if(visible()) void refresh()},30000);
        return;
      }
      try {socket = new WebSocket(
        (location.protocol === "https:" ? "wss://" : "ws://") +
          location.host +
          "/app/messenger/stream",
      );
      }catch {backoff();return}
      const current=socket;
      handshake=window.setTimeout(()=>{if(socket===current)backoff()},12000);
      socket.onmessage = (e) => {
        if(stopped||socket!==current)return;
        if (e.data === "refresh") {
          clearTimeout(handshake);
          streamFailures=0;
          void refresh();
        }
      };
      socket.onclose = () => {
        if(stopped||socket!==current)return;
        backoff();
      };
    };
    const show = () => open(2);
    const openSettings = () => {
      if (open()) void options();
    };
    const push = (e: MessageEvent) => {
      if (e.data === "witchup-inbox") open();
    };
    const resync = () => {
      if(!visible()){disconnect();return}
      streamFailures=0;
      failures=0;
      clearTimeout(retry);
      void refresh();
    };
    const channel=new BroadcastChannel("wumode-notice-preferences");
    channel.onmessage=resync;
    window.addEventListener("offline",disconnect);
    window.addEventListener("witchup-notice-settings", openSettings);
    window.addEventListener("witchup-pending", show);
    window.addEventListener("online", resync);
    navigator.serviceWorker?.addEventListener?.("message", push);
    const sourcePage = location.hash.split("?")[0];
    const restore = () => {
      // popstate precedes the router's hashchange. Leave a different page's
      // return position for its own Inbox to consume when it mounts.
      if (location.hash.split("?")[0] !== sourcePage) return;
      const saved = window.history.state?.noticePosition;
      if (saved && !dialog.current?.open && open(saved.tab)) {
        returnScroll.current = saved.y;
        window.history.replaceState({...window.history.state, noticePosition: undefined}, "");
      }
    };
    window.addEventListener("popstate",restore);
    if(window.history.state?.noticePosition)restore();
    else if (location.hash === "#notifications") {
      window.history.replaceState(null, "", "#home");
      open();
    } else resync();
    document.addEventListener("visibilitychange", resync);
    return () => {
      stopped = true;window.removeEventListener("popstate",restore);
      generation.current++;
      historyVersion.current++;
      window.removeEventListener("witchup-notice-settings", openSettings);
      window.removeEventListener("witchup-pending", show);
      window.removeEventListener("online", resync);
      navigator.serviceWorker?.removeEventListener?.("message", push);
      document.removeEventListener("visibilitychange", resync);
      window.removeEventListener("offline",disconnect);
      channel.close();
      service.current=()=>{};
      disconnect();
      for (const e of popups.current.values()) e.popup.close();
      popups.current.clear();
    };
  }, [csrf]);
  async function act(rows: Notice[], action: string, choice?: string | number) {
    if(busy || !loaded)return;
    wait(true);setRetry(undefined);report("");
    const ok:string[]=[],bad:Notice[]=[];
    const summary=()=>t("Confirmed","已确认")+" "+ok.length+"/"+rows.length+" · "+ok.join("、");
    try {
      for(const [i,n] of rows.entries()){
        report((i+1)+"/"+rows.length+" · "+n.title);
        try {
          await request("state",{id:n.id,revision:n.revision,action,choice});
          ok.push(n.title);
        } catch {bad.push(...rows.slice(i));break}
      }
      await refresh();
      if(bad.length){
        setRetry({rows:bad,action,choice});
      }
      report(summary()+(bad.length?t(" · Change unconfirmed. Check the latest state. "," · 更改未确认，请核对最新状态。 ")+bad.map(n=>n.title).join("、"):"")+
        (action==="respond"?t(" · A receipt alone does not confirm execution."," · 收到回执不代表业务执行成功。"):""));
    } finally {wait(false)}
  }
  const retryRows=failed?.rows.filter(old=>active.some(n=>n.id===old.id && n.revision===old.revision &&
    (failed.action!=="read"||!n.read) && (failed.action!=="unread"||n.read) &&
    (failed.action!=="acknowledged"||!n.acknowledged)))||[];
  async function options() {
    wait(true);
    configure(true);
    settingsFailed(false);
    if(!settingsGuard.current)preferences(undefined);
    try {
      const prefs = await request("preferences");
      if(!prefs || typeof prefs!=="object" || Array.isArray(prefs))throw Error();
      preferences(prefs);
    } catch {
      settingsFailed(true);
    } finally {
      wait(false);
    }
  }
  const unread = active.filter((n) => !n.read);
  const items = grouped(
    tab === 3
      ? past
      : tab === 2
        ? active.filter(pending)
        : tab === 1
          ? unread
          : active,
  );
  const day = (n: Notice) =>
    n.updated
      ? new Date(n.updated * 1000).toLocaleDateString(language(), {
          month: "short",
          day: "numeric",
          year: "numeric",
        })
      : t("Earlier", "此前");
  const count = loaded ? grouped(unread).length : 0;
  const stale=!loaded||connection!=="connected";
  const status=!loaded?t("Notifications unconfirmed","通知待核对"):t("Live updates interrupted · showing last results","实时连接中断 · 当前为上次结果");
  return (
    <>
      <button
        type="button"
        ref={bell}
        className="notice-bell"
        onClick={() => open()}
        title={error || (stale?status:undefined)} data-stale={stale}
        aria-label={t("Notifications", "通知") + (count ? " · " + count : "")}
        aria-haspopup="dialog"
      >
        <Bell size={19} aria-hidden="true" />
        {count > 0 && <b>{count}</b>}
        {stale && issue!=="disabled" && <CircleAlert className="notice-warning" size={14} aria-hidden />}
      </button>
      {createPortal(
        <dialog closedby={busy ? "closerequest" : "any"} aria-busy={busy}
          className="notice-drawer"
          onCancel={(event) => { if (!canDismiss()) event.preventDefault(); }}
          ref={dialog}
          onClose={() => {
            returnScroll.current = null;
            configure(false);
            bell.current?.focus();
          }}
          aria-label={t("Notifications", "通知")}
        >
          <header>
            <strong>
              {settings
                ? t("Settings / Notifications", "设置 / 通知")
                : t("Notifications", "通知")}
            </strong>
            {settings ? (
              <button
                onClick={() => {
                  if (!canDismiss()) return;
                  configure(false);
                  void refresh();
                }}
              >
                {t("Back", "返回")}
              </button>
            ) : (
              <button
                aria-label={t("Notification settings", "通知设置")}
                disabled={busy || !!issue && issue!=="unknown"}
                onClick={options}
              >
                <Settings size={18} />
              </button>
            )}
            <button
              aria-label={t("Close notifications", "关闭通知")}
              onClick={() => { if (canDismiss()) dialog.current?.close(); }}
            >
              <X size={20} />
            </button>
          </header>
          {stale && !error && <p role="status">{status}</p>}
          {batch && <p role="status">{batch}</p>}
          {failed && loaded && !!retryRows.length && <button disabled={busy} onClick={()=>{
            if(failed.action==="respond"&&!confirm(retryRows[0].title+" · "+retryRows[0].message+" · "+failed.choice+" · "+t("Resubmit this decision?","再次提交决定？")))return;
            void act(retryRows,failed.action,failed.choice);
          }}>{t("Retry unconfirmed","仅重试未确认项")} · {retryRows.length}</button>}
          {settings && settingsError && <p role="alert">
            {t("Settings unavailable", "无法读取设置")}{" "}
            <button disabled={busy} onClick={options}>{t("Retry","重试")}</button>
          </p>}
          {!settings && tab===3 && historyError && <p role="alert">
            {t("History unavailable","无法读取通知历史")}{" "}
            <button disabled={busy||loadingHistory} onClick={()=>void loadHistory()}>{t("Retry","重试")}</button>
          </p>}
          {!settings && (tab!==3 || issue!=="unknown") && error && (
            <p role={issue==="disabled"?"status":"alert"}>
              {error}{" "}
              {issue==="unknown" && <button onClick={() => void refresh(true)}>
                {t("Retry", "重试")}
              </button>}
            </p>
          )}
          {settings ? initial ? (
            <Preferences
              ref={settingsGuard}
              initial={initial}
              request={request}
              names={names}
              events={[...new Set([...active, ...past].map((n) => n.type))]}
              saved={() => {
                const channel=new BroadcastChannel("wumode-notice-preferences");
                channel.postMessage("saved");
                channel.close();
              }}
            />
          ) : busy && <p role="status">{t("Loading settings…","正在读取设置…")}</p> : (
            <>
              <nav>
                {tabs.map((name, i) => (
                  <button
                    key={i}
                    disabled={i===3 && !!issue && issue!=="unknown"}
                    aria-pressed={tab === i}
                    onClick={() => {
                      view(i);
                      if(i===3 && !loadingHistory && !historyError && !historyLoaded)void loadHistory();
                    }}
                  >
                    {name}
                  </button>
                ))}
              </nav>
              {unread.length > 0 && tab !== 3 && (
                <button disabled={busy || !loaded} title={unread.map(n=>n.title).join(" · ")} onClick={() => act(unread, "read")}>
                  {t("Mark all read", "全部已读")}
                </button>
              )}
              {tab===3 && !historyLoaded && !historyError && loadingHistory && <p role="status">{t("Loading history…","正在读取通知历史…")}</p>}
              {(tab===3 ? historyLoaded && !historyError : loaded && !error) && !items.length && (
                <div className="notice-empty" role="status">
                  <InboxIcon size={28} aria-hidden />
                  <p>{t("No notifications here", "暂无通知")}</p>
                  {tab !== 0 && <button onClick={()=>view(0)}>{t("View all notifications","查看全部通知")}</button>}
                </div>
              )}
              {items.map((n, i) => {
                const link = n.project
                  ? boardRoute(n.project, { ticket: n.ticket })
                  : undefined;
                const fresh = n.members.filter((m) => !m.read);
                return (
                  <div key={n.id}>
                    {(!i || day(n) !== day(items[i - 1])) && <h3>{day(n)}</h3>}
                    <article data-new={!!fresh.length && tab !== 3}>
                    {!!fresh.length && tab!==3 && <small>{t("Unread","未读")} · {fresh.length}</small>}
                      <small>
                        {n.project
                          ? (names[n.project] || n.project) + " · "
                          : ""}
                        {n.source}{" "}
                        {n.updated &&
                          new Date(n.updated * 1000).toLocaleTimeString(
                            language(),
                            { hour: "2-digit", minute: "2-digit" },
                          )}
                      </small>
                      <h4>
                        {n.title}{" "}
                        {n.members.length > 1 && "×" + n.members.length}
                      </h4>
                      <p>{n.message}</p>
                      {n.project && /^[0-9a-f-]{36}$/i.test(n.id) && <FileLibrary project={n.project} csrf={csrf} target={n.id} kind="messenger" />}
                      {n.members.length > 1 && (
                        <details>
                          <summary>{t("Previous updates", "此前进展")}</summary>
                          {n.members.slice(1).map((m) => (
                            <p key={m.id}>{m.message}</p>
                          ))}
                        </details>
                      )}
                      {link && (
                        <a
                          href={link}
                          onClick={(e) => {
                            window.history.replaceState({...window.history.state,noticePosition:{tab,y:dialog.current?.scrollTop||0}},"");
                            dialog.current?.close();
                            if (location.hash.startsWith("#board")) {
                              e.preventDefault();
                              location.assign(link);
                              location.reload();
                            }
                          }}
                        >
                          {n.result
                            ? t("View result", "查看成果")
                            : n.ticket
                              ? t("Open task", "查看任务")
                              : t("Open project", "查看项目")}
                        </a>
                      )}
                      {tab === 3 ? (
                        <small>
                          {n.dismissed
                            ? t("Archived", "已归档")
                            : (
                                {
                                  active: t("Active", "有效"),
                                  resolved: t("Resolved", "已解决"),
                                  decided: t("Decided", "已决定"),
                                  cancelled: t("Cancelled", "已取消"),
                                  expired: t("Expired", "已过期"),
                                } as Record<string, string>
                              )[n.state] || n.state}{" "}
                          {n.outcome &&
                            ((
                              {
                                executed: t("Executed", "已执行"),
                                rejected: t("Rejected", "已拒绝"),
                                failed: t("Failed", "失败"),
                                unknown: t("Unknown", "未知"),
                                snoozed: t("Snoozed", "稍后提醒"),
                                ignored: t("Ignored", "已忽略"),
                              } as Record<string, string>
                            )[n.outcome] ||
                              n.outcome)}
                        </small>
                      ) : (
                        <fieldset disabled={busy || !loaded}>
                          <button
                            onClick={() =>
                              act(
                                fresh.length ? fresh : n.members,
                                fresh.length ? "read" : "unread",
                              )
                            }
                          >
                            {fresh.length
                              ? t("Mark read", "已读")
                              : t("Mark unread", "标为未读")}
                          </button>
                          <button
                            onClick={() => act(n.members, "snooze", 15)}
                            disabled={n.members.some(
                              (m) =>
                                Date.parse(m.expires_at) <= Date.now() + 900000,
                            )}
                          >
                            {t("Remind in 15 min", "15 分钟后提醒")}
                          </button>
                          <button onClick={() => act(n.members, "dismissed")}>
                            {t("Archive", "归档")}
                          </button>
                          {!n.acknowledged && (
                            <button
                              onClick={() => act(n.members, "acknowledged")}
                            >
                              {t("Acknowledge", "确认收到")}
                            </button>
                          )}
                          {n.actions.map((a) => (
                            <button
                              key={a.id}
                              disabled={Date.parse(n.expires_at)<=Date.now()}
                        onClick={()=>{
                          const target=[n.title,n.source,n.project,n.ticket,n.type,"v"+n.revision].filter(Boolean).join(" · ");
                          if(confirm(target+"\n"+n.message+"\n"+t("Send this decision to the requester? It may trigger the requested action.","将此决定发送给请求方，可能触发上述业务操作。确认提交？")+" "+a.label))
                            void act([n], "respond", a.id);
                        }}
                            >
                              {a.label}
                            </button>
                          ))}
                        </fieldset>
                      )}
                    </article>
                  </div>
                );
              })}
            </>
          )}
        </dialog>,
        document.body,
      )}
    </>
  );
}

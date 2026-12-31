import {useDraftGuard} from "./use-draft-guard";
import {useLive} from "./live";
import { HubIcon } from "./hub-icon";
import "../../../cmd/core/session-drafts.js";
import "../../../cmd/core/dialog-dismiss.js";
import "./dialog-lock";
declare global {
  interface Window {
    wumodeDrafts: {
      current(): string;
      expire(id: string): void;
      expired(): Promise<boolean>;
      track(id: string, callback: () => void): void;
      clear(id?: string): void;
      calendar(id: string): string;
    };
  }
}
import "../../../cmd/core/hub.css";
import "./calendar.css";
import "./schedule.css";
import { HubRail } from "./hub-rail";
import {simpleDates,summarizeRule} from "./calendar-rule";
import { useLayoutEffect, useEffect, useRef, useState } from "react";
import { PersonalAccess } from "./personal-access";
import { createRoot } from "react-dom/client";

import { boardRoute } from "./board-route";
const installed = location.pathname === "/app/";
if (installed) document.documentElement.classList.add("hub-next", "app-installed");

async function clearShell() {
  try {
    await caches.delete("wumode-shell-v2");
  } catch { /* The browser may not expose cache storage. */ }
}

type Session = { notebook?:string; current: string; csrf: string };
type Draft = { request?: string; project?: string; session: string; action: string; row: Entry };
type Entry = {
  ID: string;
  Occurrence: string | null;
  Version: number;
  SlotVersion: number;
  Kind: "event" | "personal_task" | "recurring_task" | "ticket";
  Title: string;
  Start: string;
  End: string;
  Zone: string;
  Rule: string;
  Original: string;
  Status: string;
  Delivery?: string;
  DeliveryDetail?: {
    channel: string;
    consumer: string;
    last_attempt?: {outcome: string; receipt?: string; started_at: string} | null;
  };
  AllDay: boolean;
  Project: boolean;
};
import { zh, t } from "./pwa-language";
document.documentElement.lang = zh ? "zh-CN" : "en";
document.title=location.pathname.startsWith("/app/")?"WuMode Hub":t("Calendar","日历")+" · WuMode Hub";
const kinds = {
  event: t("Event", "事件"),
  personal_task: t("Calendar task", "日历任务"),
  recurring_task: t("Recurring", "重复任务"),
  ticket: t("Board task", "看板任务"),
};
const views = [
  t("Today", "今天"),
  t("Agenda", "日程"),
  t("Week", "周"),
  t("Month", "月"),
];
const date = (key: string) => new Date(key + "T12:00:00Z");
const iso = (d: Date) => d.toISOString().slice(0, 10);
function localToday() {
  const now = new Date();
  return iso(new Date(now.getTime() - now.getTimezoneOffset() * 60000));
}
function shift(key: string, n: number) {
  const d = date(key);
  d.setUTCDate(d.getUTCDate() + n);
  return iso(d);
}
function monday(key: string) {
  return shift(key, -((date(key).getUTCDay() + 6) % 7));
}
function label(key: string, options: Intl.DateTimeFormatOptions) {
  return date(key).toLocaleDateString(zh ? "zh-CN" : "en-GB", {
    ...options,
    timeZone: "UTC",
  });
}
function fresh(day: string): Entry {
  return {
    ID: "00000000-0000-0000-0000-000000000000",
    Occurrence: null,
    Version: 0,
    SlotVersion: 0,
    Kind: "event",
    Title: "",
    Start: day + "T09:00",
    End: "",
    Zone: Intl.DateTimeFormat().resolvedOptions().timeZone || "UTC",
    Rule: "",
    Original: "",
    Status: "pending",
    AllDay: false,
    Project: false,
  };
}
const keyOf = (r: Entry) => r.Occurrence || r.ID;
type Adopt = (saved: Entry | null) => void;
function Editor({
  pendingReminder,
  defaultZone,
  scope,
  ticketProject,
  changed,
  entry,
  save,
  close,
  error,
  busy,
}: {
  scope: string;
  defaultZone: string;
  pendingReminder: boolean;
  ticketProject: string;
  entry: Entry;
  changed: () => void;
  save: (action: string, row: Entry, adopt?: Adopt) => void;
  close: () => void;
  error: string;
  busy: boolean;
}) {
  const [r, set] = useState(entry);
  // Keep the inactive inputs local to this editor. Only the active mode is submitted.
  const times = useRef(new Map<string, Pick<Entry, "Start" | "End">>());
  const end = useRef<HTMLInputElement>(null);
  const zone = useRef<HTMLInputElement>(null);
  const rules = ["FREQ=DAILY","FREQ=WEEKLY","FREQ=MONTHLY"];
  const [custom,advanced] = useState(!rules.includes(entry.Rule) && !!entry.Rule);
  const raw=useRef<string|null>(null);
  const lastRule=useRef(entry.Rule||rules[0]);
  const ruleText=custom ? summarizeRule(r.Rule||'',r.Start,!!r.AllDay) : '';
  const ruleInput=useRef<HTMLInputElement>(null);
  const zones = ["UTC",...Intl.supportedValuesOf("timeZone")];
  const reversed = r.Kind==="event" && !!r.End && !!r.Start &&
    Date.parse(r.End+(r.AllDay?"T00:00":"")+"Z") <= Date.parse(r.Start+(r.AllDay?"T00:00":"")+"Z");
  const invalidZone = !r.Occurrence && r.Kind!=="ticket" && !validZone(r.Zone);
  function validZone(value:string){
    try { new Intl.DateTimeFormat("en",{timeZone:value}); return true; } catch { return false; }
  }
  const [unresolved, blockSave] = useState(false);
  const modified = useRef(false);
  const patch = (data: Partial<Entry>) => {
    modified.current = true;
    changed();
    set({ ...r, ...data });
  };
  function switchMode(kind: Entry["Kind"], allDay: boolean) {
    const key = (k: Entry["Kind"], day: boolean) => (k === "event" ? "event" : "task") + (day ? "-day" : "-time");
    times.current.set(key(r.Kind, r.AllDay), { Start: r.Start, End: r.End });
    const saved = times.current.get(key(kind, allDay));
    const date = r.Start.slice(0, 10);
    const start = allDay === r.AllDay ? r.Start : date + (allDay || !date ? "" : "T09:00");
    patch({
      Kind: kind, AllDay: allDay,
      Start: saved?.Start ?? start,
      End: kind === "event" ? saved?.End ?? "" : "",
      Rule: kind === r.Kind ? r.Rule : kind === "recurring_task" ? lastRule.current : "",
    });
  }
  const dialog = useRef<HTMLDialogElement>(null);
  useEffect(() => {
    dialog.current?.showModal();
  }, []);
  useEffect(()=>{
    const viewport=window.visualViewport;
    const resize=()=>dialog.current?.style.setProperty("--editor-height",(viewport?.height || innerHeight)+"px");
    resize();
    viewport?.addEventListener("resize",resize);
    return ()=>viewport?.removeEventListener("resize",resize);
  },[]);
  useEffect(()=>{
    if(error)dialog.current?.querySelector<HTMLElement>('[role="alert"]')?.scrollIntoView({block:"nearest"});
  },[error]);
  const [future, setFuture] = useState(false);
  const ticket = r.Kind === "ticket",
    slot = !!r.Occurrence;
  const action = ticket
    ? "due"
    : slot
      ? future
        ? "future"
        : "move"
      : r.Version
        ? "edit"
        : "create";
  const inputType = r.AllDay ? "date" : "datetime-local";
  const fmt = (s: string) => (r.AllDay ? s.slice(0, 10) : s);
  useDraftGuard(modified.current || busy,()=>!busy && confirm(t("Discard unsaved changes?", "放弃未保存的修改？")));
  const dismiss = () => {
    if (busy ? confirm(t("Save is pending. Close and check the result later?", "正在保存，关闭后需核对结果。仍要关闭？"))
      : !modified.current || confirm(t("Discard unsaved changes?", "放弃未保存的修改？"))) close();
  };
  const canChange = !slot || entry.Status === "pending";
  return (
    <dialog className="calendar-editor" aria-busy={busy} closedby={busy ? "closerequest" : "any"} ref={dialog} onCancel={(event) => {
      event.preventDefault();
      dismiss();
    }} aria-labelledby="editor-title">
      <form
        onSubmit={(e) => {
          e.preventDefault();
          if (unresolved || busy) return;
          if(reversed || invalidZone){(reversed?end:zone).current?.focus();return;}
          if(r.Kind==="recurring_task"&&(!slot||future)&&custom&&!ruleText){ruleInput.current?.focus();return}
          save(action, r, saved => {
            if (!saved) blockSave(true);
            else set(latest => ({...latest, ID: saved.ID, Version: saved.Version}));
          });
        }}
      >
        <header>
          <h2 id="editor-title">
            {ticket ? t("Set due date", "设置截止日期") : r.Version ? t("Edit entry", "编辑日程") : t("New entry", "新建日程")}
          </h2>
          <button type="button" onClick={dismiss} aria-label={t("Close", "关闭")}>
            <HubIcon name="X" />
          </button>
        </header>
        {installed && (ticket || slot) && <p>{t('Calendar scope','日历范围')} · {ticket || r.Project ? scope : t("Personal","个人")}</p>}
        {!r.Version && (
          <label>
            {t("Type", "类型")}
            <select
              disabled={busy}
              value={r.Kind}
              onChange={(e) => switchMode(e.target.value as Entry["Kind"], r.AllDay)}
            >
              {(["event", "personal_task", "recurring_task"] as const).map(
                (k) => (
                  <option key={k} value={k}>
                    {kinds[k]}
                  </option>
                ),
              )}
            </select>
          </label>
        )}
        {!ticket&&!slot&&<small>{t("Calendar entries stay in the calendar, even when assigned to a project. No board task will be created.","日程和日历任务只保存在日历中，选择项目也不会新建看板任务。")}</small>}
        {ticket ? (
          installed && ticketProject ? (
            <a className="calendar-link" href={boardRoute(ticketProject, {ticket:entry.ID})}>
              {entry.Title}
            </a>
          ) : (
            <strong>{entry.Title}</strong>
          )
        ) : slot ? (
          <details>
            <summary>{entry.Title}</summary>
            <label>
              {t("Series title", "系列标题")}
              <input
                value={r.Title}
                maxLength={200}
                onChange={(e) => patch({ Title: e.target.value })}
              />
            </label>
            <button
              type="button"
              disabled={busy || !r.Title.trim()}
              onClick={() => save("rename", r)}
            >
              {t("Rename series", "重命名系列")}
            </button>
          </details>
        ) : (
          <label>
            {t("Title", "标题")}
            <input
              required
              maxLength={200}
              value={r.Title}
              onChange={(e) => patch({ Title: e.target.value })}
            />
          </label>
        )}
        {!ticket && !slot && (
          <>
            <fieldset className="calendar-target">
              <legend>{t("Save to","保存到")}</legend>
              <label>
                <input type="radio" name="destination" checked={!r.Project} onChange={()=>patch({Project:false})}/>
                {t("Personal","个人")}
              </label>
              <label>
                <input type="radio" name="destination" checked={r.Project} onChange={()=>patch({Project:true})}/>
                {t("Project","项目")} · {scope}
              </label>
            </fieldset>
            <div className="pair">
            <label>
              <input
                type="checkbox"
                checked={r.AllDay}
                onChange={(e) => switchMode(r.Kind, e.target.checked)}
              />
              {t("All day", "全天")}
            </label>
            </div>
          </>
        )}
        {slot && canChange && (
          <label>
            {t("Apply to", "修改范围")}
            <select
              value={future ? "future" : "move"}
              onChange={(e) => {
                const all = e.target.value === "future";
                changed();
                setFuture(all);
                patch({
                  Start: all ? r.Original + r.Start.slice(10) : entry.Start,
                });
              }}
            >
              <option value="move">
                {t("Only this occurrence", "仅本次")}
              </option>
              <option value="future">
                {t("This and future occurrences", "本次及以后")}
              </option>
            </select>
          </label>
        )}
        {canChange && (
          <label>
            {ticket ? t("Due date", "截止日期") : t("Start", "开始")}
            <input
              required={!ticket}
              type={inputType}
              step="any"
              min={future ? r.Original + (r.AllDay ? "" : "T00:00") : undefined}
              max={
                future
                  ? r.Original + (r.AllDay ? "" : "T23:59:59.999")
                  : undefined
              }
              value={fmt(r.Start)}
              onChange={(e) => patch({ Start: e.target.value })}
            />
          </label>
        )}
        {r.Kind === "event" && (
          <label>
            {r.AllDay
              ? t("End date (exclusive)", "结束日期（不含当天）")
              : t("End", "结束")}
            <input
              type={inputType}
              step="any"
              ref={end} aria-invalid={reversed} aria-describedby={reversed?"end-error":undefined}
              value={fmt(r.End)}
              onChange={(e) => patch({ End: e.target.value })}
            />
            {reversed && <span id="end-error" role="alert">{t("End must be after start","结束时间必须晚于开始时间")}</span>}
          </label>
        )}
        {!ticket && !slot && (
          <label>
            {t("Time zone", "时区")}
            <input
              aria-label={t("Time zone", "时区")}
              required
              list="calendar-zones" ref={zone} aria-invalid={invalidZone} aria-describedby={invalidZone?"zone-error":undefined}
              value={r.Zone}
              onChange={(e) => patch({ Zone: e.target.value })}
            />
            <datalist id="calendar-zones">{zones.map(z=><option key={z} value={z}/>)}</datalist>
            <small>{defaultZone ? t("Workspace default","工作区默认时区") : t("Browser default","浏览器默认时区")} · {defaultZone || Intl.DateTimeFormat().resolvedOptions().timeZone || "UTC"}</small>
            {invalidZone && <span id="zone-error" role="alert">{t("Choose a valid time zone","请选择有效时区")}</span>}
          </label>
        )}
        {r.Kind === "recurring_task" && (!slot || future) && (
          <>
            <label>
              {t("Frequency","重复频率")}
              <select value={custom || !rules.includes(r.Rule)?"custom":r.Rule} onChange={e=>{
                const next=e.target.value;
                if(custom){
                  if(!rules.includes(r.Rule)&&!confirm(t("Use a simple frequency instead? The advanced draft stays available until you close.","改用普通频率保存？关闭前可切回高级规则恢复原文。")))return;
                  raw.current=r.Rule;
                }
                advanced(next==="custom");
                lastRule.current=next==="custom"?(raw.current??r.Rule):next;
                patch({Rule:lastRule.current});
              }}>
                <option value={rules[0]}>{t("Daily","每天")}</option>
                <option value={rules[1]}>{t("Weekly","每周")}</option>
                <option value={rules[2]}>{t("Monthly","每月")}</option>
                <option value="custom">{t("Advanced","高级规则")}</option>
              </select>
            </label>
            {custom?<><label>
              {t("Repeat rule", "重复规则")}
              <input
                required
                ref={ruleInput}
                aria-invalid={!ruleText}
                aria-describedby="rule-summary"
                list="rules"
                value={r.Rule}
                onChange={(e) => {lastRule.current=e.target.value;patch({ Rule: e.target.value })}}
              />
            </label>
            <datalist id="rules">
              {["DAILY", "WEEKLY", "MONTHLY"].map((f) => (
                <option key={f} value={"FREQ=" + f} />
              ))}
            </datalist>
            <p id="rule-summary" role={ruleText?"status":"alert"}>{ruleText||t("Check the rule and start date. Example: FREQ=WEEKLY;COUNT=4","请核对规则与开始日期。例如 FREQ=WEEKLY;COUNT=4")}</p></>:
              r.Start&&<p role="status">{t("Next three dates after start","开始日期之后的三次日期")} · {simpleDates(r.Start,r.Rule).join("、")}</p>}
            {future && (
              <small>
                {t(
                  "Keep the original date. Change the time or rule.",
                  "保留原日期，可修改时间或规则。",
                )}
              </small>
            )}
          </>
        )}
        {entry.Version > 0 &&
          !ticket &&
          !entry.AllDay &&
          entry.Status === "pending" &&
          !entry.Delivery && (
            <button
              type="button"
              disabled={busy}
              onClick={() => save(pendingReminder ? "checkReminder" : installed ? "notify" : "remind", entry)}
            >
              {pendingReminder ? t("Check reminder","核对提醒") : installed ? t("Notify me privately at saved start","按已保存时间发送私人通知") : t(
                "Queue test reminder at saved start",
                "按已保存时间加入测试提醒队列",
              )}
            </button>
          )}
        {entry.Delivery && entry.DeliveryDetail?.channel==="messenger" && <p role="status">{t("Event saved. Reminder record found. See the calendar for delivery status.","日程已保存，已查到提醒记录。可在日历查看投递状态。")}</p>}
        {busy && <p role="status">{t("Saving…","正在保存…")}</p>}
        {error && <p role="alert">{error}</p>}
        <footer>
          <button type="button" disabled={busy} onClick={dismiss}>{t("Cancel","取消")}</button>
          {!!r.Version && !ticket && (
            <button
              type="button"
              className="danger"
              disabled={busy}
              onClick={() => {
                if (
                  confirm(
                    slot
                      ? t("Delete every occurrence of “"+entry.Title+"”?", "删除“"+entry.Title+"”的全部日程？")
                      : t("Delete “"+entry.Title+"”?", "删除日程“"+entry.Title+"”？"),
                  )
                )
                  save("delete", entry);
              }}
            >
              {slot ? t("Delete series", "删除系列") : t("Delete", "删除")}
            </button>
          )}
          {canChange && (
            <button className="primary" disabled={busy || unresolved}>
              {t("Save", "保存")}
            </button>
          )}
        </footer>
      </form>
    </dialog>
  );
}

import { AutomationCenter } from "./automation-center";
import { Waza } from "./waza";
import { Ideas } from "./ideas";
import { Projects } from "./projects";
import { readSetup } from "./workspace-setup";
import { Home } from "./home";
import { Install, OwnerBoard } from "./owner-board.js";
import "./workspace.css";

function Calendar() {
  const [route, setRoute] = useState(location.hash);
  const pending = installed && route.split("?")[0] === "#pending";
  const home = installed && (pending || !route || route === "#home" || route==="#notifications");
  const automation = installed && route.split("?")[0]==="#automation";
  const waza = installed && (route === "#waza" || automation);
  const ideas=installed && (route==="#ideas"||route.startsWith("#ideas?"));
  const catalog=installed && (route==="#projects" || route==="#projects?settings=services");
  const onBoard =
    installed && (route === "#board" || route.startsWith("#board?") || home || catalog || ideas || waza);
  useLayoutEffect(() => {
    const page = home || ideas || waza ? "home-page" : onBoard ? "board-page" : "calendar-page";
    document.documentElement.classList.add(page);
    return () => document.documentElement.classList.remove(page);
  }, [home, ideas, waza, onBoard]);
  useEffect(() => {
    const change = (event:HashChangeEvent) => {
      if(location.hash==="#board?reviews=1" && event.oldURL && !new URL(event.oldURL).hash.startsWith("#board"))
        history.replaceState({...history.state,reviewReturn:true},"",location.href);
      setRoute(location.hash);
    };
    window.addEventListener("hashchange", change);
    return () => window.removeEventListener("hashchange", change);
  }, []);
  const [token, login] = useState("");
  const [session, identify] = useState<Session | null>(null);
  const [offline, disconnect] = useState(false);
  const [denied, deny] = useState(false);
  const [defaultZone, setZone] = useState("");
  useEffect(() => {
    if (!session || offline || catalog) return;
    const ctrl = new AbortController();
    const initial = location.hash;
    readSetup(ctrl.signal).then(({ preferences, has_projects }) => {
      if (ctrl.signal.aborted) return;
      setZone(preferences.zone);
      if (!has_projects && ["", "#home", "#board", "#calendar"].includes(initial) &&
          location.hash === initial && !sessionStorage.getItem("wu-setup-seen:" + session.current)) {
        sessionStorage.setItem("wu-setup-seen:" + session.current, "1");
        location.replace("#projects");
      }
      if (preferences.language && !localStorage.getItem("wumode-language"))
        localStorage.setItem("wumode-language", preferences.language);
    }).catch(() => { /* Keep the browser defaults if optional settings are unavailable. */ });
    return () => ctrl.abort();
  }, [session, offline, catalog]);
  function newEntry(day: string) {
    const row = fresh(day);
    return defaultZone ? { ...row, Zone: defaultZone } : row;
  }
  const [draft, keep] = useState<Draft | null>(null);
  const [preview, inspectEntry]=useState<Entry>();
  // Resolve the complete window before fetching. On Back, never ask the new
  // project for the previous view's dates while waiting on a route effect.
  const params = new URLSearchParams(route.split("?")[1]);
  const targetDay = params.get("day") || "";
  const validDay = /^\d{4}-\d{2}-\d{2}$/.test(targetDay) && Number.isFinite(date(targetDay).getTime()) && iso(date(targetDay)) === targetDay;
  const day = validDay ? targetDay : localToday();
  const view = /^[0-3]$/.test(params.get("view") || "") ? Number(params.get("view")) : params.has("entry") ? 0 : 1;
  const requestedFilter = params.get("filter");
  const filter = requestedFilter === "personal" || requestedFilter === "project" ? requestedFilter : "all";
  const [resolvedProject, resolveProject] = useState("");
  const source = useRef<HTMLElement | null>(null);
  const [entries, show] = useState<Entry[]>([]);
  const [edit, setEdit] = useState<Entry | null>(null);
  const editorRound = useRef(0);
  const revision = useRef(0);
  function open(row: Entry | null) {
    if(row && !preview) source.current = document.activeElement as HTMLElement | null;
    editorRound.current++;
    setEdit(row);
  }
  const [error, warn] = useState("");
  const [busy, wait] = useState(false);
  const [reload, refresh] = useState(0);
  const [loaded, setLoaded] = useState("");
  const [today, setToday] = useState(localToday);
  useEffect(() => {
    let timer: number;
    function update() {
      clearTimeout(timer);
      setToday(localToday());
      const now = new Date();
      const next = new Date(now.getFullYear(), now.getMonth(), now.getDate() + 1);
      timer = window.setTimeout(update, next.getTime() - now.getTime() + 50);
    }
    update();
    document.addEventListener("visibilitychange", update);
    window.addEventListener("focus", update);
    return () => {
      clearTimeout(timer);
      document.removeEventListener("visibilitychange", update);
      window.removeEventListener("focus", update);
    };
  }, []);
  const [ticketQuery, searchTickets] = useState("");
  const unscheduled = useRef<HTMLDetailsElement>(null);
  const first =
    view === 3
      ? monday(day.slice(0, 8) + "01")
      : view === 2
        ? monday(day)
        : day;
  const days = Array.from({ length: [1, 14, 7, 42][view] }, (_, i) =>
    shift(first, i),
  );

  const jump = useRef<URLSearchParams | null>(null);
  useEffect(() => {
    jump.current = null;
    inspectEntry(undefined);
    if (!route.startsWith("#calendar")) return;
    open(null);
    if(params.has("entry") && validDay) jump.current=params;
  }, [route]);
  const requestedKey = params.get("project") || "";
  useEffect(() => { searchTickets(""); }, [filter, requestedKey]);
  const projectKey = /^[a-f0-9-]{36}$/i.test(requestedKey) ? requestedKey : "";
  const [updates, background] = useState(0);
  const [projectError, setProjectError] = useState(false);
  const [catalogUpdates, catalogRefresh] = useState(0);
  const watching = !!(installed && session && !offline && !onBoard);
  useLive("projects", () => catalogRefresh(v => v + 1), !!edit || busy, watching);
  useLive("calendar board projects", () => background(v => v + 1), !!edit || busy, watching);
  const [choices, projects] = useState<{ ID: string; Name: string }[]>([]);
  useEffect(() => {
    if (!installed || !session || offline || onBoard) return;
    const c = new AbortController();
    fetch("/app/board", {
      cache: "no-store",
      redirect: "error",
      signal: c.signal,
    })
      .then((r) => {
        if (!r.ok) throw Error();
        return r.json();
      })
      .then(rows => {
        if (c.signal.aborted) return;
        projects(rows);
        setProjectError(false);
      })
      .catch(() => { if (!c.signal.aborted) setProjectError(true); });
    return () => c.abort();
  }, [onBoard, session, offline, catalogUpdates]);
  useEffect(() => {
    open(null);
  }, [projectKey, onBoard]);
  const ticketProject = projectKey || resolvedProject;
  const scope = choices.find(c => c.ID === ticketProject)?.Name || projectKey || t("Server default","服务端默认项目");
  const range=JSON.stringify([session?.current,first,projectKey]);
  const [received,mark]=useState(""), [readFail,failed]=useState(""), [receipt,reportSaved]=useState("");
  const requestKey = JSON.stringify([range,reload,updates,route]);
  const loading = loaded !== requestKey;
  useEffect(()=>{reportSaved("");warn("")},[range]);
  useLayoutEffect(() => {
    if (onBoard || loading || received !== range || location.hash !== route) return;
    const saved = history.state?.calendarPosition;
    if (!saved) return;
    if (unscheduled.current) unscheduled.current.open = saved.open;
    const trigger = document.querySelector<HTMLElement>('[data-cal-ticket="'+CSS.escape(saved.ticket)+'"]');
    (trigger || document.querySelector<HTMLElement>(".calendar-content .period button"))?.focus({preventScroll:true});
    window.scrollTo(0,saved.y);
    history.replaceState({...history.state,calendarPosition:undefined},"");
  }, [route, range, received, loading, onBoard]);
  useLayoutEffect(() => {
    if (edit || preview || onBoard || !source.current || params.has("entry")) return;
    const trigger = source.current;
    source.current = null;
    if (trigger.isConnected) trigger.focus({preventScroll:true});
    else document.querySelector<HTMLElement>(".calendar-content .top .primary")?.focus({preventScroll:true});
  }, [edit, preview, route, onBoard]);
  const auth: Record<string, string> = installed
    ? {}
    : { Authorization: "Bearer " + token };
  const unsynced = t("Unsynced draft", "未同步草稿");
  const drafts = window.wumodeDrafts;
  const draftKey = drafts.calendar(session?.current || "");
  function discard() {
    try { localStorage.removeItem(draftKey); } catch {}
    keep(null);
  }
  async function endSession(confirmed = false, report = () => true) {
    if (!confirmed && !(await drafts.expired())) {
      if (report()) warn(t("Access denied. Drafts kept.", "访问受限，草稿已保留。"));
      return;
    }
    drafts.clear(session?.current || drafts.current());
    await clearShell();
    // Keep the intended Hub route in the fragment, never in the login request.
    location.replace("/owner/#return="+encodeURIComponent(location.hash || "#home"));
  }
  useEffect(() => {
    if (!installed) return;
    if ("serviceWorker" in navigator)
      navigator.serviceWorker
        .register("/app/sw.js")
        .then(()=>navigator.serviceWorker.ready)
        .then(reg=>reg.active?.postMessage({kind:"language",language:zh?"zh":"en"}))
        .catch(() => warn(t("Offline mode unavailable", "离线模式不可用")));
    let retry: number | undefined;
    let delay = 800;
    let generation = 0;
    let request: AbortController | undefined;
    const down = () => {
      generation++;
      request?.abort();
      clearTimeout(retry);
      delay = 800;
      disconnect(true);
      retry = window.setTimeout(connect, delay);
    };
    let lastSession = "";
    async function connect() {
      const current = ++generation;
      clearTimeout(retry);
      request?.abort();
      request = new AbortController();
      try {
        const res = await fetch("/owner/sessions", {
          cache: "no-store", redirect: "error",
          signal: AbortSignal.any([request.signal, AbortSignal.timeout(10000)]),
        });
        if (current !== generation) return;
        if (res.status === 401) return void endSession(true);
        if (res.status === 403) {
          disconnect(true);
          deny(true);
          return;
        }
        if (!res.ok) throw Error();
        const active: Session = await res.json();
        if (current !== generation) return;
        if (lastSession && lastSession !== active.current)
          return location.reload();
        lastSession = active.current;
        drafts.track(active.current, () => {
          void clearShell();
          location.replace("/owner/");
        });
        identify(active);
        try {
          const key = drafts.calendar(active.current);
          const saved = localStorage.getItem(key);
          if (saved) {
            const pending: Draft = JSON.parse(saved);
            if (pending.session === active.current) keep(pending);
          }
        } catch { warn(t("Draft storage unavailable", "草稿存储不可用")); }
        delay = 800;
        deny(false);
        disconnect(false);
        refresh((n) => n + 1);
      } catch {
        if (current !== generation) return;
        disconnect(true);
        retry = window.setTimeout(connect, delay);
        delay = Math.min(30000, delay * 2);
      }
    }
    const online = () => void connect();
    window.addEventListener("offline", down);
    window.addEventListener("online", online);
    // A loopback or LAN Hub can be reachable without internet access.
    void connect();
    return () => {
      generation++;
      request?.abort();
      clearTimeout(retry);
      window.removeEventListener("offline", down);
      window.removeEventListener("online", online);
    };
  }, []);
  const fail = t(
    "Could not load the calendar. Try again.",
    "日历加载失败，请重试。",
  );
  useEffect(() => {
    if (installed ? !session || offline || onBoard : !token) return;
    const ctrl = new AbortController();
    if (received!==range) show([]);
    failed("");
    fetch((installed ? "/app/data/" : "/calendar/data?from=") + first, {
      headers: {
        ...auth,
        ...(projectKey && installed ? { "X-WuMode-Project": projectKey } : {}),
      },
      signal: ctrl.signal,
    })
      .then(async (res) => {
        if (res.status === 401) {
          if (installed) return endSession();
          login("");
          warn(t("Invalid access token", "访问令牌无效"));
          return;
        }
        if(ctrl.signal.aborted) return;
        if (!res.ok) {if([403,404].includes(res.status)){show([]);mark("")} throw Error();}
        const data: Entry[] = await res.json();
        if (ctrl.signal.aborted) return;
        const resolved = res.headers.get("X-WuMode-Project") || "";
        resolveProject(/^[a-f0-9-]{36}$/i.test(resolved) ? resolved : "");
        mark(range);
        show(data.sort((a, b) => a.Start.localeCompare(b.Start)));
        const target = jump.current;
        if (target && target.get("day") === day) {
          jump.current = null;
          const row = data.find(e => e.ID === target.get("entry") &&
            (e.Occurrence || "") === (target.get("occurrence") || ""));
          if (row) inspectEntry(row);
          else warn(t("Entry no longer available.", "这条日程已不可用。"));
        }
      })
      .catch(() => {
        if (!ctrl.signal.aborted) failed(requestKey);
      })
      .finally(() => {
        if (!ctrl.signal.aborted) setLoaded(requestKey);
      });
    return () => ctrl.abort();
  }, [first, token, reload, updates, session, offline, onBoard, projectKey, route]);
  const [unconfirmed, trackReminder] = useState<Set<string>>(new Set());
  const reminderKey=(row:Entry)=>[session?.current,projectKey,row.ID,row.Version,row.Occurrence,row.SlotVersion].join("/");
  async function save(Action: string, Row: Entry, adopt?: Adopt) {
    reportSaved("");
    const round = editorRound.current;
    const submitted = revision.current;
    const current = () => editorRound.current === round;
    if (busy) return;
    if (draft && edit === draft.row && (draft.project || "") !== projectKey) {
      warn(t("Reopen in the original project", "请在原项目中重新打开"));
      return;
    }
    if (installed && draft?.request && Action === "create" &&
        (edit !== draft.row || JSON.stringify(Row) !== JSON.stringify(draft.row))) {
      warn(t("Review or discard the unconfirmed entry first.", "请先核对或丢弃尚未确认的新增日程。"));
      return;
    }
    if (installed && session && (offline || !navigator.onLine)) {
      if (
        !["edit", "create"].includes(Action) ||
        Row.Kind === "recurring_task"
      ) {
        warn(t("Reconnect to perform this action.", "该操作需联网。"));
        return;
      }
      try {
        if (JSON.parse(localStorage.getItem(draftKey) || "null")?.request) {
          warn(t("Reconnect to resolve the pending entry.", "请联网确认待保存的日程。"));
          return;
        }
        if (
          localStorage.getItem(draftKey) &&
          !confirm(t("Replace the unsynced draft?", "替换未同步草稿？"))
        )
          return;
        const pending = {
          project: projectKey,
          session: session.current,
          action: Action,
          row: Row,
        };
        localStorage.setItem(draftKey, JSON.stringify(pending));
        keep(pending);
        finishEditing();
        warn("");
      } catch {
        warn(
          t(
            "No space for draft. Keep this window open.",
            "草稿未保存，请勿关闭窗口。",
          ),
        );
      }
      return;
    }
    let RequestID: string | undefined;
    if (installed && session && Action === "create") {
      try {
        const saved = localStorage.getItem(draftKey);
        if (saved !== (draft ? JSON.stringify(draft) : null) ||
            (draft && edit !== draft.row)) {
          warn(t("Reload and review the existing draft first.", "请刷新并先处理现有草稿。"));
          return;
        }
        RequestID = draft?.request || crypto.randomUUID();
        const pending = {project: projectKey, session: session.current,
          action: Action, row: Row, request: RequestID};
        localStorage.setItem(draftKey, JSON.stringify(pending));
        keep(pending);
        setEdit(Row);
      } catch {
        warn(t("Unable to store the draft. Nothing sent.", "无法保存草稿，尚未发送。"));
        return;
      }
    }
    function clearPending() {
      if (!RequestID) return;
      try {
        if (JSON.parse(localStorage.getItem(draftKey) || "null")?.request === RequestID) discard();
      } catch {
        // A confirmed creation still needs its returned identity if storage becomes unavailable.
      }
    }
    wait(true);
    warn("");
    const reminder = Action==="notify" || Action==="checkReminder";
    const unresolved=()=>{
      trackReminder(old=>new Set(old).add(reminderKey(Row)));
      warn(t("Event saved. Reminder unconfirmed. Check the original entry before taking further action.","日程已保存。暂时无法确认提醒是否设置成功，请核对原日程。"));
    };
    try {
      if(Action==="checkReminder"){
        const check=await fetch("/app/data/"+first,{cache:"no-store",redirect:"error",headers:projectKey?{"X-WuMode-Project":projectKey}:{}});
        if(!check.ok) throw Error();
        const rows: Entry[]=await check.json();
        if(!current())return;
        const match=rows.find(item=>reminderKey(item)===reminderKey(Row));
        if(!match?.Delivery || match.DeliveryDetail?.channel!=="messenger")return unresolved();
        trackReminder(old=>{const next=new Set(old);next.delete(reminderKey(Row));return next});
        setEdit({...Row,Delivery:match.Delivery,DeliveryDetail:match.DeliveryDetail});
        refresh(n=>n+1);
        return;
      }
      const res = await fetch(installed ? "/app/data" : "/calendar/data", {
        method: "POST",
        headers: {
          ...auth,
          ...(projectKey && installed
            ? { "X-WuMode-Project": projectKey }
            : {}),
          ...(session ? { "X-CSRF-Token": session.csrf } : {}),
          "Content-Type": "application/json",
        },
        body: JSON.stringify({ Action, Row, RequestID }),
      });
      if (installed && res.status === 401) return endSession(false, current);
      if (!current()) {
        if (RequestID && (res.ok || res.status === 422)) clearPending();
        if (res.ok || res.status === 409) refresh(n => n + 1);
        return;
      }
      if(reminder && !res.ok){
        if(res.headers.get("X-WuMode-Reminder")==="disabled")
          return warn(t("Event saved. Notifications are disabled in this workspace. No reminder was set.","日程已保存。此工作区未启用通知，未设置提醒。"));
        if(res.status===422)return warn(t("Event saved. Check that the reminder time is still in the future.","日程已保存。请检查提醒时间是否已过。"));
        if(res.status===403)return warn(t("Event saved. Check your notification permissions.","日程已保存，请核对通知权限。"));
        if(res.status===409)return warn(t("The event changed. Reopen it to check the reminder.","日程已变化，请重新打开核对提醒。"));
        return unresolved();
      }
      if (res.status === 409) {
        warn(
          t(
            "Changed on another device. Close and reopen to review the latest version.",
            "其他设备已修改。请关闭并重新打开，查看最新版本。",
          ),
        );
        refresh((n) => n + 1);
        return;
      }
      if (res.status === 422) {
        clearPending();
        warn(
          t(
            "Check the dates, time zone and repeat rule.",
            "请检查日期、时区和重复规则。",
          ),
        );
        return;
      }
      if (!res.ok) throw Error();
      mark("");
      if (RequestID) clearPending();
      else if (draft && edit === draft.row && Action === draft.action) discard();
      if (revision.current === submitted) {
        finishEditing();
        reportSaved(reminder?t("Event saved. Reminder queued.","日程已保存，提醒已加入队列。"):Action==="due"
          ? Row.Start ? t("Due date saved · ", "已设置截止日期 · ")+Row.Start : t("Due date removed", "已移除截止日期")
          : Action==="complete"?t("Completed. Personal tasks can be reopened in this list.","已完成。个人任务可在列表中重新打开。"):Action==="reopen"?t("Reopened","已重新打开"):t("Saved","已保存"));
      }
      else {
        const [ID, version] = (res.headers.get("X-WuMode-Entry") || "").split(":");
        const Version = Number(version);
        if (adopt && (Action === "create" || Action === "edit")) {
          if (!ID || !Number.isSafeInteger(Version) || Version <= 0) {
            adopt(null);
            warn(t("Saved. Copy new changes and reopen before editing.", "已保存。请复制后续修改，重新打开日程后再编辑。"));
            refresh(n => n + 1);
            return;
          }
          const saved = {...Row, ID, Version};
          setEdit(saved);
          adopt(saved);
        }
        warn(t("Earlier changes saved. New changes are unsaved.", "上一版已保存，后续修改尚未保存。"));
      }
      refresh((n) => n + 1);
    } catch {
      if (!current()) return;
      if (reminder) return unresolved();
      warn(
        t(
          "Save not confirmed. Reload before retrying.",
          "未确认保存，请刷新后再试。",
        ),
      );
    } finally {
      wait(false);
    }
  }
  if (installed && denied)
    return <p role="alert">
      {t("Access denied. Check workspace permissions.","访问受限，请核对工作区权限。")}{" "}
      <button onClick={()=>location.reload()}>{t("Check access", "重新核对")}</button>
    </p>;
  if (installed && !session)
    return (
      <p role="status">
        {offline && (
          <button onClick={() => location.reload()}>
            {t("Retry", "重试")}
          </button>
        )}{" "}
        {offline
          ? t(
              "Hub unavailable. Reconnecting to recover drafts.",
              "暂时连不上 Hub，正在自动重连并恢复草稿。",
            )
          : t("Checking session…", "正在确认会话…")}
      </p>
    );
  function calendarHash(d=day,v=view,f=filter,p=projectKey) {
    return "#calendar?"+new URLSearchParams({day:d,view:String(v),filter:f,...(p?{project:p}:{})});
  }
  function visit(d:string,v=view,f=filter,p=projectKey) {
    if(installed) location.hash=calendarHash(d,v,f,p);
    else setRoute(calendarHash(d,v,f,p));
  }
  function navigate(n: number) {
    if (view === 3) {
      const d = date(day);
      d.setUTCMonth(d.getUTCMonth() + n, 1);
      visit(iso(d));
    } else visit(shift(day, n * days.length));
  }
  function finishEditing() {
    open(null);
    inspectEntry(undefined);
    // A completed edit must not reopen the preview above an offline draft.
    if (installed && location.hash === route && route.startsWith("#calendar?") &&
        new URLSearchParams(route.split("?")[1]).has("entry")) {
      if (history.state?.calendarPreview) {
        history.back();
        return;
      }
      history.replaceState(history.state, "", calendarHash());
      setRoute(location.hash);
    }
  }
  return <PersonalAccess zone={defaultZone} session={session?.current||""} notebook={session?.notebook} key={session?.current} csrf={session?.csrf} offline={offline} logout={endSession}>
    {renderPage()}
  </PersonalAccess>;

  function renderPage() {
  if(session && automation) return <AutomationCenter key={route+session.current} csrf={session.csrf} offline={offline} project={new URLSearchParams(route.split("?")[1]).get("project")||""}/>;
  if(session && waza) return <Waza session={session.current} key={session.current} csrf={session.csrf} offline={offline}/>;
  if(session && ideas) return <Ideas key={session.current+route} session={session.current} csrf={session.csrf} offline={offline} initial={new URLSearchParams(route.split("?")[1]).get("project")||""}/>;
  if(session && catalog) return <Projects key={session.current} session={session.current} csrf={session.csrf} offline={offline}/>;
  if (session && home) return <Home pendingPage={pending} key={session.current} session={session.current} csrf={session.csrf} offline={offline} logout={endSession} today={today} />;
  if (session && onBoard)
    return (
      <OwnerBoard
        sessionID={session.current}
        key={session.current}
        csrf={session.csrf}
        offline={offline}
        logout={endSession}
      />
    );
  if (!installed && !token)
    return (
      <form
        className="access"
        onSubmit={(e) => {
          e.preventDefault();
          warn("");
          login(String(new FormData(e.currentTarget).get("token")));
          e.currentTarget.reset();
        }}
      >
        <strong>WuMode Hub</strong>
        <h1>{t("Calendar", "日历")}</h1>
        <label>
          {t("Owner preview token", "预览访问令牌")}
          <input name="token" autoComplete="off" type="password" required />
        </label>
        {error && <p role="alert">{error}</p>}
        <button className="primary">{t("Open calendar", "打开日历")}</button>
      </form>
    );
  function editor(r: Entry) {
    warn("");
    open(r);
  }
  const hasData=received===range, readError=readFail===requestKey;
  const filtered = (hasData ? entries : []).filter(
    (r) => filter === "all" || (r.Project ? "project" : "personal") === filter,
  );
  const undated = filtered.filter((r) => !r.Start);
  const term = ticketQuery.trim().toLowerCase();
  const matches = term ? undated.filter(ticket => ticket.Title.toLowerCase().includes(term)) : undated;
  const byDay = days.map((d) =>
    filtered.filter(
      (r) =>
        r.Start &&
        (r.Start.slice(0, 10) === d ||
          (r.Start.slice(0, 10) < d && r.End > d + "T00:00:00")),
    ),
  );
  const multiDay = view === 1 || view === 2;
  const end = days[days.length - 1];
  function deliveryInfo(r: Entry) {
    return <>
      {t("Reminder", "提醒")}{" / "}
      {r.DeliveryDetail?.channel === "local-preview"
        ? t("Test only · no sender", "仅测试 · 不发送")
        : r.DeliveryDetail?.channel}
      {" · "}{r.Delivery === "delivered" ? t("Service accepted", "服务已受理") : r.Delivery}
      {r.DeliveryDetail?.consumer === "not_running_here" && t(" · No local consumer", " · 本服务未启动消费程序")}
      {r.DeliveryDetail?.last_attempt && <>
        {" · "}{new Date(r.DeliveryDetail.last_attempt.started_at).toLocaleString()}
        {" · "}{r.DeliveryDetail.last_attempt.outcome}
        {r.DeliveryDetail.last_attempt.receipt && <> · {t("Receipt", "收据")} {r.DeliveryDetail.last_attempt.receipt}</>}
      </>}
      {t(" · Phone display unconfirmed", " · 手机是否显示未知")}
    </>;
  }
  function openPreview(r: Entry) {
    if (!installed || !r.Start || offline) {
      editor(r);
      return;
    }
    source.current = document.activeElement as HTMLElement | null;
    const target = calendarHash()+"&entry="+encodeURIComponent(r.ID)+(r.Occurrence?"&occurrence="+encodeURIComponent(r.Occurrence):"");
    history.pushState({calendarPreview:true}, "", target);
    setRoute(location.hash);
  }

  function occurrenceTime(r:Entry, d:string) {
    if (r.Start.slice(0,10) < d)
      return !r.AllDay && r.End?.startsWith(d)
        ? t("Until ","至 ")+r.End.slice(11,16)
        : t("Continues","延续");
    if (r.AllDay) return t("All day","全天");
    return r.Start.slice(11,16) + (r.End ? r.End.startsWith(d)
      ? "–"+r.End.slice(11,16) : t(" onwards"," 起") : "");
  }

  function card(r: Entry, d: string) {
    const done = r.Status === "completed" || r.Status === "skipped";
    const hasActions = r.Kind === "personal_task" || (!!r.Occurrence && !done);
    const scheduledTicket = installed && !!ticketProject && r.Kind === "ticket" && r.Start;
    const overdue = !done && r.Kind !== "event" && !!r.Start && r.Start.slice(0,10) < today;
    const timeLabel = r.Start && occurrenceTime(r,d);
    const description = <>
      <strong>{r.Title}</strong>
      <small>
        {kinds[r.Kind]}
        {view === 2 && timeLabel && " · "+timeLabel}
        {!r.AllDay && r.Zone && " · "+r.Zone}
        {r.Project && r.Kind!=="ticket" && " · "+t("Project","项目")}
        {overdue && <span className="calendar-overdue"> · {t("Overdue", "已过期")}</span>}
        {done && " · "+(r.Status === "completed" ? t("Done","已完成") : t("Skipped","已跳过"))}
        {!installed && r.Delivery && <span> · {deliveryInfo(r)}</span>}
      </small>
    </>;
    return (
      <article key={keyOf(r)} data-actions={hasActions || undefined} className={r.Kind + (done ? " done" : "")}>
        {timeLabel && view !== 2 && <span className="entry-time">{timeLabel}</span>}
        {scheduledTicket ? <>
          <a className="summary" data-cal-ticket={r.ID} href={boardRoute(ticketProject,{ticket:r.ID})}
            onClick={e=>{
              if(e.metaKey || e.ctrlKey || e.shiftKey || e.altKey || e.button !== 0) return;
              e.preventDefault();
              const calendarPosition = {ticket:r.ID, open:!!unscheduled.current?.open, y:window.scrollY};
              history.replaceState({...history.state, calendarPosition}, "", calendarHash());
              history.pushState({boardDetail:true,taskDepth:1}, "", e.currentTarget.href);
              setRoute(location.hash);
            }}>{description}</a>
          <button className="change-due" aria-label={t("Edit due date · ","编辑截止日期 · ")+r.Title}
            title={t("Edit due date","编辑截止日期")} onClick={()=>editor(r)}>
            <HubIcon name="CalendarDays" />
          </button>
        </> : <button className="summary" onClick={()=>openPreview(r)}>{description}</button>}
        {installed && r.Delivery && (
          <details className="entry-reminder">
            <summary>{r.DeliveryDetail?.channel === "local-preview" ? t("Test only","仅测试") : t("Reminder","提醒")} · {
              r.Delivery === "pending" ? t("Pending","等待处理") :
              r.Delivery === "delivered" ? t("Service accepted","服务已受理") :
              r.Delivery === "failed" ? t("Failed","发送失败") : r.Delivery
            }</summary>
            <small>{deliveryInfo(r)}</small>
          </details>
        )}
        {hasActions && <div className="calendar-actions">
          <button
            disabled={busy}
            onClick={() => save(done ? "reopen" : "complete", r)}
          >
            {done ? t("Reopen", "重新打开") : t("Done", "完成")}
          </button>
          {r.Occurrence && !done && (
          <button disabled={busy} onClick={() => save("skip", r)}>
            {t("Skip", "跳过")}
          </button>
          )}
        </div>}
      </article>
    );
  }
  return (
    <div className={installed ? "hub-shell" : undefined}>
      {installed && <HubRail page="calendar" csrf={offline?undefined:session?.csrf} project={projectKey} />}
      <div className="calendar-content">
      <header className="top">
        <div>
          {!installed && <strong className="brand">WuMode Hub</strong>}
          <h1>{t("Calendar", "日历")}</h1>
        </div>
        <button className="primary" onClick={() => editor(newEntry(day))}>
          <HubIcon name="Plus" /> {t("New entry", "新建日程")}
        </button>
      </header>
      {installed && (
        <aside className="connection">
          {choices.length > 0 && (
            <select
              aria-label={t("Calendar project", "日历项目")}
              value={projectKey}
              disabled={busy || !!edit || offline}
              onChange={(e) =>
                visit(day,view,filter,e.target.value)
              }
            >
              <option value="">{t("Default project","默认项目")}{!projectKey && resolvedProject ? " · "+scope : ""}</option>
              {projectKey && !choices.some(p=>p.ID===projectKey) && <option value={projectKey} disabled>{projectKey}</option>}
              {choices.map((p) => (
                <option key={p.ID} value={p.ID}>
                  {p.Name}
                </option>
              ))}
            </select>
          )}
          <Install key={route} />

          {offline && (
            <strong role="status">
              {t("Offline · calendar may be outdated", "离线 · 日历可能已过期")}
            </strong>
          )}
          {draft && (
            <>
              <strong>
                {unsynced} · {draft.row.Title}
              </strong>
              <button
                onClick={() => {
                  if ((draft.project || "") !== projectKey) {
                    location.hash = draft.project
                      ? "#calendar?project=" + draft.project
                      : "#calendar";
                    return;
                  }
                  editor(draft.row);
                }}
              >
                {t("Review draft", "查看草稿")}
              </button>
              <button onClick={discard}>
                {t("Discard draft", "丢弃草稿")}
              </button>
            </>
          )}
        </aside>
      )}
      <div className="schedule-tools">
        <nav>
          {views.map((v, i) => (
            <button
              key={v}
              aria-pressed={i === view && (i !== 0 || day === today)}
              onClick={() => {
                visit(i===0?today:day,i);
              }}
            >
              {v}
            </button>
          ))}
          <select
            aria-label={t("Filter", "筛选")}
            value={filter}
            onChange={(e) => visit(day,view,e.target.value)}
          >
            <option value="all">{t("All calendars", "所有日历")}</option>
            <option value="personal">{t("Personal", "个人")}</option>
            <option value="project">{t("Project", "项目")}</option>
          </select>
        </nav>
        <header className="period">
          <button
            aria-label={t("Previous", "上一页")}
            onClick={() => navigate(-1)}
          >
            <HubIcon name="ChevronLeft" />
          </button>
          <h2>
            <span>{label(multiDay ? first : day, {
              year: "numeric",
              month: multiDay ? "short" : "long",
              day: view === 3 ? undefined : "numeric",
            })}</span>
            {multiDay && <> – <span>{label(end, {
              year: end.slice(0,4) === first.slice(0,4) ? undefined : "numeric",
              month: "short", day: "numeric",
            })}</span></>}
          </h2>
          <button aria-label={t("Next", "下一页")} onClick={() => navigate(1)}>
            <HubIcon name="ChevronRight" />
          </button>
          <button
            aria-label={t("Refresh", "刷新")}
            onClick={() => {
              warn("");
              refresh((n) => n + 1);
            }}
          >
            <HubIcon name="RefreshCw" />
          </button>
        </header>
      </div>
      {!edit && error && <p role="alert">{error}</p>}
      {receipt && !edit && !readError && <p role="status">{receipt}</p>}
        {readError && !offline && <div role="alert">{fail} {hasData && t("Showing last results.","当前为上次结果。")} <button onClick={()=>refresh(n=>n+1)}>{t("Retry","重试")}</button></div>}
        {loading && !offline && <p role="status">{t("Loading…", "正在加载…")}</p>}
        {hasData && (
        <>
          {view === 3 && (
            <div className="month">
              {days.map((d, i) => (
                <button
                  key={d}
                  className={
                    (d === today ? "today " : "") +
                    (d.slice(0, 7) !== day.slice(0, 7) ? "outside" : "")
                  }
                  aria-current={d === today ? "date" : undefined}
                  data-selected={d === day || undefined}
                  aria-description={d === day ? t("Selected date", "所选日期") : undefined}
                  data-entries={byDay[i].length || undefined}
                  title={byDay[i].map(r=>(r.AllDay?t("All day","全天"):r.Start.slice(11,16))+" "+r.Title).join("\n")}
                  aria-label={d + " · " + byDay[i].length + (byDay[i].length?t(" entries"," 条日程"):t(" entries · open to add"," 条日程 · 打开后新建"))}
                  onClick={() => {
                    visit(d,0);
                  }}
                >
                  {i < 7 && <small>{label(d, { weekday: "short" })}</small>}
                  <b>{Number(d.slice(8))}</b>
                  {byDay[i].slice(0, 2).map((r) => (
                    <span className={r.Kind} key={keyOf(r)}>
                      {!r.AllDay && occurrenceTime(r,d)+" "}{r.Title}
                    </span>
                  ))}
                  {byDay[i].length > 0 && <em>{byDay[i].length}</em>}
                </button>
              ))}
            </div>
          )}
          {view !== 3 && (
            <section className={view === 2 ? "week" : "agenda"}>
              {days.map((d, i) =>
                view === 1 && !byDay[i].length ? null : (
                  <section key={d}>
                    <h3 className={d === today ? "today" : ""}>
                      <button aria-label={t("Add entry on ","新建日程 · ")+d}
                        aria-current={d === today ? "date" : undefined}
                        data-selected={d === day || undefined}
                        aria-description={d === day ? t("Selected date", "所选日期") : undefined}
                        onClick={() => editor(newEntry(d))}>
                        {label(d, {
                          weekday: "short",
                          day: "numeric",
                          month: "short",
                        })}{" "}
                        <HubIcon name="Plus" />
                      </button>
                    </h3>
                    {byDay[i].map(r=>card(r,d))}
                  </section>
                ),
              )}
              {!loading && !offline && !readError && !byDay.some((a) => a.length) && (
                <p>{t("Nothing scheduled", "暂无日程")}</p>
              )}
            </section>
          )}
          {!!undated.length && (
            <details ref={unscheduled} className="undated" key={projectKey + filter}>
              <summary>
                {t("Tickets without a date", "未排期任务")} · {undated.length}
              </summary>
              {installed && <input type="search" aria-label={t("Search unscheduled tickets","搜索未排期任务")}
                placeholder={t("Search by ticket title","按任务标题搜索")} value={ticketQuery}
                onChange={event => searchTickets(event.target.value)} />}
              {installed && !matches.length && <p role="status">{t("No matching tickets","没有匹配的任务")}</p>}
              {matches.map(r=>card(r,""))}
            </details>
          )}
        </>
      )}
      {preview && !edit && <dialog className="calendar-preview" ref={el=>{if(el && !el.open)el.showModal()}}
        aria-labelledby="entry-name" closedby="any" onClose={finishEditing}>
        <h2 id="entry-name">{preview.Title}</h2>
        <p>{kinds[preview.Kind]} · {preview.Project ? scope : t("Personal", "个人")}</p>
        <p>{preview.AllDay ? preview.Start.slice(0,10)+" · "+t("All day", "全天") : preview.Start.replace("T"," ")}
          {preview.End && " – "+(preview.AllDay ? shift(preview.End.slice(0,10),-1) : preview.End.replace("T"," "))}
          {!preview.AllDay && " "+preview.Zone}
        </p>
        <footer>
          <button onClick={e=>e.currentTarget.closest("dialog")?.close()}>{t("Close","关闭")}</button>
          <button className="primary" disabled={offline} onClick={()=>{inspectEntry(undefined);editor(preview)}}>{t("Edit","编辑")}</button>
        </footer>
      </dialog>}
      {edit && (
        <Editor scope={scope} ticketProject={ticketProject} defaultZone={defaultZone}
          pendingReminder={installed && unconfirmed.has(reminderKey(edit))}
          key={editorRound.current}
          changed={() => { revision.current++; }}
          entry={edit}
          save={save}
          close={() => {
            finishEditing();
            warn("");
          }}
          error={error}
          busy={busy}
        />
      )}
      </div>
    </div>
  );
  }
}
createRoot(document.getElementById("calendar")!).render(<Calendar />);

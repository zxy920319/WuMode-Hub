import { useMemo, type ReactNode, useEffect, useRef, useState } from "react";
import { states, summary, type ActivitySummary } from "./activity-feed";
import { type Card, type Project, labels, readBoard } from "./board-client";
import { boardRoute } from "./board-route";
import { HubIcon } from "./hub-icon";
import { useLive } from "./live";
import { t } from "./pwa-language";
import { WorkDetail } from "./work-detail";
import { HomeHealth } from "./home-health";

type State = (typeof states)[number];
type Ticket = {
  ticket_id: string;
  execution_id?: string;
  current: boolean;
  ticket_state: string;
  last_report?: { at: string };
  last_verified_at?: string;
  block?: { at: string };
};
type Binding = { project_id: string; session_id: string; tickets: Ticket[] };
type Item = {
  agent: string;
  device_id: string;
  child_id?: string;
  bindings: Binding[];
  activity: State;
  connection: string;
  availability: string;
  waiting_for?: string;
  expired: boolean;
  last_contact: string;
  last_activity: string;
  last_tool: string;
};
type Page = ActivitySummary & {
  items: Item[];
  valid_until?: string;
  registered: number;
  devices?: Record<string, string>;
  agents?: string[];
};
type Props = {
  projects: Project[];
  items: { p: Project; c: Pick<Card, "ID" | "Key" | "Title"> }[];
  csrf: string;
  logout: () => void;
};
const unknown = t("Unknown", "未知");
const names: Record<State, string> = {
  running: t("Running", "运行中"),
  waiting: t("Waiting", "等待中"),
  idle: t("Idle", "空闲"),
  error: t("Error", "出错"),
  ended: t("Ended", "已结束"),
  unknown,
};
const short = (id: string) => id.slice(0, 8);
const when = (at?: string) =>
  at && Date.parse(at) > 0
    ? new Date(at).toLocaleString()
    : t("No record", "无记录");
const empty = {
  project_id: "",
  device_id: "",
  agent: "",
  state: "",
  limit: 5,
  offset: 0,
};

// Reuse the board's authenticated socket. Serialize reads and coalesce wakeups
// so continuous tool activity cannot starve the display or replay stale data.
function useActivity(filters: typeof empty, logout: Props["logout"]) {
  const request = useRef<() => void>(() => {});
  const [result, set] = useState<{
    filters: typeof empty;
    page: Page | null;
  }>();
  useLive("activity board projects", () => request.current());
  useEffect(() => {
    const ctl = new AbortController();
    const query = new URLSearchParams();
    for (const [key, value] of Object.entries(filters)) {
      if (value) query.set(key, String(value));
    }
    let timer = 0,
      busy = false,
      pending = false,
      latest = -Infinity;
    async function read() {
      if (busy) {
        pending = true;
        return;
      }
      busy = true;
      const start = performance.now();
      try {
        const signal = AbortSignal.any([
          ctl.signal,
          AbortSignal.timeout(10000),
        ]);
        const page: Page = await readBoard(
          "/activity?" + query,
          signal,
          logout,
        );
        if (ctl.signal.aborted) return;
        const meta = summary(
          page,
          filters.project_id,
          filters.limit,
          filters.offset,
        );
        const asOf = Date.parse(meta.as_of);
        if (
          asOf < latest ||
          page.items.some(
            (i) =>
              !i.bindings.length ||
              !states.includes(i.activity) ||
              i.bindings.some(
                (b) =>
                  !b.project_id || !b.session_id || !Array.isArray(b.tickets),
              ) ||
              (filters.device_id && i.device_id !== filters.device_id) ||
              (filters.agent && i.agent !== filters.agent) ||
              (filters.state && i.activity !== filters.state),
          )
        )
          throw Error("invalid activity");
        latest = asOf;
        const ttl = page.valid_until
          ? Date.parse(page.valid_until) - asOf
          : 30000;
        const remaining = Math.min(ttl, 30000) - (performance.now() - start);
        if (!(ttl > 0)) throw Error("invalid expiry");
        clearTimeout(timer);
        set({ filters, page: remaining > 0 ? { ...page, ...meta } : null });
        timer = window.setTimeout(
          () => {
            set({ filters, page: null });
            void read();
          },
          Math.max(250, remaining),
        );
      } catch {
        if (!ctl.signal.aborted) {
          clearTimeout(timer);
          set({ filters, page: null });
        }
      } finally {
        busy = false;
        if (pending && !ctl.signal.aborted) {
          pending = false;
          void read();
        }
      }
    }
    request.current = read;
    void read();
    return () => {
      ctl.abort();
      clearTimeout(timer);
    };
  }, [filters, logout]);
  return {
    page: result?.filters === filters ? result.page : undefined,
    refresh: () => request.current(),
  };
}

const unavailableSession=()=>{};
export function SessionObservations({project,children}:{
  project:string;
  children:(label:(id:string,ended:boolean)=>string)=>ReactNode;
}) {
  const filters=useMemo(()=>({...empty,project_id:project,limit:50}),[project]);
  const {page}=useActivity(filters,unavailableSession);
  const [online,connect]=useState(navigator.onLine);
  useEffect(()=>{
    const update=()=>connect(navigator.onLine);
    window.addEventListener("offline",update);
    window.addEventListener("online",update);
    return ()=>{window.removeEventListener("offline",update);window.removeEventListener("online",update)};
  },[]);
  const observations=new Map<string,Item>();
  for(const item of page?.items || [])
    for(const binding of item.bindings) if(!item.child_id) observations.set(binding.session_id,item);
  return children((id,ended)=>{
    if(ended) return names.ended;
    const item=observations.get(id);
    if(!online || !page || !item) return t("Activity unknown","活动状态未知");
    const status=item.expired ? t("Expired","观测已过期") :
      item.connection==="connected" ? names[item.activity] :
      item.connection==="disconnected" ? t("Offline","已断开") : unknown;
    return status+" · "+t("Observed ","观测于 ")+when(page.as_of);
  });
}

// The display gets aggregate counts and public provider names only. Do not
// forward device labels, bindings, reports or IDs to the simulated screen.
export function useBadgeActivity(logout: Props["logout"]) {
  const { page, refresh } = useActivity(empty, logout);
  const running = page?.items.filter(
    (i) => i.activity === "running" && !i.expired,
  );
  return {
    counts: page?.counts,
    asOf: page?.as_of,
    providers: [...new Set(running?.map((i) => i.agent))],
    unavailable: page === null,
    refresh,
  };
}

export function ActivityPanel(props: Props) {
  const [filters, select] = useState<typeof empty>(history.state?.activityFilters || empty);
  const [expanded,expand]=useState<string[]>(history.state?.activityOpen || []);
  useEffect(()=>{
    if(!location.hash || location.hash==="#home")history.replaceState({...history.state,activityFilters:filters,activityOpen:expanded},"",location.href);
  },[filters,expanded]);
  const { page, refresh } = useActivity(filters, props.logout);
  const change = (patch: Partial<typeof empty>) =>
    select((f) => ({ ...f, offset: 0, ...patch }));
  const projects = new Map(props.projects.map((p) => [p.ID, p.Name]));
  const tickets = new Map(
    props.items.map(({ p, c }) => [p.ID + "/" + c.ID, c]),
  );
  const devices =
    page?.devices ??
    Object.fromEntries((page?.items || []).map((i) => [i.device_id, ""]));
  const agents = page?.agents ?? [...new Set(page?.items.map((i) => i.agent))];
  const { offset, limit } = filters;
  useEffect(() => {
    if (page && offset > 0 && offset >= page.total)
      select((f) => ({ ...f, offset: 0 }));
  }, [page, offset]);
  const deviceName = (id: string) =>
    [devices[id], short(id)].filter(Boolean).join(" · ");
  const all = t("All", "全部");
  function picker(
    field: "project_id" | "device_id" | "agent" | "state",
    label: string,
    options: Map<string, string>,
  ) {
    const value = filters[field];
    return (
      <label>
        {label}
        <select
          value={value}
          onChange={(e) => change({ [field]: e.target.value })}
        >
          <option value="">{all}</option>
          {value && !options.has(value) && (
            <option value={value}>{t("Selected", "已选择")}</option>
          )}
          {Array.from(options, ([id, name]) => (
            <option key={id} value={id}>
              {name}
            </option>
          ))}
        </select>
      </label>
    );
  }
  return (
    <div className="cc-activity">
      <HomeHealth logout={props.logout} />
      <div className="cc-tools">
        {picker("project_id", t("Project", "项目"), projects)}
        {picker(
          "device_id",
          t("Device", "设备"),
          new Map(Object.keys(devices).map((id) => [id, deviceName(id)])),
        )}
        {picker("agent", "Agent", new Map(agents.map((a) => [a, a])))}
        {picker("state", t("Status", "状态"), new Map(Object.entries(names)))}
        <label>
          {t("Show", "显示")}
          <select
            value={limit}
            onChange={(e) => change({ limit: Number(e.target.value) })}
          >
            <option value="5">{t("Last 5", "最近 5 条")}</option>
            <option value="10">{t("Last 10", "最近 10 条")}</option>
            <option value="50">{all}</option>
          </select>
        </label>
        <button onClick={() => select({ ...empty })}>
          {t("Reset", "重置")}
        </button>
      </div>
      {page === undefined ? (
        <p role="status">{t("Loading sessions…", "正在读取会话…")}</p>
      ) : !page ? (
        <p role="status">
          {t(
            "Session status unknown. Activity data unavailable.",
            "会话状态未知，暂时无法读取活动数据。",
          )}
          <button onClick={refresh}>{t("Retry", "重试")}</button>
        </p>
      ) : (
        <>
          <div className="cc-totals" aria-live="polite">
            <b>
              {t("Sessions", "会话")} · {page.total}
            </b>
            {states
              .filter((s) => page.counts[s] > 0)
              .map((s) => (
                <span key={s} data-state={s}>
                  {names[s]} {page.counts[s]}
                </span>
              ))}
            <small>
              {t("Updated", "更新于")}{" "}
              {new Date(page.as_of).toLocaleTimeString()}
            </small>
            <button
              aria-label={t("Refresh sessions", "刷新会话")}
              onClick={refresh}
            >
              <HubIcon name="RefreshCw" />
            </button>
          </div>
          {!page.items.length && (
            <p role="status">
              {page.registered ||
              filters.project_id ||
              filters.device_id ||
              filters.state ||
              filters.agent
                ? t("No matching sessions.", "没有符合条件的会话。")
                : t(
                    "No observations yet. Availability unknown.",
                    "尚未收到会话观察，可用性未知。",
                  )}
            </p>
          )}
          {page.items.map((i) => {
            const key = i.bindings[0].session_id + "/" + (i.child_id || "");
            const state = i.expired
              ? t("Expired", "已过期")
              : i.connection === "disconnected"
                ? t("Offline", "已断开")
                : i.waiting_for === "approval"
                  ? t("Awaiting approval", "等待审批")
                  : i.waiting_for === "user"
                    ? t("Awaiting input", "等待用户输入")
                    : names[i.activity];
            const titles = i.bindings.map(
              (b) => projects.get(b.project_id) || short(b.project_id),
            );
            const active = i.bindings
              .flatMap((b) =>
                b.tickets
                  .filter((k) => k.current)
                  .map(
                    (k) => tickets.get(b.project_id + "/" + k.ticket_id)?.Title,
                  ),
              )
              .filter(Boolean);
            return (
              <details key={key} className="cc-stream" open={expanded.includes(key)} onToggle={e=>{
                const open=e.currentTarget.open;
                expand(old=>old.includes(key)===open?old:open?[...old,key]:old.filter(k=>k!==key));
              }}>
                <summary>
                  <span data-state={i.activity}>{state}</span>
                  <span className="cc-caption">
                    <b>
                      {i.agent} ·{" "}
                      {i.child_id ? t("Child", "子 Agent") + " " : ""}
                      {short(i.child_id || i.bindings[0].session_id)} ·{" "}
                      {titles.join(" / ")}
                    </b>
                    <small>
                      {deviceName(i.device_id)}
                      {active.length > 0 && " · " + active.join(" / ")}
                    </small>
                  </span>
                  <time dateTime={i.last_contact}>{when(i.last_contact)}</time>
                  <HubIcon name="ChevronDown" />
                </summary>
                <div className="cc-detail">
                  <div className="cc-facts">
                    <span>
                      {t("Availability", "可用性")} ·{" "}
                      {i.availability === "available"
                        ? t("Available", "可用")
                        : i.availability === "offline"
                          ? t("Offline", "离线")
                          : i.availability === "ended"
                            ? names.ended
                            : unknown}
                    </span>
                    <span>
                      {t("Connection", "连接")} ·{" "}
                      {i.connection === "connected"
                        ? t("Connected", "已连接")
                        : i.connection === "disconnected"
                          ? t("Disconnected", "已断开")
                          : unknown}
                    </span>
                    <span>
                      {t("Last contact", "最后联系")} · {when(i.last_contact)}
                    </span>
                    <span>
                      {t("Last activity", "最近活动")} · {when(i.last_activity)}
                    </span>
                    <span>
                      {t("Last tool activity", "工具活动")} ·{" "}
                      {when(i.last_tool)}
                    </span>
                  </div>
                  {i.bindings.map((b, n) => (
                    <div className="cc-binding" key={b.session_id}>
                      <b>{titles[n]}</b> <small>{b.session_id}</small>
                      {!b.tickets.length && (
                        <p>{t("No linked ticket", "未关联工单")}</p>
                      )}
                      {b.tickets.map((k) => {
                        const card = tickets.get(
                          b.project_id + "/" + k.ticket_id,
                        );
                        return (
                          <div
                            key={k.execution_id || k.ticket_id}
                            className="cc-linked"
                          >
                            <a
                              href={boardRoute(b.project_id, {
                                ticket: k.ticket_id,
                              })}
                            >
                              {card
                                ? card.Key + " · " + card.Title
                                : short(k.ticket_id)}{" "}
                              <HubIcon name="ArrowUpRight" />
                            </a>
                            <span>
                              {k.current
                                ? labels[k.ticket_state] || k.ticket_state
                                : t("Previous assignment", "历史关联")}
                            </span>
                            {k.block && (
                              <strong>
                                {t("Blocked since", "正式受阻于")}{" "}
                                {when(k.block.at)}
                              </strong>
                            )}
                            <small>
                              {t("Last report", "最近汇报")} ·{" "}
                              {when(k.last_report?.at)}
                            </small>
                            <small>
                              {t("Verified result", "已验证成果")} ·{" "}
                              {when(k.last_verified_at)}
                            </small>
                            {k.current && (
                              <LinkedTicket
                                item={i}
                                ticket={k}
                                binding={b}
                                csrf={props.csrf}
                                logout={props.logout}
                              />
                            )}
                          </div>
                        );
                      })}
                    </div>
                  ))}
                </div>
              </details>
            );
          })}
          {limit === 50 && (offset > 0 || page.total > limit) && (
            <div className="cc-pages">
              <button
                disabled={!offset}
                onClick={() => change({ offset: offset - limit })}
              >
                {t("Previous", "上一页")}
              </button>
              <span>
                {offset / limit + 1} /{" "}
                {Math.max(1, Math.ceil(page.total / limit))}
              </span>
              <button
                disabled={offset + limit >= page.total}
                onClick={() => change({ offset: offset + limit })}
              >
                {t("Next", "下一页")}
              </button>
            </div>
          )}
        </>
      )}
    </div>
  );
}

// Fetch sensitive ticket details only on demand. The original component owns
// launch eligibility, server-side authorization and the fallback handoff.
function LinkedTicket({
  item,
  ticket,
  binding,
  csrf,
  logout,
}: Pick<Props, "csrf" | "logout"> & {
  item: Item;
  ticket: Ticket;
  binding: Binding;
}) {
  const [open, toggle] = useState(false);
  return (
    <div>
      <button aria-expanded={open} onClick={() => toggle(!open)}>
        {t("Progress & handoff", "进度与交接")}
      </button>
      {open && (
        <WorkDetail
          project={binding.project_id}
          ticket={ticket.ticket_id}
          state={ticket.ticket_state}
          session={{
            id: binding.session_id,
            device: item.device_id,
            agent: item.agent,
          }}
          csrf={csrf}
          logout={logout}
        />
      )}
    </div>
  );
}

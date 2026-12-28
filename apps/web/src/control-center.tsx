import { useEffect, useState } from "react";
import { type Card, type Project } from "./board-client";
import { boardRoute } from "./board-route";
import { HubIcon } from "./hub-icon";
import { t } from "./pwa-language";
import { WorkDetail } from "./work-detail";
import { ActivityPanel } from "./activity-panel";
import { BadgePreview } from "./badge-preview";
import "./control-center.css";

type Work = {
  p: Project;
  c: Pick<Card, "ID" | "Key" | "Title" | "State" | "Due">;
};
type Access = { csrf: string; logout: () => void };
const keyOf = ({ p, c }: Work) => p.ID + "/" + c.ID;

export function ControlCenter({
  items,
  projects: allProjects,
  available,
  csrf,
  logout,
}: Access & { items: Work[]; projects: Project[]; available: boolean }) {
  const prior=history.state?.control;
  const [view, show] = useState<"tickets" | "sessions" | "badge">(prior?.view || "tickets");
  const [open, toggle] = useState(!!prior?.open);
  const [project, select] = useState<string>(prior?.project || "");
  const [all, expand] = useState(!!prior?.all);
  const [selected, inspect] = useState<string>(prior?.selected || "");
  useEffect(()=>{
    if(!location.hash || location.hash==="#home")history.replaceState({...history.state,control:{open,view,all,project,selected}},"",location.href);
  },[open,view,all,project,selected]);
  // Unmount both readers on loss of access. Keep only the selected preview,
  // never old counts, project labels or a ticket detail.
  if (!available)
    return open && view === "badge" ? (
      <div className="badge-preview" role="status">
        <div className="badge-dial" data-tone="alert">
          <div className="badge-title">
            <HubIcon name="TriangleAlert" />
            {t("Offline", "已断开")}
          </div>
          <div className="badge-content">
            <b>{t("Status unknown", "状态未知")}</b>
            <span>{t("Waiting for Hub", "等待重新连接")}</span>
          </div>
        </div>
      </div>
    ) : null;
  const work = items.filter(
    ({ c }) => c.State === "blocked" || c.State === "in_progress",
  );
  const projects = new Map(work.map(({ p }) => [p.ID, p.Name]));
  const scope =
    open && view === "tickets" && projects.has(project) ? project : "";
  const visible = scope ? work.filter(({ p }) => p.ID === scope) : work;
  const blocked = visible.filter(({ c }) => c.State === "blocked");
  const running = visible.filter(({ c }) => c.State === "in_progress");
  const rows = [...blocked, ...running];
  const current = rows.find((item) => keyOf(item) === selected);

  return (
    <section className="cc-work" aria-label={t("Control Center", "控制中心")}>
      <button
        className="cc-switch"
        aria-expanded={open}
        onClick={() => toggle(!open)}
      >
        <span>
          <HubIcon name="Activity" />
          {t("Control Center", "控制中心")}
        </span>
        <span className="cc-counts">
          {scope && <small>{projects.get(scope)}</small>}
          <span>{t("Tickets", "工单")}</span>
          <strong>
            {running.length} {t("in progress", "进行中")}
          </strong>
          <strong className="cc-wait">
            {blocked.length} {t("blocked", "受阻")}
          </strong>
        </span>
        <HubIcon name={open ? "Minus" : "ChevronDown"} />
      </button>
      {open && (
        <>
          <div className="cc-tabs" role="group" aria-label={t("View", "视图")}>
            <button
              aria-pressed={view === "tickets"}
              onClick={() => show("tickets")}
            >
              {t("Tickets", "工单")}
            </button>
            <button
              aria-pressed={view === "sessions"}
              onClick={() => show("sessions")}
            >
              {t("Agent sessions", "Agent 会话")}
            </button>
            <button
              aria-pressed={view === "badge"}
              onClick={() => show("badge")}
            >
              {t("Round display", "圆屏模拟器")}
            </button>
          </div>
          {view === "badge" ? (
            <BadgePreview logout={logout} />
          ) : view === "sessions" ? (
            <ActivityPanel
              projects={allProjects}
              items={items}
              csrf={csrf}
              logout={logout}
            />
          ) : (
            <>
              <div className="cc-tools">
                <label>
                  {t("Filter projects", "筛选项目")}
                  <select
                    value={scope}
                    onChange={(e) => {
                      select(e.target.value);
                      inspect("");
                      expand(false);
                    }}
                  >
                    <option value="">{t("All projects", "全部项目")}</option>
                    {Array.from(projects, ([id, name]) => (
                      <option key={id} value={id}>
                        {name}
                      </option>
                    ))}
                  </select>
                </label>
                <small>
                  {t(
                    "Includes parent tickets. Counts do not indicate live sessions.",
                    "含父工单，数量不代表在线会话数。",
                  )}
                </small>
              </div>
              {!rows.length && (
                <p>
                  {t(
                    "No in-progress or blocked tickets.",
                    "暂无进行中或受阻的工单。",
                  )}
                </p>
              )}
              <div className="cc-list">
                {rows.slice(0, all ? undefined : 5).map((item) => {
                  const { p, c } = item;
                  const waiting = c.State === "blocked";
                  const active = item === current;
                  return (
                    <div className="cc-item" key={keyOf(item)}>
                      <div className="cc-entry">
                        <button
                          aria-expanded={active}
                          onClick={() => inspect(active ? "" : keyOf(item))}
                        >
                          <span className={waiting ? "cc-wait" : "cc-going"}>
                            <HubIcon
                              name={waiting ? "TriangleAlert" : "Activity"}
                            />
                            {waiting
                              ? t("Blocked", "受阻")
                              : t("In progress", "进行中")}
                          </span>
                          <span className="cc-caption">
                            <small>
                              {p.Name} · {c.Key}
                              {c.Due && " · " + t("Due ", "到期 ") + c.Due}
                            </small>
                            <b>{c.Title}</b>
                          </span>
                          <span className="cc-expand">
                            {active?t("Collapse progress & sessions","收起进度与会话"):t("Expand progress & sessions","展开进度与会话")}
                            <HubIcon name={active ? "Minus" : "ChevronDown"} />
                          </span>
                        </button>
                        <a
                          href={boardRoute(p.ID, { ticket: c.ID })}
                          title={t("Open task","进入任务")} aria-label={t("Open ticket ", "打开工单 ") + c.Key}
                        >
                          <HubIcon name="ArrowUpRight" />
                        </a>
                      </div>
                      {active && (
                        <WorkDetail
                          key={keyOf(item)}
                          project={item.p.ID}
                          ticket={item.c.ID}
                          ticketKey={item.c.Key}
                          state={item.c.State}
                          csrf={csrf}
                          logout={logout}
                        />
                      )}
                    </div>
                  );
                })}
              </div>
              {rows.length > 5 && (
                <button aria-expanded={all} onClick={() => expand(!all)}>
                  {all
                    ? t("Show less", "收起列表")
                    : t("View all tickets", "查看全部工单") +
                      " · " +
                      rows.length}
                </button>
              )}
            </>
          )}
        </>
      )}
    </section>
  );
}

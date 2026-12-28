import { useEffect, useState } from "react";
import { useBadgeActivity } from "./activity-panel";
import { service, useHomeHealth } from "./home-health";
import { HubIcon } from "./hub-icon";
import { t } from "./pwa-language";
import "./badge-preview.css";

const faces = [
  [t("Overview", "总览"), "Layers"],
  [t("AI work", "AI 工作"), "Activity"],
  [t("Attention", "待处理"), "Inbox"],
  [t("Health", "系统健康"), "House"],
] as const;
const number = (n: number) => (n > 999 ? "999+" : String(n));
const unknown = t("Unknown", "未知");

export function BadgePreview({ logout }: { logout: () => void }) {
  const { counts, asOf, providers, unavailable, refresh } =
    useBadgeActivity(logout);
  const home = useHomeHealth(logout);
  const health = home.view;
  const [face, select] = useState(0);
  const waiting = counts ? counts.waiting + counts.error : 0;
  const issue =
    health &&
    health.service !== "disabled" &&
    (health.service !== "up" ||
      health.devices?.some((d) => d.collection !== "fresh"));
  const priority = unavailable || waiting ? 2 : issue ? 3 : 0;

  // A new warning takes priority once. Keep manual navigation possible
  // until the active warning group changes or clears.
  useEffect(() => select(priority), [priority]);

  const running = counts ? number(counts.running) : "—";
  const attention = counts ? number(waiting) : "—";
  const ha = health ? service[health.service] : "…";
  const device = (id: string) => {
    const d = health?.devices?.find((d) => d.id === id);
    if (d?.collection === "stale") return t("Stale", "已过期");
    if (d?.collection === "disconnected") return t("Link lost", "采集中断");
    if (d?.state !== "up") return unknown;
    return d.cpu_percent == null
      ? t("Online", "在线")
      : "CPU " + Math.round(d.cpu_percent) + "%";
  };
  const labels = [
    counts
      ? t("Sessions", "会话") +
        " " +
        number(Object.values(counts).reduce((a, b) => a + b, 0))
      : unknown,
    running + " " + t("running", "运行中"),
    attention + " " + t("pending", "待处理"),
    issue ? t("Check source", "检查来源") : ha,
  ];
  const color = unavailable || waiting || issue ? "alert" : "normal";
  const time =
    asOf &&
    new Date(asOf).toLocaleTimeString([], {
      hour: "2-digit",
      minute: "2-digit",
      hour12: false,
    });
  return (
    <div className="badge-preview">
      <div
        className="badge-dial"
        data-tone={color}
        role="group"
        aria-label={t("Round display preview", "圆屏预览")}
      >
        <div className="badge-title">
          <HubIcon name={faces[face][1]} />
          {faces[face][0]}
        </div>
        <div className="badge-content" aria-live="polite">
          {face === 3 ? (
            <>
              <b>HA · {ha}</b>
              <span>
                {t("Pi 4", "树莓派 4")} · {device("rp4")}
              </span>
              <span>
                {t("Pi 5", "树莓派 5")} · {device("rp5")}
              </span>
              <span>
                {t("PC", "电脑")} · {device("pc")}
              </span>
            </>
          ) : !counts ? (
            <>
              <b>
                {unavailable
                  ? t("No activity data", "会话来源不可达")
                  : t("Connecting…", "正在连接…")}
              </b>
              <span>{t("Status unknown", "状态未知")}</span>
            </>
          ) : face === 2 ? (
            <>
              <strong>{attention}</strong>
              <span>
                {number(counts.waiting)} {t("waiting", "等待")} ·{" "}
                {number(counts.error)} {t("errors", "异常")}
              </span>
              {issue && <span>{t("Check health", "请检查系统健康")}</span>}
            </>
          ) : face === 1 ? (
            <>
              <strong>{running}</strong>
              <b>{t("Running", "运行中")}</b>
              <span dir="auto">
                {providers.slice(0, 2).join(" · ") ||
                  (counts.running
                    ? t("See sessions", "查看会话")
                    : t("No active runs", "暂无运行任务"))}
              </span>
            </>
          ) : (
            <>
              <div className="badge-totals">
                <div>
                  <strong>{running}</strong>
                  {t("Running", "运行中")}
                </div>
                <div>
                  <strong>{attention}</strong>
                  {t("Pending", "待处理")}
                </div>
              </div>
              <span>
                {issue
                  ? t("Check health", "请检查系统健康")
                  : counts.unknown
                    ? number(counts.unknown) + " " + t("unknown", "未知")
                    : "HA · " + ha}
              </span>
            </>
          )}
        </div>
        <div className="badge-dots" aria-hidden="true">
          {faces.map(([name], i) => (
            <i key={name} data-on={face === i} />
          ))}
        </div>
      </div>
      <div className="badge-controls">
        <div className="badge-meta">
          <b>{t("1.28″ preview", "1.28 英寸预览")}</b>
          <span>240 × 240 px</span>
          <button
            aria-label={t("Refresh display", "刷新圆屏")}
            onClick={() => {
              refresh();
              home.refresh();
            }}
          >
            <HubIcon name="RefreshCw" />
          </button>
        </div>
        <div
          className="badge-picker"
          role="group"
          aria-label={t("Screen", "切换画面")}
        >
          {faces.map(([name, icon], i) => (
            <button
              key={name}
              aria-label={name}
              aria-pressed={i === face}
              onClick={() => select(i)}
            >
              <HubIcon name={icon} />
              <span>{name}</span>
              <small>{labels[i]}</small>
            </button>
          ))}
        </div>
        <small>
          {unavailable
            ? t("Activity unavailable", "会话数据不可用")
            : time
              ? t("Activity updated ", "会话更新于 ") + time
              : t("Connecting…", "正在连接…")}{" "}
          ·{" "}
          {t("Returns to overview when alerts clear", "提示解除后自动返回总览")}
        </small>
      </div>
    </div>
  );
}

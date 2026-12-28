import { useEffect, useRef, useState } from "react";
import { readBoard } from "./board-client";
import { HubIcon } from "./hub-icon";
import { t } from "./pwa-language";

export const service = {
  disabled: t("Not connected", "未接入"),
  configuration_error: t("Check configuration", "配置异常"),
  denied: t("Access denied", "无权访问"),
  unreachable: t("Source unreachable", "来源不可达"),
  partial: t("Some entities unavailable", "部分实体不可用"),
  up: t("Reachable", "可访问"),
  unknown: t("Unknown", "未知"),
};
const collection = {
  fresh: t("Live", "采集正常"),
  stale: t("Stale", "采样已过期"),
  disconnected: t("Collector disconnected", "采集中断"),
  partial: t("CPU unavailable", "CPU 未知"),
  unknown: t("Collector unknown", "采集未知"),
};
type Device = {
  id: "rp4" | "pc" | "rp5";
  state: "up" | "unknown";
  collection: keyof typeof collection;
  sample_at?: string;
  cpu_percent?: number;
};
type Health = {
  service: keyof typeof service;
  as_of?: string;
  devices?: Device[];
};

// Independent of session traffic. Only keep sample times across source outages.
export function useHomeHealth(logout: () => void) {
  const [view, set] = useState<Health>();
  const refresh = useRef(() => {});
  useEffect(() => {
    let timer = 0,
      busy = false,
      pending = false;
    const expiries: number[] = [];
    const ctl = new AbortController();
    async function read() {
      if (busy || ctl.signal.aborted || document.hidden) return;
      busy = true;
      clearTimeout(timer);
      const started = performance.now();
      let data: Health;
      try {
        data = await readBoard(
          "/home-health",
          AbortSignal.any([ctl.signal, AbortSignal.timeout(6000)]),
          logout,
        );
        if (
          !data ||
          !Object.hasOwn(service, data.service) ||
          (data.devices && !Array.isArray(data.devices))
        )
          throw Error();
      } catch {
        data = { service: "unknown" };
      }
      busy = false;
      if (ctl.signal.aborted) return;
      expiries.splice(0).forEach((id) => clearTimeout(id));
      if (
        ["denied", "disabled", "configuration_error"].includes(data.service)
      ) {
        pending = false;
        set({ service: data.service });
        return;
      }
      const now = Date.parse(data.as_of ?? "") + performance.now() - started;
      for (const d of data.devices ?? []) {
        if (d.state !== "up") continue;
        const left = Date.parse(d.sample_at ?? "") + 75000 - now;
        if (!(left > 0 && left <= 75000)) {
          d.state = "unknown";
          d.collection = "stale";
          delete d.cpu_percent;
          continue;
        }
        // One collector can stop while the other is still reporting.
        expiries.push(
          window.setTimeout(() => {
            set(
              (old) =>
                old && {
                  ...old,
                  devices: old.devices?.map((item) =>
                    item.id === d.id
                      ? {
                          id: d.id,
                          sample_at: d.sample_at,
                          state: "unknown",
                          collection: "stale",
                        }
                      : item,
                  ),
                },
            );
            void read();
          }, left),
        );
      }
      set((old) => ({
        ...data,
        devices: (["rp4", "pc", "rp5"] as const).map((id) => {
          const d = data.devices?.find((x) => x.id === id);
          const previous = old?.devices?.find((x) => x.id === id);
          return {
            id,
            state: "unknown" as const,
            collection: "unknown" as const,
            sample_at: previous?.sample_at,
            ...d,
          };
        }),
      }));
      timer = window.setTimeout(read, pending ? 0 : 15000);
      pending = false;
    }
    refresh.current = () => {
      if (busy) pending = true;
      else void read();
    };
    document.addEventListener("visibilitychange", read);
    window.addEventListener("online", read);
    void read();
    return () => {
      ctl.abort();
      clearTimeout(timer);
      expiries.forEach((id) => clearTimeout(id));
      document.removeEventListener("visibilitychange", read);
      window.removeEventListener("online", read);
    };
  }, [logout]);
  return { view, refresh: () => refresh.current() };
}

export function HomeHealth({ logout }: { logout: () => void }) {
  const { view, refresh } = useHomeHealth(logout);
  if (!view) return null;
  const ok = view.service === "up";
  const disabled = view.service === "disabled";
  return (
    <section
      className="cc-health"
      aria-label={t("Home health", "家庭设备健康")}
    >
      <div>
        <b>Home Assistant</b>
        <span data-state={ok ? "running" : disabled ? "unknown" : "waiting"}>
          {service[view.service]}
        </span>
        {!disabled && (
          <button
            aria-label={t("Refresh health", "刷新健康状态")}
            onClick={refresh}
          >
            <HubIcon name="RefreshCw" />
          </button>
        )}
      </div>
      {view.devices?.map((d) => (
        <div key={d.id}>
          <b>
            {d.id === "pc"
              ? t("PC", "电脑")
              : t("Raspberry Pi ", "树莓派 ") + d.id.slice(2)}
          </b>
          <span data-state={d.state === "up" ? "running" : "unknown"}>
            {d.state === "up" ? t("Online", "在线") : service.unknown}
          </span>
          {d.state === "up" && d.cpu_percent != null && (
            <span>CPU {d.cpu_percent}%</span>
          )}
          <small>
            {collection[d.collection]}
            {d.sample_at &&
              " · " +
                t("Last sample", "最后采样") +
                " " +
                new Date(d.sample_at).toLocaleString()}
          </small>
        </div>
      ))}
    </section>
  );
}

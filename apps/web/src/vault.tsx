import {useLive} from "./live";
import { useEffect, useState, useRef } from "react";
import { t } from "./pwa-language";
export type Device = {
  Device: string;
  Project: string | null;
  Online: boolean;
  Revoked: boolean;
  Codex: boolean;
  Business: boolean;
  Seen: string | null;
};
export async function vaultAPI(path: string, csrf: string, data?: unknown, signal?: AbortSignal) {
  const res = await fetch(
    "/app/board/vault" + path,
    data
      ? {
          method: "POST",
          headers: { "X-CSRF-Token": csrf, "Content-Type": "application/json" },
          body: JSON.stringify(data),
        }
      : { cache: "no-store", signal },
  );
  if (!res.ok) throw Error(String(res.status));
  return res.json();
}
export function useVaultRows<T>(path: string, csrf: string, enabled: boolean) {
  const [rows, set] = useState<T[]>([]);
  const [loaded, ready] = useState(false);
  const [lost, offline] = useState(false);
  const refresh = useRef<() => void>(() => {});
  useEffect(() => {
    if (!enabled) return;
    let active = true;
    let request: AbortController | undefined;
    const load = async () => {
      request?.abort();
      const current = new AbortController();
      request = current;
      const timeout = window.setTimeout(() => current.abort(), 8000);
      try {
        const data = await vaultAPI(path, csrf, undefined, current.signal);
        if (!Array.isArray(data) || current.signal.aborted) throw Error("Invalid Vault response");
        if (active && request === current) {
          set(data);
          ready(true);
          offline(false);
        }
      } catch {
        if (active && request === current) offline(true);
      } finally {
        clearTimeout(timeout);
      }
    };
    refresh.current = load;
    void load();
    // Heartbeats can lapse without a board event. Refresh only open panels.
    const timer = window.setInterval(() => { if (!document.hidden) void load(); }, 10000);
    return () => {
      clearInterval(timer);
      active = false;
      refresh.current = () => {};
      request?.abort();
    };
  }, [path, csrf, enabled]);
  useLive("vault", () => refresh.current(), false, enabled);
  return { rows, set, loaded, lost, retry: () => refresh.current() };
}

export function DeviceRead({loaded,lost,retry}: {loaded:boolean;lost:boolean;retry:()=>void}) {
  if (lost) return <p role="alert">
    {loaded ? t("Device refresh failed. Showing last known devices.", "设备刷新失败，显示上次确认的设备。")
      : t("Could not load devices.", "设备读取失败。")}{" "}
    <button type="button" onClick={retry}>{t("Retry", "重试")}</button>
  </p>;
  return loaded ? null : <p role="status">{t("Loading devices…","正在读取设备…")}</p>;
}

export function Devices({ csrf, project }: { csrf: string; project: string }) {
  const [open, toggle] = useState(false),
    [error, fail] = useState(false);
  const list = useVaultRows<Device>("", csrf, open);
  const { rows: devices, set, retry } = list;
  async function revoke(device: string) {
    fail(false);
    try {
      await vaultAPI("", csrf, { action: "revoke", device });
      set(rows => rows.map(d => d.Device === device ? {...d,Revoked:true,Online:false} : d));
      retry();
    } catch {
      fail(true);
    }
  }
  return (
    <details className="vault-panel"
      onToggle={(e) => {
        toggle(e.currentTarget.open);
        fail(false);
      }}
    >
      <summary>{t("Device management", "设备管理")} · WuMode Vault</summary>
      {open && (
        <section>
          <p>
            {t(
              "Agent access is managed in Hub. In Vault → Execution & permissions, check the project, enable Codex and select a local read directory.",
              "在 Hub 管理 Agent 授权。在 Vault → 执行与权限中核对项目、启用 Codex，并选择本机可读目录。",
            )}
          </p>
          <p>{t("Current project", "当前项目")} <code>{project}</code></p>
          <p>{t("The device checks each file locally. Only supported UTF-8 text up to 64 KiB can be read. Check the task’s Vault history for execution results.",
            "每次读取都由本机检查。仅支持不超过 64 KiB 的 UTF-8 文本。在任务的 Vault 执行记录中查看运行状态。")}</p>
          {error && (
            <p role="alert">
              {t(
                "Could not confirm revocation. Check device status.",
                "未能确认撤销结果，请核对设备状态。",
              )}
            </p>
          )}
          <DeviceRead {...list} />
          {list.loaded && !list.lost && !devices.length && <p>{t("No Vault device connected. Check vault hub_status on the device before connecting.", "暂无 Vault 连接。请先在本机运行 vault hub_status 检查设备。")}</p>}
          {devices.map((d) => (
            <div key={d.Device} className="vault-device">
              <strong>Vault · <code>{d.Device}</code></strong>
              <p>{t("Agent access", "Agent 授权")} · {d.Business
                ? t("Business access enabled", "已开启统一授权")
                : t("Check device access in Hub", "请在 Hub 核对设备授权")}</p>
              <p>{t("Vault connection", "Vault 连接")} ·{" "}
              {d.Revoked
                ? t(
                    "Revoked · local stop unconfirmed",
                    "已撤销 · 本机停止未确认",
                  )
                : d.Online
                  ? t("Online", "在线")
                  : d.Seen ? t("Offline", "离线") : t("Awaiting first connection", "尚未连接")}{" "}
              · {d.Seen ? new Date(d.Seen).toLocaleString() : "—"}</p>
              <p>{t("Local project", "本机项目")} · <code>{d.Project ?? "—"}</code>
              {" · "}{d.Codex ? "Codex" : t("AI off", "AI 未启用")}</p>
              {!d.Revoked && <p>{!d.Online
                ? t("Check vault hub_status and start Vault locally.", "请在本机运行 vault hub_status，检查 Vault 服务是否启动。")
                : d.Project !== project
                  ? t("Select this project in Vault before dispatch.", "请先在 Vault 中切换到当前项目。")
                  : t("Check the directory and file restrictions in Vault → Execution & permissions.", "在 Vault → 执行与权限中核对目录和文件限制。")}</p>}
              {!d.Revoked && (
                <button
                  type="button"
                  disabled={list.lost}
                  onClick={() =>
                    confirm([d.Device,
                      t("Disconnect this Vault device from Hub? This blocks future sync and deliveries. Agent access stays unchanged. Check running processes locally.",
                        "要断开此 Vault 设备与 Hub 的连接吗？断开后将拒绝后续同步和派发，Agent 授权保持不变。请在本机确认运行中的进程是否停止。")
                    ].join("\n")) && revoke(d.Device)
                  }
                >
                  {t("Disconnect Vault", "断开 Vault 连接")}
                </button>
              )}
            </div>
          ))}
        </section>
      )}
    </details>
  );
}

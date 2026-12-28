import { useState } from "react";
import { useVaultRows, vaultAPI } from "./vault";
import { t } from "./pwa-language";
type Run = {
  id: string;
  device: string;
  project_id: string;
  actor: string;
  file: string;
  created: string;
  expires: string;
  state: string;
  offered: boolean;
  control: string | null;
  revoked: boolean;
  online: boolean;
  observation?: string | null;
  order_uncertain?: boolean;
  events: { state: string; at: number; disposition?: string; sequence?: number }[] | null;
};
const names: Record<string, string> = {
  expired_unsent: "未投递，已过期",
  unconfirmed: "已发出，设备未确认",
  approval_expired: "审批已过期",
  observation_lost: "观察中断，本机状态未知",
  queued: "Hub 已受理，等待设备领取",
  requested: "等待本机审批",
  once: "已批准一次",
  timed: "已限时批准",
  starting: "启动中",
  running: "运行中",
  paused: "已暂停",
  control_failed: "控制失败",
  residual: "仍有进程未停止",
  finished: "已结束，结果在 Vault 查看",
  failed: "执行失败",
  denied: "已拒绝",
  expired: "已过期",
  stopped: "已停止",
  revoked: "已撤权",
  pause: "暂停",
  resume: "恢复",
  stop: "停止",
};
function label(state: string) {
  const observations: Record<string, string> = {
    queued: "Accepted by Hub, awaiting delivery",
    finished: "Completed on device · read result in Vault",
    expired_unsent: "Expired before delivery",
    unconfirmed: "Offered · device acknowledgement pending",
    approval_expired: "Approval expired",
    observation_lost: "Observation lost · local state unknown",
  };
  return t(observations[state] ?? state, names[state] ?? state);
}
export function VaultHistory({ task, csrf }: { task: string; csrf: string }) {
  const [open, setOpen] = useState(false);
  return <details className="vault-panel" onToggle={event => setOpen(event.currentTarget.open)}>
    <summary>{t("Vault execution history", "Vault 执行记录")}</summary>
    {open && <History key={task} task={task} csrf={csrf} />}
  </details>;
}
export function History({ task, csrf }: { task: string; csrf: string }) {
  const {rows:runs,set,lost,retry,loaded} = useVaultRows<Run>("/history/" + task, csrf, true);
  const [error, fail] = useState(false);
  const [busy,wait]=useState(false);
  async function control(id: string, action: string) {
    const run=runs.find(item=>item.id===id);
    if(!run || busy || (action==="stop" && !confirm([task,run.device,run.file,id,t("Request stop? Wait for the device to confirm. This does not revoke access.","请求停止？需等待设备确认，不会撤销授权。")].join("\n"))))return;
    wait(true);
    fail(false);
    try {
      await vaultAPI("/control", csrf, { id, action });
      set((prev) =>
        prev.map((r) => (r.id === id ? { ...r, control: action } : r)),
      );
      retry();
    } catch {
      fail(true);retry();
    }finally{wait(false)}
  }
  return (
    <section>
      {!loaded && !lost && <p role="status">{t("Loading history…", "正在读取历史…")}</p>}
      {lost && (
        <p role="status">
          {t(
            "History unavailable. Only previous observations are shown.",
            "历史读取失败，仅显示上次记录。",
          )}
          <button type="button" onClick={retry}>{t("Retry", "重试")}</button>
        </p>
      )}
      {error && (
        <p role="alert">
          {t("Request unconfirmed. Check Vault.", "请求未确认，请查看 Vault。")}
        </p>
      )}
      {loaded && !lost && !runs.length && <p>{t("No Vault runs for this task.", "此任务暂无 Vault 执行记录。")}</p>}
      {runs.map((r) => {
        const ended = [
          "finished",
          "stopped",
          "denied",
          "failed",
          "expired",
        ].includes(r.state);
        return (
          <article key={r.id}>
            <strong>Codex · {r.state === "stopped" && !r.offered
              ? t("Cancelled before delivery", "已在派发前取消")
              : label(r.observation || r.state)}</strong>
            {r.observation === "unconfirmed" && ended && " · " + label("expired")}
            {r.observation === "observation_lost" && (
              <span> · {t("Last observed", "最后记录")} {label(r.state)}</span>
            )}{" "}
            {r.order_uncertain && <p role="status">{t("Event order unclear. Showing the last confirmed state.", "事件顺序不明，保留最后确认状态。")}</p>}
            {new Date(r.created).toLocaleString()}
            <p>
              {t("Requested by", "发起人")} {r.actor} · Vault {r.device} ·{" "}
              {r.project_id} / {r.file}
            </p>
            {!ended && (
              <>
                {r.revoked
                  ? t(
                      "Access revoked. Local stop unconfirmed.",
                      "已撤销连接，本机停止未确认。",
                    )
                  : !r.online || lost
                    ? t("Offline · actual state unknown", "离线 · 实际状态未知")
                    : null}
                {Date.parse(r.expires) < Date.now() && (
                  <p>
                    {t(
                      "Request expired. Verify locally.",
                      "请求期限已过，请在本机核对。",
                    )}
                  </p>
                )}
                {r.state === "requested" && !r.revoked && r.online && !lost && (
                  <p>
                    {t(
                      "Check the local read scope in Vault → Execution & permissions. Review this request in Vault if required.",
                      "请在 Vault → 执行与权限中核对本机可读范围。需要单独处理时，在 Vault 查看此请求。",
                    )}
                  </p>
                )}
                {r.control && (
                  <p>
                    {label(r.control)} ·{" "}
                    {t(
                      "Requested, awaiting device confirmation",
                      "已请求，等待设备确认",
                    )}
                  </p>
                )}
                {!r.revoked &&
                  ["pause", "resume", "stop"].map((a) => (
                    <button
                      type="button"
                      key={a}
                      disabled={busy || lost || (!r.online && a !== "stop") ||
                        (a === "stop"
                          ? r.control === "stop"
                          : !!r.control ||
                            r.state !== (a === "pause" ? "running" : "paused"))
                      }
                      onClick={() => control(r.id, a)}
                    >
                      {label(a)}
                    </button>
                  ))}
              </>
            )}
            <details>
              <summary>
                {t("Execution timeline", "执行时间线")} · {r.id}
              </summary>
              <ol>
                {r.events?.map((e, i) => (
                  <li key={i}>
                    {new Date(e.at * 1000).toLocaleString()} · {label(e.state)}
                    {!!e.sequence && " · #" + e.sequence}
                    {e.disposition && ["late","terminal","ambiguous"].includes(e.disposition) && t(" · History only", " · 仅记入历史")}
                  </li>
                ))}
              </ol>
            </details>
          </article>
        );
      })}
    </section>
  );
}

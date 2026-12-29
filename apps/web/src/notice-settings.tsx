import { type Ref, useImperativeHandle, useEffect, useState } from "react";
import { useDraftGuard } from "./use-draft-guard";
import type { RequestJSON } from "./inbox";
import { t } from "./pwa-language";
import { localDigest, nextDigest } from "./notice-time";

export type Pref = {
  channels?: string[];
  muted?: string[];
  projects?: string[];
  events?: Record<string, string[]>;
  digest?: number;
  digest_zone?: string;
  inbox?: boolean;
  quiet?: {
    zone: string;
    start: string;
    end: string;
    except_priorities?: string[];
  };
};
const channels: Record<string, string> = {
  inbox: t("In-app", "站内"),
  push: t("Web Push", "浏览器推送"),
  ha: "Home Assistant",
  desktop: t("Desktop", "桌面"),
  mirror: t("Mirror", "镜面"),
  phone: t("Phone", "手机"),
  wake: t("Wake display", "唤醒屏幕"),
};
const eventNames: Record<string, string> = {
  "ticket.progress": t("Task progress","任务进展"),
  "ticket.blocked": t("Blocked task","任务受阻"),
  "ticket.acceptance": t("Task acceptance","任务验收"),
  "ticket.delivery": t("Task delivery","任务交付"),
  "calendar.reminder": t("Calendar reminder","日历提醒"),
  "system.alert": t("System alert","系统警报"),
};
const defaults = ["mirror", "phone", "ha", "wake"];
function toggle(values: string[], v: string) {
  return values.includes(v) ? values.filter((s) => s !== v) : [...values, v];
}
async function fingerprint(sub: PushSubscription) {
  const digest = await crypto.subtle.digest(
    "SHA-256",
    new TextEncoder().encode(sub.endpoint),
  );
  return Array.from(new Uint8Array(digest), (n) =>
    n.toString(16).padStart(2, "0"),
  ).join("");
}
async function registration() {
  const reg = await navigator.serviceWorker.getRegistration("/app/");
  if (!reg?.active || !reg.pushManager) throw Error();
  return reg;
}
export function Preferences({
  ref,
  initial,
  request,
  names,
  events,
  saved,
}: {
  ref?: Ref<{ canDismiss: () => boolean }>;
  initial: Pref;
  request: RequestJSON;
  names: Record<string, string>;
  events: string[];
  saved: () => void;
}) {
  const [p, set] = useState(initial),
    [status, message] = useState(""),
    [busy, wait] = useState(false),
    [key, publicKey] = useState(""),
    [enabled, on] = useState(false),
    [event, select] = useState("");
  const [baseline, remember] = useState(initial);
  const [denied, setDenied] = useState(false);
  const dirty = JSON.stringify(p) !== JSON.stringify(baseline);
  const canDismiss = () => !busy && (!dirty || confirm(t("Discard unsaved changes?", "放弃未保存的修改？")));
  useImperativeHandle(ref, () => ({canDismiss}));
  useDraftGuard(busy || dirty, canDismiss);
  const selected = p.channels || defaults;
  const rules = p.events || {};
  const [supported, support] = useState(true);
  const [pushState, report] = useState(t("Checking…", "正在检查…"));
  function update(patch: Partial<Pref>) {
    if (busy) return;
    setDenied(false);
    set({ ...p, ...patch });
    message("");
  }
  useEffect(() => {
    void (async () => {
      try {
        const info = await request("push");
        const reg = await registration(),
          sub = await reg.pushManager.getSubscription();
        const live = !!sub && info.devices.includes(await fingerprint(sub));
        publicKey(info.publicKey || "");
        on(live);
        report(
          live
            ? t("Subscribed on this device", "本设备已订阅")
            : info.publicKey
              ? t("Off on this device", "本设备未启用")
              : t(
                  "Messenger Web Push is not configured",
                  "Messenger 尚未配置 Web Push",
                ),
        );
      } catch {
        support(false);
        report(
          t(
            "Web Push unavailable on this device or service",
            "设备或服务暂不支持 Web Push",
          ),
        );
      }
    })();
  }, []);
  async function push() {
    wait(true);
    try {
      if (!enabled && (await Notification.requestPermission()) !== "granted") {
        report(
          t(
            "Permission denied. Check browser settings.",
            "权限未获批准，请检查浏览器设置。",
          ),
        );
        return;
      }
      const reg = await registration();
      let sub = await reg.pushManager.getSubscription();
      if (enabled) {
        if (sub) {
          const device = await fingerprint(sub);
          const info = await request("push", { remove: device });
          if (info.devices.includes(device)) throw Error();
          await sub.unsubscribe();
        }
        on(false);
        report(t("Unsubscribed", "已取消订阅"));
      } else {
        const data = key.replace(/-/g, "+").replace(/_/g, "/");
        const applicationServerKey = Uint8Array.from(
          atob(data + "=".repeat((4 - (data.length % 4)) % 4)),
          (c) => c.charCodeAt(0),
        );
        const existing = !!sub;
        sub =
          sub ||
          (await reg.pushManager.subscribe({
            userVisibleOnly: true,
            applicationServerKey,
          }));
        try {
          const info = await request("push", { subscription: sub.toJSON() });
          if (!info.devices.includes(await fingerprint(sub))) throw Error();
        } catch (e) {
          if (!existing) await sub.unsubscribe();
          throw e;
        }
        on(true);
        report(t("Subscribed on this device", "本设备已订阅"));
      }
    } catch {
      report(
        t(
          "Change unconfirmed. Reopen settings to verify.",
          "更改未确认，请重新打开设置核对。",
        ),
      );
    } finally {
      wait(false);
    }
  }
  async function save(withoutDesktop=false) {
    if (!dirty || busy) return;
    wait(true);
    message(t("Saving…", "正在保存…"));
    try {
      if (
        !withoutDesktop && selected.includes("desktop") &&
        globalThis.Notification?.permission !== "granted" &&
        (await globalThis.Notification?.requestPermission().catch(() => "denied")) !== "granted"
      ) {
        setDenied(true);
        message(t("Desktop permission denied. No changes were saved.", "桌面权限未获批准，本次所有设置均未保存。"));
        return;
      }
      setDenied(false);
      const next = withoutDesktop ? {...p,channels:selected.filter(c=>c!=="desktop")} : p;
      await request("preferences", next);
      const verified = await request("preferences");
      if(withoutDesktop && verified.channels?.includes("desktop"))throw Error();
      set(verified);
      remember(verified);
      saved();
      message(t("Saved", "已保存"));
    } catch {
      message(
        t(
          "Save unconfirmed. Check the times or reload.",
          "保存未确认，请核对时间或重新加载。",
        ),
      );
    } finally {
      wait(false);
    }
  }
  const zone = p.quiet?.zone ?? p.digest_zone ?? (p.digest===undefined ? Intl.DateTimeFormat().resolvedOptions().timeZone : "UTC");
  const zones = new Set([zone, "UTC", ...Intl.supportedValuesOf("timeZone")]);
  const legacy=p.digest!==undefined && !p.digest_zone;
  const [now,tick]=useState(Date.now);
  useEffect(()=>{
    const timer=setInterval(()=>tick(Date.now()),30000);
    return ()=>clearInterval(timer);
  },[]);
  const preview=p.digest===undefined ? "" : localDigest(nextDigest(p.digest,p.digest_zone ?? "UTC",now),zone);
  const digestTime=legacy ? preview.slice(-5) : new Date((p.digest??540)*60000).toISOString().slice(11,16);
  function changeZone(value:string) {
    const [hour,minute]=digestTime.split(":").map(Number);
    update({
      quiet:p.quiet && {...p.quiet,zone:value},
      digest:p.digest===undefined ? undefined : hour*60+minute,
      digest_zone:p.digest===undefined ? undefined : value,
    });
  }
  return (
    <fieldset className="notice-settings" disabled={busy} aria-busy={busy}>
      <h3>Web Push</h3>
      <p>{pushState}</p>
      <button
        disabled={busy || !supported || (!enabled && !key)}
        onClick={push}
      >
        {enabled
          ? t("Unsubscribe this device", "取消本设备订阅")
          : t("Enable on this device", "在本设备启用")}
      </button>
      <small>
        {t(
          "Works with the Hub tab closed. Only a count is sent.",
          "关闭 Hub 标签页后仍可提醒，仅推送数量。",
        )}
      </small>
      <fieldset disabled={busy}>
        <legend>{t("Channels", "渠道")}</legend>
        {Object.keys(channels)
          .filter((c) => c !== "push")
          .map((c) => (
            <label key={c}>
              <input
                type="checkbox"
                checked={
                  c === "inbox" ? p.inbox !== false : selected.includes(c)
                }
                onChange={() =>
                  update(
                    c === "inbox"
                      ? { inbox: p.inbox === false }
                      : { channels: toggle(selected, c) },
                  )
                }
              />
              {channels[c]}
            </label>
          ))}
      </fieldset>
      <h3>{t("Project subscriptions", "项目订阅")}</h3>
      {Object.entries(names).map(([id, name]) => (
        <label key={id}>
          <input
            type="checkbox"
            checked={
              !p.muted?.includes(id) && (!p.projects || p.projects.includes(id))
            }
            onChange={(e) =>
              update({
                muted: e.target.checked
                  ? (p.muted || []).filter((v) => v !== id)
                  : [...(p.muted || []), id],
                projects:
                  p.projects && e.target.checked
                    ? [...new Set([...p.projects, id])]
                    : p.projects,
              })
            }
          />
          {name}
        </label>
      ))}
      <h3>{t("Channels per event", "按事件选择渠道")}</h3>
      <select
        aria-label={t("Event", "事件")}
        value={event}
        onChange={(e) => select(e.target.value)}
      >
        <option value="">{t("Select event", "选择事件")}</option>
        {[
          ...new Set([
            ...events,
            ...Object.keys(rules),
            "ticket.progress",
            "ticket.blocked",
            "ticket.acceptance",
            "ticket.delivery",
            "calendar.reminder",
            "system.alert",
          ]),
        ].map((k) => (
          <option value={k} key={k}>{eventNames[k] ? eventNames[k] + " · " + k : k.replace(/[._]/g, " ")}</option>
        ))}
      </select>
      {event && (
        <>
          <small>
            {t(
              "Channel permissions and subscriptions still apply.",
              "仍需启用相应渠道并授权。",
            )}
          </small>
          {Object.keys(channels).map((c) => {
            const values =
              rules[event] ||
              (event.endsWith(".progress") ? ["inbox"] : Object.keys(channels));
            return (
              <label key={c}>
                <input
                  type="checkbox"
                  disabled={c === "push" && (!supported || (!enabled && !key))}
                  checked={values.includes(c)}
                  onChange={() =>
                    update({ events: { ...rules, [event]: toggle(values, c) } })
                  }
                />
                {channels[c]}
              </label>
            );
          })}
        </>
      )}
      <h3>{t("Quiet hours", "免打扰")}</h3>
      {(p.quiet || p.digest!==undefined) && <label>
        {t("Quiet hours and digest time zone","免打扰和摘要时区")}
        <select aria-label={t("Notification time zone","通知时区")} value={zone} onChange={e=>changeZone(e.target.value)}>
          {[...zones].map(z=><option key={z}>{z}</option>)}
        </select>
      </label>}
      <label>
        <input
          type="checkbox"
          checked={!!p.quiet}
          onChange={() =>
            update({
              quiet: p.quiet
                ? undefined
                : {
                    zone,
                    start: "22:00",
                    end: "07:00",
                  },
            })
          }
        />
        {t("Delay alerts", "延迟提醒")}
      </label>
      {p.quiet && (
        <div>
          {p.quiet.zone}{" "}
          {(["start", "end"] as const).map((k) => (
            <label key={k}>
              {k === "start" ? t("Start", "开始") : t("End", "结束")}
              <input
                type="time"
                value={p.quiet![k]}
                onChange={(e) =>
                  update({ quiet: { ...p.quiet!, [k]: e.target.value } })
                }
              />
            </label>
          ))}
        </div>
      )}
      <h3>{t("Web Push schedule", "浏览器推送时间")}</h3>
      <label>
        <input
          type="checkbox"
          checked={p.digest !== undefined}
          onChange={() =>
            update({ digest: p.digest === undefined ? 540 : undefined, digest_zone:p.digest===undefined ? zone : undefined })
          }
        />
        {t(
          "Daily summary instead of instant delivery",
          "每日定时摘要，关闭则即时投递",
        )}
      </label>
      {p.digest !== undefined && (
        <input
          type="time"
          aria-label={t("Digest time", "摘要时间")}
          value={digestTime}
          onChange={(e) => {
            if (Number.isFinite(e.target.valueAsNumber)) update({ digest: e.target.valueAsNumber / 60000, digest_zone:zone });
          }}
        />
      )}
      {preview && <p aria-live="polite">
        {t("Next scheduled summary","下次计划摘要")} · {preview} {zone}
        {p.quiet && <small>{t(" Quiet hours may delay delivery."," 免打扰时段内可能延后投递。")}</small>}
      </p>}
      {legacy && <p>{t("Existing schedule follows UTC. The next local time is shown.","旧设置按 UTC 运行，当前显示下一次的当地时间。")}
        <button type="button" onClick={()=>changeZone(zone)}>{t("Keep this local time","固定此当地时间")}</button>
      </p>}
      {denied && <div>
        <button type="button" onClick={()=>void save(true)}>{t("Turn off desktop notifications and save other settings","关闭桌面通知并保存其余设置")}</button>
        <button type="button" onClick={()=>{setDenied(false);message("")}}>{t("Return to editing","返回编辑")}</button>
      </div>}
      <footer>
        <button disabled={busy || !dirty} onClick={()=>void save()}>
          {t("Save settings", "保存设置")}
        </button>
        <span role="status">{status}</span>
      </footer>
    </fieldset>
  );
}

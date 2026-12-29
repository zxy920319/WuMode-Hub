import { useEffect, useState } from "react";
import { t } from "./pwa-language";

type Snapshot = {
  checked_at:string;
  revision?:string;
  files:string;
  memory:string;
  certificate:string;
  expires_at?:string;
  backup:string;
};
type Failure = "denied"|"offline"|"stale";
const ttl = 5 * 60_000;
const date = (x:string) => new Date(x).toLocaleString();

export function Maintenance() {
  const [snapshot, show] = useState<Snapshot|Failure>();
  const [attempt, retry] = useState(0);
  useEffect(() => {
    const controller = new AbortController();
    let timer:number|undefined;
    let expires=0;
    const stale = () => {
      if(expires && Date.now() >= expires) show("stale");
    };
    document.addEventListener("visibilitychange", stale);
    async function read() {
      try {
        const res = await fetch("/owner/maintenance", {
          signal:AbortSignal.any([controller.signal,AbortSignal.timeout(6000)]),
          redirect:"error", cache:"no-store"
        });
        if(controller.signal.aborted) return;
        if(res.status===401 || res.status===403) return show("denied");
        if(!res.ok) return show("offline");
        const data:Snapshot = await res.json();
        if(controller.signal.aborted) return;
        const checked = Date.parse(data?.checked_at);
        if(!Number.isFinite(checked) || data.backup!=="check_on_host") return show("offline");
        const now=Date.now();
        expires=checked+ttl;
        if(expires<=now || checked>now+60_000) return show("stale");
        show(data);
        timer=window.setTimeout(()=>show("stale"),expires-now);
      } catch {
        if(!controller.signal.aborted) show("offline");
      }
    }
    void read();
    return () => {
      controller.abort();
      window.clearTimeout(timer);
      document.removeEventListener("visibilitychange",stale);
    };
  },[attempt]);
  const s = typeof snapshot==="object" ? snapshot : undefined;
  const revision = s && typeof s.revision==="string" && /^[0-9a-f]{40}$/.test(s.revision) ? s.revision : "";
  const memory = s?.memory==="indexed" ? t("Local index matches the writable library","本地索引与可写资料库一致")
    : s?.memory==="pending" ? t("Index or write pending. Check memory-status.","索引或写入待核对，请检查 memory-status。")
    : s?.memory==="read_only" ? t("Read-only. Check the write policy.","只读，请核对写入策略。")
    : s?.memory==="external" ? t("External source. Check the source index.","外部来源，请另查索引状态。")
    : s?.memory==="not_configured" ? t("Not configured","未配置")
    : t("Unavailable. Check the original volume.","不可用，请核对原数据卷。");
  const expiry = s?.expires_at && Number.isFinite(Date.parse(s.expires_at)) ? s.expires_at : "";
  const valid = expiry && Date.parse(expiry)>Date.now();
  const certificate = s?.certificate==="outside_validity" ? t("Outside validity. Check the clock and renew.","不在有效期内，请校时并检查续期。")
    : valid && s?.certificate==="renew_soon" ? t("Renew soon","请尽快续期")+" · "+date(expiry)
    : valid && s?.certificate==="within_validity" ? t("Expires","到期时间")+" "+date(expiry)
    : t("Unverified. Check the HTTPS endpoint.","未核实，请核对 HTTPS 入口。");
  return <article className="maintenance">
    <strong>{t("Self-hosted Hub","自托管 Hub")}</strong>
    <button type="button" disabled={!snapshot} onClick={()=>{show(undefined);retry(n=>n+1);}}>
      {t("Check server","核对服务器")}
    </button>
    <p role="status">{s ? t("Server check · ","服务器核对 · ")+date(s.checked_at)
      : snapshot==="denied" ? t("Sign in as the owner to check this server.","请使用工作区所有者身份登录后核对。")
      : snapshot==="stale" ? t("Status expired. Check the clock and refresh.","状态已过期，请校时后重新核对。")
      : snapshot==="offline" ? t("Status unavailable. Check the service and retry.","无法读取状态，请检查服务并重试。")
      : t("Checking…","正在核对…")}</p>
    {s && <dl>
      <dt>{t("Running build","运行版本")}</dt>
      <dd>{revision ? <code title={revision}>{revision.slice(0,12)}</code> : t("Unknown. Check the server image.","未知，请核对服务器镜像。")}</dd>
      <dt>{t("File storage","文件存储")}</dt>
      <dd>{s.files==="reachable" ? t("Reachable. Writes not tested.","可访问，未测试写入。") : t("Check the storage location below.","未能访问，请在下方核对存储位置。")}</dd>
      <dt>Memory</dt><dd>{memory}</dd>
      <dt>{t("TLS certificate","网站证书")}</dt><dd>{certificate} {t("Verify client trust separately.","客户端信任需另行核对。")}</dd>
      <dt>{t("Last backup","最近备份")}</dt><dd>{t("Unverified. Run --backup-status on the host.","未核实。请在主机运行 --backup-status。")}</dd>
    </dl>}
    <details>
      <summary>{t("Diagnostics, backup and upgrade","诊断、备份与升级")}</summary>
      <p>{t("Use the original kit on the server. Run --diagnose with the instance directory. Keep keys on the host.","在服务器上使用原套件，向 --diagnose 传入实例目录。密钥只留在主机。")}</p>
      <p>{t("Before upgrading, check backup support in the kit README. Stop writes, use --backup and verify the archive. Restore to a new directory with --restore or --restore-private. Keep the original data until verified.","升级前先查套件 README 的备份适用范围。停写后用 --backup 备份并验证归档。用 --restore 或 --restore-private 恢复到新目录，验收前保留原数据。")}</p>
    </details>
  </article>;
}

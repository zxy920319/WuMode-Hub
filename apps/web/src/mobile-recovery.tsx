import { useEffect, useState } from "react";
import { t } from "./pwa-language";

type Issued = { project:string; link:string; origin:string; name:string; devices:string[];
  expires:string; qr:string; workspace:string; fingerprint?:string };

export function MobileRecovery({csrf,projects,candidates}:{
  csrf:string; projects:{id:string;name:string}[]; candidates:string[];
}) {
  const [project,select]=useState(projects[0]?.id || "");
  const [card,display]=useState<Issued | "expired">();
  const [busy,wait]=useState(false);
  const [message,report]=useState("");
  const [address,edit]=useState("");
  const selected=projects.some(p=>p.id===project)?project:projects[0]?.id;
  useEffect(()=>{
    if(!card || card==="expired")return;
    let timer:number;
    function check(){
      clearTimeout(timer);
      const remaining=deadline-Date.now();
      if(remaining>0)timer=window.setTimeout(check,Math.min(remaining,300000));
      else display(current=>current===card?"expired":current);
    }
    const deadline=Date.parse(card.expires);
    check();
    document.addEventListener("visibilitychange",check);
    window.addEventListener("pageshow",check);
    window.addEventListener("focus",check);
    return ()=>{
      clearTimeout(timer);
      document.removeEventListener("visibilitychange",check);
      window.removeEventListener("pageshow",check);
      window.removeEventListener("focus",check);
    };
  },[card]);
  async function issue() {
    wait(true);display(undefined);report("");
    try {
      const r=await fetch("/owner/mobile-recovery",{method:"POST",cache:"no-store",redirect:"error",
        headers:{"Content-Type":"application/json","X-CSRF-Token":csrf},
        body:JSON.stringify({Action:"issue",Project:selected})});
      if(!r.ok)throw Error();
      const data:Issued=await r.json();
      if(data.origin!==location.origin || data.project!==selected)throw Error();
      display(Date.parse(data.expires)>Date.now()?data:"expired");
    } catch {report(t("Check your session and project, then retry.","请核对登录和项目后重试。"))}
    finally {wait(false)}
  }
  async function read(file:File){
    try {
      if(file.size>4096)throw Error();
      const link=JSON.parse(await file.text());
      const prefix=location.origin+"/owner/#move=";
      if(typeof link!=="string" || !link.startsWith(prefix) || !/^[A-Za-z0-9_-]{43}$/.test(link.slice(prefix.length)))throw Error();
      location.assign(link);
    } catch {report(t("Invalid file or different site. Import on the verified new Hub.","文件无效或站点不符。请在核对过的新 Hub 导入。"))}
  }
  function visit(value:string) {
    try {
      const url=new URL(value);
      // Check the raw boundary too. URL normalizes dot segments and empty
      // delimiters, which must not turn a path or a query into an origin.
      if(url.protocol!=="https:" || !/^https:\/\/[^@\\/?#\s]+\/?$/i.test(value) ||
        url.username || url.password || url.pathname!=="/" || url.search || url.hash)throw Error();
      report("");
      if(confirm(t("Check the new address before signing in. Your session stays here.","请核对新地址，到新站点后需要重新登录。")+"\n"+url.origin))
        location.assign(url.origin+"/owner/#move-start");
    }catch{report(t("Use an HTTPS origin without a path.","请填写不带路径的 HTTPS 地址。"))}
  }
  return <details className="mobile-recovery">
    <summary>{t("Move Hub or reconnect a phone","Hub 换址与手机恢复")}</summary>
    <p>{t("On the new Hub, select a project and scan with your phone. Verify the site before signing in. Each link works once for five minutes. Generating a new link replaces the old one.","在新 Hub 选择项目，用手机扫码。登录前请核对站点。链接五分钟内可用一次，重新生成会使旧链接失效。")}</p>
    {selected && <fieldset disabled={busy}>
      <label>{t("Project to reopen","要恢复的项目")}
        <select value={selected} onChange={e=>{select(e.target.value);display(undefined)}}>
          {projects.map(p=><option key={p.id} value={p.id}>{p.name}</option>)}
        </select>
      </label>
      {card==="expired" && <p role="status">{t("Recovery QR expired. Generate a new one to continue.","恢复二维码已过期，请重新生成。")}</p>}
      <button type="button" onClick={()=>void issue()}>{card==="expired"?t("Regenerate recovery QR","重新生成恢复二维码"):t("Generate recovery QR","生成恢复二维码")}</button>
    </fieldset>}
    {card && card!=="expired" && card.project===selected && <div>
      <strong>{card.origin} · {card.name}</strong>
      <p>{t("Workspace","工作区")} · {card.workspace}</p>
      <p>{t("Instance fingerprint","实例指纹")} · {card.fingerprint||t("Unavailable","不可用")}</p>
      <p>{t("Authorized devices","已授权设备")} · {card.devices.join(", ")||t("None","无")}</p>
      <img width="220" height="220" src={"data:image/png;base64,"+card.qr} alt={t("Single-use recovery QR","一次性恢复二维码")}/>
      <p>{t("Expires","到期时间")} · {new Date(card.expires).toLocaleTimeString()}</p>
      <a download="wumode-move.json" onClick={event=>{
        if(!(Date.parse(card.expires)>Date.now())){
          event.preventDefault();
          display("expired");
        }
      }} href={"data:application/json;charset=utf-8,"+encodeURIComponent(JSON.stringify(card.link))}>{t("Download recovery file","下载恢复配置")}</a>
    </div>}
    <label>{t("Import recovery file on this Hub","在本站导入恢复配置")}
      <input type="file" accept=".json,application/json" onChange={e=>{const file=e.target.files?.[0];e.target.value="";if(file)void read(file)}}/>
    </label>
    <p>{t("Moving to a different site? Check the address first. Sign in again and update your bookmark or reinstall the PWA.","要前往新站点？请先核对地址，重新登录后更新书签或重新安装 PWA。")}</p>
    {candidates.map(origin=><button type="button" key={origin} onClick={()=>visit(origin)}>{origin}</button>)}
    <form onSubmit={e=>{e.preventDefault();visit(address)}}>
      <fieldset><label>{t("New Hub address","新 Hub 地址")}<input type="url" required placeholder="https://hub.example" value={address} onChange={e=>edit(e.target.value.trim())}/></label>
        <button>{t("Check address","核对地址")}</button></fieldset>
    </form>
    {message && <p role="alert">{message}</p>}
  </details>
}

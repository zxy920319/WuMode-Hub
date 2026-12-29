import { FileStorage } from "./file-storage";
import { Maintenance } from "./maintenance";
import { useEffect, useState } from "react";
import { presenceRows } from "./assistant-presence";
import { service } from "./home-health";
import { t } from "./pwa-language";

export type Services = Partial<Record<"git"|"memory"|"reminders"|"mqtt"|"files",boolean>>;
const unknown=t("Unknown","未知"), checking=t("Checking…","正在核对…"), denied=t("Access denied","无权访问");
const configured=t("Configured · verify access","已配置，访问待核对"), off=t("Not configured","未配置");
type Status=[string,"normal"|"idle"|"check"|"fault"];
type Row=[string,string,Status,string,string?,string?];
const pending:Status=[checking,"check"], missing:Status=[unknown,"check"];

async function observe(url:string,signal:AbortSignal,csrf?:string):Promise<Status>{
  try{
    const res=await fetch(url,{signal,cache:"no-store",redirect:"error",...(csrf?{
      method:"POST",headers:{"X-CSRF-Token":csrf,"Content-Type":"application/json"},body:JSON.stringify({action:"presence"})
    }:{})});
    if(res.status===403||res.status===401)return [denied,"idle"];
    if(!res.ok)return missing;
    const data=await res.json();
    if(csrf){
      const rows=presenceRows(data);
      if(!rows)return missing;
      if(!rows.length)return [t("No visible devices","暂无可见设备"),"idle"];
      if(!rows.some(d=>d.online))return [t("Offline","离线"),"check"];
      if(!rows.some(d=>d.online&&d.model))return [t("Model not ready","模型未就绪"),"check"];
      return [t("Online model available","有在线模型"),"normal"];
    }
    const key=data.service as keyof typeof service;
    if(!Object.hasOwn(service,key))return missing;
    return [service[key],key==="up"?"normal":key==="disabled"||key==="denied"?"idle":key==="configuration_error"?"fault":"check"];
  }catch{return missing}
}

export function ServiceGuide({csrf,flags,failed,linked,refresh,busy,revision}:{
  csrf:string;flags?:Services;failed:boolean;linked:boolean;refresh:()=>void;busy:boolean;revision:number
}){
  const [open,expand]=useState(linked);
  const [status,set]=useState<{deck:Status;home:Status;at:string}>();
  useEffect(()=>{if(linked)expand(true)},[linked]);
  useEffect(()=>{
    set(undefined);
    if(!open)return;
    const controller=new AbortController();
    const signal=AbortSignal.any([controller.signal,AbortSignal.timeout(6000)]);
    Promise.all([csrf?observe("/owner/assistant",signal,csrf):missing,observe("/app/board/home-health",signal)])
      .then(([deck,home])=>{
        if(!controller.signal.aborted)set({deck,home,at:new Date().toLocaleString()});
      });
    return ()=>controller.abort();
  },[open,revision,csrf]);
  const flag=(key:keyof Services):Status=>flags?.[key]===true?[configured,"check"]:flags?.[key]===false?[off,"idle"]:missing;
  const host=t("Hub server","Hub 主机"),project=t("Project","项目"),computer=t("Computer","执行电脑");
  const access=t("Manage access","访问管理");
  const standalone=matchMedia("(display-mode: standalone)").matches;
  const rows:Row[]=[
    ["Deck",computer,status?.deck||pending,t("Pair and authorize a computer for dispatch. You can still copy requirements.","派发前配对电脑并授权项目。未连接也能记录任务或复制要求。"),"/owner/#access",access],
    ["CLI / Hook",computer,missing,t("Check session discovery in project overview. Manual handoff needs no Hook.","在项目概况核对会话发现。手动交接不需要 Hook。")],
    ["Messenger",host,flags?.reminders===true?[t("Reminder worker running","提醒进程运行中"),"normal"]:flags?.reminders===false?[t("Reminders not enabled","提醒未启用"),"idle"]:missing,
      t("Check delivery in notifications. You can still see due dates on the board.","在通知中核对送达情况，也可在看板查看到期任务。"),"#notifications",t("Notifications","通知")],
    ["MQTT",host,flag("mqtt"),t("Used for device updates. If sync stalls, refresh the page manually.","用于设备状态同步。更新异常时可手动刷新页面核对。")],
    [t("Project memory","项目记忆"),project,flag("memory"),t("Check project access and index freshness. Use the original task if search is unavailable.","在项目中核对授权与索引。检索不可用时可查原任务。")],
    [t("File storage","文件存储"),host,flag("files"),t("Check the directory or NAS. Keep originals and verify pending writes before retrying.","核对本地目录或 NAS。写入待核对时先保留原件，刷新文件列表再重试。")],
    ["Vault",project,missing,t("Check authorization per task. Previously authorized history stays accessible without new runs.","按任务核对授权。未启动新运行也可查看已获授权的历史。")],
    ["Home Assistant",host,status?.home||pending,t("Optional health data. Check the source in Control Center. Other tools still work.","仅影响系统健康展示。在控制中心核对来源，其他功能仍可使用。")],
    ["Git",project,flag("git"),t("Check the repository and branch rules before verification or delivery. Record tasks without Git.","核验或交付前检查项目仓库和分支规则。记录任务无需 Git。")],
    ["PWA",t("This browser","此浏览器"),[standalone?t("Standalone window","独立窗口"):t("Browser tab","网页访问"),"idle"],
      t("Installation adds a shortcut and does not enable services.","安装只增加本机访问入口，不会启用其他服务。"),"#install",t("Installation guide","安装说明")],
  ];
  return <details className="service-guide" open={open} onToggle={e=>expand(e.currentTarget.open)}>
    <summary>{t("Services and connections","服务与连接")}</summary>
    {open&&<>
      <div className="setup-bar">
        <small role="status">{status?t("Last checked · ","上次核对 · ")+status.at:checking}</small>
        <button type="button" disabled={busy||!status} onClick={refresh}>{t("Refresh status","刷新状态")}</button>
      </div>
      <p>{failed?t("Settings unavailable. Only guidance and accessible status are shown.","无法读取设置，仅展示说明及有权查看的状态。"):
        t("Configuration does not confirm installation, access or delivery.","配置状态不能确认目标电脑的安装情况、权限或送达结果。")}</p>
      <Maintenance key={revision}/>
      {rows.map(([name,scope,[label,tone],help,url,action])=><article key={name}>
        <div><strong>{name}</strong> · {scope}</div>
        <span data-tone={tone}>{label}</span>
        <p>{help} {url&&<a href={url}>{action}</a>}</p>
        {name===t("File storage","文件存储")&&<FileStorage csrf={csrf}/>}
      </article>)}
    </>}
  </details>;
}

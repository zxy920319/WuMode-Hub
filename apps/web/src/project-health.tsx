import { useEffect, useState } from "react";
import { HookDoctor } from "./hook-doctor";
import { t } from "./pwa-language";

type Device = {deviceId:string; computer:string};
type Check = {code:string;scope:string;state:string;source:string;observed_at:number;revision:number;reason:string;next_action:string};
type Status = {checks:Check[]; expires_at:number; operation:string; project_id:string;device_id:string};
const names:Record<string,string>={
 PR_ENFORCED:t("PR protection","PR 保护"), TICKET_ENFORCED:t("Ticket check","工单验票"),
 DEVICE_LEASE:t("Computer","电脑连接"), SUMMARY_ACCESS:t("Device reports","设备摘要"),
 REVIEW:t("Review","任务评审"), PROJECT_MATCH:t("Repository match","仓库匹配"),
 CLIENT_COMPATIBLE:t("Client","任务组件"), TOOL_APPROVED:t("Tool approval","工具授权"),
 HOOK_WORKING:t("Session discovery","会话发现"),
};
const messages:Record<string,string>={
 unbound_repo:t("No verified repository","未绑定已核实的仓库"),
 off:t("Branch unprotected","目标分支未保护"),
 active:t("Active PR rule","已核实 PR 规则生效"),
 mismatch:t("Wrong check source","验票来源不匹配"),
 unbound:t("Check source not restricted","未限定验票来源"),
 configured:t("Configured, enforcement unverified","已配置，尚未验证强制效果"),
 unknown:t("Unknown","未知"), no_device:t("No computer available","暂无可用电脑"),
 connected:t("Connected","已连接"),expired:t("Expired","已过期"),
 no_access:t("No summary permission","未授权读取摘要"),
 review_available:t("Review is available","可在原任务确认评审"),
 no_review:t("Review unavailable","暂无可用评审入口"),
 not_reported:t("No recent report","尚未收到有效报告"),
 ready:t("Verified by device","设备已核验"),attention:t("Needs attention","需要核对"),
 blocked:t("Unavailable","暂不可用"),not_applicable:t("Not applicable","不适用"),
 record:t("Record work in Hub","先在 Hub 记录"),
 review_rules:t("Check target rules","核对目标分支规则"),
 check_access:t("Check rule access","核对规则读取权限"),review_exceptions:t("Check bypass exceptions","核对例外权限"),
 verify_source:t("Test allowed and denied cases","核对放行和拦截样例"),
 manual:t("Copy requirements or keep a record","可复制要求或先记录"),
 reconnect:t("Reconnect this computer","重新连接电脑"),
 inspect:t("Check the selected operation","按操作核对能力"),
 open_task:t("Open the task to continue","打开任务继续"),
 recheck:t("Check again on the computer","在电脑上重新检查"),
};
type Inspect = (project:string,csrf:string,action:string,data:object,signal:AbortSignal)=>Promise<any>;
type HealthProps = {
 project:string; csrf:string; inspect:Inspect; dispatch:boolean;
 selected:boolean; hasTasks:boolean; onChoose:()=>void; onManual:()=>void;
};
export function ProjectHealth({project,csrf,inspect,dispatch,selected,hasTasks,onChoose,onManual}:HealthProps){
 const [open,toggle]=useState(false);
 const [mode,choose]=useState("repository");
 const [device,pick]=useState("");
 const [devices,list]=useState<Device[]>([]);
 const [data,set]=useState<Status>();
 const [note,notify]=useState("");
 const [refresh,reload]=useState(0);
 useEffect(()=>{if(dispatch){choose("development");toggle(true)}},[dispatch]);
 useEffect(()=>{
   set(undefined);
   if(!open)return;
   const ctrl=new AbortController();
   let timer:number|undefined;
   notify(t("Checking…","正在核对…"));
   (async()=>{
     let id="";
     if(mode!=="repository"){
       const visible:Device[]=await inspect(project,csrf,"list",{},ctrl.signal);
       if(ctrl.signal.aborted)return;
       list(visible);
       if(device&&!visible.some(d=>d.deviceId===device)){pick("");return}
       id=device||visible[0]?.deviceId||"";
     }
     const status:Status=await inspect(project,csrf,"projectHealth",{operation:mode,...(id?{deviceId:id}:{})},ctrl.signal);
     if(ctrl.signal.aborted)return;
     if(status.operation!==mode||status.project_id!==project||(id&&status.device_id!==id)||!status.checks?.length)throw Error();
     set(status);notify("");
     timer=window.setTimeout(()=>{set(undefined);notify(t("Check expired. Refresh to verify.","核对已过期，请刷新。"))},Math.max(0,status.expires_at*1000-Date.now()));
   })().catch(()=>{
     if(!ctrl.signal.aborted){list([]);notify(t("Unknown. Check access or retry. You can still record work.","状态未知，请核对权限或重试。仍可记录工作。"))}
   });
   return ()=>{ctrl.abort();clearTimeout(timer)};
 },[open,project,csrf,device,mode,refresh,inspect]);
 const current=data?.project_id===project&&data?.operation===mode&&(!device||mode==="repository"||data.device_id===device)?data:undefined;
 return <details className="project-health" open={open} onToggle={e=>toggle(e.currentTarget.open)}>
   <summary>{t("Branch protection and computer health","仓库保护与电脑状态")}</summary>
   <div className="work-choice">
     <select aria-label={t("Check operation","核对内容")} value={mode} onChange={e=>choose(e.target.value)}>
       <option value="repository">{t("Repository rules","仓库实际规则")}</option>
       <option value="development">{t("Managed development","受管开发")}</option>
       <option value="hook">{t("Session discovery","自动发现会话")}</option>
       <option value="manual">{t("Manual setup","手动接入")}</option>
     </select>
     {mode!=="repository"&&devices.length>0&&<select aria-label={t("Computer","选择电脑")} value={device||devices[0]?.deviceId} onChange={e=>pick(e.target.value)}>
       {devices.map(d=><option key={d.deviceId} value={d.deviceId}>{d.computer||t("Computer","电脑")} · {d.deviceId.slice(0,8)}</option>)}
     </select>}
     <button onClick={()=>reload(v=>v+1)}>{t("Refresh checks","重新核对")}</button>
   </div>
   <p role="status">{note}</p>
   {mode!=="repository" && <div>
     {!selected && <button onClick={onChoose}>{hasTasks?t("Choose a task or record a goal","选择任务或记录目标"):t("Record a goal","记录工作目标")}</button>}
     {mode==="development" && <p>{t("Managed development requires an authorized computer.","受管开发需要已授权的电脑。")} <a href="/owner/#access">{t("Connect a computer","连接电脑")}</a></p>}
     {mode==="hook" && <p>{t("The CLI Hook reports session events from your computer for automatic discovery. Check the Hook on that computer. Manual handoff still works.","自动发现依靠电脑上的 CLI Hook 上报会话事件。请在运行会话的电脑上检查 Hook，也可以手动接入。")}</p>}
     {mode==="manual" && <><p>{t("No Hook required. Copy read-only instructions and bring evidence back to this task.","无需 Hook。复制只读核对要求，将结果和证据带回原任务。")}</p>
       {selected && <button onClick={onManual}>{t("Preview instructions","预览核对要求")}</button>}</>}
   </div>}
   {mode==="hook"&&current?.device_id&&devices.some(d=>d.deviceId===current.device_id)&&
    <HookDoctor key={project+current.device_id} project={project} csrf={csrf} device={current.device_id} inspect={inspect}/>}
   {current?.checks.map(c=><div key={c.code} className="check-result">
     <strong>{names[c.code]||t("Check","核对项")}</strong>
     <span>{messages[c.reason]||messages.unknown}{c.next_action!=="manual" && messages[c.next_action] && " · "+messages[c.next_action]}</span>
     <details><summary>{t("Technical details","技术详情")}</summary>
       <small>{c.source} · {c.scope==="device"?t("Device","设备"):c.scope} · {new Date(c.observed_at*1000).toLocaleString()} · v{c.revision} · {c.code} · {c.reason}</small>
     </details>
   </div>)}
 </details>
}

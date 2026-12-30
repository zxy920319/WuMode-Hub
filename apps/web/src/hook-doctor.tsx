import {useEffect,useRef,useState} from "react";
import {t} from "./pwa-language";

type Props={project:string;device:string;csrf:string;inspect:(p:string,csrf:string,action:string,data:object,signal:AbortSignal)=>Promise<any>};
type Observation={run_id:string;state:string;action:string;observed_at:number;rollback:string;reason:string};
const outcomes:Record<string,string>={
 pending:t("Waiting for Deck. No result yet.","等待电脑回报，尚未验证。"),
 ready:t("Fresh session receipt verified.","已核对新会话回执。"),
 healthy:t("Working. No changes needed.","会话发现正常，无需修改。"),
 verified:t("Repaired and verified with a new session.","已修复并通过新会话复验。"),
 failed:t("The hook is unavailable.","会话注册不可用。"),
 awaiting_event:t("The entry is restored. Start a Cursor session, then resume.","已恢复注册。请在 Cursor 新建会话后继续复验。"),
 blocked:t("Check the original registration on the computer.","请在电脑上核对原有注册，已保留现有配置。"),
 authorization_required:t("Check permission in Deck.","请在 Deck 核对修复权限。"),
 cancelled:t("Cancellation recorded.","已记录取消。"),
 unknown:t("Unconfirmed. Check the original run on the computer.","暂时无法确认，请在原电脑核对记录。"),
};
export function HookDoctor({project,device,csrf,inspect}:Props){
 const [row,set]=useState<Observation>();
 const [busy,lock]=useState(false);
 const [note,notify]=useState("");
 const controller=useRef<AbortController|null>(null);
 async function send(action:string){
  if(controller.current)return;
  const ctrl=new AbortController();
  controller.current=ctrl;lock(true);
  try{
   const fresh=["doctorRepair","doctorCheck"].includes(action);
   const requestId=fresh?crypto.randomUUID():row?.run_id;
   const args=action==="doctorStatus"?{deviceId:device}:{deviceId:device,requestId,dispatch:crypto.randomUUID()};
   const result=await inspect(project,csrf,action,args,ctrl.signal);
   if(ctrl.signal.aborted)return;
   if(typeof result?.state!=="string"||typeof result?.run_id!=="string"||(action!=="doctorStatus"&&result.run_id!==requestId))throw Error();
   set(result);notify("");
  }catch(e){
   if(ctrl.signal.aborted)return;
   set(undefined);
   notify(e instanceof Error&&e.message==="403"?t("Check the live connection, summary access and Hub hook permission in Deck.","请核对电脑连接、项目摘要权限，并在 Deck 允许 Hub 修复 Hook。"):t("Unconfirmed. Refresh the record before another action. Manual work is still available.","暂时无法确认，请先刷新记录。仍可手动交接。"));
  }finally{if(controller.current===ctrl){controller.current=null;lock(false)}}
 }
 useEffect(()=>{void send("doctorStatus");return ()=>{controller.current?.abort();controller.current=null}},[project,device,csrf]);
 const pending=row?.state==="pending";
 const existing=row?.state&&row.action!=="doctorCheck";
 const unresolved=existing&&!(["verified","healthy","cancelled","failed","blocked"].includes(row.state));
 return <section className="hook-doctor" aria-label="WuMode Doctor">
  <strong>WuMode Doctor · Cursor</strong>
  <p>{t("On the selected computer, Client can restore only the protected hook. No task will be dispatched.","由所选电脑上的 Client 恢复已保护的会话注册，不派发开发任务。")}</p>
  <p role="status">{note||(busy?t("Checking…","正在核对…"):row?.state?outcomes[row.state]||outcomes.unknown:t("No current result.","尚无本次核对结果。"))}</p>
  {row?.state&&<div className="doctor-meta">
    {row.run_id} · {row.observed_at?new Date(row.observed_at*1000).toLocaleString():t("Awaiting receipt","待回执")}
    {row.rollback&&row.rollback!=="none"&&<span> · {t("Rollback","回退")} {row.rollback}</span>}
  </div>}
  <div className="work-choice">
   {row&&!pending&&!unresolved&&<>
    <button disabled={busy} onClick={()=>send("doctorCheck")}>{t("Check only","仅检查注册")}</button>
    <button disabled={busy} onClick={()=>send("doctorRepair")}>{t("Restore hook","修复会话注册")}</button>
   </>}
   <button disabled={busy} onClick={()=>send("doctorStatus")}>{t("Refresh record","刷新修复记录")}</button>
   {unresolved&&!pending&&<>
    <button disabled={busy} onClick={()=>send("doctorRefresh")}>{t("Check local run","核对本机进度")}</button>
    <button disabled={busy} onClick={()=>send("doctorResume")}>{t("Resume verification","继续复验")}</button>
   </>}
   {unresolved&&<button disabled={busy} onClick={()=>send("doctorCancel")}>{t("Cancel and keep record","取消并保留记录")}</button>}
  </div>
 </section>
}

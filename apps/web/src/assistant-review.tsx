import {Check, Laptop, ShieldCheck,Unplug} from "lucide-react";
import {useLive} from "./live";
import { useEffect, useState, useCallback, useRef } from "react";
import { t } from "./pwa-language";
import {ModePicker, ModeStatus, type ContextMode, type ModeReceipt} from "./context-mode";
import { DeckHandoff } from "./deck-handoff";

type Question={text:string;context?:string;options?:string[];recommended?:string};
function Decision({question:q,busy,answer,buffer}:{buffer?:{get:()=>string;set:(s:string)=>void};question:Question;busy:boolean;answer:(value:string)=>void}){
 const [reply,change]=useState(()=>buffer?.get()||"");
 const setReply=(value:string)=>{change(value);buffer?.set(value)};
 const [later,setLater]=useState(false);
 if(later)return <button type="button" onClick={()=>setLater(false)}>{t("View question","查看问题")}</button>;
 return <form className="development-question" onSubmit={e=>{e.preventDefault();if(!busy&&reply.trim())answer(reply.trim())}}>
   <strong>{q.text==="请补充这项需求，再重新评审"?t("What should the assistant do?","你希望怎么处理？"):q.text}</strong>
   {q.context && <p>{q.context.replace(/^ticket-rubric · [DFTUBIX] · Codex · 需要你处理 · 0 个文件有变化。/,"")}</p>}
   {q.options?.map(option=><button type="button" disabled={busy} key={option} aria-pressed={reply===option} onClick={()=>setReply(option)}>
     {option}{option===q.recommended?t(" · Recommended"," · 推荐"):""}
   </button>)}
   <textarea aria-label={t("Your answer","你的回答")} disabled={busy} maxLength={1000} value={reply} onChange={e=>setReply(e.target.value)} placeholder={q.options?.length?t("Choose or type an answer","可点选后修改，也可以直接输入回答"):t("Type your answer. Do not include secrets.","请输入回答，请勿填写密码或密钥")}/>
   <div><button disabled={busy||!reply.trim()}>{t("Answer and continue","回答并继续")}</button>
   <button type="button" disabled={busy} onClick={()=>setLater(true)}>{t("Later","稍后处理")}</button></div>
 </form>
}
const validCap=(value:string,min=1)=>/^\d{1,13}$/.test(value)&&Number(value)>=min&&Number(value)<=1_000_000_000_000;
type Dispatch=ModeReceipt & {tokenBudget?:number;id:string;device:string;agent?:string;state:string;sequence:number;codexThread?:string;question?:Question;tests:string;execution?:string;delivery?:boolean;transferring?:string;
 updated?:string;control?:string;events?:{tokenBudget?:number;action:string;question?:string;text:string;at:string}[];
 result?:{stage?:string;summary?:string;changes?:string;commit?:string;pr?:string;checkpoint?:{branch:string;head:string;local:number}}};
function RunDetails({run,busy,command}:{run:Dispatch;busy:boolean;command:(action:string,reply?:string,tokenBudget?:number)=>void}){
 const [note,setNote]=useState("");
 const [increase,setIncrease]=useState("");
 const [remove,setRemove]=useState(false);
 const cap=run.tokenBudget??0;
 useEffect(()=>{setIncrease("");setRemove(false)},[run.id,run.sequence,cap]);
 const working=run.state==="running", parked=["paused","retryable"].includes(run.state);
 const result=run.result, pr=result?.pr;
 const labels:Record<string,string>={removeBudget:t("Removed dispatch limit","解除派发上限"),permitProjectMerge:t("Allowed conditional merge under the computer's project policy","已允许按电脑上的项目策略有条件合并"),answer:t("Answer","回答"),pause:t("Pause","暂停"),resume:t("Resume","继续原任务"),stop:t("Stop","停止"),note:t("Add instructions","补充指示"),transfer:t("Handoff requested","请求换机"),received:t("Transferred from","已从此设备接手"),transferFailed:t("Destination preflight failed","接手电脑预检未通过")};
 return <div className="run-details">
  {run.updated&&<small>{t("Updated ","更新于 ")}{new Date(run.updated).toLocaleString()}</small>}
  {working&&<span role="status">{run.events?.some(e=>e.action==="answer")&&t("Answer received · resumed · ","电脑已收到回答并继续 · ")}{result?.stage}</span>}
  {working&&run.control&&<small role="status">{labels[run.control]} · {t("Waiting for computer","等待电脑确认")}</small>}
  {result?.summary&&<p>{result.summary}</p>}
  {cap>0&&<div>
   <small>{t("Token budget for this run","本次派发 Token 预算")} · {cap.toLocaleString()}</small>
   {parked&&<details><summary>{t("Adjust budget on resume","继续时调整预算")}</summary>
     <label>{t("New total limit","追加后的总上限")} <input type="text" inputMode="numeric" disabled={busy||remove} placeholder={String(cap)} value={increase} onChange={e=>setIncrease(e.target.value.trim())}/></label>
     <label><input type="checkbox" checked={remove} disabled={busy} onChange={e=>setRemove(e.target.checked)}/>{t("Remove this dispatch limit only","仅解除本次派发的上限")}</label>
     <small>{t("Local Deck budgets still apply. Use a higher limit or leave it unchanged.","保留 Deck 本机预算。可提高总上限或留空保持原值。")}</small>
   </details>}
  </div>}
  {result?.changes&&<details><summary>{t("Changed files","变更摘要")}</summary><pre>{result.changes}</pre></details>}
  {result?.commit&&<code>{result.commit.slice(0,12)}</code>}
  {pr&&/^https:\/\/github\.com\/[\w.-]+\/[\w.-]+\/pull\/\d+$/.test(pr)&&<a target="_blank" rel="noopener noreferrer" href={pr}>{run.state==="done"?t("View merged PR","查看合并记录"):t("Review PR","审核 PR")}</a>}
  {pr&&run.state==="review"&&<small>{result?.stage}</small>}
  {!!run.events?.length&&<details><summary>{t("Decisions and controls","回答与操作记录")} · {run.events.length}</summary>
    {run.events.map((event,i)=><p key={i}><small>{new Date(event.at).toLocaleString()} · {labels[event.action]}</small><br/>{event.question} {event.text}{event.tokenBudget!=null&&<> · {t("Run limit","派发上限")} {event.tokenBudget||t("Removed","已解除")}</>}</p>)}</details>}
  {working&&!run.control&&<details><summary>{labels.note}</summary>
   <textarea aria-label={labels.note} value={note} maxLength={1000} placeholder={t("Applied at the next safe step. No secrets.","下一步生效，请勿填写密码或密钥。")} onChange={e=>setNote(e.target.value)}/>
   <button type="button" disabled={busy||!note.trim()} onClick={()=>command("note",note.trim())}>{t("Send","发送指示")}</button></details>}
  <div className="assistant-bar">
   {working&&!run.control&&<button type="button" disabled={busy} onClick={()=>command("pause")}>{t("Pause after this step","本轮结束后暂停")}</button>}
   {parked&&<button type="button" disabled={busy||(!remove&&!!increase&&!validCap(increase,cap+1))} onClick={()=>{
     if(remove&&!confirm(t("Remove this token limit and continue?","确认解除本次派发上限并继续？")))return;
     command("resume",undefined,remove?0:increase?Number(increase):undefined)
    }}>{labels.resume}</button>}
   {(working||parked||["waiting","needs_input"].includes(run.state))&&run.control!=="stop"&&<button type="button" disabled={busy} onClick={()=>{if(confirm(run.id+" · "+run.device+"\n"+t("Stop and keep local changes?","停止本次执行并保留本机修改？")))command("stop")}}>{labels.stop}</button>}
  </div>
 </div>
}
type Device = {context_modes?:Record<string,string>;online?:boolean;lastReport?:string;budgetVersion?:number;summaryRead?:boolean;summaryVersion?:number;developmentAgents?:string[];computer?:string;canDeliver?:boolean;canTransfer?:boolean;workspace:boolean;development:boolean; deviceId:string; leaseId:string; available:boolean; model:string};
 const tools=[["codex","Codex"],["dsh","DeepSeek Harness"],["agy","Antigravity"],["grok","Grok"],["codebuddy","CodeBuddy"]];
function computer(d:Device,all:Device[]){
 const name=(row:Device)=>row.computer?.trim()||t("Unnamed device","未命名设备");
 return name(d)+(all.filter(x=>name(x)===name(d)).length>1?" · "+d.deviceId.slice(0,8):"");
}
function agentName(d:Device){
 return tools.find(([id])=>d.developmentAgents?.length===1&&id===d.developmentAgents[0])?.[1]||d.model;
}
function deviceName(d:Device,all:Device[]){
 return [computer(d,all),agentName(d),!d.available&&!d.development&&t("Unavailable","不可用")].filter(Boolean).join(" · ");
}
function Transfer({run,devices,busy,submit,removeLimit}:{run:Dispatch;removeLimit:()=>void;devices:Device[];busy:boolean;submit:(device:Device,note:string)=>void}){
 const [selected,select]=useState("");
 const [note,setNote]=useState("");
 if(run.state==="unknown")return <p>{t("Waiting for the original computer to confirm it has stopped writing.","等待原电脑确认停止写入，暂不可换机。")}</p>;
 if(!["paused","needs_input","retryable"].includes(run.state)||!run.execution)return null;
 if((run.tokenBudget??0)>0)return <div className="run-details">
  <p>{t("The remaining token budget cannot move. Remove the dispatch limit first or continue here.","剩余 Token 预算无法跨机核对。换机前请先解除派发上限，或留在原电脑继续。")}</p>
  <button type="button" disabled={busy} onClick={()=>{if(confirm(t("Remove this dispatch limit only? No task will start or move. Local budgets still apply.","确认仅解除本次派发上限？不会自动继续或换机。本机预算仍生效。")))removeLimit()}}>{t("Remove limit and stay paused","解除派发上限，保持暂停")}</button>
 </div>;
 const checkpoint=run.result?.checkpoint;
 if(!checkpoint)return <small>{t("No verified checkout. Resume on the original computer and pause before transferring.","工作树待核对。请在原电脑恢复并暂停，再尝试换机。")}</small>;
 const choices=devices.filter(d=>d.deviceId!==run.device&&d.development&&d.canTransfer&&d.developmentAgents?.includes(run.agent??"codex")&&(!run.delivery||d.canDeliver));
 const target=choices.find(d=>d.deviceId+"."+d.leaseId===selected);
 const name=(d:Device)=>deviceName(d,devices);
 if(run.transferring){
   const next=devices.find(d=>d.deviceId===run.transferring);
   return <p role="status">{t("Waiting for checkout verification on ","等待目标电脑核对工作树 ")}{next?name(next):run.transferring.slice(0,8)}{t(". The offer expires in two minutes. Resuming, answering or stopping the original task cancels the offer.","。两分钟未接手将失效。继续、回答或停止原任务会取消交接。")}</p>;
 }
 return <details className="run-details">
  <summary>{t("Continue on another computer","换一台电脑继续")}</summary>
  {run.events?.at(-1)?.action==="transferFailed"&&<p role="status">{t("The other computer could not start. Check its permissions, tool and Git baseline. This task remains here.","接手失败，请核对目标电脑的授权、工具和 Git 基线。原任务仍在此电脑。")}</p>}
  <p>{t("Committed baseline","已提交基线")} <code>{checkpoint.branch} · {checkpoint.head.slice(0,12)}</code></p>
  <p>{t("Uncommitted changes kept on this computer","留在原电脑的未提交变更")} · {checkpoint.local}</p>
  <small>{t("The new computer starts a fresh session at the same commit with this ticket and your note. Local changes, chat history and credentials stay on the original computer.","新电脑从相同提交新开会话，接收原票和交接说明。本地变更、聊天记录和登录信息留在原电脑。")}</small>
  {!choices.length?<p>{t("No other paired computer is online with a compatible tool and grant.","暂无支持换机且已授权相同工具的其他在线电脑。")}</p>:<>
   <select disabled={busy} aria-label={t("Destination computer","接手电脑")} value={target?selected:""} onChange={e=>select(e.target.value)}>
    <option value="">{t("Select destination computer","选择接手电脑")}</option>
    {choices.map(d=><option key={d.deviceId} value={d.deviceId+"."+d.leaseId}>{name(d)}</option>)}
   </select>
   <textarea maxLength={500} value={note} disabled={busy} aria-label={t("Handoff note","交接说明")} placeholder={t("Next step or decisions. Do not include secrets.","补充下一步和已确认的决定，请勿填写密钥。")} onChange={e=>setNote(e.target.value)}/>
   <button type="button" disabled={busy||!target} onClick={()=>{
    if(target&&confirm(name(target)+" · "+run.agent+"\n"+t("Transfer this ticket and note, share project context with the provider and allow the tool to run commands there? Local changes will not move.","将工单和说明交给目标电脑，向工具服务商发送项目上下文并允许运行命令？原机未提交的变更不会迁移。")+(run.delivery?t(" Includes a branch push and draft PR. Auto-merge permission stays on the original request."," 包括推送分支和创建草稿 PR，原请求的自动合并授权不会转移。"):"")))submit(target,note.trim());
   }}>{t("Confirm handoff","确认交接")}</button>
  </>}
 </details>
}
type Entry = ModeReceipt & {reviewId:string; version:string; deviceId:string; generatedAt:string; model:string; state:string; report:Record<string,string[]>|null};
const statuses:Record<string,string>={queued:t("Queued","排队中"),running:t("Reviewing","审核中"),stale:t("Expired","已失效"),unknown:t("Needs reconciliation","待核对")};
const fields = {issues:t("Issues","问题"),evidence:t("Evidence","原文依据"),impact:t("Impact","影响"),suggestions:t("Suggestions","建议"),unverified:t("Not verified","待核实")};

function preference(key:string){
  try {return localStorage.getItem(key)}
  catch {return undefined}
}
function persist(key:string,value:string){
  try {localStorage.setItem(key,value)}catch { /* explicit in-memory choice only */ }
}
export function AssistantReview({csrf,project,ticket,pairing,queueDrafts}:{queueDrafts?:Map<string,string>;csrf:string;project:string;ticket?:string;pairing?:string}){
 const [incoming,fingerprint,mode]=(pairing||"").split(".");
 const [code,setCode]=useState("");
 useEffect(()=>{
   if(!/^[a-f0-9-]{36}$/.test(incoming)||!/^[a-f0-9]{64}$/.test(fingerprint))return;
   const bytes=new TextEncoder().encode([location.origin,project,incoming,fingerprint,...(mode==="workspace"?["workspace"]:[])].join("|"));
   void crypto.subtle.digest("SHA-256",bytes).then(hash=>{
     const text=Array.from(new Uint8Array(hash).slice(0,6),n=>n.toString(16).padStart(2,"0")).join("").toUpperCase();
     setCode(text.match(/.{4}/g)!.join(" "));
   });
 },[incoming,fingerprint,project,mode]);
 const key="assistant-device:"+project;
 const [choice,select]=useState({key,id:preference(key)||""});
 const preferred=choice.key===key?choice.id:preference(key)||"";
 const [loaded,setLoaded]=useState(false);
 const [manual,keepManual]=useState(false);
 const [devices,setDevices]=useState<Device[]>([]);
 const [entries,setEntries]=useState<Entry[]>([]);
 const [dispatch,setDispatch]=useState<Dispatch|null>(null);
 const [ticketVersion,setTicketVersion]=useState(0);
 const [ready,setReady]=useState(false);
 const [codeTicket,setCodeTicket]=useState(false);
 const [delivery,setDelivery]=useState(false);
 const [limit,setLimit]=useState("");
 const [allowMerge,setAllowMerge]=useState(false);
 const [reviewMode,setReviewMode]=useState<ContextMode>("snapshot");
 const [developmentMode,setDevelopmentMode]=useState<ContextMode>("snapshot");
 const [brief,setBrief]=useState("");
 useEffect(()=>{setBrief("");setReviewMode("snapshot");setDevelopmentMode("snapshot")},[project,ticket]);
 const [agent,setAgent]=useState("");
 const [version,setVersion]=useState("");
 const [offline,setOffline]=useState(false);
 const [error,setError]=useState("");
 const [busy,setBusy]=useState(false);
 const [receipt,report]=useState("");
 const attempt=useRef<{key:string;id:string}|null>(null);
 const sequence=useRef(0);
 const api=useCallback(async(action:string,body:object={})=>{
   const res=await fetch("/owner/assistant",{method:"POST",headers:{"X-CSRF-Token":csrf,"Content-Type":"application/json"},
     body:JSON.stringify({action,projectId:project,...body}),signal:AbortSignal.timeout(6000)});
   if(!res.ok)throw Error((await res.json().catch(()=>({}))).reason||"unknown");
   return res.json();
 },[csrf,project]);
 const refresh=useCallback(async()=>{
   const seq=++sequence.current;
   try{
     const [list,history]=await Promise.all([api("list"),ticket?api("history",{ticketId:ticket}):{reviews:[],version:""}]);
     if(seq!==sequence.current)return;
     if(!Array.isArray(list??[])||!Array.isArray(history?.reviews)||typeof history.version!=="string")throw Error();
     setLoaded(true);setOffline(false);setDevices(list??[]);setEntries(history.reviews);setVersion(history.version);
     if(!ticket&&!list?.length)keepManual(true);
     setCodeTicket(history.code===true);setTicketVersion(history.ticketVersion);setReady(history.ready);setDispatch(history.dispatch);
   }catch{
     if(seq===sequence.current){setReady(false);setOffline(true)}
   }
 },[api,ticket]);
 useEffect(()=>{
   setReady(false);setDispatch(null);setVersion("");setError("");
   void refresh();
   return ()=>{sequence.current++};
 },[refresh]);
 useEffect(()=>{
   // Lease expiry and reconnects do not require a dispatch event.
   if(busy)return;
   const check=()=>{if(!document.hidden)void refresh()};
   const timer=setInterval(check,10000);
   document.addEventListener("visibilitychange",check);
   return ()=>{clearInterval(timer);document.removeEventListener("visibilitychange",check)};
 },[busy,refresh]);
 useLive("assistant board",()=>void refresh(),busy);
 const device=preferred || (preference(key)!==undefined && devices.length===1 && !devices[0].model.startsWith("API · ") && devices[0].model!=="Codex (OpenAI)" ? devices[0].deviceId : "");
 const current=devices.find(d=>d.deviceId===device);
 const deliveryKey="assistant-delivery:"+project+":"+device;
 useEffect(()=>setAllowMerge(false),[deliveryKey,current?.leaseId,delivery,ticket,version,agent]);
 const permitProjectMerge=delivery&&allowMerge;
 useEffect(()=>{setDelivery(!!(codeTicket&&current?.canDeliver&&preference(deliveryKey)==="true"))},[deliveryKey,codeTicket,current?.canDeliver,ticket]);
 function choose(id:string,keepReceipt=false){if(!keepReceipt)report("");select({key,id});persist(key,id);window.dispatchEvent(new Event("assistant-changed"));setError("")}
 async function submit(action:string,body:object){
   if(busy||offline)return;
   setBusy(true);setError("");report("");
   try{
     const fingerprint=JSON.stringify([project,ticket,action,body]);
     if(attempt.current?.key!==fingerprint)attempt.current={key:fingerprint,id:crypto.randomUUID()};
     const result=await api(action,{requestId:attempt.current.id,...body});
     attempt.current=null;
     if(action==="summaryAccess"){
       if(typeof result?.summaryRead!=="boolean"||typeof result.summaryVersion!=="number")throw Error();
       setDevices(rows=>rows.map(d=>d.deviceId===device?{...d,summaryRead:result.summaryRead,summaryVersion:result.summaryVersion}:d));
       report(result.summaryRead?t("Project settings access enabled.","已允许这台电脑读取项目设置。"):t("Project settings access removed.","已取消这台电脑的项目读取权限。"));
     }else report(action==="revoke"||action==="disconnect"?t("Access revoked. This does not confirm that running processes stopped.","授权已撤销，正在执行的进程是否停止需另行核对。"):t("Request sent. Check device status for the outcome.","请求已发出，请以设备回报为准。"));
     if(action==="revoke"||action==="disconnect")choose("",true);
     if(action==="pair"||action==="pairWorkspace")choose((body as {deviceId:string}).deviceId);
   }catch(err){
     const errors:Record<string,string>={
       context_unavailable:t("Mode unavailable or required material cannot be sent. Check the tool and task, then retry.","模式不可用或必要材料无法发送。请核对工具、任务内容和长度后重试。"),
       transfer:t("Handoff unavailable. Verify ownership, budget, target lease and the original checkpoint.","当前无法交接。请核对执行归属、预算、目标电脑连接和原机工作树。"),
       offline:t("Device offline or permission revoked.","设备已离线、租约变化或授权已撤销。"),
       changed:t("Ticket or instructions changed. Review before retrying.","任务状态、版本、指令或 Spec 已变化，请重新核对。"),
       blocked:t("Check dependencies and acceptance criteria.","请核对依赖和验收条件。"),
       duplicate:t("A request already exists. Check its status.","已有派发请求，请核对状态。")
     };
     setError(errors[(err as Error).message]||t("Request unconfirmed. Verify device and task status before retrying.","请求未确认，请核对设备与任务状态后重试。"))}
   finally{await refresh();setBusy(false)}
 }
 const keyForReply=dispatch && ticket ? [project,ticket,dispatch.id,dispatch.sequence].join("/") : "";
 const decision=ticket&&dispatch?.state==="needs_input"&&dispatch.question&&
   <Decision key={keyForReply} question={dispatch.question} busy={busy||offline}
     buffer={queueDrafts?{get:()=>queueDrafts.get(keyForReply)||"",set:value=>queueDrafts.set(keyForReply,value)}:undefined}
     answer={reply=>void submit("answerDevelopment",{ticketId:ticket,requestId:dispatch.id,sequence:dispatch.sequence,reply})}/>;
 const target=[current?deviceName(current,devices):device,project,ticket].filter(Boolean).join(" · ");
 const external=current?.model.startsWith("API · ");
 const grants=current?.developmentAgents??[];

 const choices=tools.filter(([id])=>grants.includes(id));
 useEffect(()=>{setAgent("");setLimit("")},[project,device,current?.leaseId,ticket]);
 const selected=choices.length===1 ? choices[0][0] : choices.some(([id])=>id===agent)?agent:"";
 const canBudget=selected==="codex"&&current?.budgetVersion===1;
 const codex=current?.model==="Codex (OpenAI)";
 const reviewTool=codex?"codex":external?"api":"local";
 const reviewBlocked=reviewMode!=="snapshot"&&(!current?.context_modes?.["review."+reviewTool+"."+reviewMode]||reviewMode==="clean"&&(!brief.trim()||new TextEncoder().encode(brief).length>6000));
 const developmentBlocked=developmentMode!=="snapshot"&&!current?.context_modes?.["develop."+selected+"."+developmentMode];
 const pending=entries.some(e=>e.version===version && ["running","queued"].includes(e.state));
 return <section className="assistant-review" data-device-panel={!ticket||undefined}>
   {!ticket&&!queueDrafts&&<div className="deck-choices">
     <div className="deck-caption"><strong>{t("Choose a device","选择设备")}</strong>
       {current&&<button type="button" disabled={busy} onClick={()=>choose("")}>{t("Clear selection","取消选择")}</button>}
     </div>
     {!loaded&&!offline&&<p role="status">{t("Loading devices…","正在读取设备…")}</p>}
     {devices.map(d=><button type="button" className="deck-machine" key={d.deviceId} aria-pressed={device===d.deviceId} disabled={busy} onClick={()=>choose(d.deviceId)}>
       <Laptop size={22} aria-hidden/><span><strong>{computer(d,devices)}</strong><span>{agentName(d)||t("Agent not configured","尚未配置 Agent")}</span></span>
       <span className="deck-signal" data-online={d.online===true}>{offline?t("Unknown","待核对"):d.online===false?t("Receiver offline","任务接收离线"):d.online&&!d.model?t("Online · Model not ready","任务接收在线 · 模型未就绪"):d.available||d.development?t("Receiver online","任务接收在线"):t("Unavailable","不可用")}</span>
       <i>{device===d.deviceId&&<Check size={14} strokeWidth={3} aria-hidden/>}</i>
     </button>)}
   </div>}
   {ticket&&!queueDrafts&&<div className="assistant-bar">
     {loaded&&!dispatch&&<p>{t("Development needs an authorized computer and a ready to-do leaf with satisfied dependencies.","派发开发需要已授权的可用电脑，以及已准备且依赖已满足的待办叶子任务。")}
       {!ready&&t(" This task isn't ready for dispatch."," 当前任务尚不满足派发条件。")}</p>}
     <strong>WuMode Deck</strong>{current?.available && <small>{external?t("Custom API","自定义接口"):codex?t("New Codex session · OpenAI","新建 Codex 会话 · OpenAI"):t("Local only","仅本地")}</small>}
     <select aria-label={t("Paired device","已配对设备")} disabled={busy} value={current?device:""} onChange={e=>choose(e.target.value)}>
       <option value="">{!loaded?t("Loading devices…","正在读取设备…"):devices.length?t("Select device","选择设备"):t("No paired device","暂无已配对设备")}</option>
        {devices.map(d=><option key={d.deviceId} value={d.deviceId}>{deviceName(d,devices)}</option>)}
     </select>
     {current?.available && version && <ModePicker purpose="review" mode={reviewMode} change={setReviewMode} modes={current.context_modes} tool={reviewTool} busy={busy}/>}
     {current?.available && reviewMode==="clean" && <label className="context-mode">{t("Independent review brief","独立评审材料")}
       <textarea value={brief} rows={4} disabled={busy} onChange={e=>setBrief(e.target.value)} placeholder={t("Neutral goal, test object, constraints and success criteria. Omit solutions and secrets.","填写中性目标、测试对象、约束和成功条件。请勿包含解法或密钥。")}/>
       {new TextEncoder().encode(brief).length>6000&&<small role="alert">{t("Limit the brief to 6,000 bytes.","材料超过 6,000 字节，请缩短。")}</small>}
     </label>}
     {current?.available && version && reviewMode==="clean" && codex && <small>{t("Only your brief goes to OpenAI in a new, temporary session.","仅将你填写的材料发送到 OpenAI 的新临时会话。")}</small>}
     {current?.available && version && reviewMode!=="clean" && (external||codex) && <small>{t("Review sends only this ticket and its criteria to ","评审只会将本票内容与验收条件发送至 ")}{codex?"OpenAI":current.model}</small>}
     {current?.available && version && <button type="button" disabled={busy||offline||pending||reviewBlocked} onClick={()=>{
       void submit("review",{context_mode:reviewMode,...(reviewMode==="clean"?{clean_brief:brief}:{}),deviceId:device,leaseId:current.leaseId,ticketId:ticket,snapshotId:version,...(codex?{confirmCodex:true}:external?{confirmEndpoint:current.model}:{})});
     }}>{t("Review only","仅评审工单")}</button>}
   </div>}
   {queueDrafts&&!dispatch&&!offline&&<p role="status">{!version?t("Checking…","正在核对…"):t("Check the full task for the latest status.","请打开完整任务核对当前状态。")}</p>}
   {ticket && dispatch && <div className="assistant-bar">
      <strong>{t("Development","开发请求")} · {tools.find(([id])=>id===(dispatch.agent??"codex"))?.[1]??t("Unknown agent","未知工具")}</strong>
     <ModeStatus run={dispatch}/><small title={dispatch.id}>{dispatch.id.slice(0,8)} → {devices.find(d=>d.deviceId===dispatch.device)?.computer||dispatch.device.slice(0,8)}</small>
      {(dispatch.agent??"codex")==="codex" && dispatch.codexThread && /^[0-9a-f]{8}-(?:[0-9a-f]{4}-){3}[0-9a-f]{12}$/i.test(dispatch.codexThread) &&
       <a className="open-codex-session" href={"codex://threads/"+dispatch.codexThread} title={t("Use on the computer running this task","请在执行任务的电脑上打开")}>{t("Open in local Codex","在本机 Codex 打开会话")}</a>}
     {dispatch.state==="queued"?<>
       <span>{t("Queued · not started","等待领取 · 尚未启动")}</span>
       <button type="button" disabled={busy} onClick={()=>void submit("cancelDevelopment",{ticketId:ticket,requestId:dispatch.id})}>{t("Cancel request","取消派发")}</button>
     </>:dispatch.state==="cancelled"?t("Cancelled","已取消"):<span>{{paused:t("Paused","已暂停"),resuming:t("Waiting to resume","等待电脑恢复原任务"),retryable:t("Can resume","可恢复"),publishing:t("Preparing PR","正在交付"),needs_input:t("Needs you","需要你处理"),answered:t("Answer saved · waiting for computer","回答已保存 · 等待电脑继续"),waiting:t("Waiting · automatic retry","等待外部条件 · 自动重试"),done:t("Closed","已关票"),expired:t("Expired","已失效"),reserved:t("Reserved","已领取"),running:t("Running","执行中"),unknown:t("Reconcile","待核对"),failed:t("Failed","失败"),stopped:t("Stopped","已停止"),review:t("Review changes","待核对修改")}[dispatch.state]} {dispatch.tests==="passed"?t("Tests passed","测试通过"):dispatch.tests==="failed"?t("Tests failed","测试失败"):["review","done"].includes(dispatch.state)?t("Tests unverified","测试未核实"):null}</span>}
   </div>}
   {ticket&&dispatch&&<RunDetails key={dispatch.id} run={dispatch} busy={busy||offline} command={(control,reply,tokenBudget)=>void submit("controlDevelopment",{ticketId:ticket,requestId:dispatch.id,sequence:dispatch.sequence,control,reply,tokenBudget})}/>}
   {!queueDrafts&&ticket&&dispatch&&!dispatch.context_binding&&<Transfer key={keyForReply} run={dispatch} devices={devices} busy={busy||offline}
      removeLimit={()=>void submit("controlDevelopment",{ticketId:ticket,requestId:dispatch.id,execution:dispatch.execution,sequence:dispatch.sequence,confirmDevelopment:true,control:"removeBudget"})}
      submit={(d,reply)=>void submit("transferDevelopment",{
    ticketId:ticket,dispatch:dispatch.id,execution:dispatch.execution,sequence:dispatch.sequence,deviceId:d.deviceId,leaseId:d.leaseId,
    snapshotId:version,ticketVersion,agent:dispatch.agent,delivery:!!dispatch.delivery,confirmDevelopment:true,reply
   })}/>}
   {decision}
   {!queueDrafts && ticket && version && current?.development && choices.length>0 && !["queued","reserved","running","needs_input","answered","paused","retryable","resuming","publishing","waiting","unknown","review","done"].includes(dispatch?.state??"") && <div className="assistant-bar development-start">
     {choices.length===1 ? <strong>{t("Runs with","执行工具")} · {choices[0][1]}</strong> : <select aria-label={t("Development agent","开发 Agent")} value={selected} onChange={e=>setAgent(e.target.value)}>
        <option value="">{t("Select development agent","选择开发 Agent")}</option>
        {choices.map(([id,label])=><option key={id} value={id}>{label}</option>)}
     </select>}
     {selected&&<ModePicker purpose="develop" mode={developmentMode} change={setDevelopmentMode} modes={current.context_modes} tool={selected} busy={busy}/>}
     {canBudget&&<details>
       <summary>{t("Run budget (optional)","本次预算（可选）")}{limit?" · "+limit+" Token":""}</summary>
       <label>{t("Token limit","Token 上限")} <input type="text" inputMode="numeric" value={limit} disabled={busy} maxLength={13} placeholder={t("No limit","不设置")} onChange={e=>setLimit(e.target.value.trim())}/></label>
       {!!limit&&!validCap(limit)&&<small role="alert">{t("Enter 1 to 1,000,000,000,000 tokens.","请输入 1 至 1,000,000,000,000 之间的整数。")}</small>}
       <small>{t("Deck counts Codex review and development. At the limit or if metering is unavailable, the next turn pauses. A single turn may exceed the limit. Counts and cost stay on the computer.","Deck 统计 Codex 评审和开发。达到上限或计量不完整时暂停下一轮，单轮可能超限。用量和费用仅在本机查看。")}</small>
     </details>}
     {codeTicket && current.canDeliver && <label><input type="checkbox" checked={delivery} disabled={busy} onChange={e=>{setDelivery(e.target.checked);persist(deliveryKey,String(e.target.checked))}}/>{t("Push a new branch and create a draft PR by default. No release.","推送新分支，默认创建草稿 PR，不发布。")}</label>}
     {codeTicket && current.canDeliver && delivery && <label><input type="checkbox" checked={allowMerge} disabled={busy} onChange={e=>setAllowMerge(e.target.checked)}/>{t("Allow conditional merge for this task if enabled for this project in Deck. Requires approval and passing checks.","若 Deck 已为此项目开启自动合并，允许此任务在审核和检查通过后自动合并。")}</label>}
      <small>{t("The agent may send the ticket, instructions, specs and code to its provider and run commands on the computer. A worktree does not restrict file access. Unclaimed requests expire in 2 minutes.","所选工具可向服务商发送工单、指令、Spec 和代码，并在电脑上执行命令。工作树不限制文件访问。两分钟未领取自动失效。")}</small>
      {selected==="grok"&&<strong>{t("Grok runs with sandboxing disabled.","Grok 将关闭沙箱运行。")}</strong>}
      {selected==="codebuddy"&&<strong>{t("CodeBuddy automatically approves tool actions.","CodeBuddy 将自动批准工具操作。")}</strong>}
     <button type="button" disabled={busy||offline||developmentBlocked||!selected||!ready||(canBudget&&!!limit&&!validCap(limit))||(delivery&&(!current.canDeliver||!codeTicket))} onClick={()=>{
       void submit("develop",{context_mode:developmentMode,ticketId:ticket,deviceId:device,leaseId:current.leaseId,snapshotId:version,ticketVersion,agent:selected,delivery,tokenBudget:canBudget&&limit?Number(limit):undefined,...(permitProjectMerge?{permitProjectMerge:true}:{}),confirmDevelopment:true});
     }}>{t("Run on computer","派发到电脑执行")}</button>
     {!ready && <small>{t("Requires a ready to-do leaf with satisfied dependencies.","仅可派发依赖已满足、已准备的待办子任务。")}</small>}
   </div>}
   {!ticket && <>
     {pairing && code && !devices.some(d=>d.deviceId===incoming) ?
       <div className="assistant-pair">
         <strong>{t("Connect this PC","连接这台电脑")}</strong>
         <p>{t("Only continue if you opened WuMode Deck on this PC and the codes match.","请确认是你刚刚在这台电脑发起了配对，且两边的短码一致。")}</p>
         <output>{code}</output>
         {mode==="workspace" ? <>
          <p>{t("Receive review requests for all current and future projects until you disconnect. This does not grant file access.","这台电脑将接收现有和未来所有项目的审核任务，直到你断开连接。不会开放本机文件。")}</p>
          <button type="button" disabled={busy} onClick={()=>submit("pairWorkspace",{deviceId:incoming,fingerprint})}>{t("Connect this computer","连接这台电脑")}</button>
         </> : <><p>{t("Allows review requests in this project. Choose the review destination before sending.","允许此设备接收本项目的审核请求。发送前可查看评审目标。")}</p>
         <button type="button" disabled={busy} onClick={()=>submit("pair",{deviceId:incoming,fingerprint})}>{t("Codes match, connect","短码一致，确认连接")}</button></>}
       </div> :
       loaded&&manual&&!offline&&<DeckHandoff project={project} empty={!devices.length} refresh={refresh}/>}
     {devices.some(d=>d.online===false)&&<details>
       <summary>{t("Last device reports","最近上报")}</summary>
       {devices.filter(d=>d.online===false).map(d=><p key={d.deviceId}>{computer(d,devices)} · {d.lastReport?new Date(d.lastReport).toLocaleString():t("No timestamp available","暂无上报时间")}</p>)}
       <button type="button" disabled={busy} onClick={()=>void refresh()}>{t("Check again","重新核对")}</button>
     </details>}
     {current && current.summaryVersion!==undefined && <details className="deck-policy" open={current.summaryRead || undefined}><summary><ShieldCheck size={18} aria-hidden/>{t("Legacy receiver access","旧版任务接收授权")}</summary><label className="deck-access" data-on={!!current.summaryRead}><input type="checkbox" role="switch" checked={!!current.summaryRead} disabled={busy||offline} onChange={e=>void submit("summaryAccess",{deviceId:device,summaryVersion:current.summaryVersion,summaryRead:e.target.checked})}/><span><strong>{t("Read project settings","读取项目设置")}</strong><span>{t("Only controls the legacy receiver. Deck with workspace access reads project settings directly. Manage that registration under Device access.","仅控制旧版接收器读取本项目名称、仓库和协作设置。已使用工作区授权的 Deck 无需开启此项。要撤销工作区授权，请到访问管理。")}</span></span><b>{current.summaryRead?t("Allowed","已允许"):t("Off","未允许")}</b></label></details>}

   </>}
   {offline&&<p role="status">{t("Offline · retrying. Your text is preserved.","同步中断，正在重试。已保留当前输入。")}</p>}
   {receipt && <p role="status">{receipt}</p>}
   {error && <p role="alert">{error}</p>}
   {!ticket&&<>
     {current && <div className="deck-danger"><span>{current.workspace?t("Disconnects all projects","断开将影响所有项目"):t("Only this project","仅影响此项目")}</span><button className="deck-disconnect" type="button" disabled={busy||offline} onClick={()=>{if(current.workspace){if(confirm(target+"\n"+t("Remote stop is not guaranteed. ","不保证远端进程停止。")+t("Disconnect this computer from all projects?","断开这台电脑与所有项目的连接？")))void submit("disconnect",{deviceId:device});return}if(confirm(target+"\n"+t("Remote stop is not guaranteed. ","不保证远端进程停止。")+t("Disconnect this device from this project?","断开这台设备与当前项目的连接？")+" "+device))void submit("revoke",{deviceId:device})}}><Unplug size={15} aria-hidden/>{t("Disconnect","断开连接")}</button></div>}
   </>}
   {!queueDrafts&&entries.map(e=><details key={e.reviewId}>
     <summary>{e.model} · {e.report?t("Review report","审核报告"):statuses[e.state]||e.state}
     {e.version!==version && t(" · Older version — review again"," · 旧版本，请复核")}</summary>
     <ModeStatus run={e}/><small>{e.deviceId} · {e.version} · {e.generatedAt && new Date(e.generatedAt).toLocaleString()}</small>
     {e.report && Object.entries(fields).map(([field,label])=><div key={field}><strong>{label}</strong><p>{e.report![field].join("\n")||"—"}</p></div>)}
   </details>)}
 </section>
}

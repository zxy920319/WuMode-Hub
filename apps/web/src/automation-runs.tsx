import {useRef, useState} from "react";
import {t} from "./pwa-language";
import {boardRoute} from "./board-route";
import "./automation-runs.css";

type Summary = {run_id:string;ticket_id:string;effects?:{step_id:string;receipt:string;seq:number}[]; title:string; created_at:string; status:string};
type Preview = {acceptance?:string[];instruction_revision?:number};
type Proposal = {title:string;acceptance:string[];duplicate_reason:string;duplicate_of?:string};
type Entry = {seq:number; step_id:string; event:string; at:string; effect_id?:string;
  actor_id:string;detail: {ticket_id?:string;label?:string; after?:number; ready?:boolean;fields?:string[];previous?:Preview;current?:Preview} | string | number};
type Run = {run_id:string;ticket_id:string;controls?:string[];next_action?:string;steps:{id:string;kind:string;when?:string}[]; revision_id:string; actor_id:string; session_id?:string; events:Entry[];
  progress:{parameters:{label:string;source:string};attempt:number;device_id?:string;
    batch?:{items:{status:string;ticket_id:string}[];label_result?:string};
    notice?:{state:string;key:string;receipt?:string;summary:{created:number;skipped:number;unconfirmed:number}};
    cursor:number;status:string;wait_reason?:string;
    planning?:{analysis?:{missing:string[];reason:string};plan?:{items:Proposal[]}};
    assignment?:{step_id:string;expires_at:string}}};

export const labels:Record<string,string> = {
  ready:t("Ready for next item","等待处理下一项"),ready_ai:t("Ready for caller","等待调用者接续"),
  waiting_confirmation:t("Awaiting owner confirmation","待本人确认"),waiting_grant:t("Waiting for authorization","等待授权"),
  owner_confirmation:t("Review the plan and confirm creation","请核对计划后确认建卡"),
  caller_next:t("The assigned caller can request the next step","由原调用者领取下一步"),
  connect_device:t("Reconnect the authorized Assistant","连接已授权的 Assistant"),
  authorize_or_transfer:t("Check the grant or transfer the pending work","检查授权或转交剩余工作"),
  submit_step:t("The assigned AI must return its result","等待指定 AI 提交结果"),
  review_and_retry:t("Check the ticket and retry after correcting it","核对并补齐任务后重试"),
  configure_receiver:t("Check the approved receiver","检查获准接收端"),
  check_receipt:t("Check the receipt without resending","查回执，不重发"),
  supplement:t("Supply details","补充信息"),confirm:t("Confirm creation","确认建卡"),
  delivery:t("Check receipt","核对回执"), child_created:t("Child created","已创建子卡"),
  accepted:t("Accepted by receiver","接收端已受理"),confirmed:t("Delivery confirmed","送达已确认"),
  uncertain:t("Delivery unknown","送达未知"),queued:t("Queued","已入队"),transfer:t("Transferred","已转交"),
  label_trigger:t("Label added","新增标签触发"),next_item:t("Next item pending","等待下一项"),
  awaiting_authorized_device:t("Waiting for the authorized device","等待获权设备"),
  renew_grant:t("Renew the device grant","续期设备授权"),grant_required:t("Grant required","需要授权"),
  grant_revoked:t("Grant revoked","授权已撤销"),transfer_required:t("Transfer required","需要转交"),
  step_expired:t("Step lease expired","步骤领取已过期"),device_restarted:t("Device restarted","设备已重启"),
  device_incompatible:t("Check the provider and model","请核对提供方与模型"),
  device_offline:t("Device offline","设备离线"),missing_label:t("Label mapping missing","缺少标签映射"),
  waiting_ai:t("Waiting for AI","等待 AI"),
  waiting_device:t("Waiting for Assistant","等待 Assistant"),
  plan_ready:t("Candidate plan ready","候选计划已生成"),
  planning_snapshot:t("Planning inputs recorded","已记录规划依据"),
  lookup:t("Checked for duplicates","已查找重复任务"),
  recompute_required:t("Recalculation needed","需要重新计算"),
  unrelated_change:t("Planning inputs unchanged","规划依据未变"),
  requirements_changed:t("Requirements changed","规划依据已变化"),
  parent_unavailable:t("Parent unavailable","父卡不可用"),
  missing_fields:t("Missing details","缺少信息"),
  acceptance:t("Acceptance criteria","验收条件"),
  instruction:t("Instructions","项目指令"),
  candidates:t("Similar tickets","相似任务"),
  children:t("Existing children","已有子卡"),
  needs_input:t("Needs input","需要补充信息"),
  paused:t("Paused","已暂停"),
  cancelled:t("Cancelled","已取消"),
  succeeded:t("Completed","已完成"),
  loaded:t("Read ticket","已读取任务"),
  invoke:t("Called from chat","对话主动调用"),
  assigned:t("Assigned to AI","已交给 AI"),
  expired:t("Assignment expired","领取已过期"),
  skipped:t("Condition not met","条件未满足"),
  analyzed:t("Analysis received","已收到分析"),
  unchanged:t("Label already present","标签已存在"),
  label_added:t("Label added","已追加标签"),
  pause:t("Pause","暂停"), resume:t("Resume","恢复"),
  retry:t("Retry","重试"), cancel:t("Stopped","已停止"),
};

function ChangeDetails({detail}:Pick<Entry,"detail">){
  if(!detail || typeof detail!=="object" || !detail.fields)return null;
  const {previous,current}=detail;
  return <div>
    {detail.fields.map(k=>labels[k] || k).join(" · ")}
    {current?.instruction_revision!==undefined && <div>v{previous?.instruction_revision} → v{current.instruction_revision}</div>}
    {current?.acceptance && <div>
      <del>{previous?.acceptance?.join(" · ") || "—"}</del> → <ins>{current.acceptance.join(" · ") || "—"}</ins>
    </div>}
  </div>
}

export function AutomationRuns({csrf,project,ticket,initial}:{csrf:string;project:string;ticket:string;initial?:string}){
  const [runs,setRuns]=useState<Summary[]>([]);
  const [view,setView]=useState<Run>();
  const [offset,setOffset]=useState(0);
  const [busy,setBusy]=useState(false);
  const [error,setError]=useState("");
  const [extra,setExtra]=useState("");
  const pending=useRef<{id:string;cursor:number;key:string;op:string;reason:string} | null>(null);

  async function post<T>(body:object):Promise<T>{
    const res=await fetch("/app/board/automation",{
      method:"POST",cache:"no-store",
      headers:{"Content-Type":"application/json","X-CSRF-Token":csrf},
      body:JSON.stringify({project_id:project,...body}),
    });
    if(!res.ok) throw new Error();
    return res.json();
  }
  async function load(page:number,id?:string,op=""){
    if(busy)return;
    setBusy(true);
    setError("");
    try {
      const target=(view?.run_id===id?view?.ticket_id:undefined)||runs.find(row=>row.run_id===id)?.ticket_id||ticket;
      if(op && id && view?.run_id===id){
        const reason=op==="supplement"?extra.trim():"Owner · "+op;
        const cursor=view.progress.cursor;
        if(!pending.current || pending.current.id!==id || pending.current.cursor!==cursor || pending.current.op!==op || pending.current.reason!==reason)
          pending.current={id,cursor,op,reason,key:crypto.randomUUID()};
        await post({kind:"run",request_id:pending.current.key,request:{
          action:op,run_id:id,ticket_id:target,cursor,reason
        }});
        pending.current=null;
        setExtra("");
      }
      const list=await post<Summary[]>({kind:"runs",request:{ticket_id:ticket},offset:page});
      setOffset(page);
      setRuns(list);
      if(!id){setView(undefined);return}
      const get=(cursor:number)=>post<Run>({kind:"run",request:{action:"get",run_id:id,ticket_id:target,cursor}});
      const previous=view?.run_id===id?view:undefined;
      const run=await get(previous?.progress.cursor||0);
      if(previous)run.events=[...previous.events,...run.events];
      // Do not mix later changes into this observed control version.
      while((run.events.at(-1)?.seq||0)<run.progress.cursor){
        const after=run.events.at(-1)?.seq||0;
        const next=await get(after);
        const delta=next.events.filter(e=>e.seq>after && e.seq<=run.progress.cursor);
        if(!delta.length)throw new Error();
        run.events.push(...delta);
      }
      if(view?.run_id!==id)setExtra("");
      setView(run);
    }catch{
      setView(undefined);
      setError(t("Refresh to check the latest state before trying again.","请刷新核对最新状态后再试。"));
    }finally{setBusy(false)}
  }
  const assignment=view?.progress.assignment;
  const planning=view?.progress.planning;
  const wait=view?.progress.wait_reason;
  return <details className="detail-review automation-runs"
    open={initial?true:undefined} onToggle={e=>{if(e.currentTarget.open)void load(0,initial)}}>
    <summary>{t("Automation runs","自动化运行")}</summary>
    <div className="run-controls">
      <button disabled={busy} onClick={()=>load(offset,view?.run_id)}>{t("Refresh","刷新")}</button>
      {offset>0 && <button disabled={busy} onClick={()=>load(offset-25)}>{t("Newer","较新")}</button>}
      {runs.length===25 && <button disabled={busy} onClick={()=>load(offset+25)}>{t("Older","较早")}</button>}
    </div>
    {error && <p role="alert">{error}</p>}
    {!busy && !error && !runs.length && <p>{t("No runs here.","此页暂无运行记录。")}</p>}
    {runs.map(row=><button type="button" className="run-row" key={row.run_id}
      disabled={busy} aria-pressed={view?.run_id===row.run_id} data-run={row.run_id}
      onClick={()=>load(offset,row.run_id)}>
      <strong>{row.title}</strong>
      {row.effects?.map(effect=><small key={effect.receipt}>{effect.step_id} · {effect.receipt}</small>)}
      <span>{labels[row.status] || row.status} · {new Date(row.created_at).toLocaleString()}</span>
    </button>)}
    {view && <section aria-busy={busy}>
      <h3>{initial && t("Run status · ", "运行状态 · ")}{labels[view.progress.status] || view.progress.status}</h3>
      <small>Run · {view.run_id}<br/>{t("Revision","修订")} · {view.revision_id}<br/>{view.session_id?t("Interactive agent","交互式 Agent"):t("Triggering actor","触发者")} · {view.actor_id}</small>
      {view.session_id?<small>{t("Session","会话")} · {view.session_id}</small>:<p>{t("Unattended Assistant · independent device policy","无人值守 Assistant · 独立设备策略")}</p>}
      <p>{t("Attempt","尝试")} {view.progress.attempt} · {view.progress.parameters.label} · {view.progress.parameters.source}</p>
      {view.progress.device_id && !view.progress.device_id.startsWith("00000000-") && <small>Assistant · {view.progress.device_id}</small>}
      {wait && <p>{labels[wait] || wait}</p>}
      {view.next_action && view.next_action!==wait && <p>{labels[view.next_action]||view.next_action}</p>}
      {view.progress.batch && <p>{view.progress.status==="cancelled"&&view.progress.batch.items.some(i=>i.status==="created")&&t("Partially completed · ","部分完成 · ")}
        {t("Created","已创建")} {view.progress.batch.items.filter(i=>i.status==="created").length} / {view.progress.batch.items.length} · {view.progress.batch.label_result}</p>}
      {view.progress.notice && <p>{labels[view.progress.notice.state]} · {view.progress.notice.receipt||view.progress.notice.key}<br/>
        {t("Created","已创建")} {view.progress.notice.summary.created} · {t("Skipped","已跳过")} {view.progress.notice.summary.skipped} · {t("Unconfirmed","未确认")} {view.progress.notice.summary.unconfirmed}</p>}
      {wait==="missing_fields" && planning?.analysis && <p>{planning.analysis.reason} · {planning.analysis.missing.join(" · ")}</p>}
      {planning?.plan && <ol>{planning.plan.items.map(item=><li key={item.title}>
        <strong>{item.title}</strong>
        <ul>{item.acceptance.map((text,i)=><li key={i}>{text}</li>)}</ul>
        <p>{item.duplicate_reason} {item.duplicate_of && <a href={boardRoute(project,{ticket:item.duplicate_of})}>{t("View match","查看重复项")}</a>}</p>
      </li>)}</ol>}
      {assignment && <p>{assignment.step_id} · {t("Lease expires","领取到期时间")} {new Date(assignment.expires_at).toLocaleString()}</p>}
      {view.controls?.includes("supplement") && <textarea aria-label={labels.supplement} maxLength={512} value={extra} onChange={e=>setExtra(e.target.value)}/>}
      {view.controls?.includes("cancel")&&<p>{t("Stopping keeps changes already made.","停止后会保留已提交的变更。")}</p>}
      <div className="run-controls">{view.controls?.map(op=><button key={op} disabled={busy||op==="supplement"&&!extra.trim()} onClick={()=>load(offset,view.run_id,op)}>{op==="cancel"?t("Stop remaining steps","停止剩余步骤"):labels[op]||op}</button>)}</div>
      <ol className="activity-log">
        {view.events.map(e=><li key={e.seq}>
          {e.step_id && e.step_id+" · "}{({pause:t("Paused","已暂停"),resume:t("Resumed","已恢复"),retry:t("Retried","已重试")} as Record<string,string>)[e.event] || labels[e.event] || e.event}
          {view.steps?.find(s=>s.id===e.step_id)?.when && <span> · {t("If","条件")} {view.steps.find(s=>s.id===e.step_id)?.when}</span>}
          {e.event==="recompute_required" && <ChangeDetails detail={e.detail}/>}
          {e.effect_id && e.detail && typeof e.detail==="object" && <>
            <br/><a href={boardRoute(project,{ticket:e.detail.ticket_id||view.ticket_id})}>{e.event==="child_created"?t("View child","查看子卡"):e.detail.label+" · "+t("Ticket version","任务版本")+" "+e.detail.after}</a>
            <br/><small>{t("Receipt","回执")} · {e.effect_id}</small></>}
          <details><summary>{t("Event details","事件详情")}</summary><small>{e.actor_id}</small><pre>{JSON.stringify(e.detail,null,2)}</pre></details>
          <br/><small>{new Date(e.at).toLocaleString()}</small>
        </li>)}
      </ol>
    </section>}
  </details>
}

import {AutomationForm} from "./automation-form";
import {useEffect,useRef,useState} from "react";
import {Activity,Workflow,Plus,ChevronRight,RefreshCw} from "lucide-react";
import {t} from "./pwa-language";
import {HubRail} from "./hub-rail";
import {AutomationRuns,labels} from "./automation-runs";
import {boardRoute} from "./board-route";
import "./automation-center.css";

type Definition={id:string;title:string;version:number;active:string|null;revisions:string[]};
type RecordRow={run_id:string;ticket_id:string;project_id:string;title:string;status:string;wait_reason:string;effects:number;created_at:string};
type Preview={version:number;preview?:string;active?:string;revision_id:string;current?:object;snapshot?:object;parameters?:object;
  Entries:string[];ActiveEntries:string[];Hits:string[];Missing:string[];Expected:string[];Unknown:string[];Changes:string[];InFlight:number};
type Options={projects:{id:string;name:string}[];devices:{device_id:string;model:string}[];interactive:{label:string;actor_id:string}[];interactive_active:boolean;
  grant?:{version:number;enabled:boolean;device_id:string;policy:object;until:string}};
const pretty=(value:unknown)=>JSON.stringify(value,null,2);
const blank={projects:[],interactive:[],interactive_active:false,devices:[]};
export function AutomationCenter({csrf,project,offline}:{csrf:string;project:string;offline:boolean}){
 const [rows,setRows]=useState<Definition[]>([]);
 const [runs,setRuns]=useState<RecordRow[]>([]);
 const [opts,setOpts]=useState<Options>(blank);
 const [selected,select]=useState<Definition>();
 const [run,setRun]=useState<RecordRow>();
 const [sample,setSample]=useState("");
 const [creation,setCreation]=useState(false);
 const [text,setText]=useState("");
 const [revision,setRevision]=useState("");
 const [preview,setPreview]=useState<Preview>();
 const [busy,setBusy]=useState(false);
 const [ready,setReady]=useState(false);
 const [error,setError]=useState("");
 const [saved,setSaved]=useState("");
 const [history,showHistory]=useState<"history"|"pending"|false>(false);
 const [page,setPage]=useState(0);
 const [dirty,setDirty]=useState(false);
 const [device,setDevice]=useState("");
 const [policy,setPolicy]=useState("");
 const prior=useRef<{data:string;key:string}|null>(null);
 async function api<T>(body:object,write=false):Promise<T>{
   const data=JSON.stringify({project_id:project||undefined,...body});
   if(write && prior.current?.data!==data)prior.current={data,key:crypto.randomUUID()};
   const res=await fetch("/app/board/automation",{method:"POST",cache:"no-store",headers:{"X-CSRF-Token":csrf,"Content-Type":"application/json"},
     body:write?JSON.stringify({...JSON.parse(data),request_id:prior.current!.key}):data});
   if(!res.ok){
     const result=await res.json().catch(()=>({}));
     throw new Error(result.error|| (res.status===409?t("Revision changed. Reload before retrying.","版本已变化，请刷新后重试。"):t("Check access and saved values.","请检查权限和输入。")));
   }
   if(write)prior.current=null;
   return res.json();
 }
 async function act(work:()=>Promise<void>){
   if(busy||offline)return;
   setBusy(true);setError("");setSaved("");
   try{await work()}catch(e){
     setError(e instanceof SyntaxError
       ? t("Check JSON syntax before continuing.", "请检查 JSON 格式后再继续。")
       : e instanceof TypeError
         ? t("Connection interrupted. Check the latest state before retrying.", "连接已中断，请先刷新核对结果再重试。")
         : e instanceof Error ? e.message : t("Check the latest state.","请核对最新状态。"))
   }
   finally{setBusy(false)}
 }
 async function list(log=history,offset=page){
    if(log)setRuns(await api({kind:log,offset}));
    else setRows(await api({kind:"catalog",offset}));
    if(history!==log||page!==offset)setRun(undefined);
    setPage(offset);showHistory(log);setReady(true);
 }
 async function options(id?:string,rev?:string){
    const value=await api<Options>({kind:"options",id,revision_id:rev||undefined});
    setOpts(value);setDevice("");
    setPolicy(value.grant?pretty({...value.grant.policy,...(value.grant.until.startsWith("9999")?{until:null}:{} )}):"");
 }
 useEffect(()=>{if(!offline)void act(async()=>{await options();await list(false,0)})},[offline]);
 const canLeave=()=>!dirty||window.confirm(t("Discard unsaved changes?","放弃未保存的改动？"));
 async function read(row:Definition,rev=""){
   const value=await api<{draft:{title:string};snapshot:{title:string};active?:string;version:number}>({kind:"get",id:row.id,revision_id:rev||undefined});
   select({...row,title:(rev?value.snapshot:value.draft).title,version:value.version,active:value.active||null});
   setDirty(false);setText(pretty(rev?value.snapshot:value.draft));setRevision(rev);
   setPreview(undefined);setSample("");setCreation(false);
   await options(row.id,rev||value.active);
 }
 function create(){
   if(!canLeave())return;
   const id=project||opts.projects[0]?.id;
   if(!id)return;
   select({id:crypto.randomUUID(),title:t("New automation","新建自动化"),version:0,revisions:[],active:null});
   setSaved("");setRevision("");setSample("");setCreation(false);setDirty(true);setPreview(undefined);
   setText(pretty({protocol_version:1,title:t("Add a label","追加标签"),trigger:"invoke",projects:{[id]:{label:""}},steps:[{id:"load",kind:"load"},{id:"mark",kind:"label",input:"load"}]}));
 }
 async function mutate(kind:string){
   if(!selected)return;
   const body={kind,id:selected.id,version:selected.version,revision_id:revision||undefined,preview:preview?.preview,
    draft:kind==="draft"?JSON.parse(text):undefined};
   const result=await api<{version:number;revision_id:string}>(body,true);
   const row={...selected,version:result.version,revisions:kind==="publish"?[result.revision_id,...selected.revisions]:selected.revisions};
   await list();
   await read(row,kind==="publish"?result.revision_id:revision);
   setSaved(({draft:t("Draft saved","草稿已保存"),publish:t("Revision published. Simulate it before enabling.","已发布修订，请模拟后启用。"),select:t("Revision enabled","已启用"),disable:t("New triggers disabled","已停止新触发")} as Record<string,string>)[kind]);
 }
 const rev=revision||selected?.active;
 async function permit(enabled=true,transfer=false){
   if(transfer&&!window.confirm(t("Transfer all unfinished label-triggered runs for this project and revision to the selected device?","把本项目此修订下所有未完成的标签触发运行转交给所选设备？")))return;
   const spec={grant:enabled?{...JSON.parse(policy),device_id:device,enabled,transfer}:{device_id:opts.grant?.device_id,enabled},version:opts.grant?.version||0};
   await api({kind:"grant",id:selected?.id,revision_id:rev||undefined,...spec},true);
   await options(selected?.id,rev||undefined);
   setSaved(t("Permissions updated","授权已更新"));
 }
 const len=history?25:50;
 return <div className="hub-shell">
  <HubRail page="automation" csrf={offline?undefined:csrf} project={project}/>
  <main className="automation-center">
    <header><div><h1>{t("Automation","自动化")}</h1></div>
      <select aria-label={t("Scope","范围")} value={project} onChange={e=>{if(canLeave())location.hash=e.target.value?"automation?project="+e.target.value:"automation"}}>
        <option value="">{t("Workspace","工作区")}</option>{opts.projects.map(p=><option key={p.id} value={p.id}>{p.name}</option>)}
      </select>
    </header>
    {offline&&<p role="status">{t("Reconnect to manage automation.","联网后可管理自动化。")}</p>}
    {error&&<p role="alert">{error}</p>}{saved&&<p role="status">{saved}</p>}
    {!ready && busy && <p role="status">{t("Loading automation…","正在读取自动化…")}</p>}
    <fieldset disabled={busy||offline} aria-busy={busy}>
    <nav>
      <button aria-pressed={!history} onClick={()=>act(()=>list(false,0))}><Workflow/>{t("Definitions","定义")}</button>
      <button aria-pressed={history==="pending"} onClick={()=>act(()=>list("pending",0))}>{t("Pending","待处理")}</button>
      <button aria-pressed={history==="history"} onClick={()=>act(()=>list("history",0))}><Activity/>{t("Run history","运行历史")}</button>
      <button aria-label={t("Refresh list","刷新列表")} onClick={()=>act(async()=>{if(!history)await options(selected?.id,rev||undefined);await list()})}><RefreshCw/></button>
      {!history&&<button className="primary" disabled={!opts.projects.length} onClick={create}><Plus/>{t("New","新建")}</button>}
    </nav>
    <div className="automation-columns">
     <section className="auto-list" data-alone={history ? !runs.length && !run : !rows.length && !selected}>
      {history?runs.map(r=><button key={r.run_id} aria-pressed={r.run_id===run?.run_id} onClick={()=>setRun(r)}>
        <span><b>{r.title}</b><small>{labels[r.status]||r.status} · {r.effects} {t("changes","项变更")}</small>
        <small>{r.wait_reason&&((labels[r.wait_reason]||r.wait_reason)+" · ")}{new Date(r.created_at).toLocaleString()}</small></span><ChevronRight/></button>):
        rows.map(r=><button data-definition={r.id} key={r.id} aria-pressed={r.id===selected?.id} onClick={()=>canLeave()&&act(()=>read(r))}>
        <span><b>{r.title}</b><small>{r.active ? t("Enabled","已启用") : r.revisions.length ? t("Published · not enabled","已发布 · 未启用") : t("Draft only","仅草稿")}
          {!!r.revisions.length && <> · {r.revisions.length} {t("revisions","个修订")}</>}</small></span><ChevronRight/></button>)}
      {ready && !offline && !error && (history||!selected) && !(history?runs:rows).length && !busy && <p className="auto-empty">{history||page?t("No records on this page.","此页暂无记录。"):t("No definitions yet. Create a draft to start.","尚未配置自动化。请先创建草稿。")}</p>}
      <div className="auto-tools">
       {page>0&&<button onClick={()=>act(()=>list(history,page-len))}>{t("Previous","上一页")}</button>}
       {(history?runs:rows).length===len&&<button onClick={()=>act(()=>list(history,page+len))}>{t("Next","下一页")}</button>}
      </div>
     </section>
     <section className="auto-detail" hidden={history ? !runs.length && !run : !rows.length && !selected}>
      {history?run?<><a href={boardRoute(run.project_id,{ticket:run.ticket_id})}>{t("Open source ticket","打开来源任务")}</a>
        <AutomationRuns key={run.run_id} csrf={csrf} ticket={run.ticket_id} project={run.project_id} initial={run.run_id}/></>:
        <p>{t("Select a run to inspect its steps and receipts.","选择一次运行查看步骤和回执。")}</p>:selected?<>

       <h2>{selected.title}</h2><details><summary>{t("Definition ID","定义编号")}</summary>{selected.id}</details>
       <label>{t("Version","版本")}<select value={revision} onChange={e=>{if(canLeave())void act(()=>read(selected,e.target.value))}}>
        <option value="">{t("Draft","草稿")}</option>{selected.revisions.map(id=><option key={id} value={id}>{id===selected.active?"✓ ":""}{id}</option>)}
       </select></label>
       <div className="revision-state" role="status" aria-atomic="true">
        <strong>{revision
          ? revision === selected.active ? t("Enabled revision","已启用修订") : t("Published revision · not enabled","已发布修订 · 未启用")
          : dirty ? t("Unsaved draft","未保存的草稿") : t("Saved draft","已保存的草稿")}</strong>
        {selected.active && selected.active !== revision &&
          <small>{t("Enabled revision","当前启用修订")} · {selected.active}</small>}
       </div>
       <AutomationForm key={selected.id+revision} projects={opts.projects} text={text} readOnly={!!revision}
         set={value=>{setText(value);setPreview(undefined);setDirty(true);setSaved("")}}/>
       <div className="auto-tools">
        {!revision&&<button onClick={()=>act(()=>mutate("draft"))}>{t("Validate & save","校验并保存")}</button>}
        {revision&&<button onClick={()=>{const {sources,...recipe}=JSON.parse(text);setText(pretty(recipe));setDirty(true);setSaved("");setPreview(undefined);setRevision("")}}>{t("Copy to draft","复制到草稿")}</button>}
        <a href="#waza">{t("Open Waza","查看招式")}</a>
       </div>
       {!!selected.version&&<><h3>{t("Simulation","模拟")}</h3>
       <div className="auto-tools">
        <input aria-label={t("Added label","新增标签")} placeholder={t("Empty for direct invocation","留空模拟主动调用")} value={sample} onChange={e=>{setPreview(undefined);setSample(e.target.value)}}/>
        <label><input type="checkbox" checked={creation} onChange={e=>{setPreview(undefined);setCreation(e.target.checked)}}/>{t("On creation","新建时")}</label>
        <button disabled={dirty} onClick={()=>act(async()=>setPreview(await api<Preview>({kind:"preview",id:selected.id,revision_id:revision||undefined,sample_label:sample,sample_create:creation})))}>{t("Simulate","模拟")}</button>
       </div>
       {preview&&<section className="auto-preview">
        <strong>{t("Simulation results · no changes applied","模拟结果 · 未执行变更")}</strong>
        <dl>{[[t("Matched projects","命中项目"),preview.Hits],[t("Simulated entry points","模拟入口"),preview.Entries],[t("Live entry points","当前生效入口"),preview.ActiveEntries],[t("Possible changes","预计写入"),preview.Expected],[t("AI decisions pending","AI 未知分支"),preview.Unknown],[t("Missing mappings","缺失映射"),preview.Missing],[t("Changed fields","变更字段"),preview.Changes],[t("In flight","在途实例"),[String(preview.InFlight)]]].map(([title,values])=><div key={String(title)}><dt>{title}</dt><dd>{Array.isArray(values)&&values.length?values.join(" / "):"—"}</dd></div>)}</dl>
        <details><summary>{t("Parameters and active version","参数来源与当前启用版本")}</summary><pre>{pretty(preview.parameters)}{pretty(preview.current)}</pre></details>
        <div className="auto-tools">
         {preview.preview&&<button className="primary" disabled={!!revision&&revision===selected.active} onClick={()=>act(()=>mutate(revision?"select":"publish"))}>{revision?t("Enable revision","启用修订"):t("Publish","发布")}</button>}
         {selected.active&&<button onClick={()=>act(()=>mutate("disable"))}>{t("Disable new triggers","停止新触发")}</button>}
        </div>
        {selected.active && <small>{t("Disabling new triggers affects the enabled revision. Existing runs continue.","停止新触发只影响当前启用的修订，已有运行会继续。")}</small>}
       </section>}
       </>}
       {project&&!!selected.version&&<>
        <section className="auto-access">
         <h3>{t("Interactive agents","交互式 Agent")}</h3>
         {opts.interactive?.length?<><p>{t("Agents with business access can manage and monitor this project's automations.","已开启业务授权的 Agent 可管理和监测本项目的自动化。")}</p>
          <ul>{opts.interactive.map(agent=><li key={agent.actor_id}><small>{agent.label} · {agent.actor_id}</small></li>)}</ul>
          {opts.interactive_active?<p>{t("Ready to invoke the active revision","可调用当前启用的修订")}</p>:
            <p>{t("No active revision for this project. Check its mapping and simulate before enabling.","本项目暂无启用的修订。请检查项目映射，模拟后再启用。")}</p>}
         </>:<p>{t("No agent has business access for this project. Existing limited access stays unchanged.","本项目尚无已开启业务授权的 Agent。原有受限授权保持不变。")}</p>}
         <a href="/owner/">{t("Manage agent access","管理 Agent 授权")}</a>
        </section>
        {rev&&<details className="auto-access">
         <summary>{t("Unattended Assistant · policy and transfer","无人值守 Assistant · 策略与转交")}</summary>
         <p>{t("Interactive access never starts background work. Only a delegated device can run label triggers.","交互授权不会启动后台任务。只有单独委托的设备才能执行标签触发的任务。")}</p>
         <small>{t("Revision","修订")} · {rev}</small>
         {opts.grant?.enabled&&<p>{t("Delegated device","已委托设备")} · {opts.grant.device_id} · {opts.grant.until.startsWith("9999") ? t("Until revoked","直到撤销") : t("Until ","到期时间 ")+new Date(opts.grant.until).toLocaleString()}</p>}
        <select value={device} aria-label={t("Device","设备")} onChange={e=>{
           const id=e.target.value;setDevice(id);
           const model=opts.devices.find(d=>d.device_id===id)?.model;
           setPolicy(pretty({provider:"local",model,fields:["title","prompt"],actions:["load","analyze","label"],until:null,continuous:true,...opts.grant?.policy,...(opts.grant?{continuous:opts.grant.until.startsWith("9999")} :{}),device_id:id,...(model?{model}:{})}))
        }}><option value="">{t("Choose a device","选择设备")}</option>
         {opts.devices.map(d=><option value={d.device_id} key={d.device_id}>{d.model} · {d.device_id}</option>)}
        </select>
        <label>{t("Local model, fields and actions. For a deadline set continuous=false and until to an ISO 8601 timestamp.","本地模型、字段与操作。持续使用直到撤销。如需限期，设 continuous 为 false 并填写 until（ISO 8601）。")}<textarea rows={9} value={policy} onChange={e=>setPolicy(e.target.value)}/></label>
        {!opts.grant?.enabled&&<button disabled={!device} onClick={()=>act(()=>permit())}>{t("Grant access for new runs","授权设备执行新运行")}</button>}
        <button disabled={!device} onClick={()=>act(()=>permit(true,true))}>{t("Grant and transfer unfinished work","授权并转交未完成工作")}</button>
        {opts.grant?.enabled&&<button onClick={()=>act(()=>permit(false))}>{t("Revoke device","撤销设备授权")}</button>}
       </details>}
       </>}
      </>:<p>{t("Choose an automation or create a draft.","选择自动化或新建草稿。")}</p>}
     </section>
    </div>
    </fieldset>
  </main>
 </div>
}

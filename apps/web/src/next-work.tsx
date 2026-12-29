import { postJSON } from "./post-json";
import { useEffect, useRef, useState } from "react";
import { ArrowRight, Copy, Plus } from "lucide-react";
import { labels, readBoard, type Card } from "./board-client";
import { t } from "./pwa-language";
import "./next-work.css";
import { ProjectHealth } from "./project-health";

type Summary = {project_id:string; repository:{full_name:string}|null; policy:{ticket:string; delivery:string; revision:number}|null};
type Props = { project:string; csrf:string; recorded:string; code:boolean; cards:Card[]; capture:React.ReactNode; show:(card:Card)=>void; logout:()=>void };

export async function inspectProject(project:string, csrf:string, action:string, data:object={}, signal?:AbortSignal) {
  const response=await postJSON("/owner/assistant", csrf, {action,projectId:project,...data}, signal?AbortSignal.any([signal,AbortSignal.timeout(8000)]):AbortSignal.timeout(8000));
  if(!response.ok) throw Error(String(response.status));
  return response.json();
}

function Presets({summary,save}:{summary:Summary;save:(ticket:string)=>Promise<void>}) {
  const p=summary.policy;
  const presets=[
    ["optional",t("Free","自由"),t("Optional tickets. Keep repository rules.","按需关联工单，沿用仓库规则。")],
    ["recommended",t("Collaborative","协作"),t("Recommend a ticket and require a PR.","建议关联工单，要求通过 PR 交付。")],
    ["required",t("Strict","严格"),t("Require a ticket and a PR for protected changes.","受保护的变更要求关联工单并通过 PR 交付。")],
  ];
  const [value,set]=useState(p?.ticket||"recommended");
  const [status,notify]=useState("");
  const [busy,lock]=useState(false);
  return <details>
    <summary>{t("Collaboration preference","协作偏好")} · {p?presets.find(x=>x[0]===p.ticket)?.[1]:t("Inherited","沿用现有约定")}</summary>
    <p>{t("Changing a preference does not change GitHub protection or existing tasks.","仅保存项目偏好，不修改 GitHub 保护或已有工单。")}</p>
    <select aria-label={t("Preset","协作预设")} disabled={busy} value={value} onChange={e=>{set(e.target.value);notify("")}}>
      {presets.map(([id,label])=><option key={id} value={id}>{label}</option>)}
    </select>
    <p>{presets.find(x=>x[0]===value)?.[2]}</p>
    <button disabled={busy || (p?.ticket===value&&p.delivery===(value==="optional"?"inherit":"pull_request"))}
      onClick={async()=>{lock(true);try{await save(value);notify(t("Preference saved","偏好已保存"))}
        catch{notify(t("Reload to verify before retrying.","请刷新核对保存结果后重试。"))}finally{lock(false)}}}>
      {t("Save preference","保存偏好")}</button>
    <span role="status">{status}</span>
  </details>;
}

export function NextWork({project,csrf,code,cards,show,recorded,capture,logout}:Props) {
  const key="wumode.next."+project;
  const [initial]=useState(()=>{try{return localStorage.getItem(key)}catch{return null}});
  const [collapsed,fold]=useState(initial==="skip");
  const [selected,select]=useState(initial==="skip"?"":initial||"");
  const [method,choose]=useState("record");
  const [summary,set]=useState<Summary>();
  const [result,display]=useState<Card>();
  const [message,tell]=useState("");
  const [manualCopy,expandCopy]=useState(false);
  const choice=useRef<HTMLSelectElement>(null);
  const resultPane=useRef<HTMLElement>(null);
  const available=collapsed ? [] : cards.filter(c=>!c.Archived && !c.Historical);
  const current=available.find(c=>c.ID===selected);
  function remember(id:string){try{localStorage.setItem(key,id)}catch{/* The board remains authoritative. */}}
  function pick(id:string){select(id);remember(id);expandCopy(false);tell("");display(undefined)}
  useEffect(()=>{if(recorded){fold(false);pick(recorded);choose("record")}},[recorded]);
  useEffect(()=>{
    const controller=new AbortController();
    if(!collapsed) inspectProject(project,csrf,"project-summary",{},controller.signal)
      .then(s=>{if(s.project_id===project&&!controller.signal.aborted)set(s)}).catch(()=>{});
    return ()=>controller.abort();
  },[project,csrf,collapsed]);
  useEffect(()=>{
    display(undefined);
    if(!current)return;
    const c=new AbortController();
    readBoard("/"+project+"/"+current.ID,c.signal,logout).then(rows=>{
      if(!c.signal.aborted)display(rows.find((x:Card)=>x.ID===current.ID))
    }).catch(()=>{if(!c.signal.aborted)tell(t("The full task is unavailable. Open the task to retry.","无法读取完整要求，请打开原任务重试。"))});
    return ()=>c.abort();
  },[project,current?.ID,current?.Version,current?.State]);
  const card=result?.ID===current?.ID && result ? result : current;
  const outcome=card?.Outcomes?.[0];
  const requirements=card && [card.Key+" · "+card.Title,card.Goal,card.Description,...(card.Criteria||[]),
    t("Read only. Report findings, evidence and next steps. Do not edit or deploy.","仅做只读核对，给出发现、证据位置和接续办法。不要修改或部署。"),
    location.origin+"/app/#board?project="+project+"&ticket="+card.ID].filter(Boolean).join("\n");
  return <div className="next-work">
    <header><h2>{t("Next step","下一步")}</h2>
      <button aria-expanded={!collapsed} onClick={()=>{remember(collapsed?selected:"skip");fold(!collapsed)}}>
        {collapsed?t("Continue","继续设置"):t("Later","稍后再说")}</button>
    </header>
    {!collapsed&&<>
      <div className="work-choice">
        {card && <select aria-label={t("How to work","工作方式")} value={method} onChange={e=>{choose(e.target.value);tell("")}}>
          <option value="record">{t("Keep a record in Hub","先在 Hub 记录")}</option>
          <option value="manual">{t("Open AI myself","我自己打开 AI")}</option>
          <option value="dispatch">{t("Dispatch from WuMode","从 WuMode 派发")}</option>
        </select>}
        {!!available.length&&<select ref={choice} aria-label={t("Existing task","复用已有任务")} value={current?.ID||""} onChange={e=>pick(e.target.value)}>
          <option value="">{t("New goal or select a task","新目标或选择已有任务")}</option>
          {available.map(c=><option value={c.ID} key={c.ID}>{c.Key} · {c.Title}</option>)}
        </select>}
      </div>
      {!card ? <>{capture}<p>{t("Record a goal without connecting Git or a computer. No AI will run.","无需 Git 或电脑。记录目标不会启动 AI。")}</p></> :
        <section className="work-result" ref={resultPane}>
          <button onClick={()=>show(current!)}>{card.Key} · {card.Title} <ArrowRight size={16}/></button>
          <p>{labels[card.State]} · {outcome?.Summary||card.Progress||card.Goal||t("Goal recorded. Open the task to add a result.","目标已记录，打开任务可补充成果。")}</p>
          {(outcome||card.Evidence?.length||card.Commit)&&<p>{t("Evidence","证据")} · {card.Commit||card.Evidence?.[0]||t("Open task → Delivery","打开任务 → 交付")}</p>}
          {method==="manual"&&<p>{t("If your CLI is connected, ask the agent to read the task by key. Otherwise paste these requirements and return the evidence to this task. No hook needed.","已接入 CLI 时让 Agent 按编号读取工单。没有 CLI 或 Hook，也可粘贴下方要求，将核对结果和证据带回原任务。")}</p>}
          {method==="dispatch"&&<p>{t("Open this task to check computer access and confirm a review. If no approved computer or read-only option is available, copy the requirements.","打开原任务查看获准电脑并确认评审。缺少授权、可用电脑或只读入口时，请复制要求。")}</p>}
          {method!=="record"&&<><button disabled={!result} onClick={async()=>{try{await navigator.clipboard.writeText(requirements!);tell(t("Copied","已复制"))}catch{expandCopy(true);tell(t("Select and copy the text below.","请手动选择下方文字复制。"))}}}><Copy size={16}/>{t("Copy requirements","复制要求")}</button>
          <span role="status">{message}</span><details open={manualCopy} onToggle={e=>expandCopy(e.currentTarget.open)}><summary>{t("Read-only instructions","只读核对要求")}</summary><p>{requirements}</p></details></>}
          <button onClick={()=>pick("")}><Plus size={16}/>{t("Another goal","记录新目标")}</button>
        </section>}
      <button type="button" onClick={()=>{
        const editor=document.querySelector<HTMLDetailsElement>(".project-board .template-editor");
        const panel=editor?.closest<HTMLDetailsElement>(".delivery-summary");
        if (!panel || !editor) {tell(t("Delivery settings unavailable. Refresh to retry.","交付配置暂不可用，请刷新重试。"));return}
        panel.open=true;editor.open=true;
        editor.querySelector("summary")?.focus();
        editor.scrollIntoView({block:"start"});
      }}>{t("Set defaults for installation or release (optional)","设置默认安装或发布位置（可跳过）")} <ArrowRight size={16}/></button>
      {!card && message && <p role="status">{message}</p>}
      <ProjectHealth project={project} csrf={csrf} inspect={inspectProject} dispatch={!!card && method==="dispatch"}
        selected={!!card} hasTasks={!!available.length}
        onChoose={()=> (choice.current || document.querySelector<HTMLInputElement>(".next-work .goal-entry input"))?.focus()}
        onManual={()=>{
          choose("manual");expandCopy(true);
          requestAnimationFrame(()=>resultPane.current?.querySelector("summary")?.focus());
        }}/>
      {(code||summary?.repository)&& (summary?<Presets summary={summary} save={async ticket=>{
        const s=await inspectProject(project,csrf,"savePolicy",{requestId:crypto.randomUUID(),policy:{revision:summary.policy?.revision||0,ticket,delivery:ticket==="optional"?"inherit":"pull_request"}});
        if(s.project_id!==project||s.policy?.ticket!==ticket)throw Error();
        set(s);
      }}/>:<small>{t("Preferences not verified","协作偏好尚未核实")}</small>)}
    </>}
  </div>
}

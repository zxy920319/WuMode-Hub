import { useEffect, useState } from "react";
import { type Card, url } from "./board-client";
import { getResponse } from "./get-json";
import { t } from "./pwa-language";

type Item = {
  ticket_id: string; key: string; title: string; status: string; responsibility: string;
  result?: { summary: string; result_commit?: string; evidence: Record<string,string> };
  integration?: { after: string };
};
type Progress = {
  milestone_id: string; goal: string; implemented: number; total: number;
  ready_for_validation: boolean; gaps: string[]; items: Item[];
  delivery_gaps: string[];
  deliveries: Record<string,{repo:{repository:string};pr?:number;result?:string}>;
  review?: {status:string; responsibility:string; summary:string; entry?:string};
};
type View = Progress | "offline" | "denied" | "unknown" | undefined;

export function milestoneOf(index:Map<string,Card>, id?:string|null) {
  const seen = new Set<string>();
  while(id && !seen.has(id)) {
    seen.add(id);
    const card = index.get(id);
    if(card?.Type==="milestone") return card;
    id=card?.Parent;
  }
}

// A read belongs to one board revision. Never reuse results after logout,
// project change or a failed refresh. Descendants share their owner's read.
export function useMilestones(cards:Card[], project:string, offline:boolean) {
  const [values,set] = useState<{cards:Card[];project:string;data:Map<string,View>}>();
  const [retry,refresh] = useState(0);
  useEffect(()=>{
    const queue=cards.filter(c=>c.Type==="milestone" && !c.Archived);
    if (offline || !project || !queue.length) return;
    const controller=new AbortController();
    const data=new Map<string,View>();
    const run=async()=>{
      while(!controller.signal.aborted && queue.length) {
        const card=queue.shift()!;
        let view:View="unknown";
        try {
          const res=await getResponse(url+"/"+project+"/"+card.ID+"/milestone",controller.signal);
          if(res.status===401 || res.status===403) view="denied";
          else if(res.ok) {
            const p:Progress=await res.json();
            if(p.milestone_id===card.ID && Array.isArray(p.items) && p.items.length===p.total &&
               Number.isInteger(p.implemented) && p.implemented>=0 && p.implemented<=p.total &&
               Array.isArray(p.gaps) && Array.isArray(p.delivery_gaps) && p.deliveries) view=p;
          }
        } catch { /* An interrupted read is unknown. */ }
        if(controller.signal.aborted) return;
        data.set(card.ID,view);
        set({cards,project,data:new Map(data)});
      }
    };
    void run(); void run();
    return ()=>controller.abort();
  },[cards,project,offline,retry]);
  return {
    read:(id:string):View=>offline?"offline":values?.project===project&&values.cards===cards?values.data.get(id):undefined,
    retry:()=>refresh(n=>n+1)
  };
}

function status(key?:string) {
  const labels:Record<string,string>={
    missing:t("Awaiting work","待实现"), pending_integration:t("Awaiting integration","待集成"),
    implemented:t("Implemented","已实现"), integrated:t("Integrated","已集成"),
    inner_validation:t("Awaiting inner milestone","待内层合验"), validated:t("Verified for parent","已交上层"),
    repair:t("Needs repair","待整改"), pending_release:t("Awaiting release","待发布"),
    scope_decision:t("Owner decision","待用户决定"), completed:t("Completed","已完成"),
    achieved:t("Goal verified","目标已达成"), missing_goal:t("Goal missing","缺少目标"),
    missing_results:t("No results yet","还没有成果"),defect:t("Defect","缺陷待处理"),
    changed_binding:t("Review repository","核对仓库绑定"),missing_baseline:t("Baseline missing","缺少基线"),
    candidate:t("Awaiting candidate","待验证候选版本"), merge:t("Awaiting merge","待合并")
  };
  return labels[key??""]??t("Unconfirmed","暂时无法确认");
}
function role(key?:string) {
  return key==="owner"?t("Owner","用户"):key==="contributor"?t("Contributor","子票执行者"):t("Milestone lead","里程碑负责人");
}
export function milestoneLabel(p:View) {
  if(typeof p!=="object") return "—";
  const phase=p.review?status(p.review.status)
    :p.ready_for_validation?t("Awaiting validation","待合验")
    :p.items.some(x=>x.status==="repair")?status("repair")
    :p.items.some(x=>x.status==="pending_integration")?status("pending_integration")
    :p.gaps.includes("missing_goal")?status("missing_goal"):t("Awaiting work","待实现");
  return t("Implemented ","已实现 ")+p.implemented+"/"+p.total+" · "+phase;
}

export function MilestonePanel({owner,card,view:p,retry}:{owner:Card;card:Card;view:View;retry:()=>void}) {
  const mine=typeof p==="object"?p.items.find(item=>item.ticket_id===card.ID):undefined;
  return <section className="milestone-panel" aria-label={t("Milestone progress","里程碑进度")}>
    <strong>{t("Milestone","里程碑")} · {owner.Key}{owner.ID!==card.ID&&" · "+owner.Title}</strong>
    {typeof p!=="object"?<div role="status">
      {p==="denied"?t("Access denied. Check project access.","无权读取，请核对项目权限。"):
        p==="offline"?t("Offline · Progress unknown","离线 · 进度暂时无法确认"):
        p==="unknown"?t("Progress unavailable","进度暂时无法确认"):t("Checking progress…","正在核对进度…")}
      {p==="unknown"&&<button type="button" onClick={retry}>{t("Check again","重新核对")}</button>}
    </div>:<>
      <p>{p.goal||status("missing_goal")}</p>
      <div role="status">{milestoneLabel(p)}</div>
      {p.total>0&&<progress value={p.implemented} max={p.total} aria-label={t("Implemented","已实现")}/>}
      <p>{role(mine?.responsibility??p.review?.responsibility)} · {mine?status(mine.status):t("Verify the overall goal","负责整体合验")}</p>
      {p.review&&<p>{p.review.summary}{p.review.entry&&" · "+p.review.entry}</p>}
    </>}
    {/* Keep the disclosure mounted during live refresh without showing stale evidence. */}
    <details key={owner.ID} hidden={typeof p==="string"}>
      <summary>{t("Gaps and evidence","缺项与证据")}</summary>
      {typeof p==="object" && <>
        {[...p.gaps,...p.delivery_gaps].map(key=>{
          const at=key.lastIndexOf(":");
          return <p key={key}>{at>=0?key.slice(0,at)+" · ":""}{status(key.slice(at+1))}</p>;
        })}
        {Object.values(p.deliveries).map(d=><p key={d.repo.repository}>{d.repo.repository}
          {d.pr?" · PR #"+d.pr:""} · {d.result?t("Merged ","已合并 ")+d.result:status("merge")}</p>)}
        {p.items.map(x=><details key={x.ticket_id}>
          <summary>{x.key} · {x.title} · {status(x.status)}</summary>
          <p>{role(x.responsibility)} · {x.result?.summary||status(x.status)}</p>
          {Object.entries(x.result?.evidence??{}).map(([k,v])=><p key={k}>{k} · {v}</p>)}
          {x.integration&&<code>{x.integration.after}</code>}
        </details>)}
      </>}
    </details>
  </section>;
}

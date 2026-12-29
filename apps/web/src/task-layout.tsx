import { OutcomeSummary } from "./outcome-history";
import { useEffect, useRef, useState, type ReactNode } from "react";
import { ArrowRight, CircleDot, Clock3, Database, Ellipsis, History, LayoutList, ListChecks, Package, TriangleAlert } from "lucide-react";
import { type Card, labels } from "./board-client";
import { t } from "./pwa-language";
import "./task-layout.css";
import { RequirementsPreview } from "./task-requirements";

type Slots = Record<
  | "parents" | "properties" | "childrenLink" | "editor" | "notice" | "fields"
  | "goal" | "description" | "memory" | "criteria" | "files"
  | "move" | "sibling" | "background" | "actions" | "delivery" | "warnings" | "references"
  | "contributions" | "outcomes", ReactNode
>;
type Props = Slots & {
  activity:(openScope:()=>void)=>ReactNode;
  review: (showSessions: () => void) => ReactNode;
  card: Card;
  record: Card | null;
  projectName: string;
  project: string;
  onTake?: () => void;
  editing: boolean;
  creating: boolean;
  offline: boolean;
  failed: boolean;
  attention: string;
  shipment: {title: string; context: string};
  deliveryError: string;
};

export function TaskLayout(p: Props) {
  if (!p.editing) return <Reader {...p} />;
  return (
    <div className="task-form">
      <div className="task-main">
        {p.parents}
        <h1 id="board-detail-title" className={p.creating?"board-sr":undefined}>{p.creating?t("New task","新建任务"):p.card.Title}</h1>
        {p.properties}{p.childrenLink}
        {p.editor}
        {p.delivery}{p.card.State!=="blocked" && p.warnings}{p.references}{p.contributions}{p.outcomes}
      </div>
    </div>
  );
}

const sections = [
  ["overview", t("Overview","概览"), LayoutList],
  ["checks", t("Criteria","验收"), ListChecks],
  ["delivery", t("Delivery","交付"), Package],
  ["activity", t("Activity","活动"), History],
  ["memory", t("Memory","相关记忆"), Database],
] as const;
type Section = typeof sections[number][0];

function Reader(p: Props) {
  const {card, record} = p;
  const [active, select] = useState<Section>("overview");
  const [opened, remember] = useState<Section[]>([]);
  const tabs = useRef<HTMLDivElement>(null);
  const [fromEstimate,returnLink]=useState(false);
  const scope=useRef<HTMLElement>(null);
  const [preview,showPreview] = useState(false);
  const recent = record?.Activity?.[0];
  const [lastRead, markRead] = useState(recent);
  useEffect(()=>{
    if (active==="activity" || !lastRead) markRead(recent);
  },[recent,active,lastRead]);
  const unread = Boolean(lastRead && recent && lastRead!==recent && active!=="activity");
  const jump = (id: Section) => {
    if (!opened.includes(id)) remember([...opened, id]);
    select(id);
    tabs.current?.querySelector<HTMLButtonElement>("#tab-" + id)?.focus({preventScroll:true});
  };
  const showSessions = () => {
    jump("activity");
    requestAnimationFrame(()=>{
      const sessions = document.querySelector<HTMLDetailsElement>("#task-activity details.session-list");
      if (!sessions) return;
      sessions.open = true;
      sessions.querySelector("summary")?.focus();
    });
  };
  const count = (id: Section) => id==="checks" ? card.Criteria?.length : id==="activity" ? record?.Activity?.length : 0;
  const panel = (id: Section) => ({
    id: "reader-"+id, role:"tabpanel", tabIndex:0, "aria-labelledby":"tab-"+id, hidden: active!==id,
  });
  const resultFirst = Boolean(card.Summary && (card.State==="done" || !card.Progress));
  const latest = resultFirst ? card.Summary : card.Progress;
  const completed = card.State==="done";
  const move = card.CompletionMove;
  const finished = move?.at || card.CompletedAt;
  const state = labels[card.State] || card.State;
  const shipment = p.deliveryError ? "" : p.shipment.title;
  const blocked = card.State === "blocked" && !card.Archived;
  const heading = blocked ? t("Reason for block","受阻原因") : card.ClosedAsIs || record?.Scope?.closed
    ? t("Closed as-is, not verified","按现状关闭，未视为验收通过")
    : p.attention || shipment;
  const context = [heading!==shipment && shipment, !p.deliveryError && p.shipment.context].filter(Boolean).join(" / ");
  const noEvidence = !card.Criteria?.length && !record?.Checks?.length && !record?.Evidence?.length
    && !record?.Outcomes?.length && !record?.Scope?.closed && !card.Summary && !card.Commit;
  return (
    <div className="reader">
      <div className="reader-title">
        <span className="reader-state" data-state={card.State}><CircleDot aria-hidden size={15}/>{state}</span>
        <h1 id="board-detail-title" tabIndex={0}>{card.Title}</h1>
        <button className="reader-more modal-icon" type="button" popoverTarget="reader-actions"
          title={t("More task actions","更多任务操作")} aria-label={t("More task actions","更多任务操作")}>
          <Ellipsis size={20} aria-hidden/>
        </button>
        <div id="reader-actions" className="task-actions" popover="auto"
          onClick={e=>{ if ((e.target as Element).closest("button")) e.currentTarget.hidePopover?.(); }}>
          {p.move}{p.sibling}
        </div>
      </div>
      <div className="reader-tabs" ref={tabs} role="tablist" aria-label={t("Task sections","任务内容")}>
        {sections.map(([id,text,Icon],i)=>(
          <button type="button" key={id} role="tab" id={"tab-"+id} aria-controls={"reader-"+id}
            aria-selected={active===id} tabIndex={active===id?0:-1}
            onClick={()=>jump(id)}
            onKeyDown={e=>{
              const n=sections.length;
              const j=({ArrowRight:(i+1)%n, ArrowLeft:(i+n-1)%n, Home:0, End:n-1} as Record<string,number>)[e.key];
              if(j===undefined)return;
              e.preventDefault();
              // Manual activation: arrowing past Memory must not request restricted data.
              tabs.current?.querySelectorAll("button")[j]?.focus();
            }}>
            <Icon size={17} aria-hidden/>{text}{id==="delivery"&&<span className="reader-extended">{t(" & files","与成果")}</span>}
            {!!count(id)&&<small>{count(id)}</small>}
            {id==="activity" && unread && <span className="reader-new" role="status">
              <span className="board-sr">{t("New activity","有新活动")}</span>
            </span>}
          </button>
        ))}
      </div>
      {/* Stable panels retain scroll offsets, input and permission listeners. Mount contributions and memory on demand. */}
      <div {...panel("overview")} className="reader-pane task-main">
        <div className="reader-overview">
          <div className="reader-content">
            {p.notice}
            {p.offline || p.failed ? <p role="alert">{t("Showing partial task information. Check your connection.","任务资料未完整读取，请检查连接。")}</p>
              : !record && <span className="reader-loading" role="status">{t("Loading task details…","正在补齐任务详情…")}</span>}
            {card.State==="todo" && !card.Archived && !p.offline && !p.failed && record && record.Version===card.Version &&
              <section className="reader-next">
                <h3>{t("Next step","下一步")}</h3>
                <div className="reader-line">
                  {p.onTake && <button onClick={p.onTake}>{t("I'll do it","我来做")}</button>}
                  <button aria-expanded={preview} onClick={()=>showPreview(!preview)}>{t("Copy review instructions","复制核对要求")}</button>
                  <button onClick={()=>{
                    jump("activity");
                    requestAnimationFrame(()=>{
                      const panel=document.querySelector<HTMLElement>("#task-activity .assistant-review");
                      panel?.scrollIntoView({block:"start"});
                      panel?.querySelector("select")?.focus({preventScroll:true});
                    });
                  }}>{t("Dispatch from Hub","从 Hub 派发")}</button>
                </div>
                <p>{t("Viewing or copying won't start AI. Confirm dispatch separately.","查看或复制不会启动 AI。派发需另行确认。")}</p>
                {preview && <RequirementsPreview key={record.Version} project={p.project} card={record}/>}
              </section>}
            {completed && <section className="reader-latest">
              <div className="reader-line">
                <h2>{t("Completion","完成记录")}</h2>
                <button onClick={()=>jump("checks")}>{t("View evidence","查看证据")} <ArrowRight size={16} aria-hidden/></button>
              </div>
              <p>{move ? (move.owner ? t("Marked done manually by me","本人手动标记完成") : t("Marked done via chat","通过会话标记完成"))
                : card.Commit ? t("Completed with a recorded commit","完成并记录提交") : t("Completion method not recorded","未记录完成方式")}
                {" · "}{finished && Number.isFinite(Date.parse(finished)) ? <time dateTime={finished}>{new Date(finished).toLocaleString()}</time> : t("Time not recorded","未记录完成时间")}</p>
              {move && <p>{t("Changing the status does not verify acceptance criteria.","标记完成不代表验收通过。")}</p>}
              <Excerpt text={(move ? move.note : card.Summary || card.Commit) || t("No result summary recorded.","尚未记录成果摘要。")}/>
            </section>}
            {heading && <section className="reader-now">
              <div className="reader-line">
                <h2>{p.attention ? <TriangleAlert size={20} aria-hidden/> : <Clock3 size={20} aria-hidden/>}{heading}</h2>
                {shipment && <button onClick={()=>jump("delivery")}>{t("View delivery","查看交付")} <ArrowRight size={16} aria-hidden/></button>}
              </div>
              {blocked && <p className="reader-attention">{card.Reason?.trim() || t("No reason recorded.","未记录受阻原因。")}</p>}
              {context && <p className="reader-shipment">{context}</p>}
            </section>}
            {p.deliveryError && <p role="alert">{p.deliveryError}</p>}
            {!blocked && card.Reason && <p className="reader-attention">{card.Reason}</p>}
            {!blocked && card.Attention && !p.attention && !card.Reason && <p>{t("Notice","提示")} · {card.Attention}</p>}
            {!!record?.Checks?.length && !p.offline && !p.failed && !card.Archived &&
              !["done","cancelled"].includes(card.State) && (
                <button className="reader-check" onClick={()=>jump("checks")}>
                  <ListChecks size={18} aria-hidden/>
                  <span><strong>{t("Required verification","约定的验证方式")}</strong>
                    <span>{record.Checks[0]}</span></span>
                  <ArrowRight size={16} aria-hidden/>
                </button>
              )}
            {!p.offline && !p.failed && record?.ID === card.ID && record.Version === card.Version &&
              (!!record.Outcomes?.length || record.Scope?.closed || (card.State==="done" && !!record.Criteria?.length)) &&
              <OutcomeSummary card={record} open={()=>jump("checks")} />}
            {p.childrenLink}
            {p.goal}
            {card.Description && (card.Goal ? <details className="reader-source">
              <summary>{t("Description & sources","任务说明与来源")}</summary><p>{card.Description}</p>
            </details> : p.description)}
            {!completed && latest && <section className="reader-latest">
              <div className="reader-line">
                <h2>{resultFirst ? t("Result","成果摘要") : t("Latest progress","最近进展")}</h2>
                <button onClick={()=>jump(resultFirst ? "checks" : "activity")}>
                  {resultFirst ? t("View evidence","查看证据") : t("All activity","全部活动")} <ArrowRight size={16} aria-hidden/>
                </button>
              </div>
              <Excerpt text={latest}/>
            </section>}
            {p.review(showSessions)}
            {p.background}
            {p.parents}
            <div className="reader-references">{p.references}</div>
          </div>
          <aside className="reader-meta">
            <h2>{t("Task information","任务信息")}</h2>
            <p>{p.projectName}</p>
            {p.properties}
            {p.fields}
            <button onClick={()=>jump("checks")}><ListChecks size={17} aria-hidden/>{t("Acceptance criteria","验收标准")} {card.Criteria?.length || ""}</button>
            {!!record?.Sessions?.length && <button onClick={showSessions}><History size={17} aria-hidden/>{t("Sessions","关联会话")} · {record.Sessions.length}</button>}
            <div className="task-actions">{p.actions}</div>
          </aside>
        </div>
      </div>
      <div {...panel("checks")} className="reader-pane">
        {!p.failed&&!p.offline&&!!record?.TaskScope?.length&&<section ref={scope} id="task-scope" tabIndex={-1} aria-labelledby="scope-heading">
          <h3 id="scope-heading">{t("Full scope","完整范围")} · {card.Key} · {record.TaskScope.length}</h3>
          <ol>{record.TaskScope.map((line,i)=><li key={i}>{line}</li>)}</ol>
          {fromEstimate&&<button type="button" onClick={()=>{
            jump("activity");returnLink(false);
            requestAnimationFrame(()=>document.querySelector<HTMLElement>('#task-activity a[href="#task-scope"]')?.focus());
          }}>{t("Return to estimate","返回派发估算")}</button>}
        </section>}
        {record && !p.failed && !p.offline && noEvidence && <p>{t("No acceptance criteria or evidence on file.","暂无验收标准或证据。")}</p>}
        {p.criteria}{p.outcomes}
      </div>
      <div {...panel("delivery")} className="reader-pane">
        {p.deliveryError && <p role="alert">{p.deliveryError}</p>}
        {p.delivery}{opened.includes("delivery") && p.contributions}{p.files}
        {p.offline && <p role="alert">{t("Reconnect to access files.","恢复连接后可查看成果和附件。")}</p>}
      </div>
      <div {...panel("activity")} className="reader-pane">
        {p.offline || p.failed ? <p role="alert">{t("Activity unavailable","暂时无法读取活动")}</p>
          : !record && <p role="status">{t("Loading activity…","正在读取活动…")}</p>}
        {card.Progress && !record?.Activity?.some(line=>line.endsWith(card.Progress)) && <Excerpt text={card.Progress}/>}
        {(card.State!=="todo" || opened.includes("activity")) && p.activity(()=>{
          returnLink(true);jump("checks");
          requestAnimationFrame(()=>{scope.current?.focus();scope.current?.scrollIntoView({block:"start"})});
        })}
      </div>
      <div {...panel("memory")} className="reader-pane">
        {p.offline ? <p role="alert">{t("Reconnect to read memory.","恢复连接后可查看相关记忆。")}</p>
          : opened.includes("memory") && p.memory}
      </div>
    </div>
  );
}

function Excerpt({text}:{text:string}) {
  const [full,expand]=useState(false);
  const chars=Array.from(text);
  return <div className="reader-copy">
    <p>{full || chars.length<=160 ? text : chars.slice(0,160).join("")+"…"}</p>
    {chars.length>160 && <button aria-expanded={full} onClick={()=>expand(!full)}>
      {full ? t("Collapse","收起") : t("Read full text","展开全文")}
    </button>}
  </div>;
}

export function ActivityLog({lines}:{lines:string[]}) {
  // Keep the list under the pointer while reading. Discard old text if the source is replaced.
  const [snapshot,replace]=useState(lines);
  const newest=lines.indexOf(snapshot[0]);
  const pending=newest>0 && snapshot.every((line,i)=>line===lines[i+newest]);
  const shown=pending ? snapshot : lines;
  if (!pending && snapshot!==lines) replace(lines);
  return <section className="reader-log">
    <div className="reader-line">
      <h3>{t("Agent updates","活动与 Agent 进度")}</h3>
      {pending && <button aria-live="polite" onClick={()=>replace(lines)}>{t("Show updates","查看更新")} · {newest}</button>}
    </div>
    {shown.map((line,i)=>{
      const parts=line.match(/^(.+?) · (\d{4}-\d\d-\d\d) (\d\d:\d\d):\d\d(?:\.\d+)?\+00 · ([\s\S]*)$/);
      const body=parts?.[4] || line;
      return <details key={line+"-"+i}>
        <summary>{parts && <time title={parts[2]+" UTC"}>{parts[2].slice(5)} {parts[3]} UTC</time>}
          <span>{body.replace(/https:\/\/github\.com\/[^/\s]+\/[^/\s]+\/pull\/(\d+)/g,"PR #$1")}</span>
        </summary>
        <p>{line}</p>
      </details>;
    })}
  </section>;
}

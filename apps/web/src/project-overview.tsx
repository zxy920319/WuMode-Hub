import { NoteLinks } from "./note-links";
import { RecordPreview } from "./record-preview";
import { ProjectHistory } from "./project-history";
import { useLayoutEffect, useRef, useState } from "react";
import type { Card } from "./board-client";
import { t } from "./pwa-language";
import { ArrowRight, Columns3 } from "lucide-react";
import { enabled } from "./ia-features";
import { NextWork } from "./next-work";

export function ProjectOverview({
  csrf, code, recorded, capture,
  project, description,
  cards,
  show,
  board,
  about,
  activity, knowledge,
  logout,
}: {
  csrf: string; code:boolean; recorded:string; capture:React.ReactNode;
  project: string;
  description?: string;
  cards: Card[];
  show: (c: Card) => void;
  board: () => void;
  about: () => void;
  activity: () => void;
  knowledge: () => void;
  logout: () => void;
}) {
  const [showIdeas,togglePreview]=useState(false);
  const [historyOpen, setHistory] = useState(false);
  const historyButton = useRef<HTMLButtonElement>(null);
  const ideasLink = useRef<HTMLAnchorElement>(null);
  useLayoutEffect(()=>{
    const saved = history.state?.overviewReturn;
    if (saved?.project !== project || !ideasLink.current) return;
    ideasLink.current.focus({preventScroll:true});
    window.scrollTo(0,saved.scroll);
    const {overviewReturn, ...rest} = history.state;
    history.replaceState(rest,"");
  },[project]);
  const active = cards.filter((c) => !c.Archived && (c.State === "in_progress" || c.State === "blocked"));
  const blocked = active.filter(c => c.State === "blocked");
  const preview = [...blocked, ...active.filter(c => c.State !== "blocked")].slice(0,4);
  return (
    <section className="next-overview">
      <NextWork {...{project,csrf,code,cards,show,recorded,capture,logout}} />
      <div>
        <div className="goal-heading">
          <h2>{t("Project goal", "项目目标")}</h2>
          <button onClick={board}>
            <Columns3 size={16} aria-hidden /> {t("Open board", "打开看板")}
          </button>
        </div>
        {description !== undefined && <p>{description || t("No goal set yet.", "尚未设置项目目标。")}</p>}
        <button onClick={about}>
          {t("About this project", "关于此项目")} <ArrowRight size={16} />
        </button>
        {enabled("projects") && <nav className="overview-resources" aria-label={t("Project resources","项目资料")}>
          <a ref={ideasLink} href={"#ideas?"+new URLSearchParams({project})} onClick={e=>{
            if (e.ctrlKey || e.metaKey || e.shiftKey || e.altKey) return;
            e.preventDefault();
            history.replaceState({...history.state,overviewReturn:{project,scroll:window.scrollY}},"");
            history.pushState({fromOverview:project},"",e.currentTarget.href);
            window.dispatchEvent(new HashChangeEvent("hashchange"));
          }}>{t("Related ideas","关联想法")}</a>
          <button type="button" onClick={knowledge}>{t("Project knowledge","项目知识库")}</button>
        </nav>}
        <NoteLinks csrf={csrf} project={project} key={project}/>
        {enabled("previews") && enabled("projects") && <details className="idea-preview"
          onToggle={e=>togglePreview(e.currentTarget.open)}>
          <summary>{t("Recent linked ideas","最近关联的想法")}</summary>
          {showIdeas && <RecordPreview key={project} csrf={csrf} project={project}/>}
        </details>}
      </div>
      <div>
        <h2>
          {t("In progress", "进行中")} · {active.length}
        </h2>
        {!active.length && <p>{t("No tasks in progress.", "暂无进行中的任务。")}</p>}
        {!!blocked.length && <p className="overview-blocked">{t("Blocked","受阻")} · {blocked.length}</p>}
        {preview.map((c) => (
          <button className="next-progress" key={c.ID} onClick={() => show(c)}>
            <small>{c.Key}</small><span>{c.Title}{c.State==="blocked" && <span className="overview-blocked">{t("Blocked","受阻")}{c.Reason && " · "+c.Reason}</span>}</span>
          </button>
        ))}
        <button onClick={activity}>
          {t("Project activity", "查看项目动态")} <ArrowRight size={16} />
        </button>
        {enabled("history") && <button type="button" ref={historyButton}
          aria-expanded={historyOpen} aria-controls={historyOpen ? "project-history" : undefined}
          onClick={()=>setHistory(!historyOpen)}>{t("Project history","项目历程")} <ArrowRight size={16} /></button>}
      </div>
      {historyOpen && <ProjectHistory activity={activity} project={project} cards={cards} show={show} close={()=>{
        setHistory(false);
        historyButton.current?.focus();
      }}/>}
    </section>
  );
}

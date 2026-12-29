import { useEffect, useState } from "react";
import { readBoard, type Card, type Project } from "./board-client";
import { RequirementsPreview } from "./task-requirements";
import { t } from "./pwa-language";

// Keep the selection inside the open dialog. Only read the full text after
// the user selects a task. Never fall back to a partial index entry.
export function DeckHandoff({project="",refresh,empty}:{project?:string;refresh:()=>void;empty:boolean}){
  const [projects,list]=useState<Project[]>([]);
  const [choice,choose]=useState(project);
  const [cards,show]=useState<Card[]>([]);
  const [id,pick]=useState("");
  const [full,display]=useState<Card>();
  const [note,tell]=useState("");
  const [revision,retry]=useState(0);
  useEffect(()=>{
    const controller=new AbortController();
    const read=(suffix:string)=>readBoard(suffix,controller.signal,()=>{});
    tell(t("Checking…","正在核对…"));
    display(undefined);
    (async()=>{
      if(!project){
        const all:Project[]=await read("");
        if(controller.signal.aborted)return;
        list(all);
        if(!choice||!all.some(p=>p.ID===choice)){
          choose("");show([]);pick("");
          tell(all.length?"":t("No visible projects","暂无可见项目"));return;
        }
      }
      const rows:Card[]=await read("/"+choice+"?index=1");
      if(controller.signal.aborted)return;
      const available=rows.filter(c=>!c.Archived&&!c.Historical);
      show(available);
      if(!available.some(c=>c.ID===id)){
        pick("");tell(available.length?"":t("No tasks available. Record a task on the board.","暂无可选任务，可先去看板记录。"));return;
      }
      const data:Card[]=await read("/"+choice+"/"+id);
      if(controller.signal.aborted)return;
      const card=data.find(c=>c.ID===id&&!c.Archived&&!c.Historical);
      if(!card)throw Error();
      display(card);tell("");
    })().catch(()=>{
      if(controller.signal.aborted)return;
      list([]);show([]);display(undefined);
      tell(t("Check access and retry.","无法读取，请核对权限后重试。"));
    });
    return ()=>controller.abort();
  },[project,choice,id,revision]);
  return <section className="deck-handoff">
    <strong>{t("Keep working in the browser","继续在网页处理")}</strong>
    <p>{empty&&t("No paired device in this view. ","当前范围暂无已配对设备。")}{t("Recording or copying a task will not dispatch it.","记录或复制不会派发任务。")}</p>
    {!project&&<select aria-label={t("Choose project","选择项目")} value={choice}
      onChange={e=>{choose(e.target.value);show([]);pick("");display(undefined)}}>
      <option value="">{t("Choose project","选择项目")}</option>
      {projects.map(p=><option key={p.ID} value={p.ID}>{p.Name}</option>)}
    </select>}
    {!!cards.length&&<select aria-label={t("Choose task","选择任务")} value={id} onChange={e=>{pick(e.target.value);display(undefined)}}>
      <option value="">{t("Choose task to preview","选择任务预览要求")}</option>
      {cards.map(c=><option key={c.ID} value={c.ID}>{c.Key} · {c.Title}</option>)}
    </select>}
    {note&&<p role="status">{note}</p>}
    {full&&full.ID===id&&<RequirementsPreview key={id} project={choice} card={full}/>}
    <details><summary>{t("Connect an existing computer","连接已有电脑")}</summary>
      <p>{t("In WuMode Deck settings open Device connection. Pair with this Hub, check the code, then confirm project permissions separately.","打开电脑上的 WuMode Deck 设置 → 设备连接。配对此 Hub，核对短码，再单独确认项目授权。")}</p>
      <a href="/owner/#access" target="_blank" rel="noopener">{t("Manage access in a new tab","在新标签页管理访问权限")}</a>
    </details>
    <details><summary>{t("Installation guide","安装指南")}</summary>
      <p>{t("If needed, request the approved WuMode Deck installer for your computer from the administrator. Install on the execution computer, not in this browser. You can keep using the web app without a package.","如需安装，请向管理员获取适用的 WuMode Deck 安装包，在执行任务的电脑上安装。浏览器快捷方式不能代替 Deck。没有可核验的安装包时仍可使用网页。")}</p>
    </details>
    <button type="button" onClick={()=>{retry(v=>v+1);refresh()}}>{t("Check again","重新核对")}</button>
  </section>;
}

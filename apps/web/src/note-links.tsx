import {NoteProject} from "./note-project";
import {useEffect,useState} from "react";
import {overviewLink} from "./board-route";
import {t} from "./pwa-language";
import {enabled} from "./ia-features";
import {usePersonalMemory} from "./personal-access";
import {failure,notebookRequest,useNotebook,useNotebookWrite} from "./notebook";

type Props={csrf:string;note?:string;project?:string;idea?:string};
type Row={id:string;title:string;label?:string;revision?:number;linked:boolean};
export function NoteLinks(props:Props){
  const mode=useNotebook();
  const [open,toggle]=useState(false);
  if(!mode||!enabled("references"))return null;
  return <details className="notebook-panel" onToggle={e=>toggle(e.currentTarget.open)}>
    <summary>{props.note?t("Projects and ideas","项目与想法"):t("Related notes","相关笔记")}</summary>
    {open&&<Picker {...props}/>}
  </details>;
}
function Picker({csrf,note,project,idea}:Props){
  const mode=useNotebook(),memory=usePersonalMemory();
  const [kind,select]=useState(idea?"idea":"project");
  const [editing,edit]=useState(false),[query,search]=useState(""),[offset,move]=useState(0);
  const [rows,show]=useState<Row[]>(),[error,warn]=useState("");
  const [revision,reload]=useState(0);
  const refresh=()=>reload(n=>n+1);
  const {send,feedback,busy}=useNotebookWrite(csrf,refresh);
  const target=project||idea;
  useEffect(()=>{
    const c=new AbortController();
    warn("");show(undefined);
    const timer=setTimeout(async()=>{
      try{
        const items=await notebookRequest<Row[]>(csrf,{Action:"references",ID:note,Notebook:{Kind:kind,Target:target},Query:query,Offset:offset},c.signal);
        if(!Array.isArray(items))throw Error();
        if(!c.signal.aborted)show(items);
      }catch(e){if(!c.signal.aborted)warn(failure(e))}
    },query?180:0);
    return ()=>{clearTimeout(timer);c.abort()};
  },[csrf,note,target,kind,query,offset,revision]);
  function change(row:Row){
    if(row.linked&&!confirm(row.title+"\n"+(kind==="project"?
      t("Remove only from this project? The original note stays.","只从这个项目移除，原笔记仍在。确认解除关联？"):
      t("Remove only this link? The original note stays.","只解除这条想法的关联，原笔记仍在。确认解除关联？"))))return;
    void send({Action:row.linked?"unlink_record":"link_record",ID:note||row.id,Notebook:{Kind:kind,Target:target||row.id}});
  }
  const visible=rows?.filter(r=>editing||r.linked);
  return <>
    <div className="nb-row">
      {note&&<select disabled={busy} aria-label={t("Record type","关联类型")} value={kind} onChange={e=>{select(e.target.value);move(0);search("")}}>
        <option value="project">{t("Projects","项目")}</option><option value="idea">{t("Ideas","想法")}</option>
      </select>}
      {mode==="write"&&<button disabled={busy} aria-pressed={editing} onClick={()=>{edit(!editing);move(0);search("")}}>
        {editing?t("Show linked only","只看已关联"):t("Link existing record","关联已有记录")}</button>}
      {editing&&<input type="search" aria-label={t("Search records","搜索已有记录")} placeholder={t("Search records","搜索已有记录")}
        value={query} onChange={e=>{search(e.target.value);move(0)}}/>}
    </div>
    {note&&kind==="project"&&mode==="write"&&<NoteProject csrf={csrf} note={note} refresh={refresh}/>}
    {feedback}
    {error?<p role="alert">{error}<button onClick={refresh}>{t("Retry","重试")}</button></p>:
      !visible?<small role="status">{t("Loading…","正在读取…")}</small>:
      !visible.length?<small>{editing||offset?t("No matches","没有匹配项"):t("Nothing linked yet","还没有关联记录")}</small>:
      visible.map(row=>{
        const text=<>{row.title||t("Untitled","未命名")}<small>{[row.label,row.revision?"v"+row.revision:"",row.id.slice(0,8),row.linked?t("Linked","已关联"):""].filter(Boolean).join(" · ")}</small></>;
        return <div key={row.id} className="nb-row">
          {note?<a className="nb-title" target="_blank" rel="noopener" href={kind==="project"?overviewLink(row.id):"#ideas?id="+row.id}>{text} ↗</a>:
            <button className="nb-title" disabled={!memory} onClick={e=>memory?.(e.currentTarget,false,row.id)}>{text}</button>}
          {mode==="write"&&<button disabled={busy} onClick={()=>change(row)}>{row.linked?t("Unlink","解除关联"):t("Link","关联")}</button>}
        </div>;
      })}
    <div className="nb-row">
      {offset>0&&<button onClick={()=>move(offset-25)}>{t("Previous","上一页")}</button>}
      {rows?.length===25&&(editing||visible?.length===25)&&<button onClick={()=>move(offset+25)}>{t("Next","下一页")}</button>}
    </div>
  </>;
}

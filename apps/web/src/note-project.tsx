import {useContext,useRef,useState} from "react";
import {getJSON} from "./get-json";
import {postJSON} from "./post-json";
import {suggestProject} from "./project-setup";
import {overviewLink} from "./board-route";
import {NotebookSession,useNotebookWrite} from "./notebook";
import {t} from "./pwa-language";

type Draft={id:string;name:string;key:string;description:string;stage:"edit"|"check"|"created"|"linked"};
type Project={id:string;name:string;project_key:string;archived?:boolean};
function fresh():Draft{return {id:crypto.randomUUID(),name:"",key:"",description:"",stage:"edit"}}

export function NoteProject({csrf,note,refresh}:{csrf:string;note:string;refresh:()=>void}){
  const key="wumode-draft::"+useContext(NotebookSession)+":note-project:"+note;
  const [draft,set]=useState<Draft>(()=>{
    try{return JSON.parse(sessionStorage.getItem(key)||"null")||fresh()}catch{return fresh()}
  });
  const [message,say]=useState(""),[busy,wait]=useState(false),[limited,limit]=useState(false);
  const lock=useRef(false);
  function update(d:Draft){
    set(d);
    try{
      if(d.stage==="linked"||(!d.name&&!d.key&&!d.description))sessionStorage.removeItem(key);
      else sessionStorage.setItem(key,JSON.stringify(d));
    }catch{limit(true)}
  }
  const link=useNotebookWrite(csrf,()=>{update({...draft,stage:"linked"});refresh()});
  async function create(){
    if(lock.current)return;
    lock.current=true;wait(true);say("");
    try{
      if(draft.stage==="check"){
        const rows=await getJSON<Project[]>("/app/board/workspace");
        const match=rows.find(p=>p.id===draft.id);
        if(match){
          if(match.archived){say(t("This project is archived.","项目已归档，请先核对项目状态。"));return}
          update({...draft,name:match.name,key:match.project_key,stage:"created"});return;
        }
      }
      update({...draft,stage:"check"});
      const res=await postJSON("/app/board/workspace",csrf,{Action:"project",Project:draft.id,Name:draft.name.trim(),Key:draft.key,
        Description:draft.description,Kind:"general",Version:0});
      if(res.status===204){update({...draft,stage:"created"});return}
      if([400,409].includes(res.status)){
        update({...draft,stage:"edit"});
        say(t("Check the project name and key.","请核对名称和编号，已有项目可直接关联。"));return;
      }
      if([401,403].includes(res.status)){say(t("Access denied. Check notebook permissions.","无权访问，请核对笔记权限。"));return}
      throw Error();
    }catch{say(t("Creation unconfirmed. Verify the same project ID.","创建结果待核对。将先按原项目 ID 查询。"))}
    finally{wait(false);lock.current=false}
  }
  const created=draft.stage==="created"||draft.stage==="linked";
  return <details className="nb-create" open={created||draft.stage==="check"||undefined}>
    <summary>{t("New project from here","在此新建项目")}</summary>
    {created?<div className="nb-row">
      <span role="status">{t("Created","项目已创建")} · <a target="_blank" rel="noopener" href={overviewLink(draft.id)}>{draft.name} · {draft.key}</a>
        <small>{draft.stage==="linked"?t("Note linked","笔记已关联"):link.busy?t("Link pending","关联待核对"):t("Note not linked yet","尚未关联笔记")}</small></span>
      {draft.stage==="created"&&<button disabled={link.busy} onClick={()=>link.send({Action:"link_record",ID:note,Notebook:{Kind:"project",Target:draft.id}})}>{t("Link this note","关联这条笔记")}</button>}
      <button disabled={link.busy} onClick={()=>{say("");update(fresh())}}>{draft.stage==="linked"?t("Done","完成"):t("Skip linking","暂不关联")}</button>
      {link.feedback}
    </div>:<>
      <small>{t("The note stays private. Link it separately after creation.","项目创建后再选择是否关联。笔记不会填入项目描述或指令。")}</small>
      <fieldset disabled={busy||draft.stage==="check"}>
        <label>{t("Describe this project in one sentence","用一句话介绍这个项目")}
          <textarea rows={2} value={draft.description} onChange={e=>{
            const description=e.target.value,old=suggestProject(draft.description,[]),next=suggestProject(description,[]);
            update({...draft,description,name:!draft.name||draft.name===old.name?next.name:draft.name,
              key:!draft.key||draft.key===old.key?next.key:draft.key});
          }}/></label>
        <label>{t("Project name","项目名称")}<input value={draft.name} onChange={e=>update({...draft,name:e.target.value})}/></label>
        <label>{t("Project key","项目编号")}<input value={draft.key} onChange={e=>update({...draft,key:e.target.value.toUpperCase()})}/></label>
      </fieldset>
      <button disabled={busy||!draft.name.trim()||!/^[A-Z][A-Z0-9]{1,15}$/.test(draft.key)} onClick={create}>
        {draft.stage==="check"?t("Verify and retry creation","核对并重试创建"):t("Create project","创建项目")}</button>
      {draft.stage==="edit"&&<button disabled={busy} onClick={()=>{if(confirm(t("Discard project draft?","放弃项目草稿？")))update(fresh())}}>{t("Cancel","取消")}</button>}
    </>}
    {message&&<p role="alert">{message}</p>}
    {limited&&<small>{t("Storage unavailable. Keep this page open.","无法存草稿，请保留当前页面。")}</small>}
  </details>
}

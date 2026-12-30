import {useState} from "react";
import {useNotebook,useNotebookWrite} from "./notebook";
import {t} from "./pwa-language";

export type Group={ID:string;Name:string;Revision:number;View?:string};
type Props={csrf:string;groups:Group[];reload:()=>void};
function label(g:Group,all:Group[]){
  return all.filter(x=>x.Name===g.Name).length>1 ? g.Name+" · "+g.ID.slice(0,8) : g.Name;
}
export function NoteGroups({groups,csrf,reload,group,pick,view,change}:Props&{view:string;change:(view:string)=>void;group:string;pick:(id:string)=>void}){
  const [name,set]=useState("");
  const {busy,send,feedback}=useNotebookWrite(csrf,()=>{set("");reload()});
  const write=useNotebook()==="write";
  const index=groups.findIndex(x=>x.ID===group),g=groups[index];
  const edit=(Action:string,Direction?:number)=>send({Action,Notebook:{Group:group,Name:name,Revision:g.Revision,Direction}});
  return <section>
    <div className="pm-row">
      <select aria-label={t("Group","分组")} value={group} onChange={e=>pick(e.target.value)}>
        <option value="">{t("All records","全部记录")}</option>
        {groups.map(x=><option key={x.ID} value={x.ID}>{label(x,groups)}</option>)}
      </select>
      <select aria-label={t("Reading view","阅读视图")} disabled={busy||!!g&&!write} value={view} onChange={e=>g?send({Action:"set_view",Notebook:{Group:group,Revision:g.Revision,View:e.target.value}}):change(e.target.value)}>
        <option value="list">{t("List","列表")}</option>
        <option value="cards">{t("Cards","卡片")}</option>
        <option value="date">{t("By date","按日期")}</option>
      </select>
      {group&&<button onClick={()=>pick("")}>{t("Show all","查看全部")}</button>}
    </div>
    {write&&<details><summary>{t("Manage groups","管理分组")}</summary>
      <fieldset disabled={busy} className="pm-row">
        <input aria-label={t("Group name","分组名称")} placeholder={t("Group name","分组名称")} maxLength={100} value={name} onChange={e=>set(e.target.value)}/>
        <button disabled={!name.trim()} onClick={()=>send({Action:"make_group",Notebook:{Group:crypto.randomUUID(),Name:name}})}>{t("Create group","新建分组")}</button>
        {g&&<>
          <button disabled={!name.trim()} onClick={()=>edit("rename_group")}>{t("Rename selected group","重命名当前组")}</button>
          <button disabled={index===0} onClick={()=>edit("move_group",-1)}>{t("Move up","上移")}</button>
          <button disabled={index===groups.length-1} onClick={()=>edit("move_group",1)}>{t("Move down","下移")}</button>
          <button onClick={()=>{if(confirm(label(g,groups)+t(" — Remove this group? All records and links will remain."," · 移除此分组？保留全部记录和关联。")))void edit("remove_group")}}>{t("Remove group","移除分组")}</button>
        </>}
      </fieldset>
    </details>}
    {feedback}
  </section>;
}
export function Membership({groups,csrf,reload,id,ids}:Props&{id:string;ids:string[]}){
  const {busy,send,feedback}=useNotebookWrite(csrf,reload);
  const write=useNotebook()==="write";
  if(!groups.length)return null;
  return <details>
    <summary>{t("Groups","所属分组")} · {ids.length}</summary>
    {groups.map(g=><label key={g.ID}>
      <input type="checkbox" disabled={busy||!write} checked={ids.includes(g.ID)}
        onChange={e=>send({Action:e.target.checked?"join_group":"leave_group",ID:id,Notebook:{Group:g.ID,Revision:g.Revision}})}/>
      {label(g,groups)}
    </label>)}
    {feedback}
  </details>;
}

export function EventDay({csrf,reload,id,day}:Omit<Props,"groups">&{id:string;day:string}){
  const [value,set]=useState(day);
  const {busy,send,feedback}=useNotebookWrite(csrf,reload);
  const label=t("Event day","发生日");
  if(useNotebook()!=="write")return day?<small>{label} · {day}</small>:null;
  return <details>
    <summary>{label} · {day||t("Optional","选填")}</summary>
    <small>{t("For sorting only. No calendar event or reminder.","仅用于整理，不创建日历事件或提醒。")}</small>
    <div className="pm-row">
      <input type="date" aria-label={label} value={value} onChange={e=>set(e.target.value)}/>
      <button disabled={busy||value===day} onClick={()=>send({Action:"set_day",ID:id,Notebook:{Day:value,Previous:day}})}>{value?t("Save day","保存日期"):t("Remove day","清除日期")}</button>
    </div>
    {feedback}
  </details>;
}

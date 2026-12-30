import { useRef, useState } from "react";
import { t } from "./pwa-language";

type Row = { ReviewID?:string; SourceRevision?:number; ID: string; Revision: number; Title: string; Body: string; Context?: string;
  Evidence?: string; Scope?: string; Space?: string; Commit?: string; Category?: string;
  Disabled?: boolean; Origin?: string };
type Event = {Time: string; ID: string; Revision?: number; Kind?: string; Outcome?: string;
  Evidence?: string; Note?: string; Status?: string; RequestID?: string; Event?: string; Commit?: string};
type Proposal = { Proposal: string; Entry: Row };
type Settings = { Mode: string; Preferences: boolean; Revision: number };
type Preview = { Preview: string; Changes: {Action: string; Entry: Row; Current?: Row}[] };
type Input = Record<string, unknown>;
type Props = { project?: string; csrf: string; reload: () => void; invalidate?: () => void };
function show(row: Row) {
  return <><strong>{row.Title}</strong> <small>{row.Category || row.Scope} · v{row.Revision}</small>
    <pre>{row.Body}</pre><small>{[row.Context, row.Origin, row.Evidence, row.Commit].filter(Boolean).join(" · ")}</small></>;
}
export function exportFile(name: string, value: unknown) {
  const url = URL.createObjectURL(new Blob([JSON.stringify(value, null, 2)], {type:"application/json"}));
  const link = document.createElement("a");
  link.href = url; link.download = name; link.click();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}
export function MemoryTools({project, csrf, reload, invalidate}: Props) {
  const [tab, select] = useState("");
  const [busy, wait] = useState(false);
  const [error, fail] = useState("");
  const [message, notify] = useState("");
  const [options, settings] = useState<Settings>();
  const [events, log] = useState<Event[]>([]);
  const [edits, revise] = useState<Record<string, Row>>({});
  const [proposals, pending] = useState<Proposal[]>([]);
  const [changes, preview] = useState<Preview>();
  const [selection, choose] = useState<number[]>([]);
  const [source, input] = useState<Input>({});
  const [entries, list] = useState<Row[]>([]);
  const [draft, edit] = useState<Row>();
  const [concurrent, compare] = useState<Row>();
  const [reason, explain] = useState("");
  const [trace, audit] = useState<Event[]>([]);
  function startEdit(row?:Row) {
    compare(undefined); explain(""); edit(row);
  }
  const [current, version] = useState<Row>();
  const [query, search] = useState("");
  const [offset, page] = useState(0);
  const [more, next] = useState(false);
  const key = useRef({json:"", id:""});
  async function send<T>(cmd: Input, write=false): Promise<T> {
    const json = JSON.stringify(cmd);
    if (write && key.current.json!==json) key.current={json,id:crypto.randomUUID()};
    const res = await fetch("/owner/personal-memory", {method:"POST", cache:"no-store",
      headers:{"X-CSRF-Token":csrf,"Content-Type":"application/json"},
      body: JSON.stringify({...cmd, Project:project, RequestID:write ? key.current.id : undefined})});
    if(!res.ok) throw Error(res.headers.get("WuMode-Memory-State") || String(res.status));
    const data = await res.json();
    if(write) {
      key.current={json:"",id:""};
      notify((data.Status || t("Saved","已保存"))+" · "+(data.Commit || ""));
      // Settings return their own revision. A list read here can race the next import preview.
      if (project ? data.Commit : cmd.Action !== "settings") reload();
    }
    return data;
  }
  async function run(fn:()=>Promise<void>) {
    wait(true); fail(""); notify("");
    try { await fn(); }
    catch(e) {
      const code=e instanceof Error?e.message:"";
      if(["401","403","index_lag","503"].includes(code) || !navigator.onLine) {
        select(""); list([]); pending([]); log([]); revise({}); startEdit(); audit([]); version(undefined); preview(undefined);
        if(["401","403","index_lag"].includes(code)) invalidate?.();
      }
      fail(!navigator.onLine ? t("Offline. Reconnect before retrying.","已离线，请恢复连接后重试。")
        : code==="409" ? t("Changed since preview. Reload before applying.","版本已变化，请重新读取后再操作。")
        : code==="index_lag" ? t("Indexing. Try again after sync.","索引更新中，请在同步后重试。")
        : ["401","403"].includes(code) ? t("Access denied. Check this browser session.","访问被拒绝，请核对本次浏览器登录。")
        : t("Memory unavailable or result unknown. Check activity before retrying.","记忆服务不可用或结果未知。请先核对活动记录再重试。"));
    }
    finally {wait(false);}
  }
  async function open(action:string, pos=0, row?:Row) {
    const cmd={Action:action, Offset:pos};
    let hasMore=false;
    if(action==="capabilities") settings((await send<{Settings:Settings}>(cmd)).Settings);
    if(action==="activity"||action==="events"||action==="reviews"){
      const data=await send<Event[]>(cmd); log(data);hasMore=data.length===25;
    }
    if(action==="pending"){
      const data=await send<Proposal[]>(cmd);pending(data);hasMore=data.length===25;
    }
    if(action==="lessons"||action==="history"){
      const data=await send<{Items:Row[];More:boolean;Trace?:Event[]}>({...cmd,Query:row?"":query,ID:row?.ID,Shared:true});
      audit(data.Trace || []);list(data.Items);hasMore=data.More;version(row ? {...row,Revision:data.Items[0]?.Scope==="retired"?0:row.Revision} : undefined);
    }
    if(action==="organize"){preview(await send<Preview>(cmd));input({});}
    choose([]);select(action);startEdit();page(pos);next(hasMore);
  }
  async function retire(row:Row, action:"delete"|"archive") {
    const prompt=action==="archive"
      ? t("Move this lesson to the Git archive? It will leave search results.","移入 Git 归档？这条经验将不再出现在搜索结果中。")
      : t("Delete this lesson from current knowledge? Git history will remain.","从当前知识中删除这条经验？Git 历史仍会保留。");
    if(!confirm(row.Title+" · v"+row.Revision+"\n"+prompt)) return;
    const result=await send<{Status:string}>({Action:action,ID:row.ID,Revision:row.Revision,
      Scope:row.Scope,Space:row.Space,Shared:true,Confirm:true},true);
    list([]);
    if(result.Status==="searchable") await open("history",0,row);
  }
  async function saveLesson(row:Row) {
    if(row.Scope!=="project"&&!confirm(t("Share only generalized steps with no private context?","确认已去除项目私有信息并共享这些步骤？")))return;
    try {
      await send({...row,Action:"save",Category:"lesson",Shared:true,Confirm:true,Note:reason},true);
    } catch (e) {
      if (!(e instanceof Error) || e.message!=="409" || !row.Revision) throw e;
      const {Items}=await send<{Items:Row[]}>({Action:"lessons",ID:row.ID,Shared:true});
      const latest=Items.find(item=>item.ID===row.ID && item.Revision>row.Revision);
      if(!latest) throw e;
      compare(latest);
      return;
    }
    await open("lessons");
  }
  async function read(file: File) {
    if(file.size>1048576) throw Error();
    const Data = await new Promise<string>((resolve,reject)=>{
      const reader=new FileReader();
      reader.onload=()=>resolve(String(reader.result).split(",")[1]);
      reader.onerror=reject;reader.readAsDataURL(file);
    });
    const data={Filename:file.name,Data};
    const result=await send<Preview>({...data,Action:"preview"});
    input(data);preview(result);choose([]);select("preview");next(false);page(0);
  }
  const buttons = [["capabilities",t("Settings","设置")],["pending",t("Candidates","待确认")],
    ["activity",t("Activity","活动")],...(project?[["lessons",t("Lessons","经验")],["events",t("Evidence","引用与效果")],["reviews",t("Review coverage","漏检与复盘")]]:[["organize",t("Review duplicates","手动整理")]])];
  return <section className="personal-memory pm-tools">
    {!project&&<small>{t("Personal import and JSON export cover records only. Groups, views, dates, links and excerpt sources require a workspace backup.","个人导入与 JSON 导出仅包含记录。分组、视图、发生日、关联和摘录出处需要工作区备份。")}</small>}
    <fieldset disabled={busy}>
      <div className="pm-row">
        {buttons.map(([action,label])=><button key={action} aria-pressed={tab===action}
          onClick={()=>void run(()=>open(tab===action?"":action))}>{label}</button>)}
        {<label className="pm-picker">{t("Import","导入")}
          <input type="file" accept={project?".json":".json,.md,.txt,.zip,.jsonl"} onChange={e=>{
            const file=e.target.files?.[0];e.target.value="";if(file)void run(()=>read(file));
          }}/></label>}
      </div>
      {error&&<p role="alert">{error}</p>}
      {message&&<small role="status">{message}</small>}
      {tab==="capabilities"&&options&&<>
        <p>{t("These preferences control automatic capture and suggestions. They do not change device access or explicit maintenance.","这些偏好控制自动记录和建议，不改变设备授权或主动维护权限。")}</p>
        <label>{t("Automatic capture","自动记录")}
          <select value={options.Mode} onChange={e=>settings({...options,Mode:e.target.value})}>
            <option value="off">{t("Off","关闭")}</option><option value="candidate">{t("Suggest only","仅候选")}</option>
            <option value="auto">{project?t("Save new lessons","自动保存新经验"):t("Save explicit preferences","自动保存明确要求记住的偏好")}</option>
          </select></label>
        {!project&&<label><input type="checkbox" checked={options.Preferences}
          onChange={e=>settings({...options,Preferences:e.target.checked})}/>{t("Use applicable preferences and habits in authorized sessions","已授权会话可使用适用的偏好和习惯")}</label>}
        <button onClick={()=>void run(async()=>settings(await send<Settings>({...options,Action:"settings"},true)))}>{t("Save settings","保存设置")}</button>
      </>}
      {tab==="pending"&&(proposals.length===0?<small>{t("No candidates","暂无候选")}</small>:proposals.map(({Entry,Proposal})=>
        <article key={Proposal}>{show(Entry)}
          {edits[Proposal]&&<>
            <label>{t("Revised title","修订标题")}<input value={edits[Proposal].Title} onChange={e=>revise({...edits,[Proposal]:{...edits[Proposal],Title:e.target.value}})}/></label>
            <label>{t("Revised content","修订内容")}<textarea rows={5} value={edits[Proposal].Body} onChange={e=>revise({...edits,[Proposal]:{...edits[Proposal],Body:e.target.value}})}/></label>
          </>}
          <button onClick={()=>revise({...edits,[Proposal]:Entry})}>{t("Edit before accepting","修改后采纳")}</button>
          <div className="pm-row">{[["accept",t("Accept","采纳")],["reject",t("Reject","拒绝")],["hold",t("Later","暂缓")]].map(([Decision,name])=>
            <button key={Decision} onClick={()=>void run(async()=>{
              const edited=Decision==="accept"?edits[Proposal]:undefined;
              if(edited&&(!edited.Title.trim()||!edited.Body.trim()))throw Error();
              const shared=Decision==="accept" && (Entry.Scope==="space" || Entry.Scope==="global");
              if(shared&&!confirm(t("Publish these general steps without private project context?","确认已去除项目私有信息并发布共享内容？")+" "+(Entry.Space||Entry.Scope)+" · "+Entry.Title+" v"+Entry.Revision))return;
              await send({Action:"decide",Confirm:shared,ID:Entry.ID,Revision:Entry.Revision,Decision,Proposal,Title:edited?.Title,Body:edited?.Body},true);
              revise({});
              await open("pending");
            })}>{name}</button>)}</div></article>))}
      {(tab==="activity"||tab==="events"||tab==="reviews")&&(events.length===0?<small>{t("No activity","暂无记录")}</small>:events.map((event,i)=>
        <div key={i}><strong>{event.Kind||event.Status} {event.Outcome}</strong> · {new Date(event.Time).toLocaleString()}
        <br/><small>{[event.ID,event.Revision&&"v"+event.Revision,event.Event,event.Evidence,event.Note,event.Commit,event.RequestID].filter(Boolean).join(" · ")}</small>
        {event.RequestID&&<button onClick={()=>void run(async()=>{
          const receipt=await send<{Status?:string;Revision?:number;Commit?:string}>({Action:"receipt",Receipt:event.RequestID});
          notify([receipt.Status||t("Saved","已保存"),receipt.Revision&&"v"+receipt.Revision,receipt.Commit].filter(Boolean).join(" · "));
        })}>{t("Check receipt","核对回执")}</button>}</div>))}
      {(tab==="preview"||tab==="organize")&&changes&&<>
        <strong>{tab==="preview"?t("Import preview","导入预览"):t("Disable exact duplicates","停用完全重复的副本")} · {changes.Changes.length}</strong>
        {changes.Changes.map(({Entry,Current,Action},i)=><article key={i}>
          <label><input type="checkbox" disabled={Action==="same"} checked={selection.includes(i)}
            onChange={e=>choose(e.target.checked?[...selection,i]:selection.filter(x=>x!==i))}/>
            {Action==="candidate"?t("Import as candidate","作为候选导入"):Action==="conflict"?t("Replace current version","替换当前版本"):Action==="same"?t("Unchanged","无变化"):Action==="add"?t("Add","新增"):t("Disable copy","停用副本")}</label>
          <div>{show(Entry)}</div>{Current&&<details><summary>{t("Compare current","对比现有版本")}</summary>{show(Current)}</details>}
        </article>)}
        <div className="pm-row"><button disabled={!selection.length} onClick={()=>void run(async()=>{
          if(selection.some(i=>changes.Changes[i].Action==="conflict")&&!confirm(t("Replace selected versions?","用导入内容替换所选版本？")))return;
          await send({...source,Action:tab==="preview"?"import":"apply",Preview:changes.Preview,Selected:selection,Confirm:true},true);
          preview(undefined);input({});select("");
        })}>{t("Apply selected","应用所选")} · {selection.length}</button>
        <button onClick={()=>{preview(undefined);input({});select("");}}>{t("Cancel","取消")}</button></div>
      </>}
      {(tab==="lessons"||tab==="history")&&<>
        <div className="pm-row">{current?<button onClick={()=>void run(()=>open("lessons"))}>{t("Back to lessons","返回经验")}</button>:<>
          <input type="search" value={query} placeholder={t("Search lessons or paste ID","搜索经验或粘贴 ID")} onChange={e=>search(e.target.value)}/>
          <button onClick={()=>void run(()=>open("lessons"))}>{t("Search","搜索")}</button>
          <button disabled={!/^[a-f0-9-]{36}$/i.test(query.trim())} onClick={()=>void run(()=>open("history",0,{ID:query.trim(),Revision:0,Title:"",Body:""}))}>{t("History by ID","按 ID 查历史")}</button>
          <button onClick={()=>startEdit({ID:crypto.randomUUID(),Revision:0,Title:"",Body:"",Evidence:"",Scope:"project"})}>{t("New lesson","新增经验")}</button></>}</div>
        {draft&&<>
          {(["Title","Context","Body","Evidence"] as const).map((field,i)=><label key={field}>{[t("Title","标题"),t("Applies to","适用条件"),t("Steps and limits","步骤和限制"),t("Evidence","依据")][i]}
            <textarea rows={field==="Body"?6:1} value={draft[field]||""} onChange={e=>edit({...draft,[field]:e.target.value})}/></label>)}
          {!draft.Revision&&<label>{t("Audience","范围")}<select value={draft.Scope} onChange={e=>edit({...draft,Scope:e.target.value})}>
            <option value="project">{t("This project","本项目")}</option><option value="global">{t("Global","全局")}</option><option value="space">Space</option></select></label>}
          {draft.Scope==="space"&&<label>Space ID<input disabled={draft.Revision>0} value={draft.Space||""} onChange={e=>edit({...draft,Space:e.target.value})}/></label>}
          {draft.Scope==="project"&&<label>{t("Reason for change","修改理由")}
            <input maxLength={1024} value={reason} onChange={e=>explain(e.target.value)}/></label>}
          {concurrent&&<article role="alert">
            <strong>{t("Another session saved a newer version. Your draft is above.","另一会话已保存新版。上方保留了你的草稿。")}</strong>
            <p>{t("Latest saved version","当前已保存版本")}</p>{show(concurrent)}
            <button onClick={()=>{edit({...draft,Revision:concurrent.Revision});compare(undefined);}}>
              {t("I reviewed the changes. Keep editing my draft","已对照新版，继续编辑草稿")}</button>
            <button onClick={()=>startEdit(concurrent)}>{t("Discard draft and edit latest","放弃草稿，编辑新版")}</button>
          </article>}
          <button disabled={!!concurrent||!draft.Title||!draft.Body||!draft.Evidence} onClick={()=>void run(()=>saveLesson(draft))}>{t("Save lesson","保存经验")}</button>
          <button onClick={()=>startEdit()}>{t("Cancel","取消")}</button>
        </>}
        {!draft&&entries.map(row=><article key={row.ID+row.Revision}>{row.Scope==="retired"?<strong>{row.Title==="delete"?t("Deleted","已删除"):t("Archived","已归档")} · v{row.Revision} · {row.Commit}</strong>:show(row)}
          <small>ID · {row.ID}</small>
          {project && row.ReviewID && row.SourceRevision && <a target="_blank" rel="noopener"
            href={"#board?"+new URLSearchParams({project,reviews:"1",review:row.ReviewID,revision:String(row.SourceRevision)})}>
            {t("Open original review","打开复盘原件")} · v{row.SourceRevision}
          </a>}
          {current&&trace.filter(event=>event.Commit===row.Commit).map(event=>
            <p key={event.RequestID}><small>{event.Note && event.Note+" · "}{t("Request","请求")} {event.RequestID}</small></p>)}
          <div className="pm-row">
            {!current&&<button onClick={()=>void run(()=>open("history",0,row))}>{t("History","历史")}</button>}
            {!current&&!row.ReviewID&&<>
              <button onClick={()=>void run(()=>retire(row,"archive"))}>{t("Archive","归档")}</button>
              <button onClick={()=>void run(()=>retire(row,"delete"))}>{t("Delete","删除")}</button>
            </>}
            {!row.ReviewID&&(!current||current.Revision>0)&&<button onClick={()=>startEdit({...row,Revision:current?.Revision||row.Revision})}>{current?t("Review restore","预览恢复"):t("Edit","编辑")}</button>}
            {!row.ReviewID&&row.Scope!=="retired"&&<button onClick={()=>exportFile("lesson-"+row.ID+".json",{format:"wumode-lessons-v1",entries:[row]})}>{t("Export","导出")}</button>}
          </div></article>)}
      </>}
      {(more||offset>0)&&<div className="pm-row">
        {offset>0&&<button onClick={()=>void run(()=>open(tab,offset-25,current))}>{t("Previous","上一页")}</button>}
        {more&&<button onClick={()=>void run(()=>open(tab,offset+25,current))}>{t("Next","下一页")}</button>}
      </div>}
    </fieldset>
  </section>;
}

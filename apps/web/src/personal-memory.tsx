import {Provenance,type Source,type Clip} from "./note-excerpt";
import {Fragment} from 'react';
import {EventDay,NoteGroups,Membership,type Group} from "./note-groups";
import {useNotebook} from "./notebook";
import { NoteLinks } from "./note-links";
import { noteLimit, noteTitle } from "./note-input";
import { enabled } from "./ia-features";
import { postJSON } from "./post-json";
import { useEffect, useRef, useState } from "react";
import { useDialogBack } from "./use-dialog-back";
import { Modal } from "./modal";
import { t } from "./pwa-language";
import "./personal-memory.css";
import { MemoryTools, exportFile } from "./memory-tools";

type Entry = {
  Source?:Source;Groups?:string[];Day?:string;ReadingDay?:string;
  ID: string;
  Revision: number;
  Title: string;
  Body: string;
  Category: "preference" | "habit" | "goal" | "note";
  Disabled: boolean;
  Context?: string;
  Origin?: string;
  SavedAt?: string;
};
function original({Source,Groups,Day,ReadingDay,...item}:Entry){return item}
type Page = { Groups?:Group[]; Items: Entry[]; More: boolean };
type Props = { clip?:Clip;zone?:string;initialID?:string; newNote?: boolean; csrf: string; close: () => void; logout: () => void };

export function PersonalMemory({ clip,zone,csrf, close, logout, newNote, initialID }: Props) {
  const label = t("My memories", "我的记忆");
  const types = {
    preference: t("Preference", "偏好"), habit: t("Habit", "习惯"),
    goal: t("Goal", "目标"), note: t("Note", "笔记"),
  };
  const dialog = useRef<HTMLDialogElement>(null);
  const [requested,requestNote]=useState(initialID);
  const [group,pick]=useState("");
  const organized=!!useNotebook()&&enabled("groups");
  const [layout,change]=useState("list");
  const tz=zone||Intl.DateTimeFormat().resolvedOptions().timeZone||"UTC";
  const position=useRef<{offset:number;scroll:number;id:string}|undefined>(undefined);
  const [query, search] = useState("");
  const [disabled, filter] = useState(false);
  const [offset, move] = useState(0);
  const [historyID, history] = useState("");
  const [page, display] = useState<Page>();
  const [catalog,groups]=useState<Group[]>();
  const view=historyID||!organized?"list":group?catalog?.find(g=>g.ID===group)?.View||"list":layout;
  const [refresh, reload] = useState(0);
  function blank(): Entry {
    return {ID: crypto.randomUUID(), Revision: 0, Category: "note", Title: "", Body: "", Disabled: false};
  }
  const [base, select] = useState<Entry | undefined>(() => newNote ? blank() : undefined);
  const [draft, edit] = useState<Entry | undefined>(()=>clip&&base?{...base,Body:clip.text}:base);
  const firstID=useRef(base?.ID);
  const source=clip&&draft?.ID===base?.ID&&draft?.Revision===0&&draft?.ID===firstID.current?clip.source:undefined;
  const quick = !!source||newNote && draft?.Revision===0 && enabled("quickNote");
  const content = useRef<HTMLTextAreaElement>(null);
  const title = draft && quick ? noteTitle(draft.Body,draft.Title) : draft?.Title || "";
  const limit = draft && noteLimit(title,draft.Body,draft.Origin);
  const [busy, wait] = useState(false);
  const [chosen, choose] = useState<Entry[]>([]);
  const [error, warn] = useState("");
  const [pending, verify] = useState<Entry>();
  const [latest, compare] = useState<Entry>();
  const request = useRef({ payload: "", key: "" });
  const dirty = draft && (draft.Title !== base?.Title || draft.Body !== base.Body ||
    draft.Origin !== base.Origin || draft.Context !== base.Context || draft.Category !== base.Category || draft.Disabled !== base.Disabled);

  useEffect(() => { dialog.current?.showModal(); content.current?.focus(); }, []);
  function post(input: object, signal?: AbortSignal) {
    return postJSON("/owner/personal-memory", csrf, input, signal);
  }
  useEffect(() => {
    if (draft) return;
    const controller = new AbortController();
    const { signal } = controller;
    display(undefined);
    warn("");
    const timer = setTimeout(async () => {
      try {
        if (requested) {
          const response=await post({Action:"open_note",ID:requested},signal);
          if (response.status===401) return logout();
          if (!response.ok) throw Error();
          const item:Entry=await response.json();
          if (signal.aborted) return;
          if(item.ID!==requested || item.Disabled || item.Category!=="note") throw Error();
          requestNote(undefined);
          begin(item);
          return;
        }
        const r = await post(historyID ? { Action: "history", ID: historyID, Offset: offset }
          : { Action: organized?"notebook_list":"list",Notebook:organized?{Group:group||undefined,Zone:tz,View:layout}:undefined, Query: query, Disabled: disabled, Offset: offset }, signal);
        if (r.status === 401) return logout();
        if (!r.ok) throw Error();
        const result: Page = await r.json();
        if (!signal.aborted) {
          if(!historyID)groups(result.Groups);
          if(group&&!historyID&&!result.Groups?.some(g=>g.ID===group))pick("");
          else display(result);
        }
      } catch {
        if (!signal.aborted) warn(requested ? t("Note unavailable. Check access or retry.","笔记暂不可用，请核对权限或重试。") : t("Could not read My memories. Retry here. Project memory is checked separately.", "个人记忆读取失败，请在这里重试。项目记忆单独核对。"));
      }
    }, !historyID && query && !offset ? 150 : 0);
    return () => { clearTimeout(timer); controller.abort(); };
  }, [csrf, query, disabled, historyID, offset, refresh, draft, requested,organized,group,layout,tz]);

  useEffect(()=>{
    if(!page||historyID||draft||!position.current)return;
    const container=dialog.current?.querySelector(".modal-content");
    const {scroll,id}=position.current;
    position.current=undefined;
    if(container){
      container.querySelectorAll<HTMLButtonElement>("[data-edit]").forEach(b=>{if(b.dataset.edit===id)b.focus({preventScroll:true})});
      container.scrollTop=scroll;
    }
  },[page,historyID,draft]);
  function remember(id:string){
    position.current={offset,scroll:dialog.current?.querySelector(".modal-content")?.scrollTop||0,id};
    display(undefined);
  }
  function begin(entry: Entry) {
    warn(""); compare(undefined); select(entry); edit(entry);
  }
  function discard() {
    return !busy && (pending ? confirm(t("Save not confirmed. Discard the draft and receipt information?", "保存结果未知，放弃草稿及核对信息？")) : !dirty || confirm(t("Discard unsaved changes?", "放弃未保存的修改？")));
  }
  function back() {
    if (!discard()) return;
    verify(undefined); edit(undefined); compare(undefined); history(""); move(position.current?.offset||0); warn("");
  }
  async function save(entry: Entry) {
    const { ID, Revision, Category, Title, Body, Disabled } = entry;
    const input = { Action: source?"excerpt":"save", Notebook:source, ID, Revision, Category, Title, Body, Disabled, Context:entry.Context, Origin:entry.Origin };
    const payload = JSON.stringify(input);
    if (request.current.payload !== payload)
      request.current = { payload, key: crypto.randomUUID() };
    wait(true); warn("");
    try {
      // An unknown write must keep its exact ID, payload and revision until reconciled.
      let r = pending ? await post({Action:"receipt", Receipt:request.current.key}) : undefined;
      if (!r || r.status===404) r = await post({ ...input, RequestID: request.current.key });
      if (r.status === 401) return logout();
      if(source&&[403,404].includes(r.status)){
        verify(undefined);
        warn(t("Source changed, unavailable or access denied. Your draft is here.","来源已变更、不可用或无权访问。草稿已保留。"));
        return;
      }
      if (r.status === 409) {
        const current = await post({ Action: "history", ID });
        if (current.status === 401) return logout();
        if (!current.ok) throw Error();
        const data: Page = await current.json();
        if (data.Items?.[0]?.ID !== ID) throw Error();
        verify(undefined);
        compare(data.Items[0]);
        warn(t("Another session changed this memory. Your draft is still here.", "其他会话已修改这条记忆。你的草稿已保留。"));
        return;
      }
      if (!r.ok) throw Error();
      const receipt: Entry = await r.json();
      if (receipt.ID !== ID || receipt.Revision !== Revision + 1) throw Error();
      verify(undefined); compare(undefined);
      choose([]); filter(Disabled); if(!Revision){search("");pick("")} move(position.current?.offset||0); edit(undefined); history(""); select(undefined);
    } catch {
      verify(entry);
      warn(t("Save unconfirmed. Your draft is here. Check the receipt before replaying the same request.",
        "保存结果未知，草稿已保留。先查回执，查不到时按原请求重试。"));
    } finally { wait(false); }
  }
  async function forget(entry: Entry) {
    if (!confirm(t("Permanently forget this memory and all versions?", "彻底忘记这条记忆及全部历史版本？"))) return;
    wait(true); warn("");
    const payload="forget-"+entry.ID+"-"+entry.Revision;
    if(request.current.payload!==payload) request.current={payload,key:crypto.randomUUID()};
    try {
      const r=await post({Action:"forget",ID:entry.ID,Revision:entry.Revision,Confirm:true,RequestID:request.current.key});
      if(r.status===401)return logout();
      if(!r.ok)throw Error();
      choose([]);select(undefined);display(undefined);reload(refresh+1);
    } catch { warn(t("Deletion unconfirmed. Verify the current version and erasure journal.","删除未确认，请核对当前版本和遗忘记录卷。")); }
    finally {wait(false);}
  }
  const dismiss = useDialogBack(close, discard);
  return <Modal dialog={dialog} heading={label} label={label} className="personal-memory"
    onDismiss={dismiss}>
    {error && <p role="alert">{error}</p>}
    {draft ? <>
      <div className="pm-row">
        <button disabled={busy} onClick={back}>{t("Back", "返回")}</button>
        {draft.Revision > 0 && <small>v{draft.Revision}</small>}
      </div>
      {(source||draft.Source)&&<Provenance source={(source||draft.Source)!}/>}
      {pending && <button className="pm-primary" disabled={busy} onClick={()=>void save(pending)}>
        {t("Verify and retry","核对并重试")}</button>}
      <fieldset disabled={busy || !!pending}>
        {quick ? <>
          <label>{t("Content","内容")}
            <textarea ref={content} rows={7} placeholder={t("Write a note…","写下想记住的事…")}
              value={draft.Body} onChange={e=>edit({...draft, Body:e.target.value})}/>
          </label>
          <label>{t("Title (optional)","标题（选填）")}
            <input aria-label={t("Title","标题")} placeholder={title || t("Use the first line","默认使用第一行内容")}
              value={draft.Title} onChange={e=>edit({...draft, Title:e.target.value})}/>
          </label>
          <label>{t("Source (optional)","来源（选填）")}
            <input value={draft.Origin || ""} onChange={e=>edit({...draft, Origin:e.target.value})}/>
          </label>
        </> : <>
        <label>{t("Category", "类别")}
          <select value={draft.Category} onChange={e => edit({...draft, Category: e.target.value as Entry["Category"]})}>
            {Object.entries(types).map(([id, name]) => <option key={id} value={id}>{name}</option>)}
          </select>
        </label>
        <label>{t("Title", "标题")}
          <input value={draft.Title} onChange={e => edit({...draft, Title: e.target.value})} />
        </label>
        <label>{t("Content", "内容")}
          <textarea aria-label={t("Content", "内容")} rows={7} value={draft.Body} onChange={e => edit({...draft, Body: e.target.value})} />
        </label>
        {draft.Origin && <small>{t("Source","来源")} · {draft.Origin}</small>}
        <label>{t("Applies to (leave blank for all tasks)", "适用情境（留空表示所有任务）")}
          <input value={draft.Context||""} maxLength={256} onChange={e=>edit({...draft,Context:e.target.value})}/>
        </label>
        </>}
        {limit && <p role="alert">{limit==="body" ? t("Content exceeds 16,384 characters.","正文超过 16,384 个字符。")
          : limit==="title" ? t("Title exceeds 200 characters.","标题超过 200 个字符。")
          : t("Source exceeds 1,024 bytes.","来源超过 1,024 字节。")}</p>}
        {base && draft.Revision>0 && dirty && <details><summary>{t("Compare saved version","对比已保存版本")} v{base.Revision}</summary>
          <strong>{base.Title}</strong><pre>{base.Body}</pre><small>{base.Context} · {types[base.Category]} · {base.Disabled?t("Disabled","已停用"):t("Active","使用中")}</small></details>}
        {!quick && <label><input type="checkbox" checked={draft.Disabled} onChange={e => edit({...draft, Disabled: e.target.checked})} />
          {t("Disable and keep history", "停用并保留历史")}</label>}
        {latest && <article>
          <strong>{t("Current version", "当前版本")} v{latest.Revision} · {latest.Title}</strong>
          <p>{types[latest.Category]} · {latest.Disabled ? t("Disabled","已停用") : t("Active","使用中")}</p>
          <pre>{latest.Body}</pre>
          <small>{[latest.Context,latest.Origin].filter(Boolean).join(" · ")}</small>
          <button onClick={() => { if (discard()) begin(latest); }}>{t("Load current version", "载入当前版本")}</button>
          <button onClick={() => { select(latest); edit({...draft, Title:title, Revision: latest.Revision,
              Disabled:latest.Disabled || draft.Disabled}); compare(undefined); warn(""); }}>
            {t("Keep draft and review against this version", "保留草稿，基于此版本继续编辑")}
          </button>
        </article>}
        <button className="pm-primary" disabled={!!latest || !dirty || !!limit || !title.trim() || !draft.Body.trim()}
          onClick={() => void save({...draft,Title:title})}>{busy ? t("Saving…","保存中…") : draft.Category === "note" ? t("Save note","保存笔记") : t("Save", "保存")}</button>
      </fieldset>
    </> : <>
      {!requested && !historyID&&<MemoryTools csrf={csrf} reload={()=>{choose([]);reload(n=>n+1);}}/>}
      {chosen.length>0&&<div className="pm-row"><button onClick={()=>exportFile("personal-memory.json",{format:"wumode-personal-v1",entries:chosen.map(original)})}>{t("Export selected","导出所选")} · {chosen.length}</button>
        <button onClick={()=>choose([])}>{t("Clear","清空选择")}</button></div>}
      {requested ? <button onClick={()=>requestNote(undefined)}>{t("Back to my memories","返回我的记忆")}</button> : historyID ? <div className="pm-row">
        <button onClick={back}>{t("Back", "返回")}</button>
        <strong>{t("Version history", "版本历史")}</strong>
      </div> : <div className="pm-row">
        <input type="search" aria-label={t("Search memories", "搜索记忆")} placeholder={t("Search title or content", "搜索标题或内容")}
          maxLength={200} value={query} onChange={e => { search(e.target.value); move(0); }} />
        <select aria-label={t("Status", "状态")} value={disabled ? "off":"on"} onChange={e => { filter(e.target.value==="off"); move(0); }}>
          <option value="on">{t("Active","使用中")}</option><option value="off">{t("Disabled","已停用")}</option>
        </select>
        <button className="pm-primary" onClick={() => begin(blank())}>
          {t("New memory", "新增记忆")}
        </button>
      </div>}
      {!historyID&&organized&&catalog&&<NoteGroups view={view} change={v=>{display(undefined);change(v);move(0)}} csrf={csrf} groups={catalog} group={group} pick={id=>{display(undefined);pick(id);move(0)}} reload={()=>{move(0);reload(n=>n+1)}}/>}
      {error && <button onClick={() => reload(refresh+1)}>{t("Retry","重试")}</button>}
      {!page && !error && <p role="status">{t("Loading…", "读取中…")}</p>}
      {page?.Items.length === 0 && <p>{query || disabled || offset ? t("No matches", "没有匹配的记忆") :
        t("Add a preference, habit, goal or note. No project needed.", "记下偏好、习惯、目标或笔记，无需选择项目。")}</p>}
      {view==="date"&&<p>{t("Event day if specified, otherwise saved day","按发生日排列，未填写时使用保存日")} · {tz}</p>}
      <div className={"nb-"+view}>
      {page?.Items?.map((entry,i) => <Fragment key={entry.ID + entry.Revision}>
        {view==="date"&&entry.ReadingDay!==page.Items[i-1]?.ReadingDay&&<h3>{entry.ReadingDay}</h3>}
        <article>
        <small>{types[entry.Category]} · v{entry.Revision} · {t("Saved","保存于")} {new Date(entry.SavedAt!).toLocaleString(undefined,{timeZone:tz})}
          {entry.Disabled && t(" · Disabled"," · 已停用")}</small>
        <h3>{!historyID&&<input type="checkbox" aria-label={t("Select ","选择 ")+entry.Title}
          checked={chosen.some(x=>x.ID===entry.ID)} onChange={e=>choose(e.target.checked?[...chosen,entry]:chosen.filter(x=>x.ID!==entry.ID))}/>} {entry.Title}</h3>
        <small>{[entry.Context,entry.Origin].filter(Boolean).join(" · ")}</small>
        <pre>{entry.Body}</pre>
        {entry.Source&&<Provenance source={entry.Source}/>}
        {!historyID&&page.Groups&&<EventDay csrf={csrf} id={entry.ID} day={entry.Day||""} reload={()=>reload(n=>n+1)}/>}
        {!historyID&&page.Groups&&<Membership groups={page.Groups} csrf={csrf} reload={()=>reload(n=>n+1)} id={entry.ID} ids={entry.Groups||[]}/>}
        {!historyID&&!entry.Disabled&&entry.Category==="note"&&<NoteLinks note={entry.ID} csrf={csrf}/>}
        <div className="pm-row">
          {!historyID ? <>
            <button disabled={busy} onClick={()=>void forget(entry)}>{t("Forget","忘记")}</button>
            <button data-edit={entry.ID} onClick={() => {remember(entry.ID);begin(entry)}}>{t("Edit", "编辑")}</button>
            <button onClick={() => { remember(entry.ID); select(entry); history(entry.ID); move(0); }}>{t("History", "历史")}</button>
          </> : base && entry.Revision < base.Revision &&
            <button onClick={() => { edit({...entry, Revision: base.Revision, Disabled:base.Disabled || entry.Disabled}); }}>{t("Review restore", "预览恢复")}</button>}
          <button onClick={() => exportFile("memory-" + entry.ID + "-v" + entry.Revision + ".json",
            {format:"wumode-personal-v1",entries:[original(entry)]})}>{t("Export JSON", "导出 JSON")}</button>
        </div>
      </article></Fragment>)}
      </div>
      <div className="pm-row">
        {offset > 0 && <button onClick={() => move(offset-25)}>{t("Previous","上一页")}</button>}
        {page?.More && <button onClick={() => move(offset+25)}>{t("Next","下一页")}</button>}
      </div>
    </>}
  </Modal>;
}

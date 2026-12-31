import { useEffect, useRef, useState } from "react";
import { postJSON } from "./post-json";
import { t } from "./pwa-language";
import { maxArchive, unpack, type Bytes } from "./waza-engine/archive";
import { decodeAudio, decodeFrames, release } from "./waza-engine/media";
import { WazaEngine } from "./waza-engine/engine";

type Prompt = {id:string;version:number};
type Effect = Prompt & {name:string;sha256:string;size:number;latest:number;refs:{id:string;title:string}[]};
type Props = {csrf:string;prompt?:Prompt;changed?:()=>void};
const chunk = 256 * 1024;
const key = (e:Prompt) => e.id + "/" + e.version;
const refOf = ({id,version}:Prompt) => ({id,version});
const intro = JSON.stringify({version:1,name:"Preview",duration:500,curve:[0,0],layers:[{shape:"ring",start:0,end:500,size:1,color:"#ffffff",from:0}]});
async function digest(bytes:Bytes) {
  return Array.from(new Uint8Array(await crypto.subtle.digest("SHA-256",bytes)),v=>v.toString(16).padStart(2,"0")).join("");
}
async function decode(bytes:Bytes) {
  const {text,media}=unpack(bytes);
  const frames=await decodeFrames(media);
  try {return {text,frames,audio:await decodeAudio(media.sound),offset:media.offset}}
  catch(err){release(frames);throw err}
}

export function Effects({csrf,prompt,changed}:Props) {
  const [rows,setRows]=useState<Effect[]>();
  const [pick,setPick]=useState("");
  const [error,setError]=useState("");
  const [busy,setBusy]=useState(false);
  const [message,setMessage]=useState("");
  const [playing,setPlaying]=useState(false);
  const canvas=useRef<HTMLCanvasElement>(null);
  const file=useRef<HTMLInputElement>(null);
  const update=useRef<Effect|undefined>(undefined);
  const cleanup=useRef<()=>void>(()=>{});
  const controller=useRef(new AbortController());
  const retry=useRef<(()=>Promise<void>)|null>(null);
  const bound=prompt && rows?.find(r=>r.refs.some(ref=>ref.id===prompt.id));
  const selected=rows?.find(r=>key(r)===pick);
  const stop=()=>{cleanup.current();cleanup.current=()=>{};setPlaying(false)};

  async function api<T>(kind:string,effect:object,request_id?:string,item?:Prompt):Promise<T>{
    const res=await postJSON("/app/board/waza",csrf,{kind:"effect_"+kind,effect,request_id,...item},
      AbortSignal.any([controller.current.signal,AbortSignal.timeout(20000)]));
    if(!res.ok)throw Error(String(res.status));
    return res.json();
  }
  async function load(){
    const data=await api<Effect[]>("list",{});
    if(!Array.isArray(data)||data.some(r=>!r.id||!r.version||!Array.isArray(r.refs)))throw Error("invalid");
    setRows(data);
    const current=data.find(r=>r.refs.some(ref=>ref.id===prompt?.id));
    setPick(current?key(current):"");
  }
  async function run(action:()=>Promise<void>){
    setBusy(true);setError("");setMessage("");stop();retry.current=null;
    try{await action()}
    catch(e){
      if(controller.current.signal.aborted)return;
      const code=e instanceof Error?e.message:"";
      if(code==="401"||code==="403"){
        setRows(undefined);setError(code==="403"?t("Missing permission to manage Waza effects.","当前账号无权管理招式效果。"):t("Check your workspace sign-in.","请检查工作区登录状态。"));
      }else if(code==="409"||code==="404"||code==="422"){
        setError(t("The version changed, is in use, or the package was rejected. Refresh to check.","版本已变化、仍被引用或包校验失败。请刷新核对。"));
      }else if(code==="invalid"){
        setError(t("Invalid or oversized .waza package.","无法解码或包过大，请检查 .waza 文件。"));
      }else{
        retry.current=action;
        setError(t("No confirmed result. Retry the same request.","暂时无法确认结果，可重试原请求。"));
      }
    }finally{setBusy(false)}
  }
  useEffect(()=>{
    const c=new AbortController();controller.current=c;
    void run(load);
    return ()=>{c.abort();cleanup.current()};
  },[csrf,prompt?.id,prompt?.version]);

  async function preview(row:Effect){
    if(row.size<1||row.size>maxArchive)throw Error("invalid");
    const bytes=new Uint8Array(row.size);
    for(let i=0;i<row.size;i+=chunk){
      const r=await api<{data:string;sha256:string;size:number}>("get",{...refOf(row),part:i/chunk});
      const b=Uint8Array.from(atob(r.data),v=>v.charCodeAt(0));
      if(r.sha256!==row.sha256||r.size!==row.size||b.length!==Math.min(chunk,row.size-i))throw Error("invalid");
      bytes.set(b,i);
    }
    if(await digest(bytes)!==row.sha256)throw Error("invalid");
    const media=await decode(bytes).catch(()=>{throw Error("invalid")});
    if(controller.current.signal.aborted||!canvas.current){release(media.frames);return}
    const engine=new WazaEngine(canvas.current,intro,{source:{x:140,y:170},target:{x:500,y:170}});
    cleanup.current=()=>{engine.dispose();release(media.frames)};
    engine.load(media.text,media);
    engine.setVolume(0.7);
    engine.onFrame=(_,active)=>{if(!active)setPlaying(false)};
    setPlaying(true);engine.play();
  }

  function importPack(f:File,old?:Effect){
    const id=old?.id??crypto.randomUUID(),upload=crypto.randomUUID(),publish=crypto.randomUUID();
    const keys=Array.from({length:Math.ceil(Math.min(f.size,maxArchive)/chunk)},()=>crypto.randomUUID());
    void run(async()=>{
      if(f.size>maxArchive||!f.size)throw Error("invalid");
      const b=new Uint8Array(await f.arrayBuffer());
      const media=await decode(b).catch(()=>{throw Error("invalid")});
      release(media.frames);
      for(let i=0;i<b.length;i+=chunk){
        let s="";
        for(const v of b.subarray(i,i+chunk))s+=String.fromCharCode(v);
        await api("stage",{upload,part:i/chunk,data:btoa(s)},keys[i/chunk]);
      }
      const version=old?.latest??0;
      await api("publish",{id,version,upload,sha256:await digest(b)},publish);
      await load();
      setPick(key({id,version:version+1}));
      setMessage(t("Imported. Existing bindings are unchanged.","已导入，原有绑定保持不变。"));
    });
  }
  function bind(row?:Effect){
    if(!prompt)return;
    const request=crypto.randomUUID();
    void run(async()=>{await api("bind",row?refOf(row):{},request,refOf(prompt));changed?.()});
  }
  function remove(row:Effect){
    if(!confirm(t("Delete this version permanently? ","永久删除此版本？ ")+row.name+" v"+row.version))return;
    const request=crypto.randomUUID();
    void run(async()=>{await api("delete",refOf(row),request);await load()});
  }
  const browse=(row?:Effect)=>{update.current=row;file.current?.click()};
  return <section className="waza-effects" aria-busy={busy}>
    <div className="effect-line">
      <strong>{prompt?t("Play on submit","发送时播放"):t("Effect library","特效库")}</strong>
      {prompt && rows && <span>{bound?bound.name+" · v"+bound.version:t("No effect","未绑定")}</span>}
      <input hidden ref={file} type="file" accept=".waza" onChange={ev=>{
        const f=ev.currentTarget.files?.[0];ev.currentTarget.value="";if(f)importPack(f,update.current)
      }}/>
      <button disabled={busy||!rows} onClick={()=>browse()}>{t("Import .waza","导入 .waza")}</button>
    </div>
    {prompt && !!rows?.length && <div className="effect-line">
      <select aria-label={t("Effect version","特效版本")} disabled={busy} value={pick} onChange={e=>{stop();setPick(e.target.value)}}>
        <option value="">{t("Select a version","选择特效版本")}</option>
        {rows.map(r=><option key={key(r)} value={key(r)}>{r.name} · v{r.version}</option>)}
      </select>
      <button disabled={busy||!selected} onClick={()=>selected&&void run(()=>preview(selected))}>{t("Preview with audio","带声预览")}</button>
      <button disabled={busy||!selected||selected===bound} onClick={()=>bind(selected)}>{bound?t("Change","更换"):t("Bind","绑定")}</button>
      {bound&&<button disabled={busy} onClick={()=>bind()}>{t("Unbind","解除绑定")}</button>}
    </div>}
    {rows?.length===0&&<small>{t("Import a package to get started.","还没有特效，导入 .waza 文件后即可预览和绑定。")}</small>}
    {busy&&<small role="status">{t("Working…","处理中…")}</small>}
    {error&&<div role="alert">{error} <button disabled={busy} onClick={()=>void run(retry.current??(changed?async()=>changed():load))}>{retry.current?t("Retry","重试"):t("Refresh","刷新")}</button></div>}
    {message&&<small role="status">{message}</small>}
    <div hidden={!playing}><canvas ref={canvas} width="640" height="340"/><button onClick={stop}>{t("Stop","停止预览")}</button></div>
    {!prompt&&rows?.map(r=><div key={key(r)} className="effect-version">
      <div><strong>{r.name} · v{r.version}</strong>
      <small>{Math.ceil(r.size/1024)} KiB · {r.refs.length?t("Used by ","引用招式 ")+r.refs.map(ref=>ref.title).join("、"):t("Unused","暂无引用")}</small></div>
      <div className="effect-line">
        <button disabled={busy} onClick={()=>void run(()=>preview(r))}>{t("Preview with audio","带声预览")}</button>
        <button disabled={busy} onClick={()=>browse(r)}>{t("New version","发布新版本")}</button>
        <button disabled={busy||!!r.refs.length} onClick={()=>remove(r)}>{t("Delete version","删除版本")}</button>
      </div>
    </div>)}
  </section>
}

import { useState } from "react";
import { t } from "./pwa-language";

type Location = {id:string;path?:string};
type Settings = {active:string;available:boolean;locations:Location[];revision:number;versions:number;bytes:number;proof?:string};
const names:Record<string,string>={
  local:t("Server local · managed","服务器本地 · 系统管理"),
  custom:t("Custom directory","自定义目录"),
  existing:t("Existing directory","原有目录"),
  nas:t("NAS · mounted directory","NAS · 已挂载目录"),
  webdav:"NAS · WebDAV",
};
const help:Record<string,string>={
  volume_unavailable:t("Check the server mount, volume marker and connection, then test again.","请核对服务器挂载、卷标和连接，再测试一次。"),
  volume_not_writable:t("Grant the Hub service write access to this directory.","请给 Hub 服务开通该目录的写入权限。"),
  volume_full:t("Free space on the destination and test again.","请为目标目录腾出空间后重新测试。"),
  digest_mismatch:t("File verification failed. Check both volumes against the backup.","文件校验失败，请对照备份核查两处文件。"),
  storage_changed:t("Settings or versions changed. Refresh and retest.","设置或版本已变化，请刷新后重新测试。"),
  storage_busy:t("A transfer is in progress. Try again when it finishes.","正在传输文件，请稍后重试。"),
};
function describe(id:string,settings:Settings){
  const path=settings.locations.find(x=>x.id===id)?.path;
  return (names[id]||id)+(path?" · "+path:"");
}

export function FileStorage({csrf}:{csrf:string}){
  const [open,expand]=useState(false);
  const [data,set]=useState<Settings>();
  const [target,select]=useState("");
  const [pending,wait]=useState("");
  const [notice,report]=useState("");
  const [error,fail]=useState("");
  async function run(action:"status"|"test"|"apply"){
    if(pending)return;
    wait(action);report("");fail("");
    try{
      const res=await fetch("/owner/file-storage",{cache:"no-store",redirect:"error",...(action==="status"?{}:{
        method:"POST",headers:{"X-CSRF-Token":csrf,"Content-Type":"application/json"},
        body:JSON.stringify({action,target,revision:data?.revision,proof:data?.proof}),
      })});
      if(!res.ok){
        const body=await res.json().catch(()=>({}));
        if(res.status===401||res.status===403){
          set(undefined);
          fail(t("Check owner access and authorized directories.","请核对所有者权限和已授权目录。"));
          return;
        }
        if(!help[body.code])throw Error();
        set(action==="status"?undefined:prev=>prev&&{...prev,proof:undefined});
        fail((action==="apply"?t("Location unchanged. ","位置未更改。"):"")+help[body.code]);
        return;
      }
      const result:Settings=await res.json();
      if(!Array.isArray(result.locations)||!result.active)throw Error();
      if(action==="test"){
        set(prev=>prev&&{...prev,proof:result.proof,versions:result.versions,bytes:result.bytes});
        report(t("Read and write test passed. Review the transfer before saving.","读写测试通过。保存前请核对下方迁移范围。"));
      }else{
        set(result);select(result.active);
        if(action==="apply")report(t("Saved. All versions verified. Originals retained.","已保存。全部版本已校验，原件已保留。"));
      }
    }catch{
      set(undefined);
      fail(action==="apply"?t("Save unconfirmed. Refresh to check the active location before retrying.","保存结果未确认，请先刷新核对生效位置再重试。"):t("Could not check storage. Refresh to retry.","无法核对存储状态，请刷新重试。"));
    }finally{wait("")}
  }
  function cancel(){
    expand(false);set(undefined);select("");fail("");report("");
  }
  return <div className="file-storage">
    <button type="button" aria-expanded={open} disabled={!!pending} onClick={()=>{if(open)cancel();else{expand(true);void run("status")}}}>
      {open?t("Close storage settings","收起存储设置"):t("Manage storage","管理文件存储")}
    </button>
    {open&&<div aria-busy={!!pending}>
      {data&&<>
        <p><strong>{t("Active location","生效位置")}</strong> · {describe(data.active,data)}</p>
        <p data-tone={data.available?"normal":"fault"}>{data.available?t("Volume identified","卷标已核对"):help.volume_unavailable}</p>
        <p>{t("Locations are on the Hub server and apply to all workspace projects. Ask the server administrator to mount and authorize any missing directory.","位置属于 Hub 服务器，影响工作区内所有项目。未配置的目录请先由服务器管理员挂载并授权。")}</p>
        <fieldset disabled={!!pending}>
          <legend>{t("Storage location","存储位置")}</legend>
          {["local","custom","nas","webdav","existing"].filter(id=>id!=="existing"||data.locations.some(x=>x.id===id)).map(id=>{
            const available=data.locations.some(x=>x.id===id);
            return <label key={id}><input type="radio" name="file-location" checked={target===id} disabled={!available}
              onChange={()=>{select(id);set({...data,proof:undefined});report("");fail("")}}/>
              <bdi>{describe(id,data)}{!available&&t(" · Not configured"," · 未配置")}</bdi>
            </label>;
          })}
        </fieldset>
      </>}
      <p role="status">{pending==="apply"?t("Copying and verifying. Uploads are paused. Keep this page open.","正在复制并校验，上传已暂停。请保持页面打开。"):pending?t("Checking…","正在核对…"):notice}</p>
      {error&&<p role="alert" data-tone="fault">{error}</p>}
      {data?.proof&&target!==data.active&&<p>{t("Copy and verify all versions, including trash","将复制并校验全部版本，含回收站")} · {data.versions} {t("versions","个版本")} · {data.bytes.toLocaleString()} B{t(". ","。")}
        {t("Uploads pause while copying. Only a verified copy becomes active. Originals are retained.","复制期间暂停上传，全部校验成功后才切换。原件保留。")}</p>}
      <div className="storage-actions">
        {data&&<button type="button" disabled={!!pending||!csrf||!data.locations.some(x=>x.id===target)} onClick={()=>void run("test")}>{t("Test access","测试读写")}</button>}
        {data?.proof&&target!==data.active&&<button type="button" disabled={!!pending} onClick={()=>void run("apply")}>{t("Copy and switch","复制并切换")}</button>}
        <button type="button" disabled={!!pending} onClick={()=>void run("status")}>{t("Refresh location","刷新位置")}</button>
        <button type="button" disabled={!!pending} onClick={cancel}>{t("Cancel","取消")}</button>
      </div>
    </div>}
  </div>;
}

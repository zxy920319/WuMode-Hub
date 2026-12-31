import {createContext,useContext,useEffect,useRef,useState} from "react";
import {postJSON} from "./post-json";
import {t} from "./pwa-language";
import "./notebook.css";

export const NotebookSession=createContext("");
export const NotebookMode=createContext("");
export const useNotebook=()=>useContext(NotebookMode);

export async function notebookRequest<T>(csrf:string,input:object,signal?:AbortSignal):Promise<T>{
  const res=await postJSON("/owner/personal-memory",csrf,input,signal);
  if(!res.ok)throw Error(String(res.status));
  return res.json();
}

export function failure(e:unknown){
  const code=e instanceof Error?e.message:"";
  if(code==="403"||code==="401")return t("Access denied. Check notebook permissions.","无权访问，请核对笔记权限。");
  if(code==="404")return t("This record is no longer available.","原记录已不可用。");
  if(code==="409")return t("Data changed or busy. Refresh and retry.","内容已变化或正在使用，请刷新后重试。");
  return t("Could not read records.","读取失败，请重试。");
}

type Write={Action:string;ID?:string;Notebook:object;RequestID?:string};
export function useNotebookWrite(csrf:string,done:()=>void){
  const [busy,wait]=useState(false),[error,warn]=useState("");
  const lock=useRef(false);
  const [pending,hold]=useState<Write>();
  async function send(input:Write){
    if(lock.current)return;
    const cmd={...input,RequestID:input.RequestID||crypto.randomUUID()};
    lock.current=true;wait(true);warn("");
    try{
      const data=await notebookRequest<{Status:string}>(csrf,cmd);
      if(data.Status!==cmd.Action)throw Error();
      hold(undefined);done();
    }catch(e){
      if(e instanceof Error && ["400","401","403","404","409"].includes(e.message)){
        hold(undefined);warn(failure(e));
      }else hold(cmd);
    }finally{wait(false);lock.current=false}
  }
  const feedback=<>
    {error&&<p role="alert">{error}</p>}
    {pending&&<p role="alert">{t("Result unknown. Retry with the same ID.","结果待核对，请按原请求重试。")}
      <button disabled={busy} onClick={()=>send(pending)}>{t("Retry same request","按原请求重试")}</button></p>}
  </>;
  return {send,feedback,busy:busy||!!pending};
}

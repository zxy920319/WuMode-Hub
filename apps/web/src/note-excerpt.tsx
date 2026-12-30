import {useEffect,useState,type RefObject} from "react";
import {usePersonalMemory} from "./personal-access";
import {useNotebook} from "./notebook";
import {enabled} from "./ia-features";
import {boardRoute} from "./board-route";
import {t} from "./pwa-language";

export type Source={Kind:"idea"|"review";Project?:string;Target:string;Revision:number;Available?:boolean};
export type Clip={text:string;source:Source};
export function Provenance({source:s}:{source:Source}){
  const idea=s.Kind==="idea";
  const label=(idea?t("Idea","想法"):t("Review","复盘"))+" · "+s.Target+" · v"+s.Revision;
  const href=idea?"#ideas?id="+s.Target:boardRoute(s.Project!,{reviews:true,review:s.Target,revision:String(s.Revision)});
  return <p style={{overflowWrap:"anywhere"}}>{t("Excerpt from","摘自")} {s.Available===false?
    label+t(" · Source unavailable or access denied"," · 来源不可用或无权访问"):s.Available?
    <a target="_blank" rel="noopener" href={href}>{label} ↗</a>:label}</p>;
}
export function ClipSelection({source,area}:{source:Source;area:RefObject<HTMLElement|null>}){
  const open=usePersonalMemory(),mode=useNotebook();
  const [text,set]=useState("");
  useEffect(()=>{
    const el=area.current;
    if(!el)return;
    const capture=()=>{
      if(el instanceof HTMLTextAreaElement){
        set(el.value.slice(el.selectionStart,el.selectionEnd));
        return;
      }
      const s=window.getSelection();
      if(s?.rangeCount&&el.contains(s.anchorNode)&&el.contains(s.focusNode))set(s.toString());
      else if(document.activeElement?.closest(".nb-excerpt")==null)set("");
    };
    document.addEventListener("selectionchange",capture);
    el.addEventListener("select",capture);
    return ()=>{document.removeEventListener("selectionchange",capture);el.removeEventListener("select",capture)};
  },[area,source.Target,source.Revision]);
  if(!open||mode!=="write"||!enabled("excerpts"))return null;
  return <div className="nb-excerpt">
    <button type="button" disabled={!text.trim()} onMouseDown={e=>e.preventDefault()}
      onClick={e=>open(e.currentTarget,true,undefined,undefined,{text,source})}>{t("Excerpt to new note","摘成新笔记")}</button>
    <small>{t("Select text to edit privately before saving.","先选中原文，可改写后保存到个人笔记。")}</small>
  </div>;
}

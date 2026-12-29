import {useState} from "react";
import {t} from "./pwa-language";

type Mapping={label:string;on_label?:string;on_create?:boolean};
type Recipe={title:string;projects:Record<string,Mapping>};
// Represent only the built-in, single-project label recipe. Never regenerate
// a graph from a partial interpretation of an advanced draft.
function simple(text:string):Recipe|undefined{
  try{
    const r=JSON.parse(text);
    if(r?.protocol_version!==1||r.trigger!=="invoke"||typeof r.title!=="string"||
       Object.keys(r).some(k=>!["title","protocol_version","trigger","steps","projects"].includes(k))||
       !Array.isArray(r.steps)||r.steps.length!==2)return;
    const [load,mark]=r.steps;
    if(load.kind!=="load"||mark.kind!=="label"||mark.input!==load.id||!load.id||!mark.id)return;
    const empty="00000000-0000-0000-0000-000000000000";
    for(const step of r.steps)for(const [k,v] of Object.entries(step)){
      if(["id","kind"].includes(k)||step===mark&&k==="input")continue;
      if(!(["waza","combo"].includes(k)&&v===empty))return;
    }
    if(Array.isArray(r.projects)||Object.keys(r.projects).length!==1)return;
    const m=r.projects[Object.keys(r.projects)[0]];
    if(typeof m.label!=="string"||Object.keys(m).some(k=>!["label","on_label","on_create"].includes(k))||
      ("on_label" in m&&typeof m.on_label!=="string")||("on_create" in m&&(typeof m.on_create!=="boolean"||!("on_label" in m))))return;
    return r;
  }catch{return;}
}
export function AutomationForm({text,set,projects,readOnly}:{
 text:string;set:(value:string)=>void;projects:{name:string;id:string}[];readOnly:boolean;
}){
  const [advanced,toggle]=useState(false);
  const recipe=simple(text);
  const id=recipe?Object.keys(recipe.projects)[0]:"";
  const m=recipe?.projects[id];
  const available=projects.some(p=>p.id===id);
  const json=readOnly||advanced||!available||!m;
  const change=(mapping:Mapping,target=id)=>set(JSON.stringify({...recipe,projects:{[target]:mapping}},null,2));
  return <>
    {!readOnly&&<p>{t("Saving a draft does not enable or run it. Any enabled revision remains unchanged.","草稿未启用。保存不会执行或替换已启用的修订。")}</p>}
    {!readOnly&&<button type="button" disabled={!recipe||!available} onClick={()=>toggle(!json)}>
      {json?t("Use form","返回普通表单"):t("Advanced JSON","高级 JSON")}
    </button>}
    {json?<>{!readOnly&&(!recipe||!available)&&<p role="status">{t("This draft needs advanced editing. Check the syntax, scope and steps.","当前配置无法用普通表单完整表示。请在高级模式核对语法、项目和步骤，原文已保留。")}</p>}
      <label>{t("Definition JSON","定义 JSON")}<textarea spellCheck={false} rows={13} readOnly={readOnly} value={text} onChange={e=>set(e.target.value)}/></label>
    </>:recipe&&m&&<>
      <p>{t("Example: When a task gains the Ready label, add the Review label.","例如，给任务加上「就绪」标签时，自动追加「待复核」标签。")}</p>
      <label>{t("Name","自动化名称")}<input value={recipe.title} onChange={e=>set(JSON.stringify({...recipe,title:e.target.value},null,2))}/></label>
      <label>{t("Trigger","触发条件")}<select value={"on_label" in m?"label":"manual"}
        onChange={e=>change(e.target.value==="manual"?{label:m.label}:{...m,on_label:""})}>
        <option value="manual">{t("Manual invocation","手动调用")}</option>
        <option value="label">{t("Also when a label is added","也在任务添加标签时触发")}</option>
      </select></label>
      {"on_label" in m&&<>
        <label>{t("Trigger label","触发标签")}<input value={m.on_label} onChange={e=>change({...m,on_label:e.target.value})}/></label>
        <label><input type="checkbox" checked={!!m.on_create} onChange={e=>change({...m,on_create:e.target.checked})}/>{t("Include new tasks with this label","包含创建时已有此标签的任务")}</label>
        <small>{t("Label triggers also need a delegated device.","标签触发还需单独委托执行设备。")}</small>
      </>}
      <label>{t("Target project","目标项目")}<select value={id} onChange={e=>change(m,e.target.value)}>
        {projects.map(p=><option key={p.id} value={p.id}>{p.name}</option>)}
      </select></label>
      <label>{t("Action · add label","执行动作 · 追加标签")}<input placeholder={t("Existing label name","已有标签名")} value={m.label} onChange={e=>change({...m,label:e.target.value})}/></label>
    </>}
  </>;
}

import {useEffect,useState} from "react";
import {getJSON,loadJSON} from "./get-json";
import {postJSON} from "./post-json";
import {t} from "./pwa-language";
import {parts,preview,propose,suggest,type Choices,type Decision,type Draft} from "./foundation-model";
import "./foundation-editor.css";
import {FoundationSources} from "./foundation-sources";

type Props={
  published:number|null;
  project:string;description:string;csrf:string;body:string;initial:boolean;
  apply:(text:string)=>void; editing:(dirty:boolean)=>void;
};

export function FoundationEditor({project,description,csrf,body,initial,apply,editing,published}:Props){
  const [expanded,expand]=useState(initial);
  const [draft,setDraft]=useState<Draft>();
  const [error,warn]=useState("");
  const [status,notify]=useState("");
  const [raw,input]=useState("");
  const [saving,wait]=useState(false);
  const [changed,mark]=useState(false);
  const [reload,retry]=useState(0);
  const [concurrent,compare]=useState<Draft>();
  const path="/app/board/workspace/foundation-draft/"+project;
  useEffect(()=>{
    if(!expanded||draft)return;
    warn("");
    return loadJSON<Draft>(path,value=>{
      setDraft(value.version?value:{...value,items:propose(description)});
    },()=>warn(t("Draft unavailable. Continue editing Instructions or retry.","草稿暂不可用。可重试或直接编辑项目指令。")));
  },[expanded,path,draft,reload,description]);
  useEffect(()=>{
    editing(changed||!!raw||saving);
    return ()=>editing(false);
  },[changed,raw,saving,editing]);

  const labels={
    mission:t("Purpose","项目使命"),audience:t("Who benefits?","为谁解决问题"),
    outcome:t("Expected outcome","预期变化"),tradeoff:t("Trade-offs","取舍原则"),
    boundary:t("When to ask","需本人确认的边界"),verification:t("Verification","验证方法"),
    review:t("Learning from corrections","如何复盘和改进"),
  };
  const origins={description:t("Project description","来自项目描述"),manual:t("Edited","手动编辑"),
    unknown:t("Open","待明确"),suggestion:t("Agent suggestion","Agent 建议")};
  const states={pending:t("Review","待审阅"),accept:t("Adopt","采纳"),ignore:t("Ignore","忽略"),defer:t("Later","暂缓")};
  function update(items:Choices){
    if(!draft)return;
    mark(true);warn("");notify("");setDraft({...draft,items});
  }
  async function save(){
    if(!draft||saving)return;
    const sent={...draft,request:crypto.randomUUID()};
    wait(true);warn("");notify("");
    try{
      const response=await postJSON(path,csrf,sent);
      if(response.status===409){
        compare(await getJSON<Draft>(path).catch(()=>undefined));
        warn(t("A newer draft exists. Your edits are still here. Copy them before reloading.","有人先保存了新版。你的编辑仍在，请先复制需要保留的内容再重新读取。"));
        return;
      }
      if(!response.ok)throw Error();
      const saved:Draft=await response.json();
      if(saved.request!==sent.request||saved.version!==sent.version+1)throw Error();
      setDraft(saved);mark(false);notify(t("Saved for review. Nothing published.","已保存供后续审阅，尚未发布。"));
    }catch{
      // Reconcile an unknown response using the original request, never a new write.
      const current=await getJSON<Draft>(path).catch(()=>undefined);
      if(current?.request===sent.request && current.version===sent.version+1){
        setDraft(current);mark(false);notify(t("Save confirmed.","已核实保存结果。"));
      }else warn(t("Save unconfirmed. Keep your edits and check the saved version.","尚未确认保存结果，请保留编辑并核对已保存版本。"));
    }finally{wait(false)}
  }
  let block="",large=false;
  try{if(draft)block=preview(draft.items)}catch{large=true}
  const exists=body.includes("```wumode-foundations");
  return <section className="foundation-editor">
    <button type="button" aria-expanded={expanded} onClick={()=>expand(!expanded)}>
      {t("Project collaboration draft","项目协作草稿")}{draft?.version?" · v"+draft.version:""}{changed?" *":""}
    </button>
    {expanded&&<>
      <FoundationSources project={project} csrf={csrf}/>
      <strong>{t("This project · Instructions","本项目 · 指令")} {published?"v"+published:t("Unpublished","尚未发布")}</strong>
      <p>{t("Keep the vision in the project description. Add only local goals, exceptions and execution details here. Saving decisions leaves published rules unchanged.","愿景沿用项目描述。这里只补充本项目的目标、例外和执行细则。保存审阅结果不会改变已发布的规则。")}</p>
      {concurrent&&draft&&<details><summary>{t("Compare saved draft","对照已保存草稿")} v{concurrent.version}</summary>
        {parts.filter(k=>JSON.stringify(draft.items[k])!==JSON.stringify(concurrent.items[k])).map(k=>
          <p key={k}>{labels[k]} · {states[concurrent.items[k].state]} · {concurrent.items[k].text}</p>)}
      </details>}
      {error&&<p role="alert">{error}</p>}
      {status&&<p role="status">{status}</p>}
      {!draft&&error&&<button type="button" onClick={()=>retry(reload+1)}>{t("Retry","重试")}</button>}
      {!draft&&!error&&<p role="status">{t("Loading…","正在读取…")}</p>}
      {draft&&<fieldset disabled={saving}>
        <details>
          <summary>{t("Use suggestions from your Agent","使用当前 Agent 的建议")}</summary>
          <p>{t("Paste an approved JSON object. Only empty pending fields are filled. No model is contacted.","粘贴已获准使用的 JSON 建议。只补充尚未填写的待审项，不会向模型发送资料。")}</p>
          <textarea aria-label={t("Agent suggestions","Agent 建议")} rows={3} value={raw}
            placeholder={JSON.stringify(Object.fromEntries(parts.map(k=>[k,labels[k]])))}
            onChange={e=>input(e.target.value)}/>
          <button type="button" disabled={!raw.trim()} onClick={()=>{
            try{update(suggest(draft.items,raw));input("")}
            catch{warn(t("Invalid suggestions. Keep editing manually.","无法导入建议，原输入已保留，可继续手动编辑。"))}
          }}>{t("Fill open fields","补充待审项")}</button>
        </details>
        {parts.map(k=>{
          const item=draft.items[k];
          function change(next:Decision){update({...draft!.items,[k]:next})}
          return <div key={k} className="foundation-row">
            <label>{labels[k]} <small>{origins[item.source]}</small>
              <textarea rows={2} maxLength={800} value={item.text}
                onChange={e=>change({text:e.target.value,state:"pending",source:"manual"})}/>
            </label>
            <select aria-label={labels[k]+" · "+t("Decision","决定")} value={item.state}
              onChange={e=>change({...item,state:e.target.value as Decision["state"]})}>
              {Object.entries(states).map(([v,label])=><option key={v} value={v} disabled={v==="accept"&&!item.text.trim()}>{label}</option>)}
            </select>
          </div>
        })}
        <div className="foundation-actions">
          <button type="button" disabled={!changed} onClick={save}>{t("Save decisions","保存审阅结果")}</button>
          <button type="button" onClick={()=>{
            if(changed&&!confirm(t("Discard unsaved decisions?","放弃未保存的审阅修改？")))return;
            mark(false);notify("");compare(undefined);setDraft(undefined);
          }}>{t("Reload decisions","重新读取")}</button>
        </div>
        {large&&<p role="alert">{t("Shorten adopted text to 8 KiB.","请将采纳内容缩减至 8 KiB 以内。")}</p>}
        {block&&<>
          <details><summary>{t("Preview adopted items","预览采纳内容")}</summary><pre>{block}</pre></details>
          {exists?<p>{t("A guide already exists. Compare the preview and merge it manually to preserve your rules.","已有协作指南。请对照预览手动合并，保留原有规则。")}</p>:
            <button type="button" disabled={changed||!draft.version} onClick={()=>apply(body+(body?"\n\n":"")+block)}>
              {t("Add saved selections to Instructions","将已保存的采纳项加入指令草稿")}
            </button>}
        </>}
      </fieldset>}
    </>}
  </section>
}

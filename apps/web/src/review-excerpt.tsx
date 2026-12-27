import { useRef, useState } from "react";
import { t } from "./pwa-language";

export function ReviewExcerpt({project,id,revision,csrf,ready}:{
  project:string;id:string;revision:number;csrf:string;ready:boolean;
}) {
  const [busy,wait]=useState(false);
  const [notice,report]=useState("");
  const request=useRef({payload:"",key:""});
  async function submit(fields:FormData | null) {
    if (busy || !ready) return;
    if (!confirm(fields
      ? t("Finalize this excerpt and share it in project Memory? Git retains its history.","定稿并共享到项目记忆？Git 会保留历史。")
      : t("Withdraw this review from project Memory?","从项目记忆撤回复盘摘录？"))) return;
    const payload=JSON.stringify({
      Action:fields?"publish_review":"withdraw_review",Project:project,ID:id,Revision:revision,
      Confirm:true,...(fields?Object.fromEntries(fields):{}),
    });
    if(request.current.payload!==payload) request.current={payload,key:crypto.randomUUID()};
    wait(true);report("");
    try {
      const res=await fetch("/owner/personal-memory",{method:"POST",cache:"no-store",redirect:"error",
        headers:{"Content-Type":"application/json","X-CSRF-Token":csrf},
        body:JSON.stringify({...JSON.parse(payload),RequestID:request.current.key})});
      if(!res.ok){
        if(res.status===403) return report(t("Check this browser’s project Memory access.","请先在项目 Memory 中核对当前浏览器的读取授权。"));
        if(res.status===409) return report(t("Check the latest revision. Revise the original before replacing a finalized excerpt.","请核对最新版本。若需修改已定稿摘录，先修订复盘原件。"));
        if(res.status===404) return report(t("No matching review or excerpt.","未找到对应复盘或摘录。"));
        if(res.status===400) return report(t("Check all four fields.","请检查四项摘录内容。"));
        throw Error();
      }
      const result=await res.json();
      const indexed=result.Status==="searchable";
      report((indexed ? fields?t("Shared in project Memory","已共享到项目记忆"):t("Excerpt withdrawn","摘录已撤回")
        : t("Saved, indexing pending. Retry to check.","已保存，等待索引。重试可核对。"))+" · "+result.Commit);
      const channel=new BroadcastChannel("witchup-memory-scope");
      channel.postMessage(project);channel.close();
      if(indexed) request.current={payload:"",key:""};
    } catch {report(t("Unconfirmed. Retry unchanged to check the original request.","结果待核实，请保留输入重试，系统会核对原请求。"))}
    finally {wait(false)}
  }
  return <details className="review-excerpt">
    <summary>{t("Share a finalized excerpt","共享定稿摘录")} · v{revision}</summary>
    <p>{t("Only enter project-safe conclusions and references. Leave private text and attachments in Hub.","只填写可在项目内共享的结论和引用。原文、私聊和附件留在 Hub。")}</p>
    <form onSubmit={e=>{e.preventDefault();void submit(new FormData(e.currentTarget))}}>
      <fieldset disabled={busy || !ready}>
        <label>{t("Public title within project","项目内标题")}<input name="Title" maxLength={150} required/></label>
        <label>{t("Conclusion","结论")}<textarea name="Body" rows={3} maxLength={3000} required/></label>
        <label>{t("Applies when","适用条件")}<input name="Context" maxLength={250} required/></label>
        <label>{t("Evidence reference","证据引用")}<input name="Evidence" maxLength={250} required/></label>
        <button>{t("Finalize and share","定稿并共享")}</button>
        <button type="button" onClick={()=>void submit(null)}>{t("Withdraw excerpt","撤回摘录")}</button>
      </fieldset>
    </form>
    {notice && <p role="status">{notice}</p>}
  </details>;
}

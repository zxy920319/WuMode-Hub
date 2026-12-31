import { t } from "./pwa-language";

export type ContextMode = "snapshot" | "clean" | "normal" | "native";
export type ModeReceipt = {
  context_binding?: {mode: ContextMode; key: string; version:string; compiled:boolean; digest:string};
  effective_mode?: ContextMode;
  context_reads?: string[];
};

export function ModePicker({purpose, mode, change, modes, tool, busy}: {
  purpose:"review"|"develop"; mode:ContextMode; change:(value:ContextMode)=>void;
  modes?:Record<string,string>; tool:string; busy:boolean;
}) {
  const review = purpose==="review";
  const choices = [
    ["clean",t("Clean · Independent review","Clean · 独立判断")],
    ["normal",t("Normal · Prepared context","Normal · 由 WuMode 整理")],
    ["native",t("Native · Agent chooses","Native · 由 AI 自己查找")],
  ] as const;
  const supports = (value:string)=>!!modes?.[purpose+"."+tool+"."+value];
  return <div className="context-mode">
    <label>{review?t("Review context mode","评审上下文模式"):t("Development context mode","开发上下文模式")}
      <select value={mode} disabled={busy} onChange={e=>change(e.target.value as ContextMode)}>
        <option value="snapshot">{t("Ticket snapshot","工单快照")}</option>
        {choices.map(([id,label])=><option key={id} value={id} disabled={!supports(id)}>{label}</option>)}
      </select>
    </label>
    {mode!=="snapshot"&&!supports(mode) ? <small role="alert">{t("This selection is unavailable. Switch back or select another mode.","当前工具不支持所选模式。请切回原工具或另选模式。")}</small> :
      <small role="status">{mode==="clean" ? t("Only the brief below is sent. No ticket, history or tools. This reviews text only.","只发送下方材料，不带工单、历史或工具。仅评审文字，不操作应用。") :
       mode==="normal" ? (review?t("Compile this ticket and its criteria for review.","整理本票说明、范围和验收条件供评审。"):t("Compile requirements and project rules before the first turn.","执行前编译任务要求和项目规则。")) :
       mode==="native" ? (review?t("Start with the title. The model selects ticket fields to read.","先提供标题，由模型选择要查阅的工单字段。"):t("Start with the goal. The agent can read sources as needed.","从目标开始，按需查阅源码与工单。")) :
       t("Use the selected ticket snapshot without compiling a separate context.","使用已选工单快照，不另行编译上下文。")}</small>}
  </div>;
}

export function ModeStatus({run}:{run:ModeReceipt}) {
  const binding=run.context_binding;
  if (!binding) return null;
  return <small>{t("Requested","请求")} {binding.mode} · {run.effective_mode ?
    <>{t("Applied","已生效")} {run.effective_mode} · {binding.compiled?t("Precompiled","已预编译"):t("No precompile","未预编译")}</> :
    t("Application unconfirmed","暂未确认生效")} · {binding.version}
    {run.context_reads && <> · {t("Fields read","按需读取")} {run.context_reads.join(", ")||t("None","无")}</>}
  </small>;
}

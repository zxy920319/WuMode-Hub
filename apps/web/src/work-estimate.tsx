import type { Card } from "./board-client";
import { estimateWork } from "./estimate";
import { t } from "./pwa-language";

export function WorkEstimate({ card,openScope }: {card: Card;openScope:()=>void}) {
  const checks = card.Criteria?.length ?? 0;
  const deps = card.Dependencies?.length ?? 0;
  const scope = card.TaskScope ?? [];
  const e = estimateWork([card.Goal, card.Description, ...scope, ...(card.Criteria || [])].filter(Boolean).join("\n"),
    checks, deps, scope.length);
  return <details className="work-estimate">
    <summary>{t("Estimate effort before dispatch", "派发前估算工作量")}</summary>
    {e ? <>
      <strong>{5 * e.rounds}–{15 * e.high} {t("min", "分钟")} · {5 * e.rounds}–{20 * e.high}k Token</strong>
      <p>{t("Checks", "验收项")} {checks} · {t("Dependencies", "依赖")} {deps} · {t("Scope items", "范围条目")} {scope.length}</p>
      {!!scope.length && <ul>{scope.slice(0, 4).map((s, i) => <li key={i}>{s}</li>)}</ul>}
      {scope.length>4&&<p>{t("Showing","已显示")} 4 / {scope.length} · <a href="#task-scope" onClick={e=>{e.preventDefault();openScope()}}>{t("View full scope","查看完整范围")}</a></p>}
      <p>{t("Using the larger of scope items, checks or one step per two task statements", "按范围条目、验收项和每两句任务描述一步三者的较大值估算")} · {e.units} {t("steps", "步")}。
        {t("Allow one extra round per dependency.", "每项依赖加一轮。")}
        {e.risk && t(" Sensitive or cross-system work adds two verification rounds.", "涉及高风险或跨系统操作，增加两轮验证。")}</p>
      <small>{e.rounds}–{e.high} {t("rounds assuming 5–15 min and 5–20k tokens each. Rough planning only. Model, context size and retries can change both ranges. Excludes queues and reviews.",
        "轮，假设每轮 5–15 分钟、5–20k Token。仅供规划，模型、上下文和重试会影响结果，未计入排队和人工审核。")}</small>
    </> : <p>{t("Insufficient task detail for a range. You can still dispatch.", "任务细节不足，暂时无法可靠估算。可直接派发。")}</p>}
  </details>;
}

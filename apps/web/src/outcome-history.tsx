import type { Card } from "./board-client";
import { t } from "./pwa-language";

import { outcomeSummary, type Verdict } from "./outcome-summary";

const verdicts: Record<Verdict, string> = {
  verified: t("Verified","已验证"), unverified: t("Unverified","未验证"),
  waived: t("Waived by owner","用户豁免"), removed: t("Removed from scope","移出范围"),
  unknown: t("Needs verification","待核实"),
};

export function OutcomeSummary({card, open}: {card: Card; open?: () => void}) {
  const {items, counts, gaps, references} = outcomeSummary(card);
  return <section className="reader-latest">
    <div className="reader-line">
      <h2>{t("Acceptance summary","验收结论")}</h2>
      {open && <button onClick={open}>{t("View evidence","查看依据")}</button>}
    </div>
    <p>{items.length ? (Object.keys(counts) as Verdict[]).filter(key => counts[key])
      .map(key => verdicts[key]+" "+counts[key]).join(" · ") : verdicts.unknown}</p>
    {gaps && <p><b>{t("Remaining gaps","遗留问题")}</b> · {gaps}</p>}
    {references && <p><b>{t("Deliverables","成果位置")}</b> · {/^https?:\/\/[^\s]+$/i.test(references)
      ? <a href={references} target="_blank" rel="noreferrer">{references}</a> : references}</p>}
    {!open && <ul>{items.map(item => <li key={item.id}>
      <strong>{verdicts[item.status]}</strong> · {item.id} · {item.text}
    </li>)}</ul>}
  </section>;
}

export function OutcomeHistory({ card }: { card: Card }) {
  const labels: Record<string, string> = {
    "goal.changes": t("Changes", "实际改动"),
    "goal.result": t("Outcome", "用户实际获得的结果"),
    "goal.evidence": t("Verification", "验证过程与证据"),
    "goal.decisions": t("Decisions", "关键决定"),
    "goal.references": t("References", "成果位置"),
    "goal.gaps": t("Remaining gaps", "遗留问题"),
  };
  return (
    <section className="detail-review">
      <h2>{t("Delivery history", "交付历史")}</h2>
      <OutcomeSummary card={card} />
      <p className="task-hint">
        {t("Reports reflect the time of submission. Check current delivery and owner decisions separately.",
           "以下为提交时的记录。当前部署、实测和本人决定请分别核对。")}
      </p>
      {card.Outcomes?.map((row, i) => (
        <details key={row.ID} open={i === 0}>
          <summary>{new Date(row.At).toLocaleString()} · {row.Summary}</summary>
          {Object.entries(labels).map(([key, label]) => {
            const value = row.Evidence?.[key];
            return typeof value === "string" && value.trim() ? (
              <p key={key}><b>{label}</b> · {value}</p>
            ) : null;
          })}
          {Array.isArray(row.Merges) && row.Merges.map((m, j) => (
            <p key={j}>PR #{m.pr} · {m.contribution} <code>{m.result}</code></p>
          ))}
          <details>
            <summary>{t("Original evidence", "原始验收依据")}</summary>
            {Object.entries(row.Evidence ?? {}).map(([key, value]) => (
              <p key={key}><b>{key}</b> · {String(value)}</p>
            ))}
          </details>
        </details>
      ))}
    </section>
  );
}

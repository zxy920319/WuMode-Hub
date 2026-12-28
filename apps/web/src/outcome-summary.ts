import type { Card } from "./board-client";

type Receipt = NonNullable<Card["Outcomes"]>[number];
type Criterion = NonNullable<Receipt["CurrentCriteria"]>[number];
export type Verdict = "verified" | "unverified" | "waived" | "removed" | "unknown";

// Free-form evidence may describe a failure, a waiver or a different version.
function verdict(ac: Criterion, value?: string | null): Verdict {
  if (!value) return "unknown";
  try {
    const data = JSON.parse(value);
    const result = data?.result ?? data?.Result;
    const evidence = data?.evidence ?? data?.Evidence;
    if (typeof evidence !== "string" || !evidence.trim()) return "unknown";
    if (ac.check && ((data.version ?? data.Version) !== ac.check.version ||
      (data.environment ?? data.Environment) !== ac.check.environment ||
      (data.method ?? data.Method) !== ac.check.method)) return "unknown";
    if (result === "waived") return "waived";
    if (result === "removed" || result === "out_of_scope") return "removed";
    if (result === "failed" || result === "unverified" || result === "not_run") return "unverified";
    if (result === "passed") return "verified";
  } catch { /* Older receipts contain plain text. */ }
  return "unknown";
}

export function outcomeSummary(card: Card) {
  const closed = card.Scope?.closed ? card.Scope : undefined;
  const row = !closed && card.State === "done"
    ? card.Outcomes?.find(x => x.CurrentCriteria?.length &&
      x.CurrentCriteria.length === card.Criteria?.length &&
      x.CurrentCriteria.every((ac, i) => ac.text === card.Criteria[i])) : undefined;
  const items = closed ? closed.items.map(ac => ({
    id: ac.id, text: ac.text, status: ac.evidence ? verdict({id: ac.id, text: ac.text || ""}, ac.evidence) : "removed" as const,
  })) : row?.CurrentCriteria?.map(ac => ({
    id: ac.id, text: ac.text, status: verdict(ac, row.Evidence?.[ac.id]),
  })) ?? (card.Criteria || []).map((text, i) => ({id: String(i+1), text, status: "unknown" as const}));
  const counts: Record<Verdict, number> = {verified:0, unverified:0, waived:0, removed:0, unknown:0};
  for (const item of items) counts[item.status]++;
  return { items, counts, gaps: closed?.note || row?.Evidence?.["goal.gaps"], references: row?.Evidence?.["goal.references"] };
}

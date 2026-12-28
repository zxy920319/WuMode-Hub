import type { Card } from "./board-client";

const prefix = "witchup-draft:";
export function draftKey(
  session: string,
  project: string,
  kind: "quick" | "create" | "edit",
  id = "",
) {
  return [prefix, session, project, kind, id].join(":");
}
export function readSession(key: string, sessionID: string) {
  try {
    const item = JSON.parse(sessionStorage.getItem(key) || "null");
    if (item?.sessionID === sessionID) return item;
  } catch {}
  return null;
}
export function creations(session: string, project: string) {
  try {
    const key = draftKey(session, project, "create");
    return Object.keys(sessionStorage)
      .filter((k) => k.startsWith(key))
      .map((k) => readSession(k, session))
      .filter((v) => v?.project === project && v.id);
  } catch {
    return [];
  }
}

export function ticketFields(card: Card) {
  return {
    kind: card.Type || "general",
    branch: card.WorkBranch || "",
    target: card.TargetBranch || "",
    source: card.GoalSource ?? "",
    archived: card.Archived,
    title: card.Title,
    goal: card.Goal ?? "",
    description: card.Description,
    priority: card.Priority,
    tags: (card.Tags || []).join("\n"),
    parent: card.Parent || "",
    state: card.State,
    due: card.Due || "",
    rank: card.Rank || 0,
    criteria: (card.Criteria || []).join("\n"),
    limits: [card.TaskScope, card.OutOfScope, card.ResourceScopes].map(x => (x || []).join("\n")),
    resources: card.Resources || "",
    tools: card.Tools || "",
    prepared: !!card.Prepared,
    refs: card.Specs || [],
    deps: card.Dependencies || [],
  };
}

export type TicketFields = ReturnType<typeof ticketFields>;

export function restoreTicket(initial: TicketFields, saved: Partial<TicketFields>) {
  // Older drafts without resources or tools start with these two fields empty.
  const draft = { ...initial, resources: "", tools: "" };
  function restore<K extends keyof TicketFields>(key: K) {
    const value = saved[key];
    if (value != null) draft[key] = value;
  }
  for (const key of Object.keys(initial) as (keyof TicketFields)[]) restore(key);
  return draft;
}

const planFields = ["kind", "branch", "target", "criteria", "limits", "resources", "tools", "prepared", "refs", "deps"] as const;
const contentFields = ["title", "goal", "description", "priority", "tags", "source", "state", "due", "rank"] as const;

export function ticketChanges(initial: TicketFields, draft: TicketFields) {
  function changed(key: keyof TicketFields) {
    const a = initial[key], b = draft[key];
    if (a === b) return false;
    return !Array.isArray(a) || !Array.isArray(b) || a.length !== b.length || a.some((v, i) => v !== b[i]);
  }
  const planEdited = planFields.some(changed);
  return { planEdited, contentChanged: planEdited || contentFields.some(changed) };
}

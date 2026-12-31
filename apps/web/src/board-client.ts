import { getResponse } from "./get-json";
import { t } from "./pwa-language";
export const url = "/app/board";
export type Project = {
  Description?: string;
  Category?: string;
  Background?: string;
  Dimming?: number;
  DefaultType?: string;
  ID: string;
  Name: string;
};
export type Card = {
  CompletedAt?: string;
  CompletionMove?: {at:string; owner:boolean; note?:string};
  Preview?: {ID:string; FileCount:number; Cover?:import("./file-library").FileKey};
  FileCount?: number;
  Cover?: import("./file-library").FileKey;
  Type?: string;
  WorkBranch?: string;
  TargetBranch?: string;
  Scope?: {
    closed: boolean;
    at?: string;
    note?: string;
    items: { id: string; text: string | null; evidence: string | null }[];
  };
  ID: string;
  Key: string;
  Background?: { items: {id:string;title:string;status:string;content_version:number;linked_version:number;sections:Record<string,string[]> | null;truncated:boolean}[];next_offset?:number };
  Sessions?: import("./ticket-sessions").Session[];
  Activity?: string[];
  Native?: boolean;
  Prepared?: boolean;
  Specs?: string[];
  Dependencies?: string[];
  TaskScope?: string[];
  OutOfScope?: string[];
  ResourceScopes?: string[];
  Resources?: string;
  Tools?: string;
  Parent: string | null;
  GoalSource?: string;
  GoalSourceKey?: string;
  GoalVersion?: number;
  Title: string;
  Goal?: string;
  Description: string;
  State: string;
  Version: number;
  Editable: boolean;
  Structural?: boolean;
  Due: string;
  Rank: number;
  Restorable: boolean;
  Manual?: boolean;
  ClosedAsIs?: boolean;
  CanStop?: boolean;
  Assignee: string;
  CompletedBy?: "Owner" | "Agent";
  Historical: boolean;
  Archived: boolean;
  Tags: string[];
  Evidence: string[];
  Checks?: string[];
  Outcomes?: {
    ID: string;
    At: string;
    Summary: string;
    CurrentCriteria?: { id: string; text: string; check?: {version: string; environment: string; method: string} }[];
    Evidence?: Record<string, string> | null;
    Merges?: { pr: number; result: string; contribution?: string }[] | null;
  }[];
  Priority: string;
  Attention: string;
  Reason: string;
  Summary: string;
  Criteria: string[];
  Commit: string;
  Progress: string;
};
export function confirmReopen(cards: Card[], parent?: string | null, moving = false) {
  const versions: Record<string, number> = {};
  const names: string[] = [];
  const seen = new Set<string>();
  const byID = new Map(cards.map((c) => [c.ID, c]));
  while (parent && !seen.has(parent)) {
    seen.add(parent);
    const card = byID.get(parent);
    if (!card) break;
    if (card.State === "done") {
      versions[card.ID] = card.Version;
      names.push(card.Title + " · " + (card.Key || card.ID) + " v" + card.Version);
    }
    parent = card.Parent;
  }
  if (!names.length) return undefined;
  const message = moving ? t(
    "Moving this subtree reopens the following completed tasks. Their previous acceptance becomes historical. Continue?",
    "移动此任务及其子任务会将以下已完成任务恢复为进行中。原验收将失效，历史记录保留。继续吗？",
  ) : t(
    "Adding this task reopens the following completed tasks. Their previous acceptance becomes historical. Continue?",
    "新增任务会将以下已完成任务恢复为进行中。原验收将失效，历史记录保留。继续吗？",
  );
  return confirm([message, ...names].join("\n")) ? versions : null;
}

export const labels: Record<string, string> = {
  todo: t("To do", "待办"),
  backlog: t("Backlog", "待规划"),
  in_progress: t("In progress", "进行中"),
  blocked: t("Blocked", "受阻"),
  done: t("Done", "已完成"),
  cancelled: t("Cancelled", "已取消"),
};
export async function readBoard(
  path: string,
  signal: AbortSignal,
  onUnauthorized: () => void,
) {
  let res = await getResponse(url + path, signal);
  if (res.status === 401 && !signal.aborted) {
    // Retry only a read and only for the same authenticated browser session.
    const session = window.wumodeDrafts.current();
    const check = await getResponse("/owner/sessions", signal);
    if (signal.aborted || session !== window.wumodeDrafts.current()) throw Error("unverified");
    if (check.status === 401) onUnauthorized();
    else {
      if (!session || !check.ok || (await check.json()).current !== session ||
          window.wumodeDrafts.current() !== session || signal.aborted) throw Error("unverified");
      res = await getResponse(url + path, signal);
      if (res.status === 401) throw Error("unverified");
    }
  }
  if (!res.ok) throw Error(String(res.status));
  return await res.json();
}

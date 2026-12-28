import type { Row } from "./assistant-presence";

export type PendingFacts = {
  ID: string; Key: string; Title: string; State: string; Due?: string;
  Question?: boolean; Approval?: boolean; Reason?: string | null; RecoveryDevice?: string; WaitingFor?: string[];
};
type Summary = {p: {ID:string; Name:string}; c: PendingFacts};

export function collect(items: Summary[], presence: Row[] | null, today: string) {
  const keys = new Set(presence?.flatMap(row => row.needs?.map(key => row.project+"/"+key) ?? []));
  return items.flatMap(({p,c}) => {
    if (c.State === "cancelled" || (c.State === "done" && !c.Approval)) return [];
    const key = p.ID+"/"+c.Key;
    const question = presence ? keys.has(key) : !!c.Question;
    const device = c.RecoveryDevice && presence?.find(r => r.project === p.ID && r.device === c.RecoveryDevice);
    const waiting = c.WaitingFor?.length && !c.Reason?.trim() && !c.RecoveryDevice;
    const kind = c.Approval ? 3 : question ? 0
      : c.RecoveryDevice && device && device.online ? 5
      : c.RecoveryDevice ? 1 : waiting ? 4
      : c.State === "blocked" ? 1 : c.Due && c.Due <= today ? 2 : -1;
    return kind < 0 ? [] : [{key,p,c,kind,question,offline:!!device && !device.online}];
  }).sort((a,b) => rank[a.kind]-rank[b.kind] || (a.c.Due||"").localeCompare(b.c.Due||""));
}

const rank = [1,2,3,0,4,5];
export const needsAction = ({kind}: {kind:number}) => kind !== 4 && kind !== 5;

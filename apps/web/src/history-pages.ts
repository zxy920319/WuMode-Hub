import type { Merge } from "./change-timeline";

// Each collection is scoped to one project and one query. Overlapping pages
// can repeat a merge at either end of a business day.
export function appendMerges(previous: Merge[], rows: Merge[]) {
  const unique = new Map(previous.map(row=>[row.id,row]));
  for (const row of rows) {
    if (!row.id || !row.merge || !Number.isFinite(Date.parse(row.merge.merged_at))) throw Error("Invalid merge");
    unique.set(row.id,row);
  }
  return [...unique.values()];
}

export function groupMerges(rows: Merge[], oldest: boolean, format: (iso: string)=>string) {
  const direction = oldest ? 1 : -1;
  const ordered = [...rows].sort((a,b)=> direction *
    (Date.parse(a.merge.merged_at)-Date.parse(b.merge.merged_at)));
  const days = new Map<string, Merge[]>();
  for (const row of ordered) {
    const day = format(row.merge.merged_at);
    if (!days.has(day)) days.set(day,[]);
    days.get(day)!.push(row);
  }
  return [...days];
}

export function changeSearch(value: string) {
  const filter = value.trim();
  if (/^#?\d+$/.test(filter)) return {field:"pr",term:filter.replace(/^#/,"")};
  if (/^[a-z][a-z0-9]+-\d+$/i.test(filter)) return {field:"ticket",term:filter.toUpperCase()};
  return {field:"query",term:filter};
}

export function readableChange(summary: string, linkedTitle?: string) {
  const text = summary?.trim();
  return !text || /^(?:[0-9a-f]{7,64}|[\w]+(?:[._:/-][\w]+)+)$/i.test(text) ? linkedTitle : text;
}

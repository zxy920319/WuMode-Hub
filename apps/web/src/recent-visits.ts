export type Visit = {project:string; ticket:string; at?:number};
const memory=new Map<string,Visit[]>();
const limited=new Set<string>();
const valid=/^[a-f0-9]{8}(?:-[a-f0-9]{4}){3}-[a-f0-9]{12}$/i;

function decode(value:string|null):Visit[] {
  try {
    const data=JSON.parse(value || "[]");
    if (Array.isArray(data)) return data.filter(v=>v && valid.test(v.project) &&
      (v.ticket==="" || valid.test(v.ticket)) && (v.at===undefined || Number.isFinite(v.at)))
      .slice(0,12).map(({project,ticket,at})=>({project,ticket,at}));
  } catch { /* Treat corrupt history as empty. */ }
  return [];
}

// The origin scopes the Hub. Its authenticated workspace session scopes the owner.
// Old tab-only visits have no timestamp and must not be assigned a guessed date.
export function readVisits(session:string,persist:boolean) {
  const key="wu-recent:"+session;
  if (persist && !limited.has(key)) {
    try {
      const raw=localStorage.getItem(key);
      if (raw!==null) return {rows:decode(raw),persistent:true};
      const old=typeof sessionStorage==="undefined"?[]:decode(sessionStorage.getItem(key));
      localStorage.setItem(key,JSON.stringify(old));
      return {rows:old,persistent:true};
    } catch { limited.add(key); }
  }
  try { return {rows:decode(sessionStorage.getItem(key)),persistent:false}; }
  catch { return {rows:memory.get(key) || [],persistent:false}; }
}

export function recordVisit(session:string,project:string,ticket:string,persist:boolean) {
  if (!session || !valid.test(project) || ticket && !valid.test(ticket)) return;
  const key="wu-recent:"+session;
  const {rows,persistent}=readVisits(session,persist);
  const recent=[{project,ticket,at:Date.now()},...rows.filter(v=>v.project!==project || v.ticket!==ticket)].slice(0,12);
  const raw=JSON.stringify(recent);
  if (persistent) {
    try { localStorage.setItem(key,raw); }
    catch { limited.add(key); }
  }
  memory.set(key,recent);
  try {sessionStorage.setItem(key,raw);} catch { /* In-memory only. */ }
}

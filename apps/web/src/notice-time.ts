// Use a UTC timestamp as a calendar coordinate for a local date and time.
// Only the returned instant represents a scheduled delivery.
const day = 86400000;
function wallClock(zone: string) {
  const formatter = new Intl.DateTimeFormat("en-US", {
    timeZone: zone, year:"numeric", month:"numeric", day:"numeric",
    hour:"numeric", minute:"numeric", hourCycle:"h23",
  });
  return (ms:number) => {
    const p = Object.fromEntries(formatter.formatToParts(ms).map(v=>[v.type,Number(v.value)]));
    return Date.UTC(p.year,p.month-1,p.day,p.hour,p.minute);
  };
}
export function nextDigest(minutes:number, zone:string, now=Date.now()) {
  const wall=wallClock(zone);
  const today=Math.floor(wall(now)/day)*day;
  for (const date of [today,today+day]) {
    const target=date+minutes*60000;
    // Test offsets on both sides of any transition. Prefer the earlier
    // occurrence on a fold and shift by the gap for a nonexistent time.
    const candidates=[target-day,target+day].map(t=>target-(wall(t)-t)).sort((a,b)=>a-b);
    const instant=candidates.find(t=>wall(t)===target) ?? candidates[1];
    if(instant>now)return instant;
  }
  throw new RangeError("Invalid digest date");
}
export function localDigest(instant:number, zone:string) {
  return new Date(wallClock(zone)(instant)).toISOString().slice(0,16).replace("T"," ");
}

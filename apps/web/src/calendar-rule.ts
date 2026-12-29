import {t} from "./pwa-language";

// Keep date arithmetic in wall-calendar days. The server validates the
// time zone and expands actual occurrences, including skips and exceptions.
export function simpleDates(start:string,rule:string){
  const first=new Date(start.slice(0,10)+"T12:00Z");
  if(!Number.isFinite(first.getTime()))return [];
  const dates:string[]=[];
  for(let i=1;i<=12&&dates.length<3;i++){
    const d=new Date(first);
    if(rule==="FREQ=MONTHLY"){
      d.setUTCMonth(d.getUTCMonth()+i);
      if(d.getUTCDate()!==first.getUTCDate())continue;
    }else d.setUTCDate(d.getUTCDate()+i*(rule==="FREQ=WEEKLY"?7:1));
    if(d.getUTCFullYear()>9999)break;
    dates.push(d.toISOString().slice(0,10));
  }
  return dates;
}

export function summarizeRule(rule:string,start:string,allDay:boolean){
  if(!start||rule.length>1024)return "";
  const fields=new Map<string,string>();
  for(const part of rule.toUpperCase().replace(/^RRULE:/,"").split(";")){
    const match=/^(FREQ|INTERVAL|BYDAY|COUNT|UNTIL)=([^=]+)$/.exec(part);
    if(!match||fields.has(match[1]))return "";
    fields.set(match[1],match[2]);
  }
  const freq=fields.get("FREQ");
  const unit=freq==="DAILY"?t("day(s)","天"):freq==="WEEKLY"?t("week(s)","周"):freq==="MONTHLY"?t("month(s)","月"):"";
  if(!unit)return "";
  const count=fields.get("COUNT"),until=fields.get("UNTIL"),interval=fields.get("INTERVAL")||"1";
  if(count&&until)return "";
  for(const n of [interval,count])if(n&&(!/^\d+$/.test(n)||+n<1||+n>2147483647))return "";
  const summary=[t("Every ","每 ")+Number(interval)+" "+unit];
  if(fields.has("BYDAY")){
    const d=new Date(start.slice(0,10)+"T12:00Z");
    const day=d.getUTCDate(),last=new Date(Date.UTC(d.getUTCFullYear(),d.getUTCMonth()+1,0)).getUTCDate();
    let matches=false;
    const days=[];
    for(const token of fields.get("BYDAY")!.split(",")){
      const m=/^([+-]?0?[1-5])?(SU|MO|TU|WE|TH|FR|SA)$/.exec(token);
      if(!m||m[1]&&freq!=="MONTHLY")return "";
      const index=["SU","MO","TU","WE","TH","FR","SA"].indexOf(m[2]),nth=Number(m[1]||0);
      if(index===d.getUTCDay()&&(!nth||nth===Math.ceil(day/7)||nth===-Math.ceil((last-day+1)/7)))matches=true;
      days.push((nth?(nth<0?t("Last #","倒数第"):t("#","第"))+Math.abs(nth)+t(" ","个"):"")+t(m[2],"周"+"日一二三四五六"[index]));
    }
    if(!matches)return "";
    summary.push(days.join(", "));
  }
  if(count)summary.push(t("Occurrences ","共 ")+count+t(""," 次"));
  if(until){
    if(!(allDay?/^\d{8}$/:/^\d{8}T\d{6}Z$/).test(until))return "";
    const iso=until.replace(/^(\d{4})(\d\d)(\d\d)/,"$1-$2-$3").replace(/T(\d\d)(\d\d)(\d\d)Z/,"T$1:$2:$3Z");
    const d=new Date(iso);
    if(!Number.isFinite(+d)||d.getUTCFullYear()<1||d.toISOString().replace(".000","").slice(0,iso.length)!==iso)return "";
    summary.push(t("Until ","截至 ")+iso);
  }
  return summary.join(" · ");
}

export const parts = ["mission","audience","outcome","tradeoff","boundary","verification","review"] as const;
export type Part = typeof parts[number];
export type Decision = {
  source: "description"|"suggestion"|"manual"|"unknown";
  state: "pending"|"accept"|"ignore"|"defer";
  text: string;
};
export type Choices = Record<Part, Decision>;
export type Draft = {version:number; request:string; items:Choices};

export function propose(description:string, suggestions:unknown = {}): Choices {
  if(!suggestions || typeof suggestions!=="object" || Array.isArray(suggestions)) throw Error();
  const values=suggestions as Record<string,unknown>;
  if(Object.keys(values).some(key=>!parts.includes(key as Part))) throw Error();
  const choices={} as Choices;
  for(const key of parts) {
    const value=values[key];
    if(value!==undefined && (typeof value!=="string"||!value.trim()||value.length>800)) throw Error();
    const fact=key==="mission"&&description.length<=800?description.trim():"";
    choices[key]={
      text:typeof value==="string"?value:fact,
      source:value?"suggestion":fact?"description":"unknown",
      state:"pending",
    };
  }
  return choices;
}

// Refresh only untouched questions. A rejected or edited item stays put.
export function suggest(current:Choices, raw:string):Choices {
  const values=propose("",JSON.parse(raw));
  const result={...current};
  for(const key of parts) {
    const old=current[key];
    if(values[key].text && old.state==="pending" && !old.text) result[key]=values[key];
  }
  return result;
}

export function preview(items:Choices):string {
  const accepted=(k:Part)=>items[k].state==="accept"?items[k].text.trim():"";
  const rules=parts.slice(3).filter(accepted).map(decision=>({scope:"project",decision,value:accepted(decision)}));
  const guide={
    mission:accepted("mission")||undefined,
    audience:accepted("audience")||undefined,
    objective:accepted("outcome")?{outcome:accepted("outcome")}:undefined,
    rules:rules.length?rules:undefined,
  };
  if(!guide.mission&&!guide.audience&&!guide.objective&&!rules.length)return "";
  const raw=JSON.stringify(guide,null,2);
  if(new TextEncoder().encode(raw).length>8192)throw Error();
  return "```wumode-foundations\n"+raw+"\n```";
}

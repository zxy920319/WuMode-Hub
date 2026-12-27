export type Target = {
  PublicPR?:string;
  Kind:string; Environment:string; Steps?:string[] | null; DeckRelease?:boolean;
  ReleaseVersion?:string; Repository?:number; FullName?:string; Branch?:string;
};
export type Binding = {ID:number; FullName:string; Target:string; Revision:number};
export function sameTarget(a:Target | undefined,b:Target) {
  return !!a && a.Kind===b.Kind && a.Environment===b.Environment &&
    (a.Repository||0)===(b.Repository||0) && (a.FullName||"")===(b.FullName||"") &&
    (a.Branch||"")===(b.Branch||"") && !!a.DeckRelease===!!b.DeckRelease &&
    (a.ReleaseVersion||"")===(b.ReleaseVersion||"") &&
    JSON.stringify(a.Steps||[])===JSON.stringify(b.Steps||[]);
}
export function templateOptions(templates:Record<string,Target>|null, plans:Record<string,{
  Abandoned:boolean; Units:Record<string,{Target:Target; Exception:string; Stage:string}>
}>|null) {
  const options=Object.entries(templates||{}).map(([name,target])=>({name,target,saved:true}));
  for (const plan of Object.values(plans||{})) {
    if (plan.Abandoned) continue;
    for(const [name,unit] of Object.entries(plan.Units||{})){
      if (unit.Exception || unit.Stage!=="delivered" || !unit.Target || unit.Target.PublicPR || templates?.[name]) continue;
      const target = {...unit.Target,DeckRelease:false,ReleaseVersion:""};
      if (!options.some(o=>o.name===name && sameTarget(o.target,target))) options.push({name,target,saved:false});
    }
  }
  return options;
}

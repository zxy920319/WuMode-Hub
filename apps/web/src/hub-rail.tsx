import { Navigation, type Destination } from "./navigation";
import type { Row } from "./assistant-presence";
import {AssistantStatus} from "./assistant-status";
import {Inbox} from "./inbox";

export function HubRail({
  page, csrf, attention,
  project, links, presence,
}: {
  links?:Destination[]; presence?:(rows:Row[]|null)=>void;
  page: "pending" | "home" | "calendar" | "projects" | "ideas" | "waza" | "automation";
  project?: string; csrf?:string; attention?:(n:number)=>void;
}) {
  return <Navigation page={page} project={project} links={links}>
    <AssistantStatus csrf={csrf} onPresence={presence}/>
    {csrf&&<Inbox csrf={csrf} attention={attention}/>}
  </Navigation>;
}

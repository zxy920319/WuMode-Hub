import { Navigation, type Destination } from "./navigation";
import type { Row } from "./assistant-presence";
import {AssistantStatus} from "./assistant-status";
import {Inbox,type NoticeStatus} from "./inbox";

export function HubRail({
  page, csrf, attention,
  project, links, presence, recentBoard,
}: {
  links?:Destination[]; presence?:(rows:Row[]|null)=>void;
  recentBoard?:Destination;
  page: "pending" | "home" | "calendar" | "projects" | "ideas" | "waza" | "automation";
  project?: string; csrf?:string; attention?:(status:NoticeStatus)=>void;
}) {
  return <Navigation page={page} project={project} links={links} recentBoard={recentBoard}>
    <AssistantStatus csrf={csrf} onPresence={presence}/>
    {csrf&&<Inbox csrf={csrf} attention={attention}/>}
  </Navigation>;
}

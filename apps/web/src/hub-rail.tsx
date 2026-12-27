import { Compare, Navigation, type Destination } from "./navigation";
import { modern } from "./experience";
import type { Row } from "./assistant-presence";
import {AssistantStatus} from "./assistant-status";
import { HubIcon } from "./hub-icon";
import { t } from "./pwa-language";
import {Inbox} from "./inbox";
import logo from "./assets/wumode.svg";

export function HubRail({
  page, csrf, attention,
  project, links, presence,
}: {
  links?:Destination[]; presence?:(rows:Row[]|null)=>void;
  page: "pending" | "home" | "calendar" | "projects" | "ideas" | "waza" | "automation";
  project?: string; csrf?:string; attention?:(n:number)=>void;
}) {
  if(modern)return <Navigation page={page} project={project} links={links}>
    <AssistantStatus csrf={csrf} onPresence={presence}/>
    {csrf&&<Inbox csrf={csrf} attention={attention}/>}
  </Navigation>;
  return (
    <div role="navigation" aria-label="WuMode Hub" className="hub-rail">
      <strong className="hub-brand">
        <img src={logo} alt="" />
        <span className="hub-name">WuMode <span>Hub</span></span>
      </strong>
      <a href="#home" aria-current={page === "home" ? "page" : undefined}>
        <HubIcon name="House" />{t("Home", "首页")}
      </a>
      <a href="#projects" aria-current={page==="projects"?"page":undefined}><HubIcon name="Layers" />{t("Projects","项目")}</a>
      <a href="#ideas" aria-current={page==="ideas"?"page":undefined}><HubIcon name="Lightbulb"/>{t("Ideas","想法")}</a>
      <a href="#board?reviews=1"><HubIcon name="AlignLeft"/>{t("Retrospectives","复盘")}</a>
      <a href="#automation" aria-current={page==="automation"?"page":undefined}><HubIcon name="Activity"/>{t("Automation","自动化")}</a>
      <a href="#waza" aria-current={page==="waza"?"page":undefined}><HubIcon name="AlignLeft"/>{t("Waza","招式")}</a>
      <a href={project ? "#board?project=" + project : "#board"}>
        <HubIcon name="Columns3" />{t("Board", "看板")}
      </a>
      <a
        href={project ? "#calendar?project=" + project : "#calendar"}
        aria-current={page === "calendar" ? "page" : undefined}
      >
        <HubIcon name="CalendarDays" />{t("Calendar", "日历")}
      </a>
      <AssistantStatus csrf={csrf}/>
      {csrf&&<Inbox csrf={csrf} attention={attention}/>}
      <a className="hub-account" href="/owner/">
        <HubIcon name="ShieldCheck" />{t("Access management", "访问管理")}
      </a>
      <Compare/>
    </div>
  );
}

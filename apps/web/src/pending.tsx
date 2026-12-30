import { useEffect, useRef, useState } from "react";
import {
  ArrowUpRight,
  ArrowRight,
  TriangleAlert,
  CalendarClock,
  MessageCircleQuestion, Clock3, ShieldCheck, RefreshCw,
} from "lucide-react";
import { AssistantReview } from "./assistant-review";
import { boardRoute } from "./board-route";
import type { Project } from "./board-client";
import type { Row } from "./assistant-presence";
import { t } from "./pwa-language";
import { NoticeSummary,type NoticeStatus } from "./inbox";

import { collect, needsAction } from "./pending-action";
export { collect } from "./pending-action";
const kinds = [
  t("Assistant", "AI 请求"),
  t("Blocked", "受阻"),
  t("Due", "到期"),
  t("Release approval","发布审批"), t("Waiting for dependencies","等待依赖"), t("Automatic recovery","自动恢复"),
];
const icons = [MessageCircleQuestion, TriangleAlert, CalendarClock, ShieldCheck, Clock3, RefreshCw];
export function unresolved(presence:Row[]|null, items:{key:string}[]){
  const seen=new Set(items.map(item=>item.key));
  return (presence||[]).flatMap(r=>(r.needs||[]).flatMap(key=>{
    const id=r.project+"/"+key;
    if(seen.has(id))return [];
    seen.add(id);
    return [{r,key}];
  }));
}
type Item = ReturnType<typeof collect>[number];
export const pendingLink = (item: Item) =>
  "#pending?" + new URLSearchParams({ item: item.key });
export function Caption({ item }: { item: Item }) {
  const Icon = icons[item.kind];
  return (
    <>
      <Icon size={20} aria-hidden />
      <span className="queue-caption" data-action={needsAction(item)}>
        <b>{item.c.Title}</b>
        <small>{item.p.Name} · {item.c.Key}</small>
        <small className="queue-reason">
          <strong>{kinds[item.kind]}</strong>{" "}
          {item.kind === 2 && item.c.Due}
          {item.kind === 1 && (item.c.Reason || t("Needs verification","待核实"))}
          {item.kind === 4 && item.c.WaitingFor?.join(", ")}
          {item.kind === 3 && t("Waiting for you","等你决定")}
        </small>
      </span>
    </>
  );
}
import {ReleaseGroups,useReleases} from "./release-home";
export function Pending({
  revision,
  logout,
  items,
  projects,
  presence,
  csrf,
  failed,
  loading,
  reload,
  notices,
  drafts,
}: {
  revision: number;
  logout: () => void;
  items: Item[];
  projects: Project[];
  presence: Row[] | null;
  csrf: string;
  failed: boolean;
  loading: boolean;
  reload: () => void;
  notices: NoticeStatus;
  drafts: Map<string, string>;
}) {
  const [scope, filter] = useState("");
  const [kind, pick] = useState("");
  const [selected, select] = useState(
    () => new URLSearchParams(location.hash.split("?")[1]).get("item") || "",
  );
  const [listOnly, list] = useState(false);
  const title = useRef<HTMLHeadingElement>(null);
  const filtered = items.filter(
    (x) => (!scope || x.p.ID === scope) && (!kind || String(x.kind) === kind),
  );
  const [held, hold] = useState<Item>();
  const pinned =
    held && projects.some((p) => p.ID === held.p.ID) ? held : undefined;
  const match = filtered.find((x) => x.key === (pinned?.key || selected));
  // A presence refresh may drop the answered question or reclassify it as blocked.
  // Keep the receipt on screen until the owner explicitly advances.
  const current =
    pinned?.kind === 0 && match?.kind !== 0
      ? pinned
      : (match ?? pinned ?? filtered[0]);
  useEffect(() => {
    if (
      !loading &&
      presence &&
      current &&
      (!pinned || pinned.kind !== current.kind)
    )
      hold(current);
  }, [loading, presence, current, pinned]);
  const index = filtered.findIndex((x) => x.key === current?.key);
  const next = filtered.length
    ? filtered[(index + 1) % filtered.length]
    : undefined;
  const missing=unresolved(presence,items).filter(({r})=>
    (!scope || scope===r.project) && (!kind || kind==="0"));
  const releases=useReleases(projects,revision,!failed,logout);
  const batches=kind?[]:releases.needed.filter(g=>!scope||g.project.ID===scope);
  const names=new Map(projects.map(p=>[p.ID,p.Name]));
  presence?.forEach(r=>names.set(r.project,r.name));
  function focusItem() {
    const item=new URLSearchParams(location.hash.split("?")[1]).get("item")||"";
    if(item!==selected){hold(undefined);select(item);list(false)}
  }
  useEffect(()=>{
    window.addEventListener("hashchange",focusItem);
    return ()=>window.removeEventListener("hashchange",focusItem);
  });
  function choose(x?: Item) {
    select(x?.key || "");
    hold(x);
    list(false);
    history.replaceState(history.state, "", x ? pendingLink(x) : "#pending");
    if (x) requestAnimationFrame(() => title.current?.focus());
  }
  return (
    <main className="next-queue">
      <div className="next-heading">
        <h1>{t("Pending", "待处理")}</h1>
        <select
          aria-label={t("Project", "项目范围")}
          value={scope}
          onChange={(e) => {
            filter(e.target.value);
            choose();
          }}
        >
          <option value="">{t("All projects", "全部项目")}</option>
          {[...names].map(([id,name]) => (
            <option key={id} value={id}>
              {name}
            </option>
          ))}
        </select>
        <select
          aria-label={t("Type", "事项类型")}
          value={kind}
          onChange={(e) => {
            pick(e.target.value);
            choose();
          }}
        >
          <option value="">{t("All types", "全部类型")}</option>
          {kinds.map((k, i) => (
            <option key={i} value={i}>
              {k}
            </option>
          ))}
        </select>
      </div>
      <div className="next-context">
        <span>
          {t("Needs my attention", "需要我处理")} · {failed || loading ? "—" : filtered.filter(needsAction).length+missing.length+batches.length}
          {" / "}{t("All matching","符合筛选")} · {failed || loading ? "—" : filtered.length+missing.length+batches.length}
        </span>
        <NoticeSummary status={notices}/>
      </div>
      {releases.error&&!kind&&!failed&&<p role="status">{t("Release data unavailable","发布信息暂不可用")} <button onClick={reload}>{t("Retry releases","重试读取发布")}</button></p>}
      <ReleaseGroups groups={batches}/>
      {scope && <a href={boardRoute(scope,{})}>{t("Project requests, connections and acceptance","项目待决定、连接与验收提醒")}</a>}
      {!presence && (
        <p role="status">
          {t(
            "Assistant status unavailable. Check your devices.",
            "暂未取得助手状态，请核对设备连接。",
          )}
        </p>
      )}
      {missing
        ?.filter(({ r }) => !scope || scope === r.project)
        .map(({ r, key }) => (
          <a
            key={r.project + key}
            className="next-missing"
            href={boardRoute(r.project, { ticket: key })} target="_blank" rel="noopener"
          >
            {r.name} · {key} · {t("Open task", "查看请求")}
          </a>
        ))}
      {failed && (
        <p role="alert">
          {t("Some data could not be loaded", "部分数据未能加载")}{" "}
          <button onClick={reload}>{t("Retry", "重试")}</button>
        </p>
      )}
      {loading ? (
        <p role="status">{t("Loading…", "加载中…")}</p>
      ) : current ? (
        <div className="queue-body" data-list={listOnly && filtered.length > 0}>
          <div className="queue-index">
            {filtered.map((x) => (
              <button
                key={x.key}
                aria-current={x.key === current.key}
                onClick={() => choose(x)}
              >
                <Caption item={x} />
              </button>
            ))}
          </div>
          <article className="queue-detail">
            <div className="next-context">
              {filtered.length > 0 && (
                <button className="queue-back" onClick={() => list(true)}>
                  {t("List", "列表")}
                </button>
              )}
              <small>
                {current.p.Name} · {current.c.Key}
              </small>
              <a
                target="_blank"
                rel="noopener"
                href={boardRoute(current.p.ID, { ticket: current.c.ID })}
              >
                {t("Full task", "完整任务")}
                <ArrowUpRight size={16} />
              </a>
            </div>
            <h2 tabIndex={-1} ref={title}>
              {current.c.Title}
            </h2>
            {current.kind === 3 && <p>{t("Waiting for your decision. Open Delivery on the task to review the release scope.","等你决定是否发布。打开完整任务的「交付」核对范围并处理。")}</p>}
            {current.kind === 4 && <p>{t("Waiting for","等待")} {current.c.WaitingFor?.join(", ")} · {t("Check the linked tasks for progress.","可在完整任务中查看依赖进度。")}</p>}
            {current.kind === 5 && <p>{t("Waiting for the assistant to resume from its checkpoint. No reply needed.","等待助手从检查点自动接续，暂时无需回复。")}</p>}
            {current.kind === 1 && <p>{current.c.Reason || t("No reason recorded.","未记录受阻原因。")}{" "}
              {current.c.WaitingFor?.length ? t("Dependencies","依赖")+" · "+current.c.WaitingFor.join(", ")+" · " : ""}
              {current.offline ? t("Assigned device offline.","执行设备离线。") : t("Open the full task to check recent progress.","打开完整任务查看最近进展。")}
            </p>}
            {(current.kind === 1 || current.kind === 5) && <a href={boardRoute(current.p.ID,{devices:true})} target="_blank" rel="noopener">{t("Check assistant devices","核对助手设备状态")}</a>}
            {current.question ? (
              <AssistantReview
                key={current.key}
                project={current.p.ID}
                ticket={current.c.ID}
                csrf={csrf}
                queueDrafts={drafts}
              />
            ) : current.kind === 2 ? <p>{t("Due ", "截止日期 ") + current.c.Due}</p> : null}
            {next && next.key !== current.key && (
              <button className="queue-next" onClick={() => choose(next)}>
                {t("Next", "下一条")}
                <ArrowRight size={16} />
              </button>
            )}
          </article>
        </div>
      ) : (
        !failed && presence && !missing.length && !batches.length && <div className="queue-empty" role="status">
          {scope || kind ? <>
            <p>{t("No matching tasks", "当前范围没有匹配的任务")}</p>
            <button onClick={()=>{filter("");pick("");choose();}}>{t("Clear filters","清除筛选")}</button>
          </> : <p>{t("Nothing needs your attention","暂无需要你处理的事项")}</p>}
        </div>
      )}
    </main>
  );
}

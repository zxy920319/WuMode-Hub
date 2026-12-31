import { getJSON, loadJSON } from "./get-json";
import { postJSON } from "./post-json";
import { useEffect, useRef, useState } from "react";
import {BatchEditor,BatchReview,type Pinned} from "./release-preview";
import {ReleaseInventory, pendingCount, releaseLabel, type ReleaseTarget} from "./release-inventory";
import { t } from "./pwa-language";
import { type Card, url } from "./board-client";
import { sameTarget, templateOptions, type Binding, type Target } from "./template-options";
const sequences: Record<string, string[]> = {
  service: ["deploy", "verify"],
  install: ["install", "verify"],
  desktop: ["build", "verify"],
  package: ["build", "publish", "verify"],
  site: ["publish", "verify"],
};
type Unit = {
  Step: number;
  Exceptions?: Record<number, string>;
  Target: Target;
  Stage: string;
  Exception: string;
  Version: string;
  Since: string;
  Next: string;
  Reason: string;
  Handler: string;
  Release: string;
  Evidence: string;
};
type Plan = {
  MergeVersion?:string;
  Exclusion?:string;
  ReleaseStatus?:string;
  Verified?: boolean;
  Git: string;
  Units: Record<string, Unit>;
  Reason: string;
  Branch: string;
  Next: string;
  Handler: string;
  Since: string;
  Abandoned: boolean;
};
type Ledger = {
  Inventory?: ReleaseTarget[]|null;
  ProjectStage?:"developing"|"in_use"|"archived";
  ReviewStage?:boolean;
  Repository?: Binding;
  Revision: number;
  Plans: Record<string, Plan>;
  Templates: Record<string, Target>;
  Releases: Record<
    string,
    {
      Preview?:Pinned;Phase?:string;Receipt?:string;Recovery?:string;Digest?:string;
      Artifacts?:string[];Commits?:string[];Previous?:string;
      Product: string;
      Version: string;
      Scope: string;
      Included?:string[];
      Decision: string;
      Tickets: string[];
      Target: Target;
    }
  >;
  History: {
    Actor: string;
    Session: string | null;
    At: string;
    Change: { Tickets?: string[]; Action: string; Reason: string };
  }[];
};
const labels: Record<string, string> = {
  developing: "开发中",
  pr: "待提交 PR",
  merge: "待合并",
  parent: "已合入父分支，待合 main",
  main: "已合入 main",
  blocked: "受阻",
  waiting: "等待",
  deploy: "待部署",
  install: "待安装",
  publish: "待发布",
  verify: "待验证",
  build: "待构建",
  running: "执行中",
  pending: "待授权",
  paused: "已暂缓",
  failed: "交付失败",
  unknown: "待核实",
  rollback: "已回滚",
  reverted: "已撤销",
  excluded: "未包含",
  none: "仅记录合并",
  approved: "已授权",
  delivered: "已交付",
  service: "服务",
  desktop: "桌面应用",
  package: "软件包",
  site: "静态站点",
  custom: "自定义",
  git: "仅 Git 合并",
};
const label = (s: string) => t(s,labels[s] || s);
function stage(u: Unit) {
  if (u.Exception === "waive") return "已豁免";
  if (u.Stage === "delivered")
    return u.Target.Kind === "service"
      ? "已上线"
      : u.Target.Kind === "install"
        ? "已安装并验证"
        : "已交付";
  if (u.Stage === "running" && u.Target.Kind === "service")
    return u.Step === 0 ? "部署中" : "验证中";
  if (u.Stage === "failed" && u.Target.Kind === "service") return "部署失败";
  if (["waiting", "approved"].includes(u.Stage))
    return u.Next === "verify" && u.Target.Kind === "service"
      ? "待生产验证"
      : label(u.Next);
  return label(u.Stage);
}
const outstanding = (u: Unit) =>
  u.Exception !== "waive" && !["none", "delivered"].includes(u.Stage);
function lines(p?: Plan) {
  if (!p || p.Abandoned) return [];
  const a = Object.entries(p.Units || {})
    .filter(([, u]) => outstanding(u))
    .map(([k, u]) => ({
      kind: stage(u),
      text: [
        k,
        u.Version,
        stage(u),
        label(u.Next),
        u.Reason,
        u.Handler || "未分配",
      ]
        .filter(Boolean)
        .join(" · "),
      since: u.Since,
    }));
  if(p.ReleaseStatus==="confirm_target") a.push({kind:"待确认目标",text:"请确认目标环境或说明此版本无需部署的原因",since:p.Since});
  if (p.Git && p.Git !== "main")
    a.unshift({
      kind: label(p.Git),
      text: [label(p.Git), p.Next, p.Reason, p.Handler || "未分配"].join(" · "),
      since: p.Since,
    });
  return a;
}
export function useDelivery(project: string, revision: number, csrf: string) {
  const [data, set] = useState<{ project: string; book: Ledger }>();
  const [error, warn] = useState("");
  const [busy,wait]=useState(false), [receipt,report]=useState("");
  const pending=useRef(new Map<string,string>());
  const [seq, refresh] = useState(0);
  const book = data?.project === project ? data.book : undefined;
  useEffect(() => {
    if (!project) return;
    report('');
    return loadJSON<Ledger>(
      url + "/" + project + "/delivery",
      book => {
        set({ project, book });
        if (!seq) warn("");
      },
      () => warn(t("Could not read delivery records. Refresh to retry.","交付记录读取失败，请刷新")),
    );
  }, [project, revision, seq]);
  async function save(Change: {Action:string;Tickets?:string[];Reason?:string;Product?:string;Release?:string;Stage?:string;[key:string]:unknown}, cards:Card[] = []) {
    if (!book || busy) return;
    const batch=Change.Release?book.Releases?.[Change.Release]:undefined;
    const ids=batch?.Tickets || Change.Tickets || [];
    const key=(id:string)=>{const card=cards.find(c=>c.ID===id);return card?card.Key+" · "+card.Title:id};
    const scope=ids.flatMap(id=>Object.entries(book.Plans?.[id]?.Units||{})
      .filter(([name])=>!Change.Product || name===Change.Product)
      .map(([name,u])=>[key(id),name,u.Target.Environment,u.Version].join(" · ")));
    if(["abandon","defer","waive","decision","no_release"].includes(Change.Action)){
      if(Change.Action!=="decision" && !Change.Reason?.trim()){
        warn(t("A reason is required.","请填写具体原因。"));return;
      }
      const product=batch?.Product || Change.Product;
      const risk=Object.entries(book.Plans||{}).filter(([id,p])=>p.Git==="main" && !ids.includes(id) &&
        (product?p.Units?.[product]:true) && p.Abandoned).map(([id])=>key(id));
      const impact:Record<string,string>={
        no_release:t("No release for this version","仅此版本无需部署")+" · "+String(Change.Version),
        abandon:t("Permanently abandon delivery","永久放弃交付"),
        waive:t("Permanently waive delivery steps","永久豁免交付阶段"),
        defer:t("Allow completion before delivery","允许先完成，稍后交付"),
        decision:Change.Stage==="approved"?t("Authorize this release","授权本批次发布"):Change.Stage==="cancelled"?t("Cancel release","取消发布"):t("Pause release","暂缓发布")
      };
      if(!confirm([impact[Change.Action],batch && [batch.Product,batch.Target.Environment,batch.Version,batch.Scope].join(" · "),
        ...ids.map(key),...scope,Change.Steps && t("Stage index ","阶段索引 ")+String(Change.Steps),
        Change.Reason,t("May also include","可能带入")+" · "+[...new Set([...risk,...(batch?.Included||[]).map(key)])].join(", ")
      ].filter(Boolean).join("\n")))return;
    }
    const previous=pending.current.get(project);
    if(previous && JSON.stringify(JSON.parse(previous).Change)!==JSON.stringify(Change)){
      warn(t("Verify the previous request first.","请先核对上一笔请求。"));return;
    }
    const body=previous||JSON.stringify({Project:project,Request:crypto.randomUUID(),Revision:book.Revision,Change});
    pending.current.set(project,body);
    wait(true);warn("");report("");
    try {
      const read=async()=>{
        const latest = await getJSON<Ledger>(url + "/" + project + "/delivery");
        set({project,book:latest});
        if(latest.Revision===JSON.parse(body).Revision) return false;
        pending.current.delete(project);
        if (Change.Action==="template") {
          const [name,target]=Object.entries(Change.Targets as Record<string,Target>)[0];
          if (sameTarget(latest.Templates?.[name],target) && (latest.Repository?.Revision||0)===Change.BindingRevision) {
            report(t("Saved and checked","已保存并回读")+" · "+[name,label(target.Kind),target.Environment,target.FullName||latest.Repository?.FullName].filter(Boolean).join(" · "));
          } else warn(t("The saved values differ. Check the latest settings before saving again.","回读值与输入不一致，请核对最新配置后再保存。"));
          return true;
        }
        report(t("Ledger changed. Verify the decision in the history.","交付台账已更新，请核对历史与实际决定。"));
        return true;
      };
      if(previous && await read())return;
      const response=await fetch(url+"/delivery",{method:"POST",redirect:"error",
        headers:{"Content-Type":"application/json","X-CSRF-Token":csrf},body}).catch(()=>null);
      if(response && response.status>=400 && response.status<500){
        pending.current.delete(project);
        warn(response.status===403 ? t("Owner permission required.","需要所有者权限。") : response.status===401 ? t("Check your sign-in.","请检查登录状态。") :
          t("Settings changed or invalid. Review the current values and retry.","版本冲突或配置无效，请核对最新配置后重试。"));
        if(response.status===409)refresh(x=>x+1);
        return;
      }
      if(!await read() && pending.current.has(project)) throw Error();
    } catch { warn(t("Unconfirmed. Retry checks the ledger first.","结果未知，重试将先查台账再沿用原请求。")); }
    finally {wait(false)}
  }
  const retry=()=>{
    const body=pending.current.get(project);
    if(body) void save(JSON.parse(body).Change);
  };
  const changes = new Map<string,{name:string;status:string;reason:string;sha:string}[]>();
  for(const row of book?.Inventory||[])for(const m of row.Main||[]){
    if(!m.Ticket)continue;
    const items=changes.get(m.Ticket)||[];
    items.push({name:[row.Product,row.Target.Environment].filter(Boolean).join(" · "),status:m.Status,reason:m.Reason,sha:m.SHA});
    changes.set(m.Ticket,items);
  }
  const plan = (c: Card) => book?.Plans?.[c.ID];
  function badge(c: Card) {
    if (!book) return "";
    const p = plan(c);
    const entries=changes.get(c.ID);
    if(entries?.length) return [...new Set(entries.map(x=>[x.name,book.ProjectStage==="developing"&&["confirm_target","await_batch","waiting"].includes(x.status)?"已合入 main":releaseLabel(x.status)].filter(Boolean).join(" · ")))].join(" / ");
    if (book.ProjectStage==="developing" && !Object.keys(p?.Units||{}).length) return p?.Verified?"已合入 main":"";
    if (!p)
      return c.Type === "code"
        ? c.State === "done"
          ? "历史状态未知"
          : "待判断交付"
        : "";
    if (p.Abandoned) return "已放弃";
    if(p.ReleaseStatus==="owner_no_release")return "已合入 main · 本人确认无需部署";
    if(p.ReleaseStatus==="confirm_target")return label(p.Git)+" · 待确认发布目标";
    if (p.Git === "main" && !Object.keys(p.Units || {}).length)
      return "已合入 main · 待核对交付范围";
    return (
      [
        label(p.Git),
        ...Object.entries(p.Units || {}).map(([k, u]) => k + " · " + stage(u)),
      ]
        .filter(Boolean)
        .join(" / ") || "待核对交付范围"
    );
  }
  async function archive(c: Card) {
    try {
      const res = await postJSON(url + "/edit", csrf, {
        Project: project,
        Request: crypto.randomUUID(),
        ID: c.ID,
        Version: c.Version,
        Archived: !c.Archived,
      });
      if (res.status === 422) {
        warn("暂不能归档 · " + (await res.json()).delivery);
        return false;
      }
      if (!res.ok) throw Error();
      return true;
    } catch {
      warn("未确认归档，请刷新核对");
      return false;
    }
  }
  return {
    project,changes,reload:()=>{warn("");refresh(n=>n+1)},archive, busy, receipt, retry, pending:pending.current.has(project),
    book,
    plan,
    save,
    error,
    badge,
    overview: (c: Card) => {
      const p = plan(c);
      if(changes.has(c.ID))return {title:badge(c),context:label(p?.Git||"")};
      const units = Object.entries(p?.Units || {});
      const unit = units.find(([, u]) => outstanding(u));
      if (!p || p.Abandoned || !unit) return { title: badge(c), context: "" };
      const [product, u] = unit;
      const title = [product, u.Target.Environment, stage(u)].filter(Boolean).join(" · ");
      const context = [
        label(p.Git),
        ...units.filter(([k]) => k !== product).map(([k, value]) => k + " · " + stage(value)),
      ].filter(Boolean).join(" / ");
      return { title, context };
    },
    reason: (c: Card) =>
      lines(plan(c))
        .map((x) => x.text)
        .join(" / "),
  };
}
type Delivery = ReturnType<typeof useDelivery>;
export function DeliverySummary({
  page=false,
  d,
  cards,
  open,
}: {
  d: Delivery;
  cards: Card[];
  page?:boolean;
  open: (c: Card) => void;
}) {
  const [filter, choose] = useState("");
  const [preparing,prepare]=useState<ReleaseTarget|null|undefined>();
  const items = cards
    .map((c) => ({ c, rows: lines(d.plan(c)) }))
    .filter((x) => x.rows.length)
    .map((x) => ({
      ...x,
      at: Math.min(...x.rows.map((r) => Date.parse(r.since))),
    }))
    .sort((a, b) => a.at - b.at);
  const kinds = new Set(items.flatMap((x) => x.rows.map((r) => r.kind)));
  const matches = (kind: string) =>
    items.filter((x) => !kind || x.rows.some((r) => r.kind === kind));
  if (!d.book && d.error) return <details className="delivery-summary" open><summary>交付</summary><DeliveryFeedback d={d}/></details>;
  if (!d.book) return page?<p role="status">{t("Loading delivery records…","交付记录读取中…")}</p>:null;
  const inventory=d.book.Inventory||[];
  return (
    <details className="delivery-summary" key={page?"page":"summary"} open={page||undefined}>
      <summary>
        {d.book.ProjectStage==="developing"?"开发中 · 项目成果":d.book.ProjectStage==="archived"?"已归档 · 交付历史":d.book.ProjectStage==="in_use"?"已投入使用 · 待发布":"待交付"} {inventory.length?(d.book.ProjectStage==="in_use"?pendingCount(inventory):inventory.reduce((n,r)=>n+(r.Main?.length||0),0)):items.length}　
        {[...kinds].map((k) => k + " " + matches(k).length).join(" · ")}
      </summary>
      <DeliveryFeedback d={d}/>
      {d.book.ReviewStage&&<p role="status">{t("Imported history is incomplete. Check running versions.","导入记录不完整，请核对实际运行版本。")}</p>}
      {d.book.ProjectStage==="developing"&&<p>{t("No release configuration needed for development. Configure a target to prepare your first release.","开发时无需配置部署。准备首次发布时再添加目标，验证运行成功后自动转为已投入使用。")}</p>}
      <ReleaseInventory prepare={target=>prepare(target||null)} rows={inventory} project={d.project} stage={d.book.ProjectStage} cards={cards} open={open}/>
      {preparing!==undefined&&d.book.ProjectStage!=="archived"&&<BatchEditor key={d.project+JSON.stringify(preparing?.Target)} rows={inventory} initial={preparing} binding={d.book.Repository} busy={d.busy} project={d.project} cancel={()=>prepare(undefined)} submit={change=>void d.save(change,cards)}/>}
      {!inventory.length && !items.length && !Object.keys(d.book.Releases || {}).length &&
        <p>{t("No delivery plans or releases recorded for this project.", "此项目尚未登记交付批次或待交付计划。")}</p>}
      {Object.entries(d.book.Releases || {}).reverse().map(([id, batch]) =>
        <section key={id}>
          <strong>{batch.Product} · {batch.Version} · {batch.Target.Environment}</strong>
          <p>{batch.Scope} · {labels[batch.Decision] || batch.Decision || t("Awaiting decision","等待决定")}</p>
          {batch.Phase&&<p>{({build:"构建中",test:"测试中",backup:"检查备份",transfer:"传输中",activate:"激活中",verify:"待验证",unknown:"结果未知",delivered:"已交付",failed:"交付失败",rollback:"已回滚"} as Record<string,string>)[batch.Phase]||batch.Phase} · {batch.Digest} · {batch.Receipt} {batch.Recovery}</p>}
          {batch.Preview&&<BatchReview preview={batch.Preview} previous={batch.Previous||""} commits={batch.Commits||[]} artifact={batch.Artifacts?.[0]||""}
            disabled={d.busy} decide={d.book?.ProjectStage!=="archived"&&batch.Decision==="pending"?Stage=>void d.save({Action:"decision",Release:id,Version:batch.Version,Product:batch.Product,Environment:batch.Target.Environment,Scope:batch.Scope,Stage},cards):undefined} />}
          {(batch.Tickets||[]).map(ticket=>{
            const card=cards.find(c=>c.ID===ticket);
            return card ? <button type="button" key={ticket} onClick={()=>open(card)}>{card.Key} · {card.Title}</button> : <small key={ticket}>{ticket} </small>;
          })}
        </section>)}
      {["", ...kinds].map((k) => (
        <button
          type="button"
          key={k}
          aria-pressed={filter === k}
          onClick={() => choose(k)}
        >
          {k || "全部"} {matches(k).length}
        </button>
      ))}
      {matches(kinds.has(filter) ? filter : "").map(({ c, rows, at }, i) => (
        <button
          type="button"
          className="queue-row"
          key={c.ID}
          onClick={() => open(c)}
        >
          {i === 0 ? "最早等待 · " : ""}
          {c.Key} · {c.Title} · {d.plan(c)?.Branch || c.WorkBranch || "—"} ·{" "}
          {Math.max(0, Math.floor((Date.now() - at) / 60000))} 分钟 ·{" "}
          {rows.map((x) => x.text).join(" / ")}
        </button>
      ))}
      {d.book.ProjectStage!=="archived"&&<details className="template-editor">
        <summary>{t("Project delivery templates","项目交付模板")}</summary>
        <p>{t("Just merging code or trying it locally? Skip this step. WuMode checks the project PR and can verify a linked public PR under the same GitHub owner on the same work branch, merged directly to main.",
          "只合并代码或在本机试用，可以跳过。WuMode 会核对项目的 PR。同一 GitHub 账号或组织下，其他公开仓库同名工作分支直接合入 main 的 PR，也能随工单一起核对。")}</p>
        <p>{t("Save a template for repeat installations, releases or other repositories. Saving never starts a release.",
          "需要反复安装、发布或使用其他仓库时，再保存模板。保存不会启动发布。")}</p>
        <TemplateForm d={d} book={d.book}/>
      </details>}
    </details>
  );
}

function TemplateForm({d,book}:{d:Delivery;book:Ledger}) {
  const options=templateOptions(book.Templates,book.Plans);
  const [picked,pick]=useState(()=>options.length===1 ? options[0] : undefined);
  const [kind,chooseKind]=useState(picked?.target.Kind||"git");
  const [binding,bind]=useState(book.Repository);
  const stale=(binding?.Revision||0)!==(book.Repository?.Revision||0);
  const target=picked?.target;
  const [manual,other]=useState(!!target?.Repository);
  const [automatic,auto]=useState(!!target?.DeckRelease);
  const [key,reset]=useState(0);
  return <>
        {binding && <p>{t("Project repository","项目仓库")} · {binding.FullName} → {binding.Target}</p>}
        {stale && <button type="button" onClick={()=>bind(book.Repository)}>
          {t("Repository changed. Use current binding","仓库已变更，使用最新绑定")} · {book.Repository?.FullName||t("Unbound","未绑定")}
        </button>}
        {!!options.length && <label>{t("Start from","选择已有目标")}
          <select value={options.findIndex(o=>o.name===picked?.name && sameTarget(picked?.target,o.target))} onChange={e=>{
            const choice=options[Number(e.target.value)];
            pick(choice); chooseKind(choice?.target.Kind||"git");other(!!choice?.target.Repository);
            auto(!!choice?.target.DeckRelease);reset(x=>x+1);
          }}>
            <option value="-1">{t("New template","新建模板")}</option>
            {options.map(({name,target,saved},i)=><option value={i} key={i}>
              {[name,label(target.Kind),target.Environment,target.FullName||binding?.FullName,target.Branch,saved?t("Saved","已保存"):t("Previously delivered","曾交付")].filter(Boolean).join(" · ")}
            </option>)}
          </select>
        </label>}
        {Object.entries(book.Templates || {}).map(([k, t]) => (
          <p key={k}>
            {k} · {label(t.Kind)} · {t.Environment}{t.DeckRelease && " · Deck → wumode-release.yml · " + (t.ReleaseVersion || "Git SHA")}
          </p>
        ))}
        <form key={key}
          onSubmit={(e) => {
            e.preventDefault();
            const f = new FormData(e.currentTarget);
            const k = String(f.get("product")).trim();
            const Kind = f.get("kind");
            void d.save({
              Action: "template", BindingRevision:binding?.Revision||0,
              Targets: {
                [k]: {
                  Kind,
                  Environment: f.get("env") || "",
                  DeckRelease: f.has("automatic"),
                  ReleaseVersion: f.has("automatic") ? String(f.get("version")).trim() : "",
                  Repository: Number(f.get("repo")),
                  FullName: String(f.get("fullName")||"").trim(),
                  Branch: String(f.get("branch")||"").trim(),
                  Steps:
                    Kind === "custom" ? String(f.get("steps")).split(",").map(x=>x.trim()) : [],
                },
              },
            });
          }}
        >
          <label>{t("Product","交付物名称")}<input required pattern=".*\S.*" defaultValue={picked?.name||""} name="product" placeholder={t("Product","交付物名称")} /></label>
          <label>{t("Template","模板")}<select name="kind" value={kind} onChange={e=>{chooseKind(e.target.value);auto(false)}}>
            {[
              "service",
              "install",
              "desktop",
              "package",
              "site",
              "git",
              "none",
              "custom",
            ].map((k) => (
              <option key={k} value={k}>
                {label(k)}
              </option>
            ))}
          </select></label>
          {kind!=="none" && kind!=="git" && <label>{t("Environment","目标环境或位置")}<input required defaultValue={target?.Environment||""} name="env" placeholder={t("Environment","目标环境或位置")} /></label>}
          {!manual && sequences[kind] && <>
          <label><input type="checkbox" checked={automatic} onChange={e=>auto(e.target.checked)} disabled={manual||!sequences[kind]} name="automatic" />{t("Request a release after a verified Deck PR merge","Deck 核验 PR 合并后申请发布")}</label>
          <label>{t("Optional version, defaults to the merge SHA","可选版本号，默认取合并提交 SHA")}<input disabled={!automatic} defaultValue={target?.ReleaseVersion||""} name="version" maxLength={64} pattern="[a-zA-Z0-9][a-zA-Z0-9._\-]*" placeholder="v1.2.3" /></label>
          <small>{t("One target per project. Requires a local opt-in and batch approval before wumode-release.yml runs. Use a service, package, desktop, install or site template. Save the same product unchecked to disable.",
            "每个项目可选一个服务、包、桌面、安装或站点目标。执行电脑需单独启用，每批授权后才运行 wumode-release.yml。取消勾选并保存同名交付物可停用。")}</small>
          </>}
          <label><input type="checkbox" checked={manual} onChange={e=>{other(e.target.checked);auto(false)}}/>{t("Other repository (advanced)","其他仓库（高级）")}</label>
          <fieldset hidden={!manual} disabled={!manual}>
            <label>{t("GitHub ID","GitHub 数字 ID")}<input required min="1" defaultValue={target?.Repository||""} name="repo" type="number" placeholder={t("GitHub ID","GitHub 数字 ID")} /></label>
            <label>{t("owner/repo","owner/repo")}<input required defaultValue={target?.FullName||""} name="fullName" placeholder={t("owner/repo","owner/repo")} /></label>
            <label>{t("Delivery work branch","交付工作分支")}<input required defaultValue={target?.Branch||""} name="branch" placeholder={t("Delivery work branch","交付工作分支")} /></label>
          </fieldset>
          <label hidden={kind!=="custom"}>{t("Steps separated by commas","自定义阶段，英文逗号分隔")}<input required={kind==="custom"} defaultValue={target?.Steps?.join(",")||""} name="steps" placeholder={t("Steps separated by commas","自定义阶段，英文逗号分隔")} /></label>
          <button disabled={stale||d.busy||d.pending}>{t("Save template","保存模板")}</button>
        </form>
        <DeliveryFeedback d={d}/>
  </>;
}
function DeliveryFeedback({d}:{d:Delivery}){
  return <>
    {d.busy && <p role="status">{t("Checking ledger…","正在核对交付台账…")}</p>}
    {d.error && <p role="alert">{d.error} {!d.pending&&<button type="button" onClick={d.reload}>{t("Retry","重试")}</button>}</p>}
    {d.receipt && <p role="status">{d.receipt}</p>}
    {d.pending && !d.busy && <button type="button" onClick={d.retry}>{t("Verify and retry","核对并重试")}</button>}
  </>;
}
type Exception = { Action:"no_release"|"abandon"|"waive"|"defer"; Product?:string; Version?:string; Steps?:number[]; scope:string };
export function DeliveryDetail({
  projectName,
  d,
  c,
  cards,
  updated,
}: {
  projectName?:string;
  d: Delivery;
  c: Card;
  cards: Card[];
  updated: () => void;
}) {
  const [exception,review]=useState<Exception>();
  const dialog=useRef<HTMLDialogElement>(null);
  useEffect(()=>{
    if(exception)dialog.current?.showModal();
  },[exception]);
  useEffect(()=>{review(undefined)},[c.ID,d.book?.Revision,d.project]);
  const p = d.plan(c);
  const versions=d.changes.get(c.ID)?.map(x=><p key={x.name+x.sha}>{x.name} · {releaseLabel(x.status)} · <code>{x.sha}</code> {x.reason}</p>);
  if(d.book?.ProjectStage==="archived"||(!p&&versions))return <section className="delivery-detail">{versions}{p?.Reason}</section>;
  if (!p)
    return c.State === "done" && c.Type === "code" && d.book ? (
      <details>
        <summary>历史交付状态未知 · 补录证据</summary>
        <form
          onSubmit={(e) => {
            e.preventDefault();
            const f = new FormData(e.currentTarget);
            void d.save({
              Action: "history",
              Tickets: [c.ID],
              Stage: String(f.get("stage")),
              Evidence: f.get("evidence"),
              Next: f.get("next"),
              Branch: c.TargetBranch,
            });
          }}
        >
          <label>{t("Stage","阶段")}<select name="stage">
            <option value="merge">待合并</option>
            <option value="parent">已合父分支</option>
            <option value="main">已合 main</option>
          </select></label>
          <label>{t("Evidence","历史核对依据")}<input name="evidence" required placeholder={t("Evidence","历史核对依据")} /></label>
          <label>{t("Next step","下一步")}<input name="next" required placeholder={t("Next step","下一步")} /></label>
          <button>记录</button>
        </form>
      </details>
    ) : null;
  return (
    <section className="delivery-detail">
      <h3>交付 · {d.badge(c)}</h3>{versions}
      <p>{p.Reason}</p>
      {exception&&<dialog className="delivery-exception" ref={dialog} aria-labelledby="exception-title"
        style={{width:"min(92vw,32rem)",overflowWrap:"anywhere",maxHeight:"85dvh"}}
        onClose={()=>review(undefined)}>
        <form onSubmit={e=>{
          e.preventDefault();
          const Reason=String(new FormData(e.currentTarget).get("reason")||"").trim();
          if(!Reason||d.busy||d.pending)return;
          const {scope,...change}=exception;
          void d.save({...change,Reason,Tickets:[c.ID]},cards);
        }}>
          <h3 id="exception-title">{exception.scope}</h3>
          <p>{t("Project","项目")} · {projectName||d.project}</p>
          <p>{c.Key} · {c.Title}</p>
          <p>{t("Environment / version","环境 / 版本")} · {p.MergeVersion}</p>
          {Object.entries(p.Units||{}).filter(([k])=>!exception.Product||k===exception.Product)
            .map(([k,u])=><p key={k}>{k} · {u.Target.Environment} · {u.Version}</p>)}
          {!Object.keys(p.Units||{}).length&&<p>{t("Environment unconfirmed","环境尚未确认")}</p>}
          <label>{t("Reason","原因")}<textarea autoFocus name="reason" required rows={4} style={{display:"block",width:"100%"}} onChange={e=>e.currentTarget.setCustomValidity(e.target.value.trim()?"":t("Enter a reason","请填写原因"))}/></label>
          <button type="button" onClick={()=>dialog.current?.close()}>{t("Back","返回")}</button>
          <button disabled={d.busy||d.pending}>{t("Review decision","核对并确认")}</button>
        </form>
      </dialog>}
      {p.ReleaseStatus==="await_batch"&&<p>开发与发布分开记录。等待集中发布时请核对下列目标环境与版本。</p>}
      {p.ReleaseStatus==="confirm_target"&&<p>尚未确认运行目标。请在项目交付模板核对目标，或由本人明确记录此版本无需部署。</p>}
      {p.ReleaseStatus==="confirm_target"&&p.Verified&&p.MergeVersion&&<button type="button" disabled={d.busy} onClick={()=>review({Action:"no_release",Version:p.MergeVersion,scope:t("Skip this version only","仅此版本无需部署，后续版本不受影响")})}>{t("No release for this version","仅此版本无需部署")}</button>}
      {c.State === "done" && (
        <button
          type="button"
          onClick={async () => {
            if (await d.archive(c)) updated();
          }}
        >
          {c.Archived ? "恢复已归档票" : "归档已完成票"}
        </button>
      )}
      {!p.Abandoned && c.State === "cancelled" && (
        <button
          onClick={()=>review({Action:"abandon",scope:t("Permanently abandon delivery for this task","永久放弃本任务全部剩余交付")})}
        >
          {t("Abandon delivery","登记永久放弃")}
        </button>
      )}
              <DeliveryFeedback d={d}/>
      {Object.entries(p.Units || {}).map(([k, u]) => {
        const r = d.book?.Releases?.[u.Release];
        return (
          <div key={k}>
            <strong>
              {k} · {u.Version} · {u.Target.Environment} · {stage(u)}
            </strong>
            {u.Target.PublicPR && <p>
              {p.Verified ? t("Merge verified","已核对合并") : t("Awaiting merge verification","等候核对合并")} · {u.Target.PublicPR}
            </p>}
            <p>
              {u.Exception === "defer" ? "先完成，稍后交付 · " : ""}
              {u.Reason} {u.Evidence}
            </p>
            {u.Target.DeckRelease && <div>
              <span>{t("Release step","发布阶段")} · {label(u.Next || u.Stage)}</span>
              {r && <p>{r.Scope}</p>}
              {r && ["failed", "rollback"].includes(u.Stage) && <button type="button" disabled={d.busy}
                onClick={() => void d.save({Action:"request", Product:k, Tickets:[c.ID], Version:u.Version,
                  Release:crypto.randomUUID(), Scope:r.Scope, Reason:"Retry after failed release"}, cards)}>
                {t("Request a new approval for retry","重新申请授权后重试")}</button>}
            </div>}
            {outstanding(u) && (
              <details>
                <summary>{t("Choose steps","选择部分阶段")}</summary>
                {(u.Target.Steps?.length
                  ? u.Target.Steps
                  : sequences[u.Target.Kind] || []
                ).map((s, i) =>
                  i < u.Step ? null : (
                    <div key={i}>
                      {label(s)} {u.Exceptions?.[i]}{" "}
                      {(["waive", "defer"] as const).map((a) => (
                        <button
                          disabled={d.busy} key={a}
                          onClick={()=>review({Action:a,Product:k,Steps:[i],scope:(a==="waive"?t("Waive step","豁免此阶段"):t("Defer step","延期此阶段"))+" · "+label(s)})}
                        >
                          {a === "waive" ? t("Waive step","豁免此阶段") : t("Defer step","延期此阶段")}
                        </button>
                      ))}
                    </div>
                  ),
                )}
              </details>
            )}
            {outstanding(u) &&
              (["waive", "defer"] as const).map((a) => (
                <button
                  disabled={d.busy} key={a}
                  onClick={()=>review({Action:a,Product:k,scope:a==="waive"?t("Permanently waive remaining steps","永久豁免剩余阶段"):t("Defer remaining steps","先完成，稍后交付剩余阶段")})}
                >
                  {a === "waive" ? t("Permanently waive","永久豁免") : t("Defer delivery","先完成，稍后交付")}
                </button>
              ))}
            {r && r.Decision !== "approved" && outstanding(u) && (
              <details>
                <summary>{t("Release authorization","批量发布授权")} · {u.Release}</summary>
                <p>
                  {r.Product} · {r.Version} · {r.Target.Environment} · {r.Scope}
                </p>
                {r.Tickets.map((id) => (
                  <p key={id}>{cards.find((x) => x.ID === id)?.Key || id} · {cards.find((x) => x.ID === id)?.Title}</p>
                ))}
                {Object.entries(d.book?.Plans || {})
                  .filter(
                    ([, v]) => v.Abandoned && v.Git === "main" && v.Units?.[k],
                  )
                  .map(([id]) => (
                    <p key={id}>{t("May include abandoned changes","可能带入已放弃的变更")} · {id}</p>
                  ))}
                {["approved", "paused"].map((Stage) => (
                  <button
                    disabled={d.busy} key={Stage}
                    onClick={() =>
                      void d.save({
                        Action: "decision",
                        Release: u.Release,
                        Stage,
                      },cards)
                    }
                  >
                    {Stage === "approved" ? t("Authorize release","授权本批次") : t("Pause","暂缓")}
                  </button>
                ))}
              </details>
            )}
          </div>
        );
      })}
      <details>
        <summary>交付历史</summary>
        {d.book?.History?.filter((e) => e.Change.Tickets?.includes(c.ID)).map(
          (e, i) => (
            <p key={i}>
              {new Date(e.At).toLocaleString()} ·{" "}
              {e.Change.Action === "verified"
                ? "系统核验"
                : e.Session
                  ? "Agent 报告"
                  : "用户决定"}{" "}
              · {e.Actor} {e.Session} · {JSON.stringify(e.Change)}
            </p>
          ),
        )}
      </details>
    </section>
  );
}

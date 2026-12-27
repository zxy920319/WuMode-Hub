import {SessionObservations} from "./activity-panel";
import {modern} from "./experience";
import {Memory} from "./memory";
import { Modal } from "./modal";
import { FileLibrary } from "./file-library";
import {useLive} from "./live";
import { HubIcon } from "./hub-icon";
import { ProjectRecords } from "./project-records";
import { ProjectCharter } from "./project-charter";
import { suggestProject } from "./project-setup";
import { ProjectChanges } from "./project-changes";
import { useEffect, useRef, useState } from "react";
import { publicationDiff } from "./document-model.js";
import { t } from "./pwa-language";
const base = "/app/board/workspace";
type Project = {
  category?: string;
  background?: string;
  dimming?: number;
  guidance?: { English: string; Chinese: string };
  repository: {
    URL: string;
    Aliases?: string;
    Strategy?: string;
    Branch: string;
    Version: number;
  };
  id: string;
  name: string;
  project_key: string;
  description: string;
  default_ticket_type: string;
  archived: boolean;
  row_version: number;
};
type Revision = {
  revision: number;
  body: string;
  title: string;
  at: string;
  note: string;
  sha256: string;
};
type Doc = {
  id: string;
  kind: string;
  body: string;
  title: string;
  archived: boolean;
  row_version: number;
  published: number | null;
  revisions: Revision[];
};
async function read<T>(path: string): Promise<T> {
  const res = await fetch(base + path, {
    cache: "no-store",
    redirect: "error",
  });
  if (!res.ok) throw Error();
  return res.json();
}
type Report = {
  id: string;
  title: string;
  body: string;
  at: string;
  revision: number;
};
type Activity = {
  sessions: {
    provider: string;
    profile: string;
    started: string;
    ended: string;
    session: string;
    path: string;
    branch: string;
    bound: boolean;
    tickets: string[];
    ticket_keys?: Record<string, string>;
  }[];
  repos: {
    success?: string;
    name: string;
    branch: string;
    method: string;
    revision: number;
  }[];
  reports: Report[];
  feeds: { id: string; at: string }[];
  files: { id: string; type: string; sha: string; size: number }[];
  tools: unknown[];
};
export function WorkspacePanel({
  project,
  csrf,
  close, seed, created, section,
}: {
  section?:string;
  seed?: Pick<Project,"name"|"description"|"category"|"background"|"dimming"|"default_ticket_type">;
  created?:(id:string)=>string|undefined;
  project: string;
  csrf: string;
  close: () => void;
}) {
  const [uncertain,checkProject]=useState('');
  const ref = useRef<HTMLDialogElement>(null);
  const [projects, list] = useState<Project[]>([]),
    [p, select] = useState<Project>(),
    [docs, show] = useState<Doc[]>([]),
    [d, open] = useState<Doc>();
  const [activity, observe] = useState<Activity>(),
    [secret, expose] = useState("");
  const [feedMessage,showFeedMessage]=useState("");
  const [manual,reveal]=useState(false);
  const feedOwner=useRef("");
  const password=useRef<HTMLInputElement>(null);
  function hideFeed(){
    expose(""); reveal(false); showFeedMessage("");
    feedOwner.current="";
  }
  async function copyFeed(){
    if(!secret || !p || p.id!==feedOwner.current) return;
    try {
      await navigator.clipboard.writeText(secret);
      if(feedOwner.current!==p.id) return;
      hideFeed(); showFeedMessage(t("Copied and hidden","已复制并隐藏"));
    } catch {
      if(feedOwner.current!==p.id) return;
      reveal(true);
      showFeedMessage(t("Clipboard unavailable. Copy the selected password, then hide it.","无法访问剪贴板，请手动复制选中的密码后隐藏。"));
      requestAnimationFrame(()=>password.current?.select());
    }
  }
  const histories = new Map<string, Report[]>();
  for (const report of activity?.reports || []) {
    if (!histories.has(report.id)) histories.set(report.id, []);
    histories.get(report.id)!.push(report);
  }
  for (const history of histories.values()) history.sort((a,b) => b.revision - a.revision);
  async function feed(revoke?: string) {
    if (!p || busy || secret) return;
    if(!revoke && !confirm(p.name+" · "+t("Issue an additional read-only password? Existing subscriptions remain active.","生成额外的只读密码？已有订阅继续有效。")))return;
    wait(true);
    hideFeed();
    feedOwner.current=p.id;
    try {
      const res = await fetch("/owner/feeds", {
        method: "POST",
        cache: "no-store",
        redirect: "error",
        headers: { "Content-Type": "application/json", "X-CSRF-Token": csrf },
        body: JSON.stringify(revoke ? { Revoke: revoke } : { Project: p.id }),
      });
      if (!res.ok) throw Error();
      if (!revoke) {
        const value=(await res.json()).token;
        if(feedOwner.current===p.id) expose(value);
      } else showFeedMessage(t("Subscription revoked","已撤销订阅"));
      observe(await read<Activity>("/activity/" + p.id));
    } catch {
      warn(
        t("Reopen to check subscription status.", "请重新打开核对订阅状态。"),
      );
    } finally {
      wait(false);
    }
  }
  const [error, warn] = useState(""),
    [busy, wait] = useState(false),
    [note, change] = useState(""),
    [revision, compare] = useState(0),
    [dirty, mark] = useState(false);
  const [recordEditing, setRecordEditing] = useState(false);
  const discard = () =>
    (!recordEditing && !dirty && !note.trim()) || confirm(t("Discard unsaved changes?", "放弃未保存的修改？"));
  function finishProject(id:string) {
    const destination=created?.(id);
    if(!destination){closePanel();return}
    ref.current?.close();
    // Replace the dialog entry. A queued history.back would undo the new route.
    window.location.replace(destination);
  }
  function closePanel() {
    ref.current?.close();
    if (window.history.state?.workspacePanel) window.history.back();
  }
  const exit = () => {
    if (busy || !discard()) return false;
    closePanel();
    close();
    return true;
  };
  const [updates, background] = useState(0);
  // An unsaved document has no server copy to reconcile yet.
  const paused = !!(busy || dirty || recordEditing || note || revision || !p?.row_version || (d && !d.row_version));
  useLive("projects", () => background(v => v + 1), paused);
  useEffect(() => {
    if (!updates || paused || !p) return;
    let active = true;
    async function reconcile(id: string, doc?: string) {
      const rows = await read<Project[]>("");
      const next = rows.find(x => x.id === id);
      if (!next) throw Error();
      const documents = await read<Doc[]>("/" + id);
      const activity = await read<Activity>("/activity/" + id);
      const detail = doc && documents.some(x => x.id === doc)
        ? (await read<Doc[]>("/" + id + "/" + doc))[0] : undefined;
      if (!active) return;
      list(rows);
      select(next);
      show(documents);
      observe(activity);
      open(detail);
    }
    void reconcile(p.id, d?.id).catch(() => {
      if (active) warn(t("Project refresh failed", "项目刷新失败"));
    });
    return () => { active = false; };
  }, [updates, paused, p?.id, d?.id]);
  async function load(id: string, doc = "") {
    wait(true);
    warn("");
    try {
      hideFeed();
      const rows = await read<Project[]>("");
      const next = id ? rows.find((x) => x.id === id) : seed ? undefined : rows[0];
      if(id&&!next)throw Error("Unavailable project");
      const data = next ? await read<Doc[]>("/" + next.id) : [];
      observe(next ? await read<Activity>("/activity/" + next.id) : undefined);
      list(rows);
      if(seed && !id){
        select({id:crypto.randomUUID(),name:seed.name,project_key:seed.name?suggestProject(seed.name,rows.map(x=>x.project_key)).key:"",
          description:seed.description,category:seed.category,background:seed.background,dimming:seed.dimming,
          default_ticket_type:seed.default_ticket_type,archived:false,row_version:0,
          repository:{URL:"",Branch:"main",Strategy:"merge",Version:0}});
      }else select(next);
      show(data);
      open(
        doc && next && data.some((x) => x.id === doc)
          ? (await read<Doc[]>("/" + next.id + "/" + doc))[0]
          : undefined,
      );
      mark(Boolean(seed?.name && !id));
      change("");
      compare(0);
    } catch {
      warn(
        t(
          "Read failed. Reopen to check before trying again.",
          "读取失败，请重新打开核对后再试。",
        ),
      );
    } finally {
      wait(false);
    }
  }
  const [area, selectArea] = useState(modern ? section || "overview" : "overview");
  const areas = [
    ["overview", t("All","全部")],
    ["about", t("About","关于")],
    ["settings", t("Project settings","项目设置")],
    ["changes", t("Change log","交付记录")],
    ["docs", t("Documents","文档")],
  ];
  function jumpTo(area:string) {
    const target = ref.current?.querySelector<HTMLElement>('[data-area="'+area+'"]');
    if (!target) return;
    if (target instanceof HTMLDetailsElement) target.open = true;
    if (modern) {
      target.tabIndex = -1;
      target.focus({preventScroll:true});
    }
    if (area==="overview") ref.current?.querySelector(".modal-content")?.scrollTo(0,0);
    else target.scrollIntoView({block:"start"});
  }
  useEffect(() => {
    ref.current?.showModal();
    if (!window.history.state?.workspacePanel)
      window.history.pushState({ workspacePanel: true }, "", location.href);
    void load(project);
  }, []);
  // Target the committed project, even when loading finishes before React paints.
  useEffect(() => {
    if (p?.row_version && !d && (modern || section)) jumpTo(modern ? area : section!);
  }, [area, p?.id, d?.id, section]);
  useEffect(() => {
    const origin=location.href, entry=window.history.state;
    const back = () => {
      if (ref.current?.open && !exit())
        window.history.pushState(entry, "", origin);
    };
    window.addEventListener("popstate", back);
    return () => window.removeEventListener("popstate", back);
  });
  useEffect(() => {
    if (!dirty && !recordEditing) return;
    const guard = (e: BeforeUnloadEvent) => {
      e.preventDefault();
      e.returnValue = true;
    };
    window.addEventListener("beforeunload", guard);
    return () => window.removeEventListener("beforeunload", guard);
  }, [dirty, recordEditing]);
  function edit(next: Doc) {
    open(next);
    mark(true);
  }
  function choose(doc?: Doc) {
    if (!discard()) return;
    expose("");
    open(doc);
    change("");
    compare(0);
    mark(false);
    warn("");
  }
  async function verifyProject(id:string) {
    wait(true);
    try {
      const match=(await read<Project[]>("")).find(row=>row.id===id);
      checkProject("");
      if(!match) {
        warn(t("Project not found. Retry with this same ID.","未查到该项目，可沿用当前编号重试。")+" "+id);
        return;
      }
      mark(false);
      if(created){finishProject(id);return}
      await load(id);
    } catch {
      checkProject(id);
      warn(t("Creation unconfirmed. Verify this ID before saving again.","创建结果未知，再次保存前请核对原项目编号。")+" "+id);
    } finally { wait(false) }
  }
  async function save(publish = false, archive = false) {
    if (!p || busy || uncertain) return;
    const body = d
      ? {
          Action: d.kind === "retro" ? "retro" : "document",
          Project: p.id,
          ID: d.id,
          Kind: d.kind,
          Title: d.title,
          Body: d.body,
          Version: d.row_version,
          Note: publish ? note.trim() : "",
          Archived: archive ? !d.archived : d.archived,
        }
      : {
          Action: "project",
          Category: p.category || "",
          Background: p.background || "",
          Dimming: p.dimming || 0,
          Repository: p.repository,
          Project: p.id,
          Key: p.project_key,
          Name: p.name,
          Description: p.description,
          Version: p.row_version,
          Kind: p.default_ticket_type,
          Archived: archive ? !p.archived : p.archived,
        };
    wait(true);
    warn("");
    try {
      const res = await fetch(base, {
        method: "POST",
        cache: "no-store",
        redirect: "error",
        headers: { "Content-Type": "application/json", "X-CSRF-Token": csrf },
        body: JSON.stringify(body),
      });
      if (res.status === 409) {
        const conflict = await res.json().catch(() => null);
        if (Array.isArray(conflict?.affected)) {
          warn(
            t(
              "Review changed requirements for these active tasks before publishing",
              "发布前请复核以下执行中任务的要求变化",
            ) +
              " · " +
              conflict.affected.join(", "),
          );
          return;
        }
        warn(
          t(
            "Check for a newer version, duplicate key, active work or a protected project.",
            "请检查版本冲突、重复编号、执行中的任务或受保护的默认项目。",
          ),
        );
        return;
      }
      if (res.status === 400) {
        warn(
          t("Check the fields and document size.", "请检查字段和文档大小。"),
        );
        return;
      }
      if([401,403].includes(res.status)){warn(t("Not saved. Check project permissions.","未保存，请核对项目权限。"));return}
      if (!res.ok) throw Error();
      if (!p.row_version && created) {finishProject(p.id);return;}
      await load(p.id, d?.id);
    } catch {
      if(!p.row_version && !d){ await verifyProject(p.id);return }
      warn(
        t(
          "Save unconfirmed. Reopen to verify.",
          "保存结果未确认，请重新打开核对。",
        ),
      );
    } finally {
      wait(false);
    }
  }
  const keyError = p && !/^[A-Z][A-Z0-9]{1,15}$/.test(p.project_key)
    ? t("Use 2–16 letters or digits, starting with a letter.", "请输入 2 至 16 位英文字母或数字，首位须为字母。")
    : p && projects.some((x) => x.id !== p.id && x.project_key === p.project_key)
      ? t("This project key is already in use.", "该项目编号已被占用。")
      : "";
  const old = d?.revisions[revision],
    diff = old && d ? publicationDiff(old.body, d.body) : null;
  return (
    <Modal
      dialog={ref}
      className="detail workspace-panel"
      label={t("Projects & documents", "项目与文档")}
      heading={<strong data-area="overview">{t("Projects & documents", "项目与文档")}{modern && p?.row_version ? " · "+p.name : ""}</strong>}
      busy={busy}
      onDismiss={exit}
    >
      {modern && !!p?.row_version && !d && <nav className="workspace-jumps" aria-label={t("Project navigation","项目导航")}>
        {areas.map(([id,label])=><button type="button" key={id} aria-pressed={id===area}
          onClick={()=>{
            if (area === id) jumpTo(id);
            else selectArea(id);
          }}>{label}</button>)}
      </nav>}
      {error && <p role="alert">{error}</p>}
      {uncertain && <button disabled={busy} onClick={()=>verifyProject(uncertain)}>{t("Check project ID","核对原项目编号")} · {uncertain}</button>}
      <fieldset disabled={busy || !!uncertain} data-panel={modern && p?.row_version && !d ? area : undefined}>
        <select
          aria-label={t("Manage project", "管理项目")}
          value={p?.id || ""}
          onChange={(e) => {
            const id=e.target.value;
            e.currentTarget.value=p?.id || "";
            if(discard())void load(id);
          }}
        >
          {!p?.row_version && (
            <option value={p?.id}>{t("New project", "新建项目")}</option>
          )}
          {projects.map((x) => (
            <option key={x.id} value={x.id}>
              {x.archived ? t("Archived · ", "已归档 · ") : ""}
              {x.category ? x.category + " · " : ""}
              {x.project_key} · {x.name}
            </option>
          ))}
        </select>
        <button
          onClick={() => {
            if (!discard()) return;
            select({
              id: crypto.randomUUID(),
              name: "",
              project_key: "",
              default_ticket_type: "general",
              description: "",
              row_version: 0,
              repository: {
                URL: "",
                Branch: "main",
                Strategy: "merge",
                Version: 0,
              },
              archived: false,
            });
            open(undefined);
            show([]);
            mark(false);
          }}
        >
          <HubIcon name="Plus" /> {t("New project", "新建项目")}
        </button>
        {p &&
          (!d ? (
            <>
              {!p.row_version && (
                <label>
                  {t("Start with one sentence", "用一句话介绍你的想法")}
                  <textarea
                    value={p.description}
                    onChange={(e) => {
                      const idea = e.target.value,
                        keys = projects.map((x) => x.project_key),
                        old = suggestProject(p.description, keys),
                        next = suggestProject(idea, keys);
                      select({
                        ...p,
                        description: idea,
                        name:
                          !p.name || p.name === old.name ? next.name : p.name,
                        project_key:
                          !p.project_key || p.project_key === old.key
                            ? next.key
                            : p.project_key,
                      });
                      mark(true);
                    }}
                  />
                </label>
              )}
              {!!p.row_version && (
                <>
                  <h3>{p.name}</h3>
                  {!p.archived && (
                    <> <Memory compact key={"mem"+p.id} project={p.id} csrf={csrf}/> <ProjectCharter
                      key={p.id}
                      project={p.id}
                      projects={projects}
                      csrf={csrf}
                    /></>
                  )}
                  <p>{p.description || t("Goal not recorded", "目标未记录")}</p>
                  {p.guidance && (
                    <details>
                      <summary>{t("Suggested checks", "建议验证步骤")}</summary>
                      <p>{t(p.guidance.English, p.guidance.Chinese)}</p>
                      <small>
                        {t(
                          "Follow project permissions and required checks.",
                          "仍需遵守项目授权和必需检查。",
                        )}
                      </small>
                    </details>
                  )}
                </>
              )}
              {!!p.row_version && (
                <ProjectChanges
                  key={p.id}
                  project={p.id}
                  csrf={csrf}
                  repository={activity?.repos[0]?.name}
                  lastSync={activity?.repos[0]?.success}
                  onBound={() => void load(p.id)}
                  onSpec={(title, url, id) => {
                    change("");
                    compare(0);
                    hideFeed();
                    warn("");
                    edit({
                      id: crypto.randomUUID(),
                      kind: "spec",
                      title: title.slice(0, 180),
                      body: [
                        t("## Existing delivery", "## 已有成果"),
                        url,
                        "#board?project=" + p.id + "&change=" + id,
                        "",
                        t("## Remaining work", "## 后续工作"),
                        "",
                        t("## Acceptance criteria", "## 验收条件"),
                        "",
                      ].join("\n"),
                      archived: false,
                      row_version: 0,
                      published: null,
                      revisions: [],
                    });
                  }}
                  disabled={dirty}
                  archived={p.archived}
                />
              )}
              {!!p.row_version && (
                <details data-area="about">
                  <summary>{t("About this project", "关于此项目")}</summary>
                  <h3>{p.name} · {p.project_key}</h3>
                  <strong>{t("Description and goal", "项目描述与目标")}</strong>
                  <p style={{whiteSpace: "pre-wrap", overflowWrap: "anywhere"}}>
                    {p.description || t("No description yet", "尚未填写项目描述")}
                  </p>
                  {p.category && <p>{t("Category", "分类")} · {p.category}</p>}
                  {p.repository.URL && <p>{p.repository.URL} · {p.repository.Branch}</p>}
                </details>
              )}
              <div className="project-fields">
              {modern && !!p.row_version && <h3 data-area="settings"><HubIcon name="SlidersHorizontal" />{t("Project settings","项目设置")}</h3>}
              <label className="full-field">
                {t("Project key", "项目编号")}
                <input
                  aria-invalid={!!keyError}
                  aria-describedby="project-key-help"
                  maxLength={16}
                  placeholder="HUB"
                  value={p.project_key}
                  onChange={(e) => {
                    select({ ...p, project_key: e.target.value.toUpperCase() });
                    mark(true);
                  }}
                />
              </label>
              <small id="project-key-help">
                {keyError || (p.row_version
                  ? t("Only new tickets use the new prefix. Existing keys stay the same and numbering continues.", "仅新任务使用新前缀，已有任务编号不变，序号继续递增。")
                  : t("This key is the ticket prefix.", "项目编号将用作任务编号前缀。"))}
              </small>
              <label>
                <span data-area={modern?undefined:"settings"}>{t("Project name", "项目名称")}</span>
                <input
                  maxLength={200}
                  value={p.name}
                  onChange={(e) => {
                    select({ ...p, name: e.target.value });
                    mark(true);
                  }}
                />
              </label>
              <label>
                {t("Project category", "项目分类")}
                <input
                  value={p.category || ""}
                  maxLength={80}
                  onChange={(e) => {
                    select({ ...p, category: e.target.value });
                    mark(true);
                  }}
                />
              </label>
              {modern && <h4>{t("Appearance","外观")}</h4>}
              <label>
                {t("Board background", "看板背景")}
                <select
                  value={
                    p.background?.startsWith("data:")
                      ? "photo"
                      : p.background || ""
                  }
                  onChange={(e) => {
                    select({ ...p, background: e.target.value });
                    mark(true);
                  }}
                >
                  <option value="">{t("Default", "默认")}</option>
                  <option value="mist">{t("Mist", "薄雾")}</option>
                  <option value="forest">{t("Forest", "森林")}</option>
                  <option value="dusk">{t("Dusk", "黄昏")}</option>
                  {p.background?.startsWith("data:") && (
                    <option value="photo">{t("Photo", "照片")}</option>
                  )}
                </select>
              </label>
              <label>
                {t(
                  "Background photo · PNG or JPEG up to 760 KiB",
                  "背景照片 · PNG 或 JPEG，上限 760 KiB",
                )}
                <input
                  type="file"
                  accept="image/png,image/jpeg"
                  onChange={(e) => {
                    const file = e.target.files?.[0];
                    if (!file) return;
                    if (file.size > 760 * 1024) {
                      warn(t("Photo too large", "照片过大"));
                      return;
                    }
                    const reader = new FileReader();
                    reader.onload = () => {
                      select((old) =>
                        old?.id === p.id
                          ? { ...old, background: String(reader.result) }
                          : old,
                      );
                      mark(true);
                    };
                    reader.readAsDataURL(file);
                  }}
                />
              </label>
              <label className="full-field">
                {t("Dimming", "暗度")} · {p.dimming || 0}%
                <input
                  type="range"
                  min="0"
                  max="90"
                  value={p.dimming || 0}
                  onChange={(e) => {
                    select({ ...p, dimming: Number(e.target.value) });
                    mark(true);
                  }}
                />
              </label>
              {modern && !p.row_version && !p.repository.URL && <p className="full-field">{t("No repository needed. Save now to record work in Hub. You can connect tools later.","只记录工作？直接保存即可。仓库、电脑和 Agent 授权都可以稍后设置。")}</p>}
              {modern && <h4>{t("Repository (optional)","代码仓库（可选）")}</h4>}
              <label className="full-field">
                {t("Primary repository URL", "主仓库地址")}
                <input
                  value={p.repository.URL}
                  placeholder="https://github.com/owner/repo.git"
                  maxLength={2048}
                  spellCheck={false}
                  onChange={(e) => {
                    select({
                      ...p,
                      repository: {
                        ...p.repository,
                        URL: e.target.value.trim(),
                      },
                    });
                    mark(true);
                  }}
                />
              </label>
              <small>
                {t(
                  "Optional HTTPS or SSH address. Changing it pauses GitHub sync until reconnected.",
                  "可选填 HTTPS 或 SSH 地址。更换地址后需重新连接 GitHub 才会继续同步。",
                )}
              </small>
              <label>
                {t("Integration branch", "整合分支")}
                <input
                  value={p.repository.Branch}
                  required
                  spellCheck={false}
                  onChange={(e) => {
                    select({
                      ...p,
                      repository: { ...p.repository, Branch: e.target.value },
                    });
                    mark(true);
                  }}
                />
              </label>
              <label>
                {t(
                  "Repository aliases (comma separated)",
                  "仓库别名（用英文逗号分隔）",
                )}
                <input
                  value={p.repository.Aliases || ""}
                  maxLength={512}
                  onChange={(e) => {
                    select({
                      ...p,
                      repository: { ...p.repository, Aliases: e.target.value },
                    });
                    mark(true);
                  }}
                />
              </label>
              <label>
                {t("Preferred merge method", "首选合并策略")}
                <select
                  value={p.repository.Strategy || "merge"}
                  onChange={(e) => {
                    select({
                      ...p,
                      repository: { ...p.repository, Strategy: e.target.value },
                    });
                    mark(true);
                  }}
                >
                  <option value="merge">Merge commit</option>
                  <option value="squash">Squash</option>
                  <option value="rebase">Rebase</option>
                </select>
              </label>
              {!!p.row_version && (
                <label>
                  {t("Description", "描述")}
                  <textarea
                    value={p.description}
                    onChange={(e) => {
                      select({ ...p, description: e.target.value });
                      mark(true);
                    }}
                  />
                </label>
              )}
              <label>
                {t("Default type", "默认类型")}
                <select
                  value={p.default_ticket_type}
                  onChange={(e) => {
                    select({ ...p, default_ticket_type: e.target.value });
                    mark(true);
                  }}
                >
                  <option value="general">{t("General", "普通")}</option>
                  <option value="code">{t("Code", "代码")}</option>
                </select>
              </label>
              <button
                className="primary"
                disabled={
                  !dirty || !p.name.trim() || !!keyError
                }
                onClick={() => save()}
              >
                {t("Save project", "保存项目")}
              </button>
              {!!p.row_version && (
                <>
                  <button
                    disabled={dirty}
                    onClick={() => {
                      if (
                        confirm(
                          p.name +
                            " · " +
                            (p.archived
                              ? t("Restore?", "恢复？")
                              : t("Archive?", "归档？")),
                        )
                      )
                        void save(false, true);
                    }}
                  >
                    {p.archived
                      ? t("Restore project", "恢复项目")
                      : t("Archive project", "归档项目")}
                  </button>
                </>
              )}
              </div>
              {!!p.row_version && (
                <>
                  {activity && (
                    <>
                      <details data-area="activity">
                        <summary>
                          {t("Agents & checkouts", "Agent 与工作区")} ·{" "}
                          {activity.sessions.length}
                        </summary>
                        {!!activity.sessions.length && <SessionObservations project={p.id}>{label=>activity.sessions.map((x) => (
                          <article key={x.session}>
                            <strong>
                              {x.provider} · {x.profile}
                            </strong>
                            <p>
                              {x.bound
                                ? t("Bound", "已绑定")
                                : t("Unbound", "未绑定")} · {label(x.session,!!x.ended)}<br/>
                              {t("Started","开始")}
                              · {new Date(x.started).toLocaleString()}
                            </p>
                            <code>{x.session}</code>
                            <p>
                              {x.path} · {x.branch}
                            </p>
                            {x.tickets.map((id) => (
                              <a
                                key={id}
                                href={
                                  "/app/#board?project=" +
                                  p.id +
                                  "&ticket=" +
                                  id
                                }
                                target="_blank"
                                rel="noopener"
                              >
                                {x.ticket_keys?.[id] || id}
                              </a>
                            ))}
                          </article>
                        ))}</SessionObservations>}
                      </details>
                      <details>
                        <summary>
                          {t("Repositories & tools", "仓库与工具")}
                        </summary>
                        {activity.repos.map((r) => (
                          <p key={r.revision}>
                            v{r.revision} · {r.name} · {r.branch} · {r.method}
                          </p>
                        ))}
                        {!activity.repos.length && (
                          <p>{t("No repository binding", "尚无仓库绑定")}</p>
                        )}
                        <pre>
                          {JSON.stringify(
                            activity.tools.filter(Boolean),
                            null,
                            2,
                          )}
                        </pre>
                      </details>
                      <details>
                        <summary>
                          {t("Imported files", "历史附件")} ·{" "}
                          {activity.files.length}
                        </summary>
                        {activity.files.map((file) => (
                          <p key={file.id}>
                            <a
                              href={base + "/file/" + p.id + "/" + file.id}
                              download
                            >
                              {file.type} · {file.size} B
                            </a>
                            <small>{file.sha}</small>
                          </p>
                        ))}
                      </details>
                      <details>
                        <summary>
                          {t("Calendar subscriptions", "日历订阅")} ·{" "}
                          {activity.feeds.length}
                        </summary>
                        <p>
                          <strong>{p.name}</strong> · {t("Read-only project calendar. Use Basic authentication in your calendar client. No automatic expiry. New passwords do not revoke old ones. Revoke each separately to stop future reads. Never put passwords in links.","仅可读取本项目日历。请在日历客户端使用 Basic 认证。无自动到期时间，新增密码不替换旧密码，逐个撤销可停止后续读取。请勿把密码放进链接。")}<br/>
                          {location.origin}/feeds/calendar.ics ·{" "}
                          {t("Basic username", "Basic 用户名")} wumode
                        </p>
                        <button
                          disabled={p.archived || dirty || !!secret}
                          onClick={() => feed()}
                        >
                          {t(
                            "Issue project calendar password",
                            "生成项目日历订阅密码",
                          )}
                        </button>
                        {feedMessage && <p role="status">{feedMessage}</p>}
                        {secret && feedOwner.current===p.id && (
                          <label>
                            {t(
                              "Copy now. Only shown once.",
                              "仅显示一次，请立即复制。",
                            )}
                            <input
                              type={manual?"text":"password"} ref={password} autoComplete="off"
                              readOnly
                              value={secret}
                              onFocus={(e) => e.target.select()}
                            />
                            <button type="button" onClick={copyFeed}>{t("Copy and hide","复制并隐藏")}</button>
                            <button type="button" onClick={()=>{reveal(!manual);password.current?.select()}}>{manual?t("Mask","遮盖"):t("Show for manual copy","显示以手动复制")}</button>
                            <button type="button" onClick={hideFeed}>{t("Done and hide","完成并隐藏")}</button>
                          </label>
                        )}
                        {activity.feeds.map((x) => (
                          <p key={x.id}>
                            {new Date(x.at).toLocaleString()} ·{" "}
                            {x.id.slice(0, 8)}{" "}
                            <button disabled={!!secret}
                              onClick={() => {
                                if (
                                  confirm(
                                    p.name+" · "+x.id.slice(0,8)+" · "+t("Revoke and stop future sync?", "撤销此订阅并停止后续同步？"),
                                  )
                                )
                                  void feed(x.id);
                              }}
                            >
                              {t("Revoke", "撤销")}
                            </button>
                          </p>
                        ))}
                      </details>
                      <details>
                        <summary>
                          {t("Retrospectives", "复盘")} ·{" "}
                          {histories.size}
                        </summary>
                        <button
                          disabled={dirty || p.archived}
                          onClick={() =>
                            choose({
                              id: crypto.randomUUID(),
                              title: "",
                              body: "",
                              kind: "retro",
                              row_version: 0,
                              published: null,
                              archived: false,
                              revisions: [],
                            })
                          }
                        >
                          {t("New retrospective", "新建复盘")}
                        </button>
                        {[...histories.values()].map(([r, ...older]) => (
                          <details key={r.id + r.revision}>
                            <summary>
                              {r.title} · v{r.revision} ·{" "}
                              {new Date(r.at).toLocaleDateString()}
                            </summary>
                            <pre>{r.body}</pre>
                            {older.map(v => (
                              <details key={v.revision}>
                                <summary>{v.title} · v{v.revision}</summary>
                                <pre>{v.body}</pre>
                              </details>
                            ))}
                            <button
                              disabled={dirty || p.archived}
                              onClick={() =>
                                choose({
                                  id: r.id,
                                  title: r.title,
                                  body: r.body,
                                  kind: "retro",
                                  row_version: r.revision,
                                  published: null,
                                  archived: false,
                                  revisions: [],
                                })
                              }
                            >
                              {t("Revise", "修订")}
                            </button>
                          </details>
                        ))}
                      </details>
                    </>
                  )}
                  <ProjectRecords
                    onEditing={setRecordEditing}
                    key={p.id}
                    project={p.id}
                    csrf={csrf}
                    reports={activity?.reports || []}
                    disabled={p.archived || dirty}
                  />
                  <h3 data-area="docs">Instructions · Specs</h3>
                  {docs.map((doc) => (
                    <button
                      key={doc.id}
                      disabled={dirty}
                      onClick={async () => {
                        if (busy) return;
                        wait(true);
                        try {
                          const [detail] = await read<Doc[]>(
                            "/" + p.id + "/" + doc.id,
                          );
                          if (!detail) throw Error();
                          choose(detail);
                        } catch {
                          warn(t("Could not load document", "文档读取失败"));
                        } finally {
                          wait(false);
                        }
                      }}
                    >
                      {doc.archived ? t("Archived · ", "已归档 · ") : ""}
                      {doc.title || "Instructions"} ·{" "}
                      {doc.published ? "v" + doc.published : t("Draft", "草稿")}
                    </button>
                  ))}
                  {!p.archived &&
                    ["instruction", "spec"]
                      .filter(
                        (k) => k === "spec" || !docs.some((x) => x.kind === k),
                      )
                      .map((k) => (
                        <button
                          key={k}
                          disabled={dirty}
                          onClick={() =>
                            choose({
                              id: crypto.randomUUID(),
                              title: "",
                              body: "",
                              kind: k,
                              row_version: 0,
                              published: null,
                              archived: false,
                              revisions: [],
                            })
                          }
                        >
                          <HubIcon name="Plus" /> {k === "spec" ? "Spec" : "Instructions"}
                        </button>
                      ))}
                </>
              )}
            </>
          ) : (
            <>
              <button onClick={() => choose()}><HubIcon name="ArrowLeft" /> {p.name}</button>
              {d.kind !== "instruction" ? (
                <label>
                  {d.kind === "retro"
                    ? t("Report title", "复盘标题")
                    : t("Spec title", "规格标题")}
                  <input
                    maxLength={200}
                    value={d.title}
                    onChange={(e) => edit({ ...d, title: e.target.value })}
                  />
                </label>
              ) : (
                <strong>Instructions</strong>
              )}
              <label>
                {t("Markdown source", "Markdown 正文")}
                <textarea
                  rows={12}
                  value={d.body}
                  onChange={(e) => edit({ ...d, body: e.target.value })}
                />
              </label>
              <input
                aria-label={t("Import Markdown", "导入 Markdown")}
                type="file"
                accept=".md,.txt"
                onChange={async (e) => {
                  const file = e.target.files?.[0];
                  e.target.value = "";
                  if (!file) return;
                  if (file.size > 1048576) {
                    warn(t("Maximum 1 MiB", "最大 1 MiB"));
                    return;
                  }
                  wait(true);
                  try {
                    const body = await file.text();
                    if (d.body && d.body !== body && !confirm(t(
                      "Replace the current Markdown with ", "用以下文件替换当前 Markdown 正文？\n"
                    ) + file.name)) return;
                    edit({ ...d, body });
                  } catch {
                    warn(t("Import failed. Original text kept.", "导入失败，原正文已保留。"));
                  } finally {
                    wait(false);
                  }
                }}
              />
              <button
                disabled={!dirty || p.archived || d.archived}
                onClick={() => save()}
              >
                {d.kind === "retro"
                  ? t("Record revision", "记录复盘版本")
                  : t("Save draft", "保存草稿")}
              </button>
              {d.kind !== "retro" && (
                <>
                  <label>
                    {(d.kind === "spec" || d.kind === "instruction") && (
                      <small>
                        {t("UTF-8 bytes", "正文 UTF-8 字节数")} {new TextEncoder().encode(d.body).length}
                        {t(". Task snapshots above 512 KiB including inherited documents use versioned references. Agents read the full text in pages.", "。任务快照含祖先文档，超过 512 KiB 时改用固定版本引用，Agent 分段读取全文。")}
                      </small>
                    )}
                    {t("Change note", "修改原因")}
                    <input
                      value={note}
                      onChange={(e) => change(e.target.value)}
                    />
                  </label>
                  <button
                    className="primary"
                    disabled={
                      p.archived || d.archived || !note.trim() || !d.body.trim()
                    }
                    onClick={() => save(true)}
                  >
                    {t("Publish version", "发布版本")}
                  </button>
                </>
              )}
              {d.kind === "spec" && !!d.row_version && p && <FileLibrary project={p.id} csrf={csrf} target={d.id} kind="spec" />}
              {d.kind === "spec" && !!d.row_version && (
                <button
                  disabled={dirty || p.archived}
                  onClick={() => save(false, true)}
                >
                  {d.archived
                    ? t("Restore spec", "恢复规格")
                    : t("Archive spec", "归档规格")}
                </button>
              )}
              {old && diff && (
                <>
                  <select
                    aria-label={t("Revision", "版本")}
                    value={revision}
                    onChange={(e) => compare(Number(e.target.value))}
                  >
                    {d.revisions.map((v, i) => (
                      <option key={i} value={i}>
                        v{v.revision} · {new Date(v.at).toLocaleDateString()} ·{" "}
                        {v.note}
                      </option>
                    ))}
                  </select>
                  <details>
                    <summary>{t("Published text", "已发布正文")}</summary>
                    <pre>{old.body}</pre>
                    <small>{old.sha256}</small>
                  </details>
                  <button
                    onClick={() =>
                      edit({ ...d, body: old.body, title: old.title })
                    }
                  >
                    {t("Use as draft", "恢复为草稿")}
                  </button>
                  <pre>
                    <del>{diff.removed.join("\n")}</del>
                    {"\n"}
                    <ins>{diff.added.join("\n")}</ins>
                  </pre>
                </>
              )}
            </>
          ))}
      </fieldset>
    </Modal>
  );
}

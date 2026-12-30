import { SpecArchive } from "./spec-archive";
import { DocumentPreview } from "./document-preview";
import { FoundationEditor } from "./foundation-editor";
import {useDraftGuard} from "./use-draft-guard";
import { Image } from "lucide-react";
import "./workspace-panel.css";
import { getJSON } from "./get-json";
import { postJSON } from "./post-json";
import { AgentCheckouts, RepositoryTools, ImportedFiles } from "./workspace-activity";
import {Memory} from "./memory";
import {WishPicker,WishSetupReview, type WishSetup, incompleteWish} from "./project-wish";
import { MemorySpaces, SpacePicker, type SpaceSetup } from "./memory-spaces";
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
  setup?:SpaceSetup;
  wish?:WishSetup;
  targetSpace?:string;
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

type DraftCopy = Pick<Doc, "title" | "body">;
type RestoreStep = { before: DraftCopy; after: DraftCopy; wasDirty: boolean };

// Scoped to the open document version. No draft text goes to persistent storage.
function RestoreDraft({ doc, version, dirty, replace }: {
  doc: Doc;
  version: Revision;
  dirty: boolean;
  replace: (value: DraftCopy, dirty: boolean) => void;
}) {
  const dialog = useRef<HTMLDialogElement>(null);
  const [steps, setSteps] = useState<RestoreStep[]>([]);
  const [previewMode, setPreviewMode] = useState<"restore" | "undo">();
  const undoing = previewMode === "undo";
  const restoreButton = useRef<HTMLButtonElement>(null);
  const undoButton = useRef<HTMLButtonElement>(null);
  const last = steps.at(-1);
  const target = undoing && last ? last.before : version;
  const heading = undoing
    ? t("Return to the previous draft", "取回上一个草稿")
    : t(`Restore v${version.revision} as draft`, `恢复 v${version.revision} 为草稿`);
  const changes = previewMode && publicationDiff(doc.body, target.body);
  useEffect(() => {
    if (previewMode) dialog.current?.showModal();
  }, [previewMode]);
  function close() {
    dialog.current?.close();
    setPreviewMode(undefined);
  }
  function apply() {
    const before = { title: doc.title, body: doc.body };
    const after = { title: target.title, body: target.body };
    setSteps([...steps, { before, after, wasDirty: dirty }]);
    replace(after, true);
    close();
    requestAnimationFrame(() => undoButton.current?.focus());
  }
  function undo(step: RestoreStep) {
    if (doc.title !== step.after.title || doc.body !== step.after.body) {
      // The user edited the restored copy. Protect these new edits as well.
      setPreviewMode("undo");
      return;
    }
    replace(step.before, step.wasDirty);
    setSteps(steps.slice(0, -1));
    requestAnimationFrame(() => (undoButton.current ?? restoreButton.current)?.focus());
  }
  return (
    <>
      <button ref={restoreButton} type="button" onClick={() => setPreviewMode("restore")}
        disabled={doc.title === version.title && doc.body === version.body}>
        {t("Use as draft", "恢复为草稿")}
      </button>
      {last && <div className="restore-notice">
        <span role="status">{t("Draft replaced. Copy kept until saved or discarded.", "已替换草稿。保存或放弃前可取回副本。")}</span>
        <button ref={undoButton} type="button" onClick={() => undo(last)}>{t("Undo restore", "撤销恢复")}</button>
      </div>}
      {changes && <Modal dialog={dialog} className="restore-draft" label={heading} heading={heading} onDismiss={close}
        footer={<footer>
          <button type="button" onClick={close}>{t("Cancel", "取消")}</button>
          <button type="button" className="primary" onClick={apply}>{t("Keep a copy and replace", "保留副本并替换")}</button>
        </footer>}>
        <p>{t("Only your open draft changes. The published version stays intact. Undo before saving or discarding.", "只替换当前草稿，已发布版本不变。保存或放弃前可以撤销。")}</p>
        <div className="restore-compare">
          {[doc, target].map((value, i) => <section key={i}>
            <h3>{i ? t("After replacement", "替换后") : t("Current draft", "当前草稿")}</h3>
            {doc.kind !== "instruction" && <strong>{value.title || t("Untitled", "无标题")}</strong>}
            <p>{changes.unchanged ? t("Body unchanged", "正文无变化") : t("Changed lines", "正文差异")}</p>
            {!changes.unchanged && <pre>{(i ? changes.added : changes.removed).join("\n") || t("(empty)", "（空）")}</pre>}
          </section>)}
        </div>
      </Modal>}
    </>
  );
}
function read<T>(path: string) {
  return getJSON<T>(base + path);
}
type Report = {
  id: string;
  title: string;
  body: string;
  at: string;
  revision: number;
};
export type Activity = {
  sessions: {
    provider: string;
    profile: string;
    started: string;
    ended: string | null;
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
  close, seed, created, section, guard,
}: {
  section?:string;
  guard?:{current:(()=>boolean)|null};
  seed?: Pick<Project,"name"|"description"|"category"|"background"|"dimming"|"default_ticket_type">;
  created?:(id:string)=>string|undefined;
  project: string;
  csrf: string;
  close: () => void;
}) {
  const [uncertain,checkProject]=useState('');
  const ref = useRef<HTMLDialogElement>(null);
  const embedded=!!guard;
  const page=useRef<HTMLElement>(null);
  const [projects, list] = useState<Project[]>([]),
    [p, select] = useState<Project>(),
    [docs, show] = useState<Doc[]>([]),
    [d, open] = useState<Doc>();
  const [activity, observe] = useState<Activity>(),
    [secret, expose] = useState("");
  const [feedMessage,showFeedMessage]=useState("");
  const [manual,reveal]=useState(false);
  const feedOwner=useRef("");
  const generation=useRef(0);
  const password=useRef<HTMLInputElement>(null);
  function hideFeed(){
    generation.current++;
    expose(""); reveal(false); showFeedMessage("");
    feedOwner.current="";
  }
  async function copyFeed(){
    if(!secret || !p || p.id!==feedOwner.current) return;
    const issued=generation.current;
    try {
      await navigator.clipboard.writeText(secret);
      if(generation.current!==issued || feedOwner.current!==p.id) return;
      hideFeed(); showFeedMessage(t("Copied and hidden","已复制并隐藏"));
    } catch {
      if(generation.current!==issued || feedOwner.current!==p.id) return;
      reveal(true);
      showFeedMessage(t("Clipboard unavailable. Copy the selected password, then hide it.","无法访问剪贴板，请手动复制选中的密码后隐藏。"));
      requestAnimationFrame(()=>{if(generation.current===issued)password.current?.select()});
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
    if(!revoke && (activity?.feeds.length !== 0 || error) && !confirm(p.name+" · "+t("Issue an additional read-only password? Existing subscriptions remain active.","生成额外的只读密码？已有订阅继续有效。")))return;
    wait(true);
    hideFeed();
    feedOwner.current=p.id;
    try {
      const res = await postJSON("/owner/feeds", csrf, revoke ? { Revoke: revoke } : { Project: p.id });
      if (!res.ok) throw Error();
      if (!revoke) {
        const value=(await res.json()).token;
        if(feedOwner.current===p.id) expose(value);
      } else showFeedMessage(t("Subscription revoked","已撤销订阅"));
    } catch {
      warn(t("Check subscriptions before retrying.", "请先核对订阅，再决定是否重试。"));
    } finally {
      // The write may have succeeded even if its response was lost.
      try { observe(await read<Activity>("/activity/" + p.id)); }
      catch { warn(t("Reopen to check subscription status.", "请重新打开核对订阅状态。")); }
      wait(false);
    }
  }
  const [error, warn] = useState(""),
    [busy, wait] = useState(false),
    [note, change] = useState(""),
    [revision, compare] = useState(0),
    [dirty, mark] = useState(false);
  const [recordEditing, setRecordEditing] = useState(false);
  const [assist, setAssist] = useState(false);
  const [startedHere, setStartedHere] = useState("");
  const [reviewEditing, setReviewEditing] = useState(false);
  const discard = () =>
    (!reviewEditing && !recordEditing && !dirty && !note.trim()) || confirm(t("Discard unsaved changes?", "放弃未保存的修改？"));
  useDraftGuard(embedded&&(dirty||reviewEditing||recordEditing||!!note.trim()),discard);
  useEffect(()=>{
    if(guard){
      guard.current=()=>!busy&&discard();
      return ()=>{guard.current=null};
    }
  });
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
    if(startedHere && created){finishProject(startedHere);return true}
    closePanel();
    close();
    return true;
  };
  const [updates, background] = useState(0);
  // An unsaved document has no server copy to reconcile yet.
  const paused = !!(busy || dirty || reviewEditing || recordEditing || note || revision || !p?.row_version || (d && !d.row_version));
  useLive("projects", () => background(v => v + 1), paused);
  async function refresh(id: string, doc?: string, active = () => true) {
    const rows = await read<Project[]>("");
    const next = id ? rows.find(x => x.id === id) : seed ? undefined : rows[0];
    if (id && !next) throw Error("Unavailable project");
    const [documents, activity] = next ? await Promise.all([
      read<Doc[]>("/" + next.id), read<Activity>("/activity/" + next.id),
    ]) : [[], undefined];
    const detail = doc && next && documents.some(x => x.id === doc)
      ? (await read<Doc[]>("/" + next.id + "/" + doc))[0] : undefined;
    if (!active()) return;
    list(rows);
    select(seed && !id ? {
      id:crypto.randomUUID(),name:seed.name,project_key:seed.name?suggestProject(seed.name,rows.map(x=>x.project_key)).key:"",
      description:seed.description,category:seed.category,background:seed.background,dimming:seed.dimming,
      default_ticket_type:seed.default_ticket_type,archived:false,row_version:0,
      repository:{URL:"",Branch:"main",Strategy:"merge",Version:0},
    } : next);
    show(documents);
    observe(activity);
    open(detail);
  }
  useEffect(() => {
    if (!updates || paused || !p) return;
    let active = true;
    void refresh(p.id, d?.id, () => active).catch(() => {
      if (active) warn(t("Project refresh failed", "项目刷新失败"));
    });
    return () => { active = false; };
  }, [updates, paused, p?.id, d?.id]);
  async function load(id: string, doc = "") {
    wait(true);
    warn("");
    try {
      hideFeed();
      await refresh(id, doc);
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
  const [area, selectArea] = useState(section || "overview");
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
    target.tabIndex = -1;
    target.focus({preventScroll:true});
    if (area==="overview") ref.current?.querySelector(".modal-content")?.scrollTo(0,0);
    else target.scrollIntoView({block:"start"});
  }
  useEffect(() => {
    if(embedded){void load(project);return}
    ref.current?.showModal();
    if (!window.history.state?.workspacePanel)
      window.history.pushState({ workspacePanel: true }, "", location.href);
    void load(project);
  }, []);
  // Target the committed project, even when loading finishes before React paints.
  useEffect(() => {
    if (!embedded && p?.row_version && !d) jumpTo(area);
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
    if (!dirty && !reviewEditing && !recordEditing) return;
    const guard = (e: BeforeUnloadEvent) => {
      e.preventDefault();
      e.returnValue = true;
    };
    window.addEventListener("beforeunload", guard);
    return () => window.removeEventListener("beforeunload", guard);
  }, [dirty, reviewEditing, recordEditing]);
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
  async function afterCreation(id:string) {
    if(p && (p.targetSpace || p.wish) && !p.row_version) {
      setStartedHere(id);
      mark(false);
      selectArea("settings");
      try {await refresh(id)}
      catch {
        checkProject(id);
        warn(t("Project saved. Reopen this ID to finish setup.","项目已保存，请核对原项目编号继续设置。"));
      }
      return;
    }
    if(!assist) {
      if(created) finishProject(id);
      else await load(id);
      return;
    }
    await openDraft(id);
  }
  async function openDraft(id:string) {
    // Project creation already succeeded. Never resubmit the project when
    // opening the optional planning step fails.
    setStartedHere(id);
    mark(false);
    try {
      await refresh(id);
      const docs=await read<Doc[]>("/"+id);
      const instructions=docs.find(doc=>doc.kind==="instruction");
      if(instructions) {
        const [detail]=await read<Doc[]>("/"+id+"/"+instructions.id);
        if(!detail)throw Error();
        open(detail);
      }else{
        open({id:crypto.randomUUID(),title:"",body:"",kind:"instruction",row_version:0,
          published:null,archived:false,revisions:[]});
      }
    }catch{
      checkProject(id);
      warn(t("Project created. Check its ID to reopen the collaboration draft.","已建项，核对原项目编号后可重新打开协作草稿。"));
    }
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
      if(p?.row_version)await openDraft(id);
      else await afterCreation(id);
    } catch {
      checkProject(id);
      warn(t("Creation unconfirmed. Verify this ID before saving again.","创建结果未知，再次保存前请核对原项目编号。")+" "+id);
    } finally { wait(false) }
  }
  async function save(publish = false, archive = false) {
    if (!p || busy || uncertain || (!p.row_version && incompleteWish(p.wish))) return;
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
          SetupWish: !p.row_version?p.wish:undefined,
          SetupSpace: !p.row_version ? p.targetSpace : undefined,
          ReviewDraft: !p.row_version && assist,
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
      const res = await postJSON(base, csrf, body);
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
      if (!p.row_version && !d) {await afterCreation(p.id);return;}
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
  const creating = !d && (p ? !p.row_version : !!seed);
  const title = creating
    ? seed?.name ? t("Copy project","复制项目") : t("New project","新建项目")
    : t("Projects & documents", "项目与文档");
  useEffect(() => {
    if (!creating || !p) return;
    const body = (page.current??ref.current)?.querySelector(".modal-content");
    body?.scrollTo(0,0);
    body?.querySelector<HTMLElement>(seed?.name ? "#workspace-name" : ".project-idea textarea")?.focus({preventScroll:true});
  }, [creating, p?.id]);
  const keyError = p && !/^[A-Z][A-Z0-9]{1,15}$/.test(p.project_key)
    ? t("Use 2–16 letters or digits, starting with a letter.", "2–16 位字母或数字，以字母开头。")
    : p && projects.some((x) => x.id !== p.id && x.project_key === p.project_key)
      ? t("This project key is already in use.", "该项目编号已被占用。")
      : "";
  const saveButton = p && (
    <button type="button" className="primary" disabled={busy || !!uncertain || !dirty || !p.name.trim() || !!keyError || (!p.row_version && incompleteWish(p.wish))}
      onClick={() => save()}>
      {t("Save project", "保存项目")}
    </button>
  );
  const old = d?.revisions[revision],
    diff = old && d ? publicationDiff(old.body, d.body) : null;
  const content=<>
      {!embedded && !!p?.row_version && !d && <nav className="workspace-jumps" aria-label={t("Project navigation","项目导航")}>
        {areas.map(([id,label])=><button type="button" key={id} aria-pressed={id===area}
          onClick={()=>{
            if (area === id) jumpTo(id);
            else selectArea(id);
          }}>{label}</button>)}
      </nav>}
      {busy && !p && <p role="status">{t("Loading projects…","正在读取项目…")}</p>}
      {error && <p role="alert">{error}</p>}
      {uncertain && <button disabled={busy} onClick={()=>verifyProject(uncertain)}>{t("Check project ID","核对原项目编号")} · {uncertain}</button>}
      <fieldset disabled={busy || !!uncertain} data-panel={p?.row_version && !d ? area : undefined}>
        {!creating && <>
          <select
            aria-label={t("Manage project", "管理项目")}
            value={p?.id || ""}
            onChange={(e) => {
              const id=e.target.value;
              e.currentTarget.value=p?.id || "";
              if(discard())void load(id);
            }}
          >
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
              hideFeed();
              observe(undefined);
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
        </>}
        {p &&
          (!d ? (
            <>
              {!p.row_version && (
                <>
                {projects.filter(x=>(x.setup||x.wish)&&!x.archived).map(x=>
                  <button type="button" key={x.id} onClick={()=>{
                    if(!discard())return;
                    selectArea("settings");setStartedHere(x.id);void load(x.id);
                  }}>{x.wish?t("Resume Wish setup","继续关联愿望"):t("Resume space setup","继续加入空间")} · {x.name}</button>)}
                <label className="project-idea">
                  <span id="project-idea-label">{t("Describe this project in one sentence", "用一句话介绍这个项目")}</span>
                  <textarea
                    rows={2}
                    placeholder={t("For example, plan a move and track each step", "例如，整理搬家清单，跟踪每件事的进度")}
                    aria-labelledby="project-idea-label"
                    aria-describedby="project-idea-hint"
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
                  <small id="project-idea-hint">{t("We’ll suggest a name and key. You can also enter them below.", "自动生成项目名称和编号，也可以直接在下方填写。")}</small>
                </label>
                <WishPicker key={"wish"+p.id} selected={p.wish} choose={wish=>{select({...p,wish});mark(true)}}/>
                <SpacePicker key={p.id} projects={projects} csrf={csrf}
                  selected={p.targetSpace??""} choose={targetSpace=>{select({...p,targetSpace});mark(true)}}
                  template={seed?.name|| (p.default_ticket_type==="code"?t("Code","代码项目"):t("General","通用项目"))}/>
                <label className="foundation-opt-in">
                  <input type="checkbox" checked={assist} onChange={event=>setAssist(event.target.checked)}/>
                  {t("Review a collaboration draft after creation","创建后整理协作草稿")}
                  <small>{t("Optional. Review inherited rules later in Instructions. Only add project differences.","可跳过。之后在项目指令中查看继承条款，只需补充本项目的差异。")}</small>
                </label></>
              )}
              {!!p.row_version && (
                <>
                  <h3>{p.name}</h3>
                  {!p.archived && (
                    <> <Memory compact key={"mem"+p.id} project={p.id} projectName={p.name} csrf={csrf}/> <ProjectCharter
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
                {!!p.row_version && <h3 data-area="settings"><HubIcon name="SlidersHorizontal" />{t("Project settings","项目设置")}</h3>}
                <label>
                  <span>{t("Project name", "项目名称")}</span>
                  <input
                    id="workspace-name"
                    placeholder={t("Project name","填写项目名称")}
                    required
                    maxLength={200}
                    value={p.name}
                    onChange={(e) => {
                      select({ ...p, name: e.target.value });
                      mark(true);
                    }}
                  />
                </label>
                <div className="project-key">
                  <label>
                    {t("Project key", "项目编号")}
                    <input
                      required
                      aria-invalid={!!keyError && (dirty || !!p.project_key)}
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
                  <small id="project-key-help" data-invalid={!!keyError && (dirty || !!p.project_key)}>
                    {keyError || (p.row_version
                      ? t("Only new tickets use the new prefix. Existing keys stay the same and numbering continues.", "仅新任务使用新前缀，已有任务编号不变，序号继续递增。")
                      : t("This key is the ticket prefix.", "项目编号将用作任务编号前缀。"))}
                  </small>
                </div>
                <label>
                  {t("Project category", "项目分类")}
                  <input
                    placeholder={t("Optional","选填")}
                    value={p.category || ""}
                    maxLength={80}
                    onChange={(e) => {
                      select({ ...p, category: e.target.value });
                      mark(true);
                    }}
                  />
                </label>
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
                {!!p.row_version && (
                  <label className="full-field">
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
                <div className="project-options full-field" key={p.id+":"+creating}>
                  {!!p.row_version && !p.archived && p.wish && <WishSetupReview project={p.id} name={p.name} csrf={csrf} intent={p.wish} />}
                  {startedHere===p.id && assist && p.wish && !p.setup && <button type="button" onClick={async()=>{if(discard()){wait(true);try{await openDraft(p.id)}finally{wait(false)}}}}>{t("Review collaboration draft","整理协作草稿")}</button>}
                  {!!p.row_version && !p.archived && <MemorySpaces project={p.id} csrf={csrf} setup={p.setup} draft={async()=>{
                    if(!discard())return;
                    wait(true);
                    try{await openDraft(p.id)}finally{wait(false)}
                  }} />}
                  <details open={!creating} className="project-appearance-options">
                    <summary><Image size={18} aria-hidden />{t("Appearance","外观")}
                      <small>{p.background?.startsWith("data:") ? t("Photo","照片") :
                        p.background==="forest" ? t("Forest","森林") : p.background==="mist" ? t("Mist","薄雾") :
                        p.background==="dusk" ? t("Dusk","黄昏") : t("Default","默认")}</small>
                      <HubIcon name="ChevronDown" />
                    </summary>
                    <div className="project-option-fields">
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
                        {t("Background photo", "背景照片")}
                        <span className="project-upload">
                          <Image size={16} aria-hidden />
                          {p.background?.startsWith("data:") ? t("Replace photo","更换照片") : t("Choose a photo","选择照片")}
                          <input
                            aria-label={t("Background photo","背景照片")}
                            aria-describedby="photo-limit"
                            type="file"
                            accept="image/png,image/jpeg"
                            onChange={(e) => {
                              const file = e.target.files?.[0];
                              if (!file) return;
                              if (file.size > 760 * 1024) {
                                warn(t("Choose a photo up to 760 KiB.", "照片过大，请选择不超过 760 KiB 的照片。"));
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
                        </span>
                        <small id="photo-limit">PNG / JPEG · {t("Up to 760 KiB","上限 760 KiB")}</small>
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
                    </div>
                  </details>
                  <details open={!creating} className="project-repo-options">
                    <summary><HubIcon name="GitBranch"/>{t("Repository","代码仓库")}
                      <small>{p.repository.URL ? p.repository.Branch : t("Optional","选填")}</small>
                      <HubIcon name="ChevronDown" />
                    </summary>
                    <div className="project-option-fields">
                      <label className="full-field">
                        {t("Primary repository URL", "主仓库地址")}
                        <input
                          aria-describedby="project-repo-help"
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
                      <small id="project-repo-help">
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
                    </div>
                  </details>
                </div>
                {!creating && saveButton}
                {!!p.row_version && (
                  <button disabled={dirty} onClick={() => {
                    if (p.archived || confirm(p.name + " · " + t("Archive?", "归档？"))) void save(false, true);
                  }}>
                    {p.archived ? t("Restore project", "恢复项目") : t("Archive project", "归档项目")}
                  </button>
                )}
                {p.archived && <small>{t("Restoring makes this project available to authorized agents and resumes valid calendar subscriptions.", "恢复后，已获授权的 Agent 可再次访问此项目，有效的日历订阅也会恢复同步。")}</small>}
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
                        <AgentCheckouts key={p.id} project={p.id} rows={activity.sessions} />
                      </details>
                      <details>
                        <summary>
                          {t("Repositories & tools", "仓库与工具")}
                        </summary>
                        <RepositoryTools repos={activity.repos} tools={activity.tools} />
                      </details>
                      <details>
                        <summary>
                          {t("Imported files", "历史附件")} ·{" "}
                          {activity.files.length}
                        </summary>
                        <ImportedFiles key={p.id} files={activity.files} project={p.id} />
                      </details>
                      <details>
                        <summary>
                          {t("Calendar subscriptions", "日历订阅")} ·{" "}
                          {activity.feeds.length}
                        </summary>
                        <div className="workspace-list">
                          <p><strong>{p.name}</strong> · {t(
                            "Read-only access to this project calendar. Passwords do not expire automatically. Issuing another keeps existing subscriptions active. Revoke a password to stop future sync.",
                            "仅可读取本项目日历。密码不会自动过期。新增密码不影响已有订阅，撤销对应密码可停止后续同步。"
                          )}</p>
                          <ol>
                            <li>{t("Add a calendar subscription in a client that supports Basic authentication.", "在支持 Basic 认证的日历客户端添加订阅。")}</li>
                            <li>{t("Enter the following address without a password.", "填写下列地址，请勿将密码写入链接。")}<br/>
                              <code>{location.origin}/feeds/calendar.ics</code>
                            </li>
                            <li>{t("Use the username", "用户名填写")} <code>wumode</code>{t(" and the password generated below.", "，密码使用下方生成的订阅密码。")}</li>
                          </ol>
                          {!activity.feeds.length && <p>{t("No active subscriptions in this project.", "此项目暂无有效订阅。")}</p>}
                        </div>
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
                          <div className="feed-password">
                            <label>{t(
                              "Copy now. Only shown once.",
                              "仅显示一次，请立即复制。",
                            )}
                            <input
                              type={manual?"text":"password"} ref={password} autoComplete="off"
                              readOnly
                              value={secret}
                              onFocus={(e) => e.target.select()}
                            />
                            </label>
                            <button type="button" onClick={copyFeed}>{t("Copy and hide","复制并隐藏")}</button>
                            <button type="button" aria-pressed={manual} onClick={()=>{reveal(!manual);password.current?.select()}}>{manual?t("Mask","遮盖"):t("Show for manual copy","显示以手动复制")}</button>
                            <button type="button" onClick={hideFeed}>{t("Done and hide","完成并隐藏")}</button>
                          </div>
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
                  <DocumentPreview key={"document-preview:"+p.id} project={p.id} csrf={csrf}
                    disabled={dirty||busy||p.archived} onDraft={async(id,version)=>{
                      if(busy||dirty||p.archived)return;
                      wait(true);
                      try {
                        const [detail]=await read<Doc[]>("/"+p.id+"/"+id);
                        if(!detail||detail.id!==id||detail.archived||detail.row_version!==version) {
                          warn(t("The source changed. Preview again.","原件已变化，请重新预览。"));
                          return;
                        }
                        choose(detail);
                      } catch { warn(t("Could not load document","文档读取失败")); }
                      finally { wait(false); }
                    }}/>
                  <p>{t("Instructions are ongoing project rules, such as running regression tests before a merge. Tasks use the published instructions.","项目指令（Instructions）写长期规则，例如「合并前运行回归测试」。任务按项目已发布的指令执行。")}</p>
                  <p>{t("A Spec describes one requirement, such as file upload limits. Publish it, then link it to relevant tasks.","需求规格（Spec）写本次目标和验收条件，例如「一次可上传 10 个附件」。发布后，由相关任务引用。")}</p>
                  <p>{t("Saving a draft does not publish it or replace the published version.","保存草稿不会发布，也不会替换已发布版本。")}</p>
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
                <>
                  <strong>Instructions</strong>
                  {!p.archived && !d.archived && <FoundationEditor key={p.id+":"+d.id}
                    project={p.id} csrf={csrf} description={p.description} body={d.body} published={d.published}
                    editing={setReviewEditing} initial={p.id===startedHere} apply={body=>edit({...d,body})}/>}
                </>
              )}
              <label>
                {t("Markdown source", "Markdown 正文")}
                <textarea
                  rows={12}
                  value={d.body}
                  onChange={(e) => edit({ ...d, body: e.target.value })}
                />
              </label>
              <span className="project-upload">
                {t("Import Markdown", "导入 Markdown")} · .md / .txt · 1 MiB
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
              </span>
              <button
                disabled={!dirty || reviewEditing || p.archived || d.archived}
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
                      reviewEditing || p.archived || d.archived || !note.trim() || !d.body.trim()
                    }
                    onClick={() => save(true)}
                  >
                    {t("Publish version", "发布版本")}
                  </button>
                </>
              )}
              {d.kind === "spec" && !!d.row_version && p && <FileLibrary project={p.id} csrf={csrf} target={d.id} kind="spec" />}
              {d.kind === "spec" && !!d.row_version && (
                <SpecArchive key={p.id + "/" + d.id + "/" + d.row_version}
                  project={p.id} csrf={csrf} doc={d} disabled={dirty || p.archived}
                  save={() => void save(false, true)} />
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
                  <RestoreDraft key={p.id + "/" + d.id + "/" + d.row_version}
                    doc={d} version={old} dirty={dirty}
                    replace={(value, changed) => {
                      open({ ...d, title: value.title, body: value.body });
                      mark(changed);
                    }} />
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
  </>;
  if(embedded)return <section className="workspace-panel project-inline" ref={page} aria-label={area==="docs"?t("Documents","文档"):t("Settings","设置")}>
    <div className="modal-content">{content}</div>
  </section>;
  return (
    <Modal
      dialog={ref}
      className={"detail workspace-panel" + (creating ? " project-create" : "")}
      label={title}
      heading={<strong data-area="overview">{title}{p?.row_version ? " · "+p.name : ""}</strong>}
      footer={creating && <footer className="project-footer">
        <button type="button" disabled={busy} onClick={exit}>{t("Cancel","取消")}</button>
        {saveButton}
      </footer>}
      busy={busy}
      onDismiss={exit}
    >
      {content}
    </Modal>
  );
}

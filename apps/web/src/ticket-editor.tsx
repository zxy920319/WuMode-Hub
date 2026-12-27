import { goalAncestors } from "./goal-reference";
import { groupSnapshot } from "./board-model";
import { useImperativeHandle, type Ref, useMemo, useEffect, useRef, useState } from "react";
import { t } from "./pwa-language";
import { draftKey, readSession } from "./board-drafts";
import { confirmReopen, type Card, url, labels } from "./board-client";
const lines = (text: string) => text.split("\n").map(v => v.trim()).filter(Boolean);

export function EditTicket({
  ref,
  labelNames = [],
  cards,
  creating,
  sessionID,
  card,
  project,
  csrf,
  cancel,
  stashed,
  saved,
}: {
  ref: Ref<{ canDismiss: () => boolean }>;
  card: Card;
  labelNames?:string[];
  cards: Card[];
  creating: boolean;
  sessionID: string;
  project: string;
  csrf: string;
  cancel: () => void;
  stashed?: () => void;
  saved: (c: Card, changedAgain: boolean) => void;
}) {
  const [labelQuery, searchLabel]=useState("");
  const [kind, setKind] = useState(card.Type || "general"),
    [branch, setBranch] = useState(card.WorkBranch || ""),
    [target, setTarget] = useState(card.TargetBranch || "");
  const initialLimits = [
    card.TaskScope,
    card.OutOfScope,
    card.ResourceScopes,
  ].map((x) => (x || []).join("\n"));
  const [limits, setLimits] = useState(initialLimits);
  const [resources, setResources] = useState(card.Resources || ""),
    [tools, setTools] = useState(card.Tools || "");
  const [criteria, requireText] = useState((card.Criteria || []).join("\n")),
    [prepared, prepare] = useState(!!card.Prepared),
    [refs, link] = useState(card.Specs || []),
    [deps, depend] = useState(card.Dependencies || []),
    [specs, listSpecs] = useState<{ id: string; title: string }[]>([]);
  useEffect(() => {
    const ctrl = new AbortController();
    fetch(url + "/workspace/specs/" + project, {
      cache: "no-store",
      redirect: "error",
      signal: ctrl.signal,
    })
      .then((r) => r.json())
      .then((rows) =>
        listSpecs(
          rows.filter(
            (x: { kind: string; published: number; archived: boolean }) =>
              x.kind === "spec" && x.published && !x.archived,
          ),
        ),
      )
      .catch(() => {});
    return () => ctrl.abort();
  }, [project]);
  const descendants = useMemo(() => groupSnapshot(cards, card.ID).versions, [cards, card.ID]);
  const structural = creating || (card.Structural ?? card.Editable);
  const [archived, archive] = useState(card.Archived);
  const [parent, reparent] = useState(card.Parent || ""),
    [due, deadline] = useState(card.Due || ""),
    [state, transition] = useState(card.State),
    [rank, order] = useState(card.Rank || 0);
  const [title, setTitle] = useState(card.Title),
    [goal, setGoal] = useState(card.Goal ?? ""),
    [description, setDescription] = useState(card.Description),
    [priority, setPriority] = useState(card.Priority),
    [tags, setTags] = useState((card.Tags || []).join("\n"));
  const [busy, setBusy] = useState(false),
    [message, notify] = useState(""),
    [pending, keep] = useState("");
  const [source, setSource] = useState(card.GoalSource ?? "");
  const sources = useMemo(() => goalAncestors(cards, parent), [cards, parent]);
  const locked = busy || !!pending;
  const editorKey = draftKey(
    sessionID,
    project,
    creating ? "create" : "edit",
    card.ID,
  );
  const restored = useRef(false);
  useEffect(() => {
    if (restored.current) return;
    restored.current = true;
    const saved = readSession(editorKey, sessionID);
    if (saved?.project !== project || saved.id !== card.ID) return;
    if (saved.version !== card.Version && !saved.pending) {
      notify(
        t(
          "A newer version exists. Your draft is available below.",
          "已有更新版本，可在下方查看旧草稿。",
        ),
      );
      return;
    }
    setKind(saved.kind ?? card.Type ?? "general");
    setBranch(saved.branch ?? card.WorkBranch ?? "");
    setTarget(saved.target ?? card.TargetBranch ?? "");
    setSource(saved.source ?? card.GoalSource ?? "");
    setTitle(saved.title);
    setGoal(saved.goal ?? card.Goal ?? "");
    setDescription(saved.description);
    setTags(saved.tags);
    archive(saved.archived ?? card.Archived);
    setPriority(saved.priority);
    deadline(saved.due);
    order(saved.rank);
    reparent(saved.parent);
    transition(saved.state);
    requireText(saved.criteria);
    if (saved.limits) setLimits(saved.limits);
    setResources(saved.resources || "");
    setTools(saved.tools || "");
    prepare(saved.prepared);
    link(saved.refs);
    depend(saved.deps);
    keep(saved.pending);
    notify(
      t("Draft restored. Check before saving.", "已恢复草稿，请核对后保存。"),
    );
  }, []);
  const [prior, showPrior] = useState(() => readSession(editorKey, sessionID));
  function stash(request = pending) {
    try {
      sessionStorage.setItem(
        editorKey,
        JSON.stringify({
          sessionID,
          project,
          id: card.ID,
          version: card.Version,
          kind,
          branch,
          target,
          source,
          archived,
          title,
          goal,
          description,
          priority,
          tags,
          parent,
          state,
          due,
          rank,
          criteria,
          limits,
          resources,
          tools,
          prepared,
          refs,
          deps,
          pending: request,
        }),
      );
      return true;
    } catch {
      notify(
        t("Draft not stored. Keep this tab open.", "无法暂存，请勿关闭页面。"),
      );
      return false;
    }
  }
  const planEdited = kind !== (card.Type || "general") ||
      branch !== (card.WorkBranch || "") || target !== (card.TargetBranch || "") ||
      criteria !== (card.Criteria || []).join("\n") || JSON.stringify(limits) !== JSON.stringify(initialLimits) ||
      resources !== (card.Resources || "") || tools !== (card.Tools || "") ||
      prepared !== !!card.Prepared || refs.join() !== (card.Specs || []).join() ||
      deps.join() !== (card.Dependencies || []).join();
  const contentChanged = planEdited ||
      title !== card.Title ||
      goal !== (card.Goal ?? "") ||
      description !== card.Description ||
      priority !== card.Priority ||
      tags !== (card.Tags || []).join("\n") ||
      source !== (card.GoalSource ?? "") ||
      state !== card.State ||
      due !== card.Due ||
      rank !== card.Rank;
  const otherChanges = contentChanged || pending || parent !== (card.Parent || "");
  const tagValues = lines(tags);
  const parents=cards.filter(c=>c.ID!==card.ID && !Object.hasOwn(descendants,c.ID) &&
    !c.Archived && (["todo","backlog","in_progress","done"].includes(c.State) || c.ID===card.Parent));
  const states=creating ? ["todo","backlog"] : card.Restorable ? ["cancelled","todo"]
    : structural ? [...new Set(["todo","backlog","cancelled",card.State])] : [card.State];
  const missingParent=!!parent && !parents.some(c=>c.ID===parent);
  const illegalState=!states.includes(state);
  const issue=!pending && ((parent!==(card.Parent||"") && (missingParent || !structural)) || illegalState);
  const errorRef=useRef<HTMLParagraphElement>(null);
  useEffect(()=>{ if(message || issue) errorRef.current?.focus(); },[message,issue]);
  const dirty = otherChanges || archived !== card.Archived;
  const closed = card.State === "done" || card.State === "cancelled";
  const confirmDiscard = () => window.confirm(
    t("Discard unsaved changes?", "放弃未保存的修改？"),
  );
  useImperativeHandle(ref, () => ({
    canDismiss() {
      if (busy) return false;
      if (!dirty) return true;
      if (prior?.id === card.ID && prior.version !== card.Version) return confirmDiscard();
      if (stash()) { stashed?.(); return true; }
      return confirmDiscard();
    },
  }));
  useEffect(() => {
    if (!restored.current) return;
    if (prior?.id === card.ID && prior.version !== card.Version) return;
    if (dirty) stash();
  }, [
    kind,
    branch,
    target,
    source,
    archived,
    title,
    goal,
    description,
    priority,
    tags,
    parent,
    state,
    due,
    rank,
    criteria,
    limits,
    resources,
    tools,
    prepared,
    refs,
    deps,
    pending,
    prior,
  ]);
  function clearDraft() {
    if (readSession(editorKey, sessionID)?.id === card.ID)
      sessionStorage.removeItem(editorKey);
  }
  useEffect(() => {
    if (!dirty && !pending && !busy) return;
    const guard = (e: BeforeUnloadEvent) => {
      e.preventDefault();
      e.returnValue = true;
    };
    window.addEventListener("beforeunload", guard);
    return () => window.removeEventListener("beforeunload", guard);
  }, [dirty,pending,busy]);
  async function submit() {
    if (busy || issue) return;
    const archiveOnly = closed && archived !== card.Archived;
    if (!pending && archiveOnly && otherChanges) {
      notify(t("Save other changes separately from archiving.", "请将归档操作与其他修改分开保存。"));
      return;
    }
    if (!pending && archived && !card.Archived && !closed && kind === "code" && state !== "cancelled") {
      notify(t("Complete this code task or select Cancelled before archiving.", "代码任务需先完成，或将状态选为「已取消」后再归档。"));
      return;
    }
    const moving = !creating && parent !== (card.Parent || "");
    const moveOnly = moving && !contentChanged && archived === card.Archived;
    if (!pending && moving && !moveOnly && (!structural || Object.keys(descendants).length)) {
      notify(t("Save other edits separately from the move.", "请将父任务调整与其他修改分开保存。"));
      return;
    }
    const Reopen = !pending && (moveOnly || creating && !archived && state !== "cancelled")
      ? confirmReopen(cards, parent, moving)
      : undefined;
    if (Reopen === null) return;
    const body =
      pending ||
      JSON.stringify(archiveOnly ? {
        ID: card.ID, Project: project, Request: crypto.randomUUID(),
        Version: card.Version, Archived: archived,
      } : moveOnly ? {
        ID: card.ID, Project: project, Request: crypto.randomUUID(),
        Version: card.Version, Move: true, Parent: parent || null, Reopen,
      } : {
        ID: card.ID,

        Plan: !creating && !planEdited ? undefined : {
          Type: kind,
          WorkBranch: kind === "code" ? branch.trim() : "",
          TargetBranch: kind === "code" ? target.trim() : "",
          Criteria: lines(criteria),
          Scope: lines(limits[0]),
          OutOfScope: lines(limits[1]),
          ResourceScopes: lines(limits[2]),
          Resources: resources,
          Tools: tools,
          Prepared: prepared,
          Specs: refs,
          Dependencies: deps,
        },
        Reopen,
        Create: creating,
        ...(archived !== card.Archived ? { Archived: archived } : {}),
        Due: due,
        ...(rank !== card.Rank ? { Rank: rank } : {}),
        ...(creating || state !== card.State ? { State: state } : {}),
        ...(creating || parent !== (card.Parent || "")
          ? { Move: true, Parent: parent || null }
          : {}),
        Project: project,
        Request: crypto.randomUUID(),
        Version: card.Version,
        Title: title.trim(),
        Description: description,
        ...(source !== (card.GoalSource ?? "") ? {GoalSource: source} : {}),
        Goal: goal.trim(),
        Priority: priority,
        Tags: tagValues,
      });
    stash(body);
    keep(body);
    setBusy(true);
    notify("");
    try {
      const response = await fetch(url + "/edit", {
        method: "POST",
        cache: "no-store",
        redirect: "error",
        headers: { "Content-Type": "application/json", "X-CSRF-Token": csrf },
        body,
      });
      if (response.status === 422) {
        const { delivery } = await response.json();
        keep("");
        notify(t("Cannot archive: ", "暂不能归档 · ") + delivery);
        return;
      }
      if (response.status === 409) {
        keep("");
        notify(
          t(
            "Task changed or no longer editable. Copy your changes, then cancel and refresh.",
            "任务已变化或不可编辑。请复制修改内容，取消后刷新。",
          ),
        );
        return;
      }
      if (response.status === 400) {
        keep("");
        notify(
          t(
            "Check fields, dependencies, published instructions and project type.",
            "请检查字段、循环依赖、项目要求是否发布及项目类型。",
          ),
        );
        return;
      }
      if (response.status === 401 && await window.witchupDrafts.expired())
        return window.witchupDrafts.expire(sessionID);
      if (response.status === 401 || response.status === 403) {
        if (!pending) keep("");
        notify(
          t(
            "Access denied. Copy your changes before leaving.",
            "没有权限，请在离开前复制修改内容。",
          ),
        );
        return;
      }
      if (response.status !== 204) throw Error();
      const read = await fetch(url + "/" + project + "/" + card.ID, {
        cache: "no-store",
        redirect: "error",
      });
      if (read.status === 401 && await window.witchupDrafts.expired()) return window.witchupDrafts.expire(sessionID);
      if (!read.ok) throw Error();
      const [next]: Card[] = await read.json();
      // Restoring a pending edit can reopen the already committed version.
      const sent = JSON.parse(body);
      if (sent.ID !== card.ID || sent.Project !== project ||
          !Number.isSafeInteger(sent.Version) || next?.ID !== card.ID ||
          !Number.isSafeInteger(next.Version) || next.Version <= sent.Version ||
          next.Version < card.Version) throw Error();
      clearDraft();
      saved(next, next.Version > sent.Version + 1);
    } catch {
      notify(
        t(
          "Save unconfirmed. Retry uses the same request.",
          "尚未确认保存结果，重试将沿用原请求。",
        ),
      );
    } finally {
      setBusy(false);
    }
  }
  return (
    <form
      className="edit-ticket"
      onSubmit={(e) => {
        e.preventDefault();
        void submit();
      }}
    >
      {!structural && <p>{t("Editing creates a new revision. Assignment, status and past results are preserved.", "修改会生成新版本，保留负责人、当前状态和历史成果。")}</p>}
      <label>
        {t("Task title", "任务标题")}
        <input
          autoFocus
          required
          maxLength={200}
          value={title}
          readOnly={locked}
          onChange={(e) => setTitle(e.target.value)}
        />
      </label>
      <label>
        {t("Goal (optional)", "目标（可选）")}
        <textarea rows={3} value={goal} readOnly={locked}
          placeholder={t("What will users be able to do, or what result can they verify?", "完成后，使用者能做什么，或将产生什么可以确认的结果？")}
          onChange={(e) => setGoal(e.target.value)} />
      </label>
      <label>
        {t("Description", "说明")}
        <textarea
          rows={5}
          value={description}
          readOnly={locked}
          onChange={(e) => setDescription(e.target.value)}
        />
      </label>
      {(sources.length > 0 || source) && <label>
        {t("Reference an ancestor goal (optional)", "引用上级目标（可选）")}
        <select value={source} disabled={locked} onChange={e => setSource(e.target.value)}>
          <option value="">{t("No reference", "不引用")}</option>
          {source && !sources.some(c => c.ID === source) &&
            <option value={source} disabled>{t("No longer applicable", "引用已失效")}</option>}
          {sources.map(c => <option key={c.ID} value={c.ID}>
            {c.Key} v{c.GoalVersion} · {c.Goal}
          </option>)}
        </select>
      </label>}
      <label>
        {t("Priority", "优先级")}
        <select
          value={priority}
          disabled={locked}
          onChange={(e) => setPriority(e.target.value)}
        >
          <option value="">{t("No priority", "无优先级")}</option>
          {["P0", "P1", "P2", "P3"].map((x) => (
            <option key={x}>{x}</option>
          ))}
        </select>
      </label>
      <label>
        {t("Search or create labels","搜索或创建标签")}
        <input readOnly={locked} value={labelQuery} onChange={e=>searchLabel(e.target.value)}/>
      </label>
      <div className="property-list">
        {[...new Set([labelQuery.trim(),...labelNames,...cards.flatMap(c=>c.Tags||[])])].filter(x=>x&&x.toLowerCase().includes(labelQuery.trim().toLowerCase())).map(x=>{
          return <button type="button" disabled={locked} key={x} aria-pressed={tagValues.includes(x)}
            onClick={()=>setTags((tagValues.includes(x)?tagValues.filter(y=>y!==x):[...tagValues,x]).join("\n"))}>{tagValues.includes(x)?"✓ ":""}{x}</button>
        })}
      </div>
      <label>
        {t("Tags (one per line)", "标签（每行一个）")}
        <textarea
          rows={2}
          value={tags}
          readOnly={locked}
          onChange={(e) => setTags(e.target.value)}
        />
      </label>
      <details className="task-plan">
          <summary>{t("Requirements and AI handoff", "验收条件与 AI 交接")}
            {prepared && t(" · Prepared", " · 已准备")}
            {kind === "code" && t(" · Code", " · 代码")}
            {planEdited && t(" · Edited", " · 有修改")}
          </summary>
          <label>
            {t("Task type", "任务类型")}
            <select
              disabled={locked || !structural}
              value={kind}
              onChange={(e) => setKind(e.target.value)}
            >
              <option value="general">{t("General", "普通")}</option>
              <option value="code">{t("Code", "代码")}</option>
            </select>
          </label>
          {kind === "code" && (
            <>
              <label>
                {t("Work branch", "工作分支")}
                <input
                  disabled={locked || !structural}
                  value={branch}
                  onChange={(e) => setBranch(e.target.value)}
                  placeholder="feature/…"
                />
              </label>
              <label>
                {t("Target branch", "目标分支")}
                <input
                  disabled={locked || !structural}
                  value={target}
                  onChange={(e) => setTarget(e.target.value)}
                  placeholder={t(
                    "Project integration branch",
                    "默认项目整合分支",
                  )}
                />
              </label>
            </>
          )}
          {[
            t("Scope", "范围"),
            t("Out of scope", "范围外"),
            t("Resource scopes", "资源范围"),
          ].map((label, i) => (
            <label key={i}>
              {label}
              <textarea
                disabled={locked}
                rows={2}
                value={limits[i]}
                onChange={(e) =>
                  setLimits(
                    limits.map((x, j) => (i === j ? e.target.value : x)),
                  )
                }
              />
            </label>
          ))}
          <label>
            {t("Requirements (one per line)", "验收条件（每行一条）")}
            <textarea
              disabled={locked}
              rows={3}
              value={criteria}
              onChange={(e) => requireText(e.target.value)}
            />
          </label>
          <label>
            {t("References · URLs or file paths", "参考资料 · 链接或文件路径")}
            <textarea
              rows={2}
              disabled={locked}
              value={resources}
              onChange={(e) => setResources(e.target.value)}
            />
          </label>
          <label>
            {t("Skills and MCP requirements", "Skills 和 MCP 要求")}
            <textarea
              rows={2}
              disabled={locked}
              value={tools}
              onChange={(e) => setTools(e.target.value)}
            />
          </label>
          <label>
            {t("Linked specs", "关联规格")}
            <select
              multiple
              disabled={locked}
              value={refs}
              onChange={(e) =>
                link(Array.from(e.target.selectedOptions, (x) => x.value))
              }
            >
              {specs.map((x) => (
                <option key={x.id} value={x.id}>
                  {x.title}
                </option>
              ))}
            </select>
          </label>
          <label>
            {t("Dependencies", "前置任务")}
            <select
              multiple
              disabled={locked}
              value={deps}
              onChange={(e) =>
                depend(Array.from(e.target.selectedOptions, (x) => x.value))
              }
            >
              {cards
                .filter(
                  (x) =>
                    x.ID !== card.ID && x.State !== "cancelled" && !x.Archived,
                )
                .map((x) => (
                  <option key={x.ID} value={x.ID}>
                    {x.Key} · {x.Title}
                  </option>
                ))}
            </select>
          </label>
          <label className="ticket-choice">
            <input
              type="checkbox"
              disabled={locked}
              checked={prepared}
              onChange={(e) => prepare(e.target.checked)}
            />
            {t(
              "Prepare task for agents · requires published instructions, description and requirements. Code also requires a GitHub binding and work branch. Dependencies must finish before claim.",
              "准备任务供 Agent 认领。需发布项目要求、填写描述与验收条件。代码任务还需绑定 GitHub 并填写工作分支。依赖完成后才能认领。",
            )}
          </label>
      </details>
      <label>
        {t("Parent", "父任务")}
        <select
          disabled={locked || card.Archived}
          value={parent}
          onChange={(e) => reparent(e.target.value)}
        >
          <option value="">{t("Project root", "项目顶层")}</option>
          {missingParent && <option value={parent} disabled>{t("Parent unavailable","原父卡不可选")} · {parent}</option>}
          {parents.map((c) => (
              <option key={c.ID} value={c.ID}>
                {c.Key} · {c.Title}
              </option>
            ))}
        </select>
      </label>
      <label>
        {t("Due date", "截止日期")}
        <input
          type="date"
          disabled={locked}
          value={due}
          onChange={(e) => deadline(e.target.value)}
        />
      </label>
      {!creating && (
        <label className="ticket-choice">
          <input
            type="checkbox"
            checked={archived}
            disabled={locked || (!structural && !closed)}
            onChange={(e) => archive(e.target.checked)}
          />
          {t("Archived", "已归档")}
        </label>
      )}
      <label>
        {t("Order (lower first)", "排序（数值小的在前）")}
        <input
          type="number"
          min="-999999"
          max="999999"
          disabled={locked || !structural}
          value={rank}
          onChange={(e) => order(Number(e.target.value))}
        />
      </label>
      <label>
        {t("Status", "状态")}
        <select
          disabled={locked || (!structural && !card.Restorable)}
          value={state}
          onChange={(e) => transition(e.target.value)}
        >
          {illegalState && <option disabled value={state}>{labels[state] || state} · {t("Unavailable","不可选")}</option>}
          {states.map((v) => (
            <option key={v} value={v}>
              {labels[v]}
            </option>
          ))}
        </select>
      </label>
      {prior?.id === card.ID && prior.version !== card.Version && (
        <details>
          <summary>{t("Previous local draft", "旧版草稿")}</summary>
          <pre>
            {[
              prior.title,
              prior.goal,
              prior.description,
              prior.priority,
              prior.tags,
              prior.criteria,
              prior.due,
            ].join("\n")}
          </pre>
          <button
            type="button"
            onClick={() => {
              clearDraft();
              showPrior(null);
            }}
          >
            {t("Discard previous draft", "删除旧草稿")}
          </button>
        </details>
      )}
      {(issue || message) && <p role="alert" ref={errorRef} tabIndex={-1}>{issue ?
        t("Draft parent or status no longer available. Reselect or restore current task values.","草稿中的父卡或状态已不可选，请重新选择或恢复任务当前值。") : message}
        {issue && <button type="button" onClick={()=>{reparent(card.Parent||"");transition(card.State)}}>{t("Restore parent and status","恢复原父卡和状态")}</button>}</p>}
      <div>
        <button className="primary" disabled={busy || issue || !title.trim()}>
          {pending
            ? t("Retry save", "重试保存")
            : t("Save changes", "保存修改")}
        </button>
        <button
          type="button"
          disabled={busy}
          onClick={() => {
            if (
              !pending ? !dirty || confirmDiscard() :
              window.confirm(
                t(
                  "Stop checking? Changes may already be saved.",
                  "停止核对？修改可能已经保存。",
                ),
              )
            ) {
              clearDraft();
              cancel();
            }
          }}
        >
          {t("Cancel", "取消")}
        </button>
      </div>
    </form>
  );
}

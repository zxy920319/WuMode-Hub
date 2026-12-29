import { milestoneOf } from "./milestone";
import { getResponse } from "./get-json";
import { postJSON } from "./post-json";
import { goalAncestors } from "./goal-reference";
import { groupSnapshot } from "./board-model";
import { useImperativeHandle, type ChangeEvent, type Ref, useMemo, useEffect, useRef, useState } from "react";
import { t } from "./pwa-language";
import { draftKey, readSession, ticketFields, restoreTicket, ticketChanges, type TicketFields } from "./board-drafts";
import { confirmReopen, type Card, url, labels } from "./board-client";
const lines = (text: string) => text.split("\n").map(v => v.trim()).filter(Boolean);

const noLabels: string[] = [];
type TextField = {
  [K in keyof TicketFields]: TicketFields[K] extends string ? K : never
}[keyof TicketFields];

export function EditTicket({
  ref,
  labelNames = noLabels,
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
  const [specs, listSpecs] = useState<{ id: string; title: string }[]>([]);
  useEffect(() => {
    const ctrl = new AbortController();
    getResponse(url + "/workspace/specs/" + project, ctrl.signal)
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
  const { descendants, parents, parentIDs, dependencies } = useMemo(() => {
    const descendants = groupSnapshot(cards, card.ID).versions;
    const parents = [], dependencies = [];
    const parentIDs = new Set<string>();
    for (const c of cards) {
      if (c.ID === card.ID || c.Archived) continue;
      const option = <option key={c.ID} value={c.ID}>{c.Key} · {c.Title}</option>;
      if (c.State !== "cancelled") dependencies.push(option);
      if (!Object.hasOwn(descendants, c.ID) &&
          (["todo", "backlog", "in_progress", "done"].includes(c.State) || c.ID === card.Parent)) {
        parents.push(option);
        parentIDs.add(c.ID);
      }
    }
    return { descendants, parents, parentIDs, dependencies };
  }, [cards, card.ID, card.Parent]);
  const structural = creating || (card.Structural ?? card.Editable);
  const editorKey = draftKey(sessionID, project, creating ? "create" : "edit", card.ID);
  const initial = useMemo(() => ticketFields(card), [card]);
  const [prior, showPrior] = useState(() => {
    const saved = readSession(editorKey, sessionID);
    return saved?.project === project && saved.id === card.ID ? saved : null;
  });
  const stale = prior && prior.version !== card.Version;
  const conflict = stale && !prior.pending;
  const [draft, setDraft] = useState(() => prior && !conflict ? restoreTicket(initial, prior) : initial);
  const [pending, keep] = useState<string>(() => prior?.pending || "");
  const [busy, setBusy] = useState(false);
  const [message, notify] = useState(() => !prior ? "" : conflict
    ? t("A newer version exists. Your draft is available below.", "已有更新版本，可在下方查看旧草稿。")
    : t("Draft restored. Check before saving.", "已恢复草稿，请核对后保存。"));
  const locked = busy || !!pending;
  const {
    kind, branch, target, source, archived, title, goal, description, priority, tags,
    parent, state, due, rank, criteria, limits, resources, tools, prepared, refs, deps,
  } = draft;
  const sources = useMemo(() => goalAncestors(cards, parent), [cards, parent]);

  function update(patch: Partial<TicketFields>) {
    setDraft(current => ({ ...current, ...patch }));
  }
  function text(key: TextField) {
    return {
      value: draft[key],
      onChange: (e: ChangeEvent<HTMLInputElement | HTMLTextAreaElement | HTMLSelectElement>) =>
        update({ [key]: e.target.value }),
    };
  }
  function multiple(key: "refs" | "deps") {
    return {
      multiple: true, disabled: locked, value: draft[key],
      onChange: (e: ChangeEvent<HTMLSelectElement>) =>
        update({ [key]: Array.from(e.target.selectedOptions, x => x.value) }),
    };
  }
  function stash(request = pending) {
    try {
      sessionStorage.setItem(
        editorKey,
        JSON.stringify({
          sessionID,
          project,
          id: card.ID,
          version: card.Version,
          ...draft,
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
  const { planEdited, contentChanged } = ticketChanges(initial, draft);
  const otherChanges = contentChanged || pending || parent !== initial.parent;
  const tagValues = useMemo(() => lines(tags), [tags]);
  const availableLabels = useMemo(() =>
    [...new Set([...labelNames, ...cards.flatMap(c => c.Tags || [])])], [cards, labelNames]);
  const labelButtons = useMemo(() => {
    const query = labelQuery.trim(), search = query.toLowerCase();
    const matches = availableLabels.filter(x => x && x !== query && x.toLowerCase().includes(search));
    if (query) matches.unshift(query);
    const selectedTags = new Set(tagValues);
    return matches.map(x => {
      const selected = selectedTags.has(x);
      const toggle = () => update({
        tags: (selected ? tagValues.filter(y => y !== x) : [...tagValues, x]).join("\n"),
      });
      return <button type="button" disabled={locked} key={x} aria-pressed={selected}
        onClick={toggle}>{selected ? "✓ " : ""}{x}</button>;
    });
  }, [labelQuery, availableLabels, tagValues, locked]);
  const states=creating ? ["todo","backlog"] : card.Restorable ? ["cancelled","todo"]
    : structural ? [...new Set(["todo","backlog","cancelled",card.State])] : [card.State];
  const missingParent=!!parent && !parentIDs.has(parent);
  // Keep the large selects intact while typing in unrelated fields.
  const parentSelect = useMemo(() => (
    <select disabled={locked || card.Archived} {...text("parent")}>
      <option value="">{t("Project root", "项目顶层")}</option>
      {missingParent && <option value={parent} disabled>{t("Parent unavailable","原父卡不可选")} · {parent}</option>}
      {parents}
    </select>
  ), [parents, parent, missingParent, locked, card.Archived]);
  const dependencySelect = useMemo(() => (
    <select {...multiple("deps")}>{dependencies}</select>
  ), [dependencies, deps, locked]);
  const illegalState=!states.includes(state);
  const issue=!pending && ((parent!==initial.parent && (missingParent || !structural)) || illegalState);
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
      if (stale) return confirmDiscard();
      if (stash()) { stashed?.(); return true; }
      return confirmDiscard();
    },
  }));
  useEffect(() => {
    if (!stale && dirty) stash();
  }, [draft, pending, prior]);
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
    const moving = !creating && parent !== initial.parent;
    const converting = !creating && kind !== initial.kind && (kind === "milestone" || initial.kind === "milestone");
    if (!pending && converting && (moving || archived !== card.Archived || ticketChanges(initial, {...draft,kind:initial.kind}).contentChanged)) {
      notify(t("Draft kept. Save other edits before changing the milestone type.", "草稿已保留。请先保存其他修改，再单独转换里程碑类型。"));
      return;
    }
    const moveOnly = moving && !contentChanged && archived === card.Archived;
    if (!pending && moving && !moveOnly && (!structural || Object.keys(descendants).length)) {
      notify(t("Save other edits separately from the move.", "请将父任务调整与其他修改分开保存。"));
      return;
    }
    if (!pending && (converting || moving)) {
      const index = new Map(cards.map(c => [c.ID,c]));
      const before = milestoneOf(index, initial.parent);
      const after = milestoneOf(index, parent);
      const affected = card.Type==="milestone" || before?.ID !== after?.ID ||
        Object.keys(descendants).some(id=>index.get(id)?.Type==="milestone");
      if (converting || affected) {
        const action = converting ? (kind==="milestone" ? t("Convert to milestone","改为里程碑") : t("Remove milestone grouping","取消里程碑归组"))
          : t("Change milestone scope","调整里程碑范围");
        const impact = t("The affected subtree will be reassessed. Earlier evidence stays in history. Active branches are unchanged.",
          "将重新核对受影响子树的交付和验收。保留历史记录，进行中的分支不会自动切换。");
        if (!window.confirm([action+" · "+card.Key+" · "+card.Title,impact].join("\n"))) return;
      }
    }
    const Reopen = !pending && (moveOnly || creating && !archived && state !== "cancelled")
      ? confirmReopen(cards, parent, moving)
      : undefined;
    if (Reopen === null) return;
    const body =
      pending ||
      JSON.stringify(converting ? {
        ID: card.ID, Project: project, Request: crypto.randomUUID(),
        Version: card.Version, Plan: {Type:kind},
      } : archiveOnly ? {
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
        ...(creating || parent !== initial.parent
          ? { Move: true, Parent: parent || null }
          : {}),
        Project: project,
        Request: crypto.randomUUID(),
        Version: card.Version,
        Title: title.trim(),
        Description: description,
        ...(source !== initial.source ? {GoalSource: source} : {}),
        Goal: goal.trim(),
        Priority: priority,
        Tags: tagValues,
      });
    stash(body);
    keep(body);
    setBusy(true);
    notify("");
    try {
      const response = await postJSON(url + "/edit", csrf, body);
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
      const read = await getResponse(url + "/" + project + "/" + card.ID);
      if (read.status === 401 && await window.witchupDrafts.expired()) return window.witchupDrafts.expire(sessionID);
      if (!read.ok) throw Error();
      const [next]: Card[] = await read.json();
      // Restoring a pending edit can reopen the already committed version.
      const sent = JSON.parse(body);
      if (sent.ID !== card.ID || sent.Project !== project ||
          !Number.isSafeInteger(sent.Version) || next?.ID !== card.ID ||
          !Number.isSafeInteger(next.Version) || next.Version <= sent.Version ||
          next.Version < card.Version || (creating && !next.Key)) throw Error();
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
  const Extra=creating?"details":"div";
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
          {...text("title")}
          readOnly={locked}
        />
      </label>
      <label>
        {t("Description", "说明")}
        <textarea rows={5} {...text("description")} readOnly={locked} />
      </label>
      <Extra className="ticket-extra">
      {creating&&<summary>{t("Additional settings","补充设置")}</summary>}
      <label>
        {t("Goal (optional)", "目标（可选）")}
        <textarea rows={3} {...text("goal")} readOnly={locked}
          placeholder={t("What will users be able to do, or what result can they verify?", "完成后，使用者能做什么，或将产生什么可以确认的结果？")} />
      </label>
      {(sources.length > 0 || source) && <label>
        {t("Reference an ancestor goal (optional)", "引用上级目标（可选）")}
        <select {...text("source")} disabled={locked}>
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
        <select {...text("priority")} disabled={locked}>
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
        {labelButtons}
      </div>
      <label>
        {t("Tags (one per line)", "标签（每行一个）")}
        <textarea rows={2} {...text("tags")} readOnly={locked} />
      </label>
      <details className="task-plan">
          <summary>{t("Requirements and AI handoff", "验收条件与 AI 交接")}
            {prepared && t(" · Prepared", " · 已准备")}
            {kind === "code" && t(" · Code", " · 代码")}
            {kind === "milestone" && t(" · Milestone", " · 里程碑")}
            {planEdited && t(" · Edited", " · 有修改")}
          </summary>
          <label>
            {t("Task type", "任务类型")}
            <select disabled={locked || !structural} {...text("kind")}>
              {(initial.kind!=="milestone" || !initial.branch) && <option value="general">{t("General", "普通")}</option>}
              {(initial.kind!=="milestone" || !!initial.branch) && <option value="code">{t("Code", "代码")}</option>}
              <option value="milestone">{t("Milestone","里程碑")}</option>
            </select>
          </label>
          {kind === "milestone" && <p role="status">{t("Subtasks deliver their own work. The milestone lead tests and verifies the goal together.", "子任务各自完成验收和单测，负责人在里程碑统一测试并核对目标。")}</p>}
          {kind === "code" && (
            <>
              <label>
                {t("Work branch", "工作分支")}
                <input
                  disabled={locked || !structural}
                  {...text("branch")}
                  placeholder="feature/…"
                />
              </label>
              <label>
                {t("Target branch", "目标分支")}
                <input
                  disabled={locked || !structural}
                  {...text("target")}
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
                onChange={e => update({ limits: limits.map((x, j) => i === j ? e.target.value : x) })}
              />
            </label>
          ))}
          <label>
            {t("Requirements (one per line)", "验收条件（每行一条）")}
            <textarea disabled={locked} rows={3} {...text("criteria")} />
          </label>
          <label>
            {t("References · URLs or file paths", "参考资料 · 链接或文件路径")}
            <textarea rows={2} disabled={locked} {...text("resources")} />
          </label>
          <label>
            {t("Skills and MCP requirements", "Skills 和 MCP 要求")}
            <textarea rows={2} disabled={locked} {...text("tools")} />
          </label>
          <label>
            {t("Linked specs", "关联规格")}
            <select {...multiple("refs")}>
              {specs.map((x) => (
                <option key={x.id} value={x.id}>
                  {x.title}
                </option>
              ))}
            </select>
          </label>
          <label>
            {t("Dependencies", "前置任务")}
            {dependencySelect}
          </label>
          <label className="ticket-choice">
            <input
              type="checkbox"
              disabled={locked}
              checked={prepared}
              onChange={(e) => update({ prepared: e.target.checked })}
            />
            {t(
              "Prepare task for agents · requires published instructions, description and requirements. Code also requires a GitHub binding and work branch. Dependencies must finish before claim.",
              "准备任务供 Agent 认领。需发布项目要求、填写描述与验收条件。代码任务还需绑定 GitHub 并填写工作分支。依赖完成后才能认领。",
            )}
          </label>
      </details>
      <label>
        {t("Parent", "父任务")}
        {parentSelect}
      </label>
      <label>
        {t("Due date", "截止日期")}
        <input type="date" disabled={locked} {...text("due")} />
      </label>
      {!creating && (
        <label className="ticket-choice">
          <input
            type="checkbox"
            checked={archived}
            disabled={locked || (!structural && !closed)}
            onChange={(e) => update({ archived: e.target.checked })}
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
          onChange={(e) => update({ rank: Number(e.target.value) })}
        />
      </label>
      <label>
        {t("Status", "状态")}
        <select disabled={locked || (!structural && !card.Restorable)} {...text("state")}>
          {illegalState && <option disabled value={state}>{labels[state] || state} · {t("Unavailable","不可选")}</option>}
          {states.map((v) => (
            <option key={v} value={v}>
              {labels[v]}
            </option>
          ))}
        </select>
      </label>
      </Extra>
      {stale && (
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
        {issue && <button type="button" onClick={() => update({ parent: initial.parent, state: initial.state })}>{t("Restore parent and status","恢复原父卡和状态")}</button>}</p>}
      <div>
        <button className="primary" disabled={busy || issue || !title.trim()}>
          {pending
            ? t("Retry save", "重试保存")
            : creating?t("Create task","创建任务"):t("Save changes", "保存修改")}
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

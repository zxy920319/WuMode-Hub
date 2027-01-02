import type { Card } from "./board-client";

export type Translate = (en: string, zh: string) => string;

// Keep only the exact placement request, never a copy of the card or CSRF.
export type MoveReceipt = { project: string; id: string; lane: number; at: string; body: string };

export function readMove(key: string, project: string, stages: readonly string[]): MoveReceipt | undefined {
  try {
    const body = sessionStorage.getItem(key);
    if (!body) return;
    const move = JSON.parse(body);
    const p = move.Placement;
    if (move.Project !== project || !move.ID || !move.Request || !p ||
        Object.keys(move).some(k => !["Project","ID","Version","Placement","Request"].includes(k))) return;
    const lane = stages.indexOf(p.Lane);
    if (lane < 0 || !Array.isArray(p.Expected)) return;
    const at = p.Anchor ? (p.After ? "after:" : "before:") + p.Anchor : "";
    return { project, id: move.ID, lane, at, body };
  } catch { return; }
}

/** Find the target lane and card anchor for a pointer drop. */
export function destinationAt(el: Element | null, y: number) {
  const column = el?.closest<HTMLElement>("[data-lane]");
  if (!column) return;
  const i = Number(column.dataset.lane);
  const target =
    el?.closest(".card-actions")?.querySelector<HTMLElement>("[data-card]") ??
    el?.closest<HTMLElement>("[data-card]");
  const rect = target?.getBoundingClientRect();
  const after = rect && y > rect.top + rect.height / 2;
  const id = target?.dataset.card;
  return { i, at: id ? (after ? "after:" : "before:") + id : "" };
}

/** Build a human-readable responsibility notice for lane transitions. */
export function moveResponsibility(
  c: Card,
  from: number,
  to: number,
  t: Translate,
) {
  if (to === 1 && from !== 1 && (!c.Assignee || c.Historical))
    return t("Move to In progress and assign to me", "移到进行中并由我负责");
  if (to === 2 && c.Assignee === "Owner" && !c.Historical)
    return t(
      "Completing releases your assignment and records you as the finisher.",
      "完成后解除当前负责关系，保留本人为完成者。",
    );
  return "";
}

/** Format server move risk warnings into confirmation lines. */
export function formatMoveWarnings(
  warnings: string[],
  byID: Map<string, Card>,
  ticketLabel: (id: string) => string,
  pendingSubtasks: number | undefined,
  t: Translate,
) {
  const reasons: Record<string, string> = {
    archived: t("The archive flag will remain.", "任务仍会保留归档标记。"),
    parent: t("An ancestor is closed or archived.", "上级任务已关闭或归档。"),
    assigned: t(
      "Moving will not stop the assigned agent.",
      "已有 Agent 认领，移动不会停止外部进程。",
    ),
    active_descendants: t(
      "Subtasks are still in progress. Moving this parent to To do leaves them running.",
      "仍有子任务进行中。将父卡退回待办不会停止子任务或改变其状态。",
    ),
    group: t("Subtasks keep their states.", "只移动父卡，子任务状态不变。"),
    cancelled: t("Reactivate a cancelled task.", "将恢复已取消的任务。"),
    reopen: t("Reopen a completed task.", "将重新打开已完成的任务。"),
    lifecycle: t(
      "Existing execution and review records are preserved.",
      "将保留已有的执行和验收记录。",
    ),
    gate: t(
      "Closing does not verify delivery or merge.",
      "手动完成不会确认交付或合并。",
    ),
    checks: t(
      "Closing does not mark checks as passed.",
      "手动完成不会将验收项标为通过。",
    ),
    dependencies: t(
      "Prerequisites lack valid results.",
      "依赖尚未完成或缺少有效成果。",
    ),
    subtasks: t(
      "Also close " + pendingSubtasks + " open subtasks.",
      "将同时关闭 " + pendingSubtasks + " 个未完成的子任务（含多级子任务）。",
    ),
  };
  return warnings.map((warning) => {
    const [id, code, dependency, seq] = warning.split(":");
    if (code === "reopen_ancestor") {
      const card = byID.get(id);
      const label = card ? card.Title + " · " + (card.Key || id) : id;
      return (
        "• " +
        label +
        " v" +
        dependency +
        " · " +
        t(
          "Returns to In progress. Previous acceptance becomes historical.",
          "将恢复为进行中。原验收将失效，历史记录保留。",
        )
      );
    }
    const reason =
      code === "defect"
        ? t("Unresolved dependency defect", "依赖存在未复核缺陷") +
          " · " +
          ticketLabel(dependency) +
          " #" +
          seq
        : reasons[code] || code;
    return "• " + ticketLabel(id) + " · " + reason;
  });
}

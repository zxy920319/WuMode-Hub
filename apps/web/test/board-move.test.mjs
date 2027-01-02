import test from "node:test";
import assert from "node:assert/strict";
import { formatMoveWarnings, moveResponsibility } from "../src/board-move.ts";

const t = (en) => en;

test("moveResponsibility explains owner assignment and completion release", () => {
  const unassigned = { ID: "1", Key: "A-1", Title: "T", State: "todo", Assignee: "", Historical: false };
  assert.match(moveResponsibility(unassigned, 0, 1, t), /In progress/);
  const owned = { ...unassigned, State: "in_progress", Assignee: "Owner" };
  assert.match(moveResponsibility(owned, 1, 2, t), /assignment/);
  assert.equal(moveResponsibility(owned, 1, 0, t), "");
});

test("formatMoveWarnings formats standard codes, reopen_ancestor and defect", () => {
  const byID = new Map([
    ["p1", { ID: "p1", Key: "HUB-1", Title: "Parent", State: "done" }],
    ["d1", { ID: "d1", Key: "HUB-2", Title: "Dep", State: "done" }],
  ]);
  const label = (id) => byID.get(id)?.Key || id;
  const lines = formatMoveWarnings(
    ["p1:reopen_ancestor:4", "p1:defect:d1:2", "p1:subtasks"],
    byID,
    label,
    3,
    t,
  );
  assert.equal(lines.length, 3);
  assert.match(lines[0], /Parent · HUB-1 v4/);
  assert.match(lines[1], /HUB-2 #2/);
  assert.match(lines[2], /3/);
});

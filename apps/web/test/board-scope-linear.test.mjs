import { test } from "node:test";
import assert from "node:assert/strict";
import { cardTrail, childIndex, labelIndex, scopedCards } from "../src/board-model.ts";
import { boardScope } from "../src/board-scope.js";

test("indexed board preserves legacy ordering and scope across malformed and mixed trees", () => {
  let seed = 397;
  const pick = n => (seed = (Math.imul(seed, 1664525) + 1013904223) >>> 0) % n;
  for (let i = 0; i < 200; i++) {
    const cards = Array.from({ length: 30 }, (_, j) => ({
      ID: String(j),
      Parent: pick(5) ? String(pick(32)) : null,
      State: pick(7) ? "todo" : "cancelled",
      Archived: !pick(11),
    }));
    const byID = new Map(cards.map(c => [c.ID, c]));
    const children = childIndex(cards);
    const rows = cards.map(c => ({
      id: c.ID, parent_ticket_id: c.Parent, state: c.State, archived: c.Archived,
    }));
    for (const scope of ["", "31", "0", String(pick(cards.length))]) {
      const trail = cardTrail(byID, scope);
      for (const history of [false, true]) {
        for (const aggregate of [false, true]) {
          const expected = boardScope(rows, [], {
            parentId: scope || null, history, view: aggregate ? "aggregate" : "level",
          });
          const actual = scopedCards(cards, byID, children, scope, trail, history, aggregate);
          assert.deepEqual(actual, expected.map(c => byID.get(c.id)));
        }
      }
    }
  }
});

test("deep board traversal is iterative and bounded by the number of cards", () => {
  let reads = 0;
  const cards = Array.from({ length: 12000 }, (_, i) => ({
    ID: String(i), get Parent() { reads++; return i === 0 ? null : String(i - 1); },
  }));
  const byID = new Map(cards.map(c => [c.ID, c]));
  const index = childIndex(cards);
  assert.deepEqual(scopedCards(cards, byID, index, "", [], false, true), cards);
  assert.deepEqual(cardTrail(byID, "11999"), cards);
  assert.ok(reads <= cards.length * 4);
});

test("label index keeps first definition, order, empty and unconfigured tags, and one entry per card", () => {
  const labels = [{ Name: "empty" }, { Name: "B", Color: "blue" }, { Name: "B", Color: "green" }];
  const cards = [{ Tags: ["A", "A", "B"] }, { Tags: ["A", "C"] }, {}, { Tags: null }];
  const result = labelIndex(labels, cards);
  assert.deepEqual([...result.keys()], ["empty", "B", "A", "C"]);
  assert.equal(result.get("B").label, labels[1]);
  for (const [name, entry] of result) {
    assert.deepEqual(entry.cards, cards.filter(c => c.Tags?.includes(name)));
  }
});

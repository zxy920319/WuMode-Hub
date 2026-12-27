import {test} from "node:test";
import assert from "node:assert/strict";
import {estimateWork} from "../src/estimate.ts";

test("a draft with no scope does not get a fabricated estimate", () => {
  assert.equal(estimateWork("edit"), null);
});
test("risk and dependency checks widen the planning range, overlapping scope is counted once", () => {
  const small = estimateWork("Correct a label in the toolbar");
  const large = estimateWork("迁移数据库并验证回滚", 3, 2, 3);
  assert.deepEqual(small, {risk:false, units:1, rounds:1, high:2});
  assert.deepEqual(large, {risk:true, units:3, rounds:7, high:21});
});

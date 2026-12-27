import test from "node:test";
import assert from "node:assert/strict";
import {mergeDate} from "../src/merge-date.ts";
test("London merge dates follow daylight saving in both languages",()=>{
  assert.equal(mergeDate("2026-03-29T23:30:00Z",false),"30/03/2026");
  assert.equal(mergeDate("2026-03-29T23:30:00Z",true),"2026/3/30");
  assert.equal(mergeDate("2026-10-25T23:30:00Z",false),"25/10/2026");
  assert.equal(mergeDate(null,true),"");
});

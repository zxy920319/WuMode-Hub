import test from "node:test";
import assert from "node:assert/strict";
import { applyDue } from "../src/board-delta.ts";
const project="12345678-9abc-4def-8123-456789abcdef";
const ID="22345678-9abc-4def-8123-456789abcdef";
const card={ID,State:"todo",Version:1,Title:"note"};
const cards=[card,{...card,ID:project}];
const event="due:"+project+":"+ID+":2:2026-12-30";

test("apply contiguous calendar events without touching other cards",()=>{
  const next=applyDue(cards,project,event);
  assert.deepEqual(next[0],{...card,Version:2,Due:"2026-12-30"});
  assert.equal(next[1],cards[1]);
  assert.equal(applyDue(next,project,event),next);
  assert.equal(applyDue(cards,ID,event),cards);
  assert.equal(applyDue(next,project,"due:"+project+":"+ID+":3:")[0].Due,"");
});
test("gaps, missing tickets, conflicting versions and unsupported edits require reconciliation",()=>{
  for (const row of [{Version:0},{Version:2},{ID:project},{State:"blocked"},{ClosedAsIs:true}])
    assert.equal(applyDue([{...card,...row}],project,event),undefined);
  assert.equal(applyDue(cards,project,event+"extra"),undefined);
});

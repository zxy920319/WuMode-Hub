import test from "node:test";
import assert from "node:assert/strict";
import { collect, needsAction } from "../src/pending-action.ts";
const p={ID:"a",Name:"Demo"};
const item=(Key,extra={})=>({p,c:{Key,ID:Key,State:"blocked",Title:Key,...extra}});
const device={project:"a",device:"one",online:true};
test("approvals win and only documented waits leave the count",()=>{
  const queue=collect([item("deps",{WaitingFor:["B"]}),item("auto",{RecoveryDevice:"one"}),
    item("approval",{Approval:true,State:"done"}),item("unknown")],[device],"2026-01-02");
  assert.deepEqual(queue.map(x=>x.kind),[3,1,4,5]);
  assert.deepEqual(queue.filter(needsAction).map(x=>x.key),["a/approval","a/unknown"]);
});
test("questions, explicit blockers and unavailable devices are not hidden",()=>{
  const items=[item("same",{WaitingFor:["B"],Reason:"owner decision"}),item("offline",{RecoveryDevice:"one"}),item("ask",{WaitingFor:["B"]})];
  const queue=collect(items,[{...device,online:false,needs:["ask"]},{...device,project:"b"}],"");
  assert.equal(queue[0].kind,0);
  assert.equal(queue.find(x=>x.c.Key==="offline").offline,true);
  assert.ok(queue.every(needsAction));
  assert.ok(collect(items.slice(0,2),null,"").every(needsAction));
});
test("preserves due and assistant items, skips closed tasks and retains a simultaneous question",()=>{
  const rows=collect([item("done",{State:"done"}),item("due",{State:"todo",Due:"2026-01-01"}),item("both",{Approval:true})],[{...device,needs:["both"]}],"2026-01-01");
  assert.deepEqual(rows.map(x=>[x.kind,x.question]),[[3,true],[2,false]]);
});

test("an unavailable presence feed retains questions observed by Home",()=>{
  const [question] = collect([item("ask",{State:"in_progress",Question:true})], null, "");
  assert.equal(question.kind,0);
  assert.ok(needsAction(question));
});

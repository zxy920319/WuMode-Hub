import test from "node:test";
import assert from "node:assert/strict";
import { outcomeSummary } from "../src/outcome-summary.ts";

function fixture(...statuses) {
  const Criteria = statuses.map((_,i)=> "criterion "+i);
  const CurrentCriteria = Criteria.map((text,i)=>({text,id:"case-"+i}));
  const Evidence = Object.fromEntries(statuses.map((result,i)=>["case-"+i,JSON.stringify({result,evidence:"run "+i})]));
  return {State:"done",Criteria,Outcomes:[{CurrentCriteria,Evidence:{...Evidence,"goal.gaps":"device offline","goal.references":"https://example.org/report"}}]};
}
test("summary and details use the same individual checks",()=>{
  const s=outcomeSummary(fixture("passed","passed","passed","passed","not_run"));
  assert.equal(s.counts.verified,4);
  assert.equal(s.counts.unverified,1);
  assert.equal(s.items[4].status,"unverified");
  assert.equal(s.gaps,"device offline");
  assert.equal(s.references,"https://example.org/report");
});
test("owner exceptions, missing and unstructured records do not pass",()=>{
  const card=fixture("waived","out_of_scope","passed","passed");
  card.Outcomes[0].Evidence["case-2"]="passed last week";
  delete card.Outcomes[0].Evidence["case-3"];
  assert.deepEqual(outcomeSummary(card).counts,{verified:0,unverified:0,waived:1,removed:1,unknown:2});
  card.Scope={closed:true,items:[{id:"A",evidence:null}]};
  assert.equal(outcomeSummary(card).counts.removed,1);
});
test("reopening, a new criterion, a changed target or a historical receipt invalidates old success",()=>{
  const card=fixture("passed");
  for (const change of [{State:"todo"},{Criteria:["new"]},{Outcomes:[{Evidence:card.Outcomes[0].Evidence}]}]){
    const s=outcomeSummary({...card,...change});
    assert.equal(s.counts.unknown,1);
    assert.equal(s.gaps,undefined);
  }
  card.Outcomes[0].CurrentCriteria[0].check={version:"v2",environment:"pi",method:"runtime"};
  assert.equal(outcomeSummary(card).counts.unknown,1);
});

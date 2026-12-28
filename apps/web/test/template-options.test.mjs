import test from "node:test";
import assert from "node:assert/strict";
import { sameTarget, templateOptions } from "../src/template-options.ts";
const base={Kind:"service",Environment:"test"};
const plan=(Target,Stage="delivered")=>({Units:{Hub:{Target,Stage}}});
test("no repository is required, old templates override delivery history",()=>{
  assert.deepEqual(templateOptions(null,null),[]);
  assert.deepEqual(templateOptions({Hub:base},{one:plan({...base,Environment:"prod"})}),[{name:"Hub",target:base,saved:true}]);
  assert.ok(sameTarget(base,{...base,Repository:0,Branch:"",Steps:[],DeckRelease:false}));
});
test("only distinct delivered targets are suggestions, never enabling release",()=>{
  const options=templateOptions(null,{a:plan(base),b:plan(base),c:plan(base,"failed"),d:plan({...base,Environment:"prod",DeckRelease:true})});
  assert.equal(options.length,2);
  assert.ok(options.every(x=>!x.target.DeckRelease));
});
test("a ledger revision alone cannot confirm the selected repository, branch or steps",()=>{
  const target={...base,Repository:42,FullName:"team/demo",Branch:"work"};
  for(const diff of [{Repository:43},{Branch:"other"},{FullName:"team/fork"},{Steps:["deploy"]},{Environment:"prod"},{DeckRelease:true}]){
    assert.equal(sameTarget(target,{...target,...diff}),false);
  }
  assert.equal(sameTarget(undefined,target),false);
});

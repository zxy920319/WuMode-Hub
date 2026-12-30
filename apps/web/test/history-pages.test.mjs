import test from "node:test";
import assert from "node:assert/strict";
import {appendMerges,groupMerges,changeSearch,readableChange} from "../src/history-pages.ts";
import {mergeDate} from "../src/merge-date.ts";

test("deduplicate pages across a London day, preserving sort and source rows",()=>{
  const rows=Array.from({length:22},(_,id)=>({id:String(id),merge:{
    merged_at:id<19?"2026-03-30T23:30:00Z":"2026-03-29T23:30:00Z"
  }}));
  const result=appendMerges(rows.slice(0,20),rows.slice(19));
  const london=iso=>mergeDate(iso,true);
  assert.equal(result.length,22);
  assert.deepEqual(groupMerges(result,false,london).map(([d,r])=>[d,r.length]),[["2026/3/31",19],["2026/3/30",3]]);
  assert.equal(groupMerges(result,true,london)[0][0],"2026/3/30");
  assert.equal(result[0].id,"0");
  assert.throws(()=>appendMerges(result,[{id:"bad",merge:{}}]));
});

test("search scopes and conservative summary fallback",()=>{
  assert.deepEqual(changeSearch(" #42 "),{field:"pr",term:"42"});
  assert.deepEqual(changeSearch("wu-21"),{field:"ticket",term:"WU-21"});
  assert.deepEqual(changeSearch("想法"),{field:"query",term:"想法"});
  assert.equal(readableChange("ticket.update","关联任务名"),"关联任务名");
  assert.equal(readableChange("abbaca99"),undefined);
  assert.equal(readableChange("修复旧链接"),"修复旧链接");
});

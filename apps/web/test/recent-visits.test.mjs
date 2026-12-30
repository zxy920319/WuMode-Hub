import {test} from "node:test";
import assert from "node:assert/strict";
import {readVisits,recordVisit} from "../src/recent-visits.ts";
test("persistent visits contain only identifiers and time, isolate sessions and tolerate unavailable storage",()=>{
  const project=crypto.randomUUID(),ticket=crypto.randomUUID(),map=new Map();
  const prior=Object.getOwnPropertyDescriptor(globalThis,"localStorage");
  try{
    Object.defineProperty(globalThis,"localStorage",{configurable:true,value:{getItem:k=>map.get(k)??null,setItem:(k,v)=>map.set(k,v)}});
    recordVisit("a",project,ticket,true);
    recordVisit("a",project,ticket,true);
    assert.deepEqual(readVisits("b",true).rows,[]);
    const rows=readVisits("a",true).rows;
    assert.equal(rows.length,1);
    assert.deepEqual(Object.keys(rows[0]),["project","ticket","at"]);
    Object.defineProperty(globalThis,"localStorage",{configurable:true,get(){throw Error()}});
    recordVisit("c",project,ticket,true);
    assert.equal(readVisits("c",true).persistent,false);
    assert.equal(readVisits("c",true).rows[0].ticket,ticket);
  }finally{if(prior)Object.defineProperty(globalThis,"localStorage",prior);else delete globalThis.localStorage;}
});

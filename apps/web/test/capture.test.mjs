import test from "node:test";
import assert from "node:assert/strict";
import { savedCapture } from "../src/capture.ts";
const ticket={ID:"a",Project:"p",Title:"Task"};
const receipt=headers=>new Response(null,{status:204,headers});
test("confirmed saves don't need a second request",async t=>{
  t.mock.method(globalThis,"fetch",()=>assert.fail("unnecessary read"));
  for (const header of ["WuMode-Ticket-Key","Witchup-Ticket-Key"])
    assert.equal((await savedCapture(ticket,assert.fail,receipt({[header]:"PR-007"}))).Key,"PR-007");
});
test("missing and conflicting headers only check the original ticket",async t=>{
  let rows=[{...ticket,Key:"PR-123"}];
  t.mock.method(globalThis,"fetch",(path,options)=>{
    assert.equal(path,"/app/board/p/a");
    assert.equal(options.method,undefined);
    return Response.json(rows);
  });
  assert.equal((await savedCapture(ticket,assert.fail,receipt({"WuMode-Ticket-Key":"PR-123","Witchup-Ticket-Key":"PR-111"}))).Key,"PR-123");
  rows[0].Title="renamed";
  await assert.rejects(savedCapture(ticket,assert.fail,receipt({})),/changed/);
  rows=[];
  assert.equal(await savedCapture(ticket,assert.fail),undefined);
});
test("expired access logs out and retains the uncertain state",async t=>{
  t.mock.method(globalThis,"fetch",()=>new Response(null,{status:401}));
  let expired=false;
  await assert.rejects(savedCapture(ticket,()=>expired=true),/denied/);
  assert.ok(expired);
});

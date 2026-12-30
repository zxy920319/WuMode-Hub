import {test} from "node:test";
import assert from "node:assert/strict";
import {noteTitle,noteLimit} from "../src/note-input.ts";

test("note title uses first nonblank line, without splitting code points",()=>{
  assert.equal(noteTitle(" \n\t 中文清单 \n- next","  "),"中文清单");
  assert.equal(noteTitle("😀".repeat(90),""),"😀".repeat(80));
  assert.equal(noteTitle("body","custom"),"custom");
  assert.equal(noteTitle(" \n",""),"");
});
test("measure limits without truncating content",()=>{
  assert.equal(noteLimit("😀".repeat(200),"😀".repeat(16384)),"");
  assert.equal(noteLimit("😀".repeat(201),"a"),"title");
  assert.equal(noteLimit("a","中".repeat(16385)),"body");
  assert.equal(noteLimit("a","b","中".repeat(342)),"origin");
});

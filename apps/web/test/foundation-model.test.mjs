import test from "node:test";
import assert from "node:assert/strict";
import {propose,suggest,preview} from "../src/foundation-model.ts";

test("quick start keeps only a description reference until accepted",()=>{
 const items=propose("Review files");
 assert.equal(items.mission.source,"description");
 assert.equal(preview(items),"");
 items.mission.state="accept";
 assert.match(preview(items),/Review files/);
 assert.equal(propose("x".repeat(900)).mission.text,"");
});
test("manual and deferred decisions survive regeneration and save",()=>{
 const items=propose("Inspect imports",{audience:"private",outcome:"not now"});
 items.verification={source:"manual",state:"accept",text:"Try a malformed import"};
 items.audience.state="ignore";
 items.outcome.state="defer";
 const next=suggest(JSON.parse(JSON.stringify(items)), JSON.stringify({verification:"do not replace",audience:"overwrite",outcome:"fast",boundary:"Ask first"}));
 assert.deepEqual(next.verification,items.verification);
 assert.deepEqual(next.audience,items.audience);
 assert.deepEqual(next.outcome,items.outcome);
 assert.equal(next.boundary.source,"suggestion");
 const text=preview(next);
 assert.match(text,/malformed import/);
 assert.doesNotMatch(text,/private|not now|Inspect imports|Ask first/);
});
test("invalid proposal leaves the current draft unchanged",()=>{
 const items=propose("Keep");
 for(const raw of ["{","[]",'{"mission":false}','{"other":"x"}'])assert.throws(()=>suggest(items,raw));
 assert.equal(items.mission.text,"Keep");
});

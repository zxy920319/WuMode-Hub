import {test} from "node:test";
import assert from "node:assert/strict";
import {localDigest,nextDigest} from "../src/notice-time.ts";

test("New York digest uses calendar days, first fold and gap shift",()=>{
  const zone="America/New_York";
  for(const [minutes,now,expected] of [
    [540,"2026-03-07T14:00","2026-03-08T13:00"],
    [540,"2026-10-31T13:00","2026-11-01T14:00"],
    [150,"2026-03-08T05:30","2026-03-08T07:30"],
    [90,"2026-11-01T04:30","2026-11-01T05:30"],
    [90,"2026-11-01T05:30","2026-11-02T06:30"],
    [15,"2026-07-02T03:59","2026-07-02T04:15"],
  ])assert.equal(nextDigest(minutes,zone,Date.parse(now+"Z")),Date.parse(expected+"Z"));
  assert.equal(localDigest(nextDigest(15,"UTC",Date.parse("2026-08-03T22:00Z")),zone),"2026-08-03 20:15");
});

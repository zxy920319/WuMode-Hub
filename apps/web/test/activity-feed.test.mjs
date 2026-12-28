import test from "node:test";
import assert from "node:assert/strict";
import { activityFeed } from "../src/activity-feed.ts";

const cursor = (b, n = "f") => ({board:b.repeat(32), notices:n.repeat(32)});
const page = (second, state = "running", project = "p") => ({
  as_of: new Date(second * 1000).toISOString(),
  total: 1, counts: {[state]:1}, items:[{bindings:[{project_id:project}]}],
});
function feed(...answers) {
  const requests = [], ctl = new AbortController();
  const stream = activityFeed("p", ctl.signal, async (url, opts) => {
    requests.push([url, opts.headers["X-Messenger-Cursor"]]);
    const v = answers.shift();
    if (v instanceof Error) throw v;
    if (typeof v === "function") return v(ctl);
    return typeof v === "number" ? new Response("", {status:v}) : Response.json(v);
  });
  return {stream, requests};
}

test("initial snapshot, duplicate and notice-only cursors, board change", async () => {
  const {stream, requests} = feed(cursor("a"), page(1), cursor("a"),
    cursor("a","e"), cursor("b"), page(2,"waiting"));
  const first = (await stream.next()).value;
  assert.equal(first.counts.running, 1);
  assert.equal(first.items, undefined);
  assert.equal((await stream.next()).value.counts.waiting, 1);
  assert.equal(requests.length, 6);
  assert.equal(requests[4][1], "a".repeat(32)+"e".repeat(32));
  assert.equal(requests[5][0], "/app/board/activity?limit=5&project_id=p");
});
test("disconnect clears data and reconnect fetches even for identical cursor", async () => {
  const {stream, requests} = feed(cursor("a"), page(2), Error(), cursor("a"),
    page(3,"idle"), cursor("b"), page(1));
  assert.equal((await stream.next()).value.counts.running, 1);
  assert.equal((await stream.next()).value, null);
  assert.equal((await stream.next()).value.counts.idle, 1);
  assert.equal(requests[3][1], undefined);
  assert.equal((await stream.next()).value, null);
});
test("deny, wrong scope and cancellation never expose data", async () => {
  const {stream} = feed(cursor("a"), 403);
  assert.equal((await stream.next()).value, null);
  assert.ok((await stream.next()).done);
  assert.equal((await feed(cursor("a"),page(1,"idle","q")).stream.next()).value, null);
  assert.ok((await feed(cursor("a"), c => {
    c.abort(); return Response.json(page(1));
  }).stream.next()).done);
});
test("expiry re-reads without waiting for another board message", async () => {
  const {stream} = feed(cursor("a"), {...page(1),valid_until:new Date(1040).toISOString()},page(2,"unknown"));
  await stream.next();
  assert.equal((await stream.next()).value.counts.unknown, 1);
});

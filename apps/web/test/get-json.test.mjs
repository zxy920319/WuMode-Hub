import test from "node:test";
import assert from "node:assert/strict";
import { setImmediate } from "node:timers/promises";
import { getResponse, getJSON, loadJSON } from "../src/get-json.ts";

test("owner reads prevent caching and redirects without hiding login expiry", async t => {
  const { signal } = new AbortController();
  t.mock.method(globalThis, "fetch", async (path, options) => {
    assert.equal(path, "/app/board");
    assert.equal(options.cache, "no-store");
    assert.equal(options.redirect, "error");
    assert.equal(options.signal, signal);
    return Response.json({ error: "expired" }, { status: 401 });
  });
  assert.equal((await getResponse("/app/board", signal)).status, 401);
  await assert.rejects(getJSON("/app/board", signal), { message: "" });
});

test("cancelled effects ignore stale results and errors even while parsing JSON", async t => {
  const requests = [];
  const events = [];
  t.mock.method(globalThis, "fetch", async (_, { signal }) => {
    const body = Promise.withResolvers();
    return { ok: true, json() { requests.push({ signal, ...body }); return body.promise; } };
  });
  const start = () => loadJSON("/app/board", data => events.push(data), () => events.push("error"));
  const old = start();
  const failed = start();
  await setImmediate();
  old();
  failed();
  start();
  start();
  await setImmediate();
  assert.ok(requests[0].signal.aborted && requests[1].signal.aborted);
  requests[0].resolve("stale");
  requests[1].reject(new Error());
  requests[2].resolve("latest");
  await setImmediate();
  requests[3].reject(new SyntaxError());
  await setImmediate();
  assert.deepEqual(events, ["latest", "error"]);
});

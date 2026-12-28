import test from "node:test";
import assert from "node:assert/strict";
import { postJSON } from "../src/post-json.ts";

test("owner commands keep their serialized retry body, cancellation and status", async t => {
  const { signal } = new AbortController();
  const raw = '{ "request": "same" }';
  const calls = [];
  t.mock.method(globalThis, "fetch", async (path, init) => {
    assert.equal(path, "/app/board/edit");
    assert.equal(init.method, "POST");
    assert.equal(init.headers["X-CSRF-Token"], "session");
    assert.equal(init.headers["Content-Type"], "application/json");
    assert.equal(init.signal, signal);
    assert.equal(init.redirect, "error");
    assert.equal(init.cache, "no-store");
    calls.push(init.body);
    return new Response(null, {status:409});
  });
  for (const data of [{request:"same"}, raw]) {
    const response = await postJSON("/app/board/edit", "session", data, signal);
    assert.equal(response.status, 409);
  }
  assert.deepEqual(calls, ['{"request":"same"}', raw]);
});

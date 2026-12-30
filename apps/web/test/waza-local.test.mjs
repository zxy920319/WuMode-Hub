import test from "node:test";
import assert from "node:assert/strict";
import { LocalDeck } from "../src/waza-local.ts";
import { receiver, endpoint, origin, workspace } from "./waza-receiver.mjs";

globalThis.location = new URL(origin);
globalThis.isSecureContext = true;
const item = {
  kind: "copy",
  id: crypto.randomUUID(),
  version: 2,
  body: "Never transmit",
  title: "Never transmit",
};

test("pair, single copy, clear and denial of late or duplicate requests", async (t) => {
  let time = Date.now(),
    packet;
  const fixture = await receiver(() => time);
  t.mock.method(globalThis, "fetch", async (url, options) => {
    assert.equal(url, endpoint);
    assert.equal(options.credentials, "omit");
    assert.equal(options.redirect, "error");
    packet = JSON.parse(options.body);
    const ack = await fixture.accept(origin, packet);
    return Response.json(ack);
  });
  const deck = await LocalDeck.connect(fixture.code, workspace);
  await deck.copied(item);
  assert.equal(fixture.events[1].id, item.id);
  assert.equal("body" in fixture.events[1], false);
  assert.equal("title" in fixture.events[1], false);
  await assert.rejects(fixture.accept(origin, packet));
  await deck.copied({ kind: "clear" });
  assert.equal(fixture.events.at(-1).kind, "clear");
  assert.equal("id" in fixture.events.at(-1), false);
  time += 7000;
  await assert.rejects(deck.copied(item));
  deck.close();
  await assert.rejects(deck.copied(item));
  assert.equal(fixture.events.length, 3);
});

test("reject wrong workspace, foreign origins, unrelated keys, expired pairing and broken receipts", async (t) => {
  let from = origin,
    time = Date.now(),
    invalid = false;
  const fixture = await receiver(() => time);
  t.mock.method(globalThis, "fetch", async (_, o) => {
    const ack = await fixture.accept(from, JSON.parse(o.body));
    return Response.json(invalid ? { ...ack, data: "invalid" } : ack);
  });
  await assert.rejects(LocalDeck.connect(fixture.code, crypto.randomUUID()));
  from = "https://other.invalid";
  await assert.rejects(LocalDeck.connect(fixture.code, workspace));
  from = origin;
  await assert.rejects(LocalDeck.connect((await receiver()).code, workspace));
  time += 62000;
  await assert.rejects(LocalDeck.connect(fixture.code, workspace));
  assert.equal(fixture.events.length, 0);
  time = Date.now();
  invalid = true;
  await assert.rejects(LocalDeck.connect(fixture.code, workspace));
});

test("pairing does not retry or fall back to a remote target", async (t) => {
  let calls = 0;
  t.mock.method(globalThis, "fetch", async (u) => {
    assert.equal(u, endpoint);
    calls++;
    throw Error("offline");
  });
  await assert.rejects(LocalDeck.connect("broken", workspace));
  assert.equal(calls, 0);
  await assert.rejects(LocalDeck.connect((await receiver()).code, workspace));
  assert.equal(calls, 1);
});

import assert from "node:assert/strict";
import { receiver, endpoint, origin } from "./waza-receiver.mjs";

export async function exercisePairing(page, item) {
  const ui = page.locator(".waza-pairing");
  const button = page.locator(".waza-copy").first();
  const deck = await receiver();
  let replay,
    previous,
    requests = 0;
  await page.route(endpoint, async (r) => {
    const req = r.request();
    const headers = {
      "Access-Control-Allow-Origin": origin,
      "Access-Control-Allow-Methods": "POST",
      "Access-Control-Allow-Headers": "content-type",
    };
    if (req.method() === "OPTIONS") return r.fulfill({ status: 204, headers });
    assert.equal(req.method(), "POST");
    assert.equal(req.headers().cookie, undefined);
    assert.equal(req.headers().referer, undefined);
    const packet = req.postDataJSON();
    assert.deepEqual(Object.keys(packet).sort(), ["data", "iv", "pair"]);
    requests++;
    if (replay) return r.fulfill({ json: previous, headers });
    const reply = await deck.accept(req.headers().origin, packet);
    await assert.rejects(deck.accept(origin, packet));
    await assert.rejects(deck.accept("https://other.invalid", packet));
    previous = reply;
    await r.fulfill({ json: reply, headers });
  });
  await ui.getByText(/未登记到本机/).waitFor();
  assert.equal(requests, 0);
  await ui.getByText("配对本机 Deck").click();
  await ui.locator("input").fill(deck.code);
  await ui.getByText("配对", { exact: true }).click();
  await ui.getByText("断开本机 Deck").waitFor();
  await page.evaluate(() => (window.failWrite = true));
  await button.click();
  await page.locator("dialog[open] textarea").waitFor();
  assert.equal(requests, 1);
  await page.locator("dialog[open] button").click();
  await page.evaluate(() => (window.failWrite = false));
  await button.click();
  await ui.getByText(/已复制并登记/).waitFor();
  assert.equal(await page.evaluate(() => window.copied), item.body);
  const event = deck.events.at(-1);
  assert.equal(event.id, item.id);
  assert.equal(event.version, item.version);
  assert.equal(event.kind, "copy");
  await page.reload();
  await ui.getByText("断开本机 Deck").waitFor();
  replay = true;
  await page.evaluate(() => (window.copied = null));
  await button.click();
  await ui.getByText(/未登记到本机/).waitFor();
  assert.equal(requests, 3);
  assert.equal(await page.evaluate(() => window.copied), item.body);
  await page.unroute(endpoint);
}

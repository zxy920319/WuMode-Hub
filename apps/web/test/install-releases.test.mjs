import test from "node:test";
import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import { readFile } from "node:fs/promises";
import preview from "../../../deploy/install/preview.json" with { type: "json" };
import { createPlan } from "../../../deploy/install/plan.mjs";
import { selectPreview } from "../../../deploy/install/releases.mjs";
import { renderPage, renderScript } from "../../../deploy/install/bundle.mjs";

const hash = data => createHash("sha256").update(data).digest("hex");
const input = { mode: "split", network: "lan", language: "zh", cli: true, deck: true, notifications: false };

function registry() {
  const data = new Map(), lists = { cli: [], deck: [], hub: [] };
  function add(id, tag, day, names) {
    const repo = { deck:"Deck", cli:"Cli", hub:"Hub" }[id];
    const record = { tag_name: tag, draft: false, prerelease: true, body: "WuMode-Install: preview-v1",
      published_at: "2026-12-" + day + "T01:00:00Z", assets: [] };
    function asset(name, text) {
      const url = "https://github.com/zxy920319/WuMode-" + repo + "/releases/download/" + tag + "/" + name;
      data.set(url, text);
      record.assets.push({ name, browser_download_url: url, size: text.length,
        state: "uploaded", digest: "sha256:" + hash(text) });
    }
    const sums = names.map(name => {
      const content = tag + name;
      asset(name, content);
      return hash(content) + "  " + name;
    });
    asset("SHA256SUMS.txt", sums.join("\n") + "\n");
    lists[id].push(record);
    return record;
  }
  return { add, data, select: () => selectPreview(id => lists[id], url => new Response(data.get(url))) };
}

test("preview snapshot and distributed Windows script agree with historical signed assets", async () => {
  const { cli, deck } = preview.components;
  assert.equal(cli.selected.tag, "cli-2026.12.28");
  assert.equal(deck.selected.tag, "v0.1.68");
  const script = await renderScript(preview);
  assert.equal(script, await readFile(new URL("../../../deploy/install/setup.ps1", import.meta.url), "utf8"));
  for (const component of [cli, deck]) {
    const file = component.selected.files[0];
    assert.ok(script.includes(file.sha256));
    assert.ok((await renderPage(preview)).includes(file.url));
    assert.ok(createPlan(input).steps[1].text.includes(file.url));
  }
});

test("only verified, compatible public previews advance the selection", async () => {
  const r = registry();
  const deck = v => r.add("deck", "v0.1." + v, v, ["WuMode-0.1." + v + "-x64.msi"]);
  deck(18);
  deck(19).assets.shift();
  deck(20).body = "WuMode-Install: preview-v2";
  deck(21).draft = true;
  deck(22).prerelease = false;
  const bad = deck(23);
  r.data.set(bad.assets[0].browser_download_url, "corrupted");
  deck(24).assets[0].browser_download_url = "https://example.invalid/";
  deck(25).assets.push({ name: "SHA256SUMS.txt" });
  const result = await r.select();
  assert.equal(result.components.deck.selected.tag, "v0.1.18");
  assert.deepEqual(result.components.deck.rejected.map(x => x.reason),
    ["missing-asset", "invalid-metadata", "digest-mismatch", "incompatible", "missing-asset"]);
  deck(26);
  const updated = await r.select();
  assert.equal(updated.components.deck.selected.tag, "v0.1.26");
  assert.match(await renderScript(updated), /WuMode-0\.1\.26-x64\.msi/);
  const desktop = createPlan({ ...input, mode:"desktop", cli:false, network:null }, updated);
  assert.match(desktop.steps[0].text, /v0\.1\.26.*WuMode-0\.1\.26-x64\.msi/);
  assert.match(desktop.steps[0].text, /setup\.ps1 -Mode Desktop/);
});

test("a missing service blocks related commands only, and partial kits do not replace a complete set", async () => {
  const r = registry();
  r.add("cli", "cli-2026.12.29", 29, ["wumode.exe"]);
  r.add("hub", "hub-2026.12.28", 28, []);
  const missing = await r.select();
  const plan = createPlan(input, missing);
  assert.match(plan.notice, /Hub \/ Deck/);
  for (const step of plan.steps) assert.doesNotMatch(step.text, /bash setup-server|\\setup\.ps1/);
  const existing = createPlan({ ...input, mode:"existing", network:null, deck:false }, missing);
  assert.equal(existing.notice, "");
  assert.match(existing.steps[0].text, /setup\.ps1 -Mode Existing/);
  const names = ["amd64","arm64"].flatMap(arch => ["","-messages"].map(s =>
    "wumode-0123456789ab-linux-" + arch + s + ".zip"));
  r.add("hub", "hub-2026.12.29", 29, names);
  r.add("hub", "hub-2026.12.30", 30, names.slice(1));
  const ok = await r.select();
  assert.equal(ok.components.hub.selected.tag, "hub-2026.12.29");
  const split = createPlan({ ...input, deck:false, notifications:true }, ok);
  assert.match(split.steps[0].text, /arm64-messages\.zip/);
  assert.doesNotMatch(split.steps[0].text, /amd64\.zip/);
  assert.match(split.steps[0].text, /bash setup-server\.sh.*--notifications/);
  assert.match(split.steps[1].text, /setup\.ps1 -Mode Existing/);
});

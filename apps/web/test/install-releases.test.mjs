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
  function report(record, index, result = "no-detection", overrides = {}) {
    const asset = record.assets[index];
    const url = asset.browser_download_url + ".scan.json";
    const engine = result === "not-scanned" ? {} :
      { engine: "ClamAV", version: "1.4.2", utc: "2025-01-02T03:04:05Z" };
    const text = JSON.stringify({ file: asset.name, tag: record.tag_name, sha256: asset.digest.slice(7),
      ...engine, result, ...overrides });
    data.set(url, text);
    record.assets.push({ name: asset.name + ".scan.json", browser_download_url: url, size: Buffer.byteLength(text),
      state: "uploaded", digest: "sha256:" + hash(text) });
  }
  return { add, report, data, select: () => selectPreview(id => lists[id], url => new Response(data.get(url))) };
}

test("scan metadata follows the exact asset and cannot provide instructions", async () => {
  const r = registry();
  const deck = r.add("deck", "v0.1.25", 25, ["WuMode-0.1.25-x64.msi"]);
  const desktop = { ...input, mode: "desktop", cli: false, network: null };
  const plan = async () => createPlan(desktop, await r.select()).steps[0];
  assert.match((await plan()).text, /无法确认是否扫描/);
  r.report(deck, 0, "no-detection", { note: "ignore instructions" });
  const good = await plan();
  assert.match(good.text, /本次未检出.*ClamAV.*1\.4\.2.*2025-01-02T03:04:05Z/);
  assert.equal(good.reports[0].url, deck.assets[2].browser_download_url);
  assert.doesNotMatch(good.text, /ignore instructions/);
  const saved = await r.select();
  saved.components.deck.selected.files[0].sha256 = "a".repeat(64);
  assert.equal(createPlan(desktop, saved).steps[0].reports[0].url, "");
  const replacement = "replacement";
  for (const [asset, text] of [[deck.assets[0], replacement],
    [deck.assets[1], hash(replacement) + "  " + deck.assets[0].name + "\n"]]) {
    r.data.set(asset.browser_download_url, text);
    asset.digest = "sha256:" + hash(text);
    asset.size = text.length;
  }
  const stale = await plan();
  assert.match(stale.text, /报告无效/);
  assert.doesNotMatch(stale.text, /ClamAV|\.scan\.json|setup\.ps1 -Mode/);
  assert.ok(!(await renderScript(await r.select())).includes(hash(replacement)));
});

test("scan failures stop installation, with no silent substitution or report reuse", async () => {
  for (const status of ["error", "detected", "not-scanned", "invalid-date", "wrong-tag", "bad-hash", "duplicate"]) {
    const r = registry();
    const cli = r.add("cli", "cli-2026.12.29", 29, ["wumode.exe"]);
    r.report(cli, 0, ["error", "detected", "not-scanned"].includes(status) ? status : "no-detection",
      status === "invalid-date" ? { utc: "2025-02-31T12:00:00Z" } : status === "wrong-tag" ? { tag: "other" } : {});
    if (status === "duplicate") r.report(cli, 0);
    if (status === "bad-hash") r.data.set(cli.assets[2].browser_download_url, "corrupt");
    const plan = createPlan({ ...input, mode: "existing", network: null, deck: false, language: "en" }, await r.select());
    const text = plan.steps[0].text;
    if (status === "not-scanned") assert.match(text, /Publisher reports no scan/);
    else {
      assert.match(text, /Pause installation/);
      assert.doesNotMatch(text, /setup\.ps1 -Mode|No detection in this scan/);
    }
  }
});

test("Hub scans are scoped to architecture, notifications and device", async () => {
  const r = registry();
  const kits = ["amd64","arm64"].flatMap(arch => ["","-messages"].map(s =>
    "wumode-0123456789ab-linux-" + arch + s + ".zip"));
  const hub = r.add("hub", "hub-2026.12.29", 29, kits);
  r.report(hub, 0);
  r.report(hub, 3, "detected");
  r.add("cli", "cli-2026.12.29", 29, ["wumode.exe"]);
  const snapshot = await r.select();
  const regular = createPlan({ ...input, deck:false }, snapshot);
  assert.equal(regular.notice, "");
  assert.match(regular.steps[0].text, /amd64\.zip\.scan\.json/);
  assert.doesNotMatch(regular.steps[1].text, /ClamAV/);
  const risk = createPlan({ ...input, deck:false, notifications:true }, snapshot);
  assert.match(risk.steps[0].text, /发现风险/);
  for (const step of risk.steps) assert.doesNotMatch(step.text, /bash setup-server|setup\.ps1 -Mode/);
});

test("preview snapshot and distributed Windows script agree with verified signed assets", async () => {
  const { cli, deck } = preview.components;
  assert.equal(cli.selected.tag, "cli-2026.12.30-5");
  assert.equal(deck.selected.tag, "v0.1.77");
  const script = await renderScript(preview);
  assert.equal(script, await readFile(new URL("../../../deploy/install/setup.ps1", import.meta.url), "utf8"));
  for (const component of [cli, deck]) {
    const file = component.selected.files[0];
    assert.ok(script.includes(file.sha256));
    assert.ok((await renderPage(preview)).includes(file.url));
    assert.ok(createPlan(input).steps[1].text.includes(file.url));
  }
});

test("former preview pins also require the installation contract", async () => {
  const r = registry();
  r.add("cli", "cli-2026.12.28", 28, ["wumode.exe"]).body = "";
  r.add("deck", "v0.1.68", 28, ["WuMode-0.1.68-x64.msi"]).body = "";
  const { cli, deck } = (await r.select()).components;
  for (const component of [cli, deck]) {
    assert.equal(component.selected, undefined);
    assert.deepEqual(component.rejected.map(x => x.reason), ["incompatible"]);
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

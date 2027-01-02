import test from "node:test";
import assert from "node:assert/strict";
import { audit, channels } from "./audit.mjs";
import { selectPreview } from "./releases.mjs";

const sha = "a".repeat(40);
const other = "b".repeat(40);
const hash = "c".repeat(64);
const signature = { status: "Valid", signer: "7659F19EFED17A64E7D5FF38842D7B8823412D34" };

function fixture() {
  const main = { cli: sha, deck: sha, hub: sha, messenger: sha, website: sha };
  const observations = { build: { ...main }, beforeSwitch: { ...main },
    running: { hub: sha, messenger: sha }, memory: { gitHead: sha, head: sha, active: sha } };
  const distribution = {}, catalog = { components: {} }, downloads = { setup: {} };
  const native = { cli: signature, deck: signature, revision: sha, version: "1.2.3", kits: {},
    pc: { cli: sha, deck: sha, deckCli: sha, deckVersion: "1.2.3",
      cliSignature: signature, deckSignature: signature, deckCliSignature: signature } };
  let html = "";
  for (const [repo, tag] of [["Cli","cli-2026.12.31"],["Deck","v1.2.3"],["Hub","hub-2026.12.31"]]) {
    const id = repo.toLowerCase();
    distribution[id] = { preview: { draft: false, prerelease: true, tag_name: tag, target_commitish: sha } };
    downloads.setup[repo] = tag;
    const files = [];
    function add(name, fields) {
      const file = { name, url: "https://example.org/" + name, size: 12, sha256: hash, ...fields,
        scan: { file: name, tag, sha256: hash, reportHash: hash, utc: "2026-01-01T00:00:00Z",
          engine: "ClamAV", version: "1.2", result: "no-detection" } };
      html += file.url + " " + file.sha256 + "\n";
      files.push(file);
    }
    if (id === "hub") {
      for (const arch of ["amd64","arm64"]) for (const notifications of [true,false]) {
        const name = "wumode-aaaaaaaaaaaa-linux-" + arch + (notifications ? "-messages" : "") + ".zip";
        add(name, { arch, notifications, platform: "linux", revision: sha.slice(0,12) });
        native.kits[name] = { Arch: arch, Messaging: notifications, Revision: sha, Core: "sha256:" + hash,
          ...(notifications && { MessengerRevision: sha, Messenger: "sha256:" + hash, Broker: "sha256:" + hash }) };
      }
      downloads.Hub = { tag, channel: "Preview", packages: structuredClone(files) };
    } else {
      add(id === "cli" ? "wumode.exe" : "WuMode-1.2.3-x64.msi");
      downloads[repo] = { tag, channel: "Preview", file: files[0].name, hash, pair: "1.2.3" };
    }
    catalog.components[id] = { selected: { tag, files } };
  }
  native.setup = { catalog: structuredClone(catalog), page: structuredClone(catalog) };
  const snapshot = structuredClone(catalog);
  snapshot.components.hub = { unavailable: "no-preview" };
  const pins = structuredClone({ cli: catalog.components.cli.selected, deck: catalog.components.deck.selected });
  return { main, tags: { cli: sha, deck: sha, hub: sha }, catalog, native, downloads, site: sha,
    pages: { "download/": html, "zh/download/": html }, snapshot, pins, distribution, observations };
}

test("complete set passes; aligned Memory updates need no software rebuild", () => {
  const data = fixture();
  assert.equal(audit(data).ok, true);
  data.observations.memory = { gitHead: other, head: other, active: other };
  assert.equal(audit(data).ok, true);
  data.observations.memory.active = sha;
  assert.equal(audit(data).softwareCurrent, true);
  assert.equal(audit(data).ok, false);
});

const kit = "wumode-aaaaaaaaaaaa-linux-arm64-messages.zip";
for (const [reason, change] of [
  ["hub: incomplete-kits", x => x.catalog.components.hub = { rejected: [{reason:"incomplete-kits"}] }],
  ["hub: kit manifest", x => delete x.native.kits[kit]],
  ["hub: mixed core", x => x.native.kits[kit].Core = "sha256:" + "d".repeat(64)],
  ["messenger: mixed", x => x.native.kits[kit].MessengerRevision = other],
  ["deck: signature", x => x.native.deck = { ...signature, signer: "unknown" }],
  ["cli: signature", x => x.native.cli = { ...signature, status: "UnknownError" }],
  ["cli: embedded", x => x.native.revision = other],
  ["deck: MSI", x => x.native.version = "1.2.4"],
  ["cli: scan", x => delete x.catalog.components.cli.selected.files[0].scan],
  ["deck: website Windows", x => x.downloads.Deck.hash = "wrong"],
  ["hub: zh/download/", x => x.pages["zh/download/"] = ""],
  ["cli: offline", x => x.snapshot.components.cli.selected.tag = "old"],
  ["deck: setup.ps1", x => delete x.pins.deck],
  ["cli: wrong channel", x => x.distribution.cli.preview.prerelease = false],
  ["hub: runtime unknown", x => delete x.observations.running.hub],
  ["deckCli: bundled", x => x.native.pc.deckCli = other],
  ["hub: built from different", x => x.observations.build.hub = other],
  ["deck: main moved", x => x.observations.beforeSwitch.deck = other],
  ["cli: pre-switch main unknown", x => delete x.observations.beforeSwitch],
  ["cli: pre-build main unknown", x => x.observations.build.cli = sha.slice(0,12)],
  ["website: release differs", x => x.main.website = other],
]) test(reason, () => {
  const data = fixture();
  change(data);
  const result = audit(data);
  assert.equal(result.ok, false);
  assert(result.issues.some(issue => issue.startsWith(reason)), JSON.stringify(result.issues));
});

test("selectPreview skips newer stable and draft releases and refuses a missing kit", async () => {
  const row = { draft: false, prerelease: true, published_at: "2026-01-01", tag_name: "hub-2026.01.01",
    body: "WuMode-Install: preview-v1", assets: [] };
  const stable = { ...row, published_at: "2026-01-02", tag_name: "hub-2026.01.02", prerelease: false };
  const draft = { ...row, published_at: "2026-01-03", tag_name: "hub-2026.01.03", draft: true };
  const list = [stable, draft, row];
  assert.deepEqual(channels(list), { preview: row, stable });
  const result = await selectPreview(id => id === "hub" ? list : []);
  assert.deepEqual(result.components.hub.rejected, [{ tag: row.tag_name, reason: "incomplete-kits" }]);
});

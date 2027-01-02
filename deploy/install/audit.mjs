import { isDeepStrictEqual as same, promisify } from "node:util";
import { execFile } from "node:child_process";
import { createReadStream } from "node:fs";
import { readFile } from "node:fs/promises";
import { createHash } from "node:crypto";
import { resolve, join } from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";
import { releases, selectPreview } from "./releases.mjs";
import { scanStatus } from "./plan.mjs";
import offline from "./preview.json" with { type: "json" };

const run = promisify(execFile);
const ids = ["cli", "deck", "hub"];
const repos = { cli: "Cli", deck: "Deck", hub: "Hub", messenger: "Messenger", website: "Website" };
const signer = "7659F19EFED17A64E7D5FF38842D7B8823412D34";
const commit = value => typeof value === "string" && /^[a-f0-9]{40}$/.test(value);
const image = value => /^sha256:[a-f0-9]{64}$/.test(value);
const trusted = signature => signature?.status === "Valid" && signature.signer === signer;
const attempt = async fn => { try { return await fn(); } catch { return null; } };

export function channels(rows) {
  const latest = preview => rows.filter(r => r.draft === false && r.prerelease === preview &&
    Number.isFinite(Date.parse(r.published_at))).sort((a,b) => Date.parse(b.published_at) - Date.parse(a.published_at))[0];
  return { preview: latest(true), stable: latest(false) };
}

// Evaluate separate observations. Never fill a missing build/switch/runtime from a tag.
export function audit({ main, tags, catalog, distribution, native, downloads, pages, site, snapshot,
  pins, observations = {}, attachmentErrors = [] }) {
  const issues = [...attachmentErrors];
  const fail = (id, reason) => issues.push(id + ": " + reason);
  const { build, beforeSwitch, memory } = observations;
  const running = { ...native?.pc, hub: observations.running?.hub, messenger: observations.running?.messenger, website: site };
  const source = { ...tags, website: site };
  const packages = {};
  const kitCores = new Map();
  const setup = native?.setup;
  if (!setup?.catalog || !same(setup.catalog, setup.page)) fail("setup", "archive/page mismatch or missing");
  const selections = {};
  for (const id of ids) {
    const { preview, stable } = distribution[id];
    const part = catalog.components[id];
    const selected = part?.selected;
    const tag = selected?.tag;
    const saved = snapshot?.components?.[id]?.selected;
    selections[id] = { preview: preview?.tag_name ?? null, stable: stable?.tag_name ?? null,
      offline: saved?.tag ?? null, dynamic: tag ?? null, website: downloads?.[repos[id]]?.tag ?? null };
    if (!selected) {
      fail(id, part?.rejected?.[0]?.reason ?? "missing preview");
      continue;
    }
    if (preview?.prerelease !== true || preview.draft !== false || tag !== preview.tag_name ||
        tag === stable?.tag_name) fail(id, "wrong channel or older preview");
    if (preview?.target_commitish !== tags[id]) fail(id, "tag/source mismatch");
    if (!same(setup?.catalog?.components?.[id]?.selected, selected)) fail(id, "setup catalog drift");
    // The source snapshot precedes the Hub build. It may explicitly omit Hub.
    if (!(id === "hub" && !saved && snapshot?.components?.hub?.unavailable === "no-preview") &&
        !same(saved, selected)) fail(id, "offline snapshot drift");
    if (id !== "hub" && !same(pins?.[id], selected)) fail(id, "setup.ps1 pins");
    const web = downloads?.[repos[id]];
    if (web?.channel !== "Preview" || web.tag !== tag || downloads?.setup?.[repos[id]] !== tag)
      fail(id, "website channel/tag");
    if (id === "hub" && web?.packages?.length !== 4) fail(id, "website kit count");
    packages[id] = selected.files.map(f => ({ name: f.name, sha256: f.sha256, scan: scanStatus(f, tag),
      reportHash: f.scan?.reportHash }));
    for (const f of selected.files) {
      for (const path of ["download/", "zh/download/"]) {
        if (!pages?.[path]?.includes(f.url) || !pages[path].includes(f.sha256)) fail(id, path + " " + f.name);
      }
      if (scanStatus(f, tag) !== "no-detection") fail(id, "scan " + f.name);
      if (id !== "hub") {
        if (web?.hash !== f.sha256 || web?.file !== f.name || web?.pair !== catalog.components.deck?.selected?.tag.slice(1))
          fail(id, "website Windows pair/digest");
        if (!trusted(native?.[id])) fail(id, "signature unverified");
        continue;
      }
      if (!web?.packages?.some(p => ["name","url","sha256","size","arch","notifications","platform"]
        .every(k => p[k] === f[k]))) fail(id, "website " + f.name);
      const m = native?.kits?.[f.name];
      if (!m || m.Arch !== f.arch || m.Messaging !== f.notifications || m.Revision !== tags.hub ||
          !tags.hub?.startsWith(f.revision) || !image(m.Core)) {
        fail(id, "kit manifest " + f.name);
        continue;
      }
      if (kitCores.has(f.arch) && kitCores.get(f.arch) !== m.Core) fail(id, "mixed core " + f.arch);
      kitCores.set(f.arch, m.Core);
      if (f.notifications) {
        if (!image(m.Messenger) || !image(m.Broker) || !commit(m.MessengerRevision) ||
            (source.messenger && source.messenger !== m.MessengerRevision)) fail("messenger", "mixed or missing " + f.name);
        source.messenger = m.MessengerRevision;
      } else if (m.Messenger || m.MessengerRevision || m.Broker) fail(id, "unexpected messaging " + f.name);
    }
  }
  if (!commit(native?.revision) || native.revision !== tags.cli) fail("cli", "embedded revision");
  if (!native?.version || "v" + native.version !== selections.deck.preview) fail("deck", "MSI product version");
  if (!running?.deckVersion || running.deckVersion !== native?.version) fail("deck", "running version unknown or different");
  for (const key of ["cli", "deck", "deckCli"]) {
    if (!trusted(running[key + "Signature"])) fail(key, "local signature unverified");
  }
  if (!commit(running.deckCli) || running.deckCli !== tags.cli) fail("deckCli", "bundled runtime unknown or different");
  for (const id of Object.keys(repos)) {
    if (!commit(source[id])) fail(id, "release source unknown");
    if (!commit(main[id])) fail(id, "main unknown");
    else if (source[id] !== main[id]) fail(id, "release differs from main");
    if (!commit(build?.[id])) fail(id, "pre-build main unknown");
    else if (source[id] !== build[id]) fail(id, "built from different revision");
    if (!commit(beforeSwitch?.[id])) fail(id, "pre-switch main unknown");
    else if (beforeSwitch[id] !== build?.[id] || beforeSwitch[id] !== main[id]) fail(id, "main moved; rebuild");
    const actual = running[id];
    if (!commit(actual)) fail(id, "runtime unknown");
    else {
      if (actual !== source[id]) fail(id, "runtime differs from release");
      if (actual !== main[id]) fail(id, "runtime differs from main");
    }
  }
  const memoryAligned = commit(memory?.gitHead) && memory.gitHead === memory.head && memory.head === memory.active;
  const softwareCurrent = issues.length === 0;
  if (!memoryAligned) fail("memory", "local main/index unknown or different");
  const recorded = phase => Object.fromEntries(Object.keys(repos).map(id => [id, commit(phase?.[id]) ? phase[id] : null]));
  return { ok: !issues.length, softwareCurrent, issues, main, build: recorded(build), beforeSwitch: recorded(beforeSwitch),
    source, running, selections,
    packages, cli: native?.cli, deck: native?.deck, embeddedCli: native?.revision, msi: native?.version,
    memory: { gitHead: memory?.gitHead, head: memory?.head, active: memory?.active, aligned: memoryAligned } };
}

async function refs(id) {
  const { stdout } = await run("git", ["ls-remote", "https://github.com/zxy920319/WuMode-" +
    repos[id] + ".git", "refs/heads/main", "refs/tags/*"], { timeout: 30000 });
  return Object.fromEntries(stdout.trim().split(/\r?\n/).map(line => line.split("\t").reverse()));
}

async function digest(path) {
  const hash = createHash("sha256");
  for await (const chunk of createReadStream(path)) hash.update(chunk);
  return hash.digest("hex");
}

async function inspect(root, msi) {
  const { stdout } = await run("pwsh", ["-NoProfile", "-NonInteractive", "-File",
    fileURLToPath(new URL("./inspect-release.ps1", import.meta.url)), "-Root", root, "-Msi", msi],
    { timeout: 180000 });
  return JSON.parse(stdout);
}

async function website(path) {
  const response = await fetch("https://wumode.com/" + path, { signal: AbortSignal.timeout(20000), redirect: "error" });
  if (!response.ok) throw Error("website unavailable");
  return response.text();
}

async function readHeads() {
  const main = {}, remotes = {};
  await Promise.all(Object.keys(repos).map(async id => {
    remotes[id] = await attempt(() => refs(id));
    main[id] = remotes[id]?.["refs/heads/main"] ?? null;
  }));
  return { main, remotes };
}

export async function collect(root) {
  const tags = {}, distribution = {}, attachmentErrors = [];
  const { main, remotes } = await readHeads();
  await Promise.all(ids.map(async id => {
    const remote = remotes[id];
    const pair = distribution[id] = channels(await attempt(() => releases(id)) ?? []);
    const ref = "refs/tags/" + pair.preview?.tag_name;
    tags[id] = remote?.[ref + "^{}"] ?? remote?.[ref] ?? null;
  }));
  const hub = name => join(root, "Hub", name);
  const [site, downloads, observations, pins, native, revision, en, zh] = await Promise.all([
    attempt(async () => (await website("revision.txt")).trim()),
    attempt(async () => JSON.parse(await website("downloads.json"))),
    attempt(async () => JSON.parse(await readFile(join(root,"observations.json"), "utf8"))),
    attempt(async () => JSON.parse((await readFile(hub("setup.ps1"),"utf8")).match(/^\$preview = '(.+)' \| ConvertFrom-Json$/m)[1])),
    attempt(() => inspect(root, "WuMode-" + distribution.deck.preview?.tag_name.slice(1) + "-x64.msi")),
    attempt(async () => {
      const { stdout } = await run("go", ["version", "-m", join(root,"Cli","wumode.exe")]);
      return stdout.includes("vcs.modified=false") ? stdout.match(/vcs.revision=([a-f0-9]{40})\s/)[1] : null;
    }),
    attempt(() => website("download/")),
    attempt(() => website("zh/download/")),
  ]);
  // Only serve the latest candidate from disk. No fallback to old good files.
  const catalog = await selectPreview(id => [distribution[id].preview].filter(Boolean), url => {
    const [, , , , repo, , , , name] = url.split("/");
    if (!/^[\w.-]+$/.test(name)) throw Error("invalid-metadata");
    return { body: createReadStream(join(root,repo.slice(7),name)) };
  });
  const sums = (await attempt(() => readFile(hub("ATTACHMENTS.sha256"),"utf8")))?.trim().split(/\r?\n/) ?? [];
  const assets = distribution.hub.preview?.assets ?? [];
  for (const required of ["install.md","setup.ps1","setup-server.sh","WuMode-Setup.zip","alpine-sources.zip"]) {
    if (!assets.some(a => a.name === required)) attachmentErrors.push("hub: missing " + required);
  }
  if (sums.length !== assets.length - 1 || !assets.some(a => a.name === "ATTACHMENTS.sha256"))
    attachmentErrors.push("hub: incomplete attachment list");
  for (const id of ids) {
    for (const asset of distribution[id].preview?.assets ?? []) {
      const name = asset.name;
      if (!/^[\w.-]+$/.test(name) || name === "." || name === "..") {
        attachmentErrors.push(id + ": invalid asset name");
        continue;
      }
      const hash = await attempt(() => digest(join(root, repos[id], name)));
      if (!hash || asset.state !== "uploaded" || asset.digest !== "sha256:" + hash ||
          (id === "hub" && name !== "ATTACHMENTS.sha256" && !sums.includes(hash + "  " + name)))
        attachmentErrors.push(id + ": missing or corrupt " + name);
      if (id === "hub" && ["setup.ps1","setup-server.sh","install.md"].includes(name) &&
          native?.setup?.catalog?.sha256?.[name === "install.md" ? name : "deploy/install/" + name] !== hash)
        attachmentErrors.push("hub: bundled " + name);
    }
  }
  return audit({ main, tags, distribution, catalog, native: { ...native, revision }, site, downloads,
    pages: { "download/": en, "zh/download/": zh },
    observations: observations ?? {}, snapshot: offline, pins, attachmentErrors });
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  if (process.argv.length !== 3) throw Error("Usage: node deploy/install/audit.mjs --heads | RELEASE_DIRECTORY");
  if (process.argv[2] === "--heads") {
    const { main } = await readHeads();
    console.log(JSON.stringify(main, null, 2));
    process.exitCode = Object.values(main).every(commit) ? 0 : 1;
  } else {
    const result = await collect(resolve(process.argv[2]));
    console.log(JSON.stringify(result, null, 2));
    process.exitCode = result.ok ? 0 : 1;
  }
}

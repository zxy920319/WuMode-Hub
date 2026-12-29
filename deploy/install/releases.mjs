// Public metadata and downloads only. No credentials, execution or publication.
import { createHash } from "node:crypto";
import { scanStatus } from "./plan.mjs";

const repos = { cli: "Cli", deck: "Deck", hub: "Hub" };
const legacy = {
  "cli-2026.12.28": "aee8da8a93b93b6257ef07d7bbdfada8a23bab2bd44877f3bd8d66adaa6102f9",
  "v0.1.68": "3d1f9947f7fe5db60e9d74fb0f8d28845d83e385c4963f85cace8d9e70bf4fa2",
};
const tags = {
  cli: /^cli-\d{4}\.\d{2}\.\d{2}(?:-\d+)?$/,
  deck: /^v\d{1,4}\.\d{1,4}\.\d{1,4}$/,
  hub: /^hub-\d{4}\.\d{2}\.\d{2}(?:-\d+)?$/,
};
const kit = /^wumode-([0-9a-f]{12})-linux-(amd64|arm64)(-messages)?\.zip$/;
const contract = "preview-v1";
const repo = id => "zxy920319/WuMode-" + repos[id];

async function request(url) {
  const response = await fetch(url, { signal: AbortSignal.timeout(120000) });
  if (!response.ok) throw Error("HTTP " + response.status);
  return response;
}

export async function releases(id) {
  const list = [];
  for (let page = 1; page <= 10; page++) {
    const response = await request("https://api.github.com/repos/" + repo(id) +
      "/releases?per_page=100&page=" + page);
    const rows = await response.json();
    if (!Array.isArray(rows)) throw Error("Invalid release list");
    list.push(...rows);
    if (rows.length < 100) return list;
  }
  throw Error("Incomplete release list");
}

async function download(release, name, requestAsset, text = false) {
  const matches = release.assets.filter(a => a.name === name);
  if (matches.length !== 1 || matches[0].state !== "uploaded") throw Error("missing-asset");
  const asset = matches[0];
  const url = release.url + "/" + name;
  if (asset.browser_download_url !== url || !/^sha256:[0-9a-f]{64}$/.test(asset.digest)) {
    throw Error("invalid-metadata");
  }
  const max = text ? 65536 : 1024 ** 3;
  const hash = createHash("sha256");
  let size = 0;
  const parts = [];
  const response = await requestAsset(url);
  for await (const chunk of response.body) {
    size += chunk.length;
    if (size > max) throw Error("oversize");
    hash.update(chunk);
    if (text) parts.push(chunk);
  }
  const sha256 = hash.digest("hex");
  if (!size || size !== asset.size || "sha256:" + sha256 !== asset.digest) throw Error("digest-mismatch");
  return text ? Buffer.concat(parts).toString("utf8") : { name, url, sha256, size };
}

async function attachReport(release, file, tag, requestAsset) {
  const name = file.name + ".scan.json";
  const asset = release.assets.find(a => a.name === name);
  if (!asset) return;
  try {
    const raw = await download(release, name, requestAsset, true);
    const { file: filename, tag: revision, sha256, engine, version, utc, result } = JSON.parse(raw);
    const scan = { file: filename, tag: revision, sha256, engine, version, utc, result, reportHash: asset.digest.slice(7) };
    if (scanStatus({ ...file, scan }, tag) === "invalid" || Date.parse(utc) > Date.now()) throw Error("invalid");
    file.scan = scan;
  } catch {
    // Keep the affected release visible. Never fall back to another report.
    file.scan = { result: "invalid" };
  }
}

async function verify(id, r, requestAsset) {
  const tag = r.tag_name;
  if (!legacy[tag] && !r.body?.split(/\r?\n/).includes("WuMode-Install: " + contract)) {
    throw Error("incompatible");
  }
  const release = { assets: r.assets, url: "https://github.com/" + repo(id) + "/releases/download/" + tag };
  const names = id === "hub" ? r.assets.map(a => a.name).filter(n => kit.test(n)).sort()
    : [id === "cli" ? "wumode.exe" : "WuMode-" + tag.slice(1) + "-x64.msi"];
  if (id === "hub") {
    const revisions = new Set(names.map(n => n.match(kit)[1]));
    if (revisions.size !== 1 || new Set(names).size !== 4 || names.length !== 4) throw Error("incomplete-kits");
  }
  const sums = await download(release, "SHA256SUMS.txt", requestAsset, true);
  const files = [];
  for (const name of names) {
    const file = await download(release, name, requestAsset);
    const lines = sums.split(/\r?\n/).filter(line => line.trim().split(/\s+/).at(-1) === name);
    if (lines.length !== 1 || lines[0] !== file.sha256 + "  " + name ||
        (legacy[tag] && file.sha256 !== legacy[tag])) throw Error("digest-mismatch");
    await attachReport(release, file, tag, requestAsset);
    if (id === "hub") {
      const [, revision, arch, notifications] = name.match(kit);
      files.push({ ...file, revision, platform: "linux", arch, notifications: !!notifications,
        services: ["Hub", "PostgreSQL", "Memory", ...(notifications ? ["Messenger", "MQTT"] : [])] });
    } else files.push({ ...file, platform: "windows", arch: "x64" });
  }
  return { tag, files };
}

export async function selectPreview(list = releases, requestAsset = request) {
  const preview = { contract, guide: "install.md", components: {} };
  for (const id of Object.keys(repos)) {
    const component = preview.components[id] = {
      hosts: id === "hub" ? ["Windows x64 (local)", "Linux amd64", "Linux arm64"] : ["Windows x64"],
      requires: id === "hub" ? ["Docker Linux", "Compose >=2"] : ["PowerShell 7", ...(id === "deck" ? ["WebView2"] : [])],
      rejected: [],
    };
    const candidates = (await list(id)).filter(r => r.draft === false && r.prerelease === true &&
      tags[id].test(r.tag_name) && Number.isFinite(Date.parse(r.published_at)))
      .sort((a, b) => Date.parse(b.published_at) - Date.parse(a.published_at));
    for (const r of candidates) {
      try {
        component.selected = await verify(id, r, requestAsset);
        break;
      } catch (e) {
        const reason = ["incompatible", "missing-asset", "incomplete-kits", "digest-mismatch",
          "invalid-metadata", "oversize"].includes(e.message) ? e.message : "download-failed";
        component.rejected.push({ tag: r.tag_name, reason });
      }
    }
    if (!component.selected) component.unavailable = component.rejected[0]?.reason ?? "no-preview";
  }
  return preview;
}

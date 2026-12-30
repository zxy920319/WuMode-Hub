import { createHash } from "node:crypto";
import { readFile, mkdir, writeFile } from "node:fs/promises";
import { join } from "node:path";
import { pathToFileURL } from "node:url";
import { selectPreview } from "./releases.mjs";
import { blocksInstall } from "./plan.mjs";

const read = file => readFile(new URL(file, import.meta.url), "utf8");
const digest = text => createHash("sha256").update(text).digest("hex");

function replaceOnce(text, marker, replacement) {
  if (text.split(marker).length !== 2) throw Error("Unexpected preview template");
  return text.replace(marker, () => replacement);
}

export async function renderPage(preview) {
  const page = await read("index.html");
  const plan = replaceOnce(await read("plan.mjs"), 'import preview from "./preview.json" with { type: "json" };',
    "const preview = " + JSON.stringify(preview) + ";");
  if (/<\/script/i.test(plan)) throw Error("Invalid inline preview");
  return replaceOnce(page, 'import { createPlan } from "./plan.mjs";', plan);
}

export async function renderScript({ components }) {
  const allowed = ({ selected }) => selected?.files.some(f => blocksInstall(f, selected.tag)) ? undefined : selected;
  const clients = JSON.stringify({ cli: allowed(components.cli), deck: allowed(components.deck) });
  const source = await read("setup.ps1");
  const marker = source.match(/^\$preview = '.*' \| ConvertFrom-Json$/m)?.[0];
  if (!marker || /['\r\n]/.test(clients)) throw Error("Invalid client pins");
  return replaceOnce(source, marker, "$preview = '" + clients + "' | ConvertFrom-Json");
}

export async function bundle(dest, preview) {
  // Write into a new directory. A missing manifest marks an incomplete build.
  const files = {
    "deploy/install/setup.ps1": await renderScript(preview),
    "deploy/install/setup-server.sh": await read("setup-server.sh"),
    "deploy/install/plan.mjs": await read("plan.mjs"),
    "deploy/offline/README.md": await read("../offline/README.md"),
    "docs/external-agent-login.zh-CN.md": await read("../../docs/external-agent-login.zh-CN.md"),
    "docs/memory-work.zh-CN.md": await read("../../docs/memory-work.zh-CN.md"),
    "install.md": await read("../../install.md"),
  };
  const manifest = { ...preview, sha256: Object.fromEntries(
    Object.entries(files).map(([name, text]) => [name, digest(text)])) };
  files["WuMode-Setup.html"] = await renderPage(manifest);
  await mkdir(dest);
  for (const [file, text] of Object.entries(files)) {
    const path = join(dest, file);
    await mkdir(join(path, ".."), { recursive: true });
    await writeFile(path, text, { flag: "wx" });
  }
  await writeFile(join(dest, "deploy/install/preview.json"), JSON.stringify(manifest, null, 2) + "\n", { flag: "wx" });
  return manifest;
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  if (process.argv.length !== 3) throw Error("Provide a new bundle directory");
  const manifest = await bundle(process.argv[2], await selectPreview());
  for (const [id, component] of Object.entries(manifest.components)) {
    console.log(id, component.selected?.tag ?? component.unavailable);
  }
}

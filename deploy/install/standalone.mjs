// Produce a single offline HTML file. Never overwrite an existing output.
import { readFile, writeFile } from "node:fs/promises";
const read = file => readFile(new URL(file, import.meta.url), "utf8");
const [page, plan] = await Promise.all([read("index.html"), read("plan.mjs")]);
const marker = 'import { createPlan } from "./plan.mjs";';
if (page.split(marker).length !== 2 || /<\/script/i.test(plan)) {
  throw new Error("Check the inline planner before exporting");
}
if (process.argv.length !== 3) throw new Error("Provide a new HTML output path");
await writeFile(process.argv[2], page.replace(marker, () => plan), { flag: "wx" });

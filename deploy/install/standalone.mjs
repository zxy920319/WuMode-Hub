// Offline export from the checked-in snapshot, with no release API calls.
import { writeFile } from "node:fs/promises";
import preview from "./preview.json" with { type: "json" };
import { renderPage } from "./bundle.mjs";

if (process.argv.length !== 3) throw new Error("Provide a new HTML output path");
await writeFile(process.argv[2], await renderPage(preview), { flag: "wx" });

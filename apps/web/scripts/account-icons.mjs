import { readFileSync, writeFileSync } from "node:fs";
import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { House, Columns3, CalendarDays, ShieldCheck } from "lucide-react";

// The Go account page runs without React. Ship its four icons inline.
const path = new URL("../../../cmd/core/owner.html", import.meta.url);
const html = readFileSync(path, "utf8");
const icons = [House, Columns3, CalendarDays, ShieldCheck].map((Icon) =>
  renderToStaticMarkup(createElement(Icon, {
    size: 18, strokeWidth: 1.75, "aria-hidden": true,
  })),
);
const template = '<template id="rail-icons">' + icons.join("") + "</template>";
if (!html.includes(template)) {
  if (!process.argv.includes("--write") || !html.includes('<template id="rail-icons">'))
    throw new Error("Run node apps/web/scripts/account-icons.mjs --write");
  writeFileSync(path, html.replace(/<template id="rail-icons">.*?<\/template>/, template));
}

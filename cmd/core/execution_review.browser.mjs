import { readFileSync } from "node:fs";
import { chromium } from "playwright-core";
import assert from "node:assert/strict";
const { cookie, value, origin, spki, project, ticket, record } = JSON.parse(
  readFileSync(0, "utf8"),
);
const browser = await chromium.launch({
  channel: process.platform === "win32" ? "msedge" : "chrome",
  headless: true,
  args: ["--ignore-certificate-errors-spki-list=" + spki],
});
try {
  const page = await browser.newPage({
    locale: "en-GB",
    serviceWorkers: "block",
  });
  page.setDefaultTimeout(9000);
  await page
    .context()
    .addCookies([
      { url: origin, name: cookie, value, secure: true, httpOnly: true },
    ]);
  await page.goto(
    origin + "/app/#board?project=" + project + "&ticket=" + ticket,
  );
  await page.locator("#tab-activity").click();
  const pane = page
    .locator("#reader-activity")
    .getByText("Execution review", { exact: true })
    .locator("..");
  const response = page.waitForResponse(
    (r) => r.url().includes("/activity?") && r.url().includes("ticket_id="),
  );
  await pane.getByText("Execution review", { exact: true }).click();
  const data = await (await response).json();
  assert.ok(
    data.executions.length === 1 &&
      JSON.stringify(data.executions[0]) === JSON.stringify(record),
  );
  await pane
    .locator("summary")
    .filter({ hasText: /active · 1/ })
    .click();
  await pane.getByText("Calls 1", { exact: false }).first().waitFor();
  await pane
    .getByText(
      "Session / execution · " + record.Session + " / " + record.Execution,
      { exact: true },
    )
    .waitFor();
} finally {
  await browser.close();
}

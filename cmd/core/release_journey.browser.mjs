import { readFileSync } from "node:fs";
import { chromium } from "playwright-core";
import assert from "node:assert/strict";
const { cookie, value, origin, spki, project, running } = JSON.parse(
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
  page.setDefaultTimeout(12000);
  await page
    .context()
    .addCookies([
      { url: origin, name: cookie, value, secure: true, httpOnly: true },
    ]);
  const summary = page.waitForResponse((r) =>
    r.url().endsWith("/app/board/release-summary"),
  );
  await page.goto(origin + "/app/");
  const group = (await (await summary).json())[project];
  assert.equal(group.length, 1);
  assert.equal(group[0].Running, running);
  assert.equal(group[0].Pending, 1);
  assert.equal(group[0].Main, null);
  const target = page.locator('.release-groups a[href*="' + project + '"]');
  await target.waitFor({ state: "attached" });
  await target.locator("..").locator("summary").click();
  await target.click();
  const pane = page.locator(".delivery-summary[open] .release-inventory");
  await pane.getByTitle(running).waitFor();
  await pane.getByLabel("Status").selectOption("rollback");
  await pane.locator(".release-line").waitFor();
  assert.equal(await pane.locator(".release-line").count(), 1);
} finally {
  await browser.close();
}

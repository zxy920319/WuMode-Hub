import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { chromium } from "playwright-core";

const origin = process.env.OWNER_TEST_ORIGIN;
const browser = await chromium.launch({
  channel: process.platform === "win32" ? "msedge" : "chrome",
  headless: true,
  args: ["--ignore-certificate-errors-spki-list=" + process.env.OWNER_TEST_SPKI],
});
try {
  const page = await browser.newPage({ locale: "en-GB", viewport: { width: 390, height: 844 } });
  page.setDefaultTimeout(10000);
  const errors = [];
  page.on("pageerror", e => errors.push(e.message));
  await page.goto(origin + "/owner/");
  await page.getByLabel("Owner password").fill(readFileSync(0, "utf8"));
  await page.getByRole("button", { name: "Sign in" }).click();
  await page.getByText("Open board", { exact: true }).click();
  const panel = page.locator(".workspace-setup");
  const button = name => panel.getByRole("button", { name, exact: true });
  const field = name => panel.getByLabel(name, { exact: true });
  await field("Workspace name").fill("Studio");
  await field("Project name").fill("First project");
  await button("Close for now").click();
  await button("Set up your workspace").click();
  await page.reload();
  assert.equal(await field("Project name").inputValue(), "First project");
  assert.equal(await field("Workspace name").inputValue(), "Studio");
  assert.ok(await panel.evaluate(el => el.scrollWidth <= el.clientWidth));
  assert.equal(await page.evaluate(async () => (await fetch("/owner/setup", {
    method: "POST", headers: { "Content-Type": "application/json" }, body: "{}",
  })).status), 403);
  await field("Time zone for new events").fill("No/Zone");
  await button("Save settings").click();
  await panel.getByText("Check the name, language and time zone.").waitFor();
  await field("Time zone for new events").fill("Asia/Shanghai");
  await button("Save settings").click();
  await panel.getByText("Settings saved.").waitFor();
  await button("Create project").click();
  const calendar = await panel.getByText("Open calendar").getAttribute("href");
  await panel.getByText("Open board").click();
  await page.getByRole("button", { name: "Add task", exact: true }).click();
  const rows = await page.evaluate(async () => (await fetch("/app/board")).json());
  assert.equal(rows.length, 1);
  assert.equal(rows[0].Name, "First project");
  await page.keyboard.press("Escape");
  await page.goto(origin + "/app/" + calendar);
  await page.getByRole("button", { name: "New entry", exact: true }).click();
  assert.equal(await page.locator("input[list=calendar-zones]").inputValue(), "Asia/Shanghai");
  assert.deepEqual(errors, []);
} finally {
  await browser.close();
}

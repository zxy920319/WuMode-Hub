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
  await page.goto(origin + "/owner/#access");
  const password = readFileSync(0, "utf8");
  await page.getByLabel("Owner password").fill(password);
  await page.getByRole("button", { name: "Sign in" }).click();
  await page.getByText("Open board", { exact: true }).click();
  const panel = page.locator(".workspace-setup");
  const button = name => panel.getByRole("button", { name, exact: true });
  const field = name => panel.getByLabel(name, { exact: true });
  await field("Workspace name").fill("Studio");
  await field("Project name").fill("First project");
  await button("Collapse settings").click();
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
  await page.goto(origin + "/app/#projects");
  await panel.locator(".setup-bar button").waitFor();
  if (await panel.locator(".setup-bar button").getAttribute("aria-expanded") !== "true")
    await button("Workspace settings").click();
  await panel.locator(".mobile-recovery summary").click();
  const issue = async () => {
    await button("Generate recovery QR").click();
    await panel.locator(".mobile-recovery img").evaluate(img => img.decode());
    const href = await panel.locator("a[download]").getAttribute("href");
    const link = JSON.parse(decodeURIComponent(href.split(",")[1]));
    assert.ok(link.startsWith(origin + "/owner/#move=") && /^[A-Za-z0-9_-]{43}$/.test(link.split("=")[1]));
    assert.ok(!link.includes(password));
    return link;
  };
  const link = await issue();
  assert.ok(await panel.evaluate(el => el.scrollWidth <= el.clientWidth));
  const phone = await browser.newPage({locale:"en-GB", viewport:{width:390,height:844}});
  phone.setDefaultTimeout(10000);
  phone.on("pageerror", e => errors.push(e.message));
  let deviceReads = 0;
  phone.on("request", r => { if (r.url() === origin + "/owner/devices") deviceReads++; });
  await phone.goto(link);
  await phone.getByText(/previous login stays/).waitFor();
  const missingCSRF = () => phone.evaluate(async () => (await fetch("/owner/mobile-recovery",{
    method:"POST", headers:{"Content-Type":"application/json"}, body:"{}",
  })).status);
  assert.equal(await missingCSRF(),401);
  await phone.getByLabel("Owner password").fill(password);
  await phone.getByRole("button",{name:"Sign in"}).click();
  const dialog = phone.locator("#move-review");
  await dialog.getByText(/First project/).waitFor();
  assert.equal(await missingCSRF(),403);
  await dialog.getByText(/Instance fingerprint.*[a-f0-9]{64}/).waitFor();
  assert.ok(await dialog.evaluate(el => el.scrollWidth <= el.clientWidth));
  assert.equal(deviceReads, 0);
  await dialog.getByText("Cancel").click();
  await phone.waitForURL(origin + "/owner/");
  await phone.locator("#account").waitFor();
  assert.equal(deviceReads, 1);
  await phone.goto(link);
  await dialog.getByText("Confirm and open project").click();
  assert.equal(deviceReads, 1);
  await phone.waitForURL(origin + "/app/#board?project=" + rows[0].ID);
  await phone.goto(link);
  await dialog.getByText(/Invalid, expired or used/).waitFor();
  await phone.goto(origin + "/owner/");
  await phone.locator("#account").waitFor();
  assert.equal(await dialog.count(), 0);
  const importFile = url => panel.locator(".mobile-recovery input[type=file]").setInputFiles({
    name:"move.json",mimeType:"application/json",buffer:Buffer.from(JSON.stringify(url)),
  });
  await importFile(link.replace(origin, "https://other.invalid"));
  await panel.getByText(/Invalid file or different site/).waitFor();
  await importFile(await issue());
  await page.locator("#move-review").getByText("Confirm and open project").waitFor();
  assert.deepEqual(errors, []);
} finally {
  await browser.close();
}

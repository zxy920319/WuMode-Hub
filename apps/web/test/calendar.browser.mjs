import { chromium } from "playwright-core";
import { checkCreateRecovery } from "./calendar-create-receipts.browser.mjs";
import assert from "node:assert/strict";
const browser = await chromium.launch({ channel: process.platform === "win32" ? "msedge" : "chrome", headless: true });
const errors = [];
const button = (page, name) => page.getByRole("button", { name, exact: true });
async function open(width) {
  const page = await browser.newPage({
    locale: "en-GB",
    viewport: { width, height: 850 },
    hasTouch: width < 600,
  });
  page.on("pageerror", (err) => errors.push(err.message));
  page.setDefaultTimeout(5000);
  await page.goto(process.env.CALENDAR_TEST_URL + "/calendar");
  await page
    .getByLabel("Owner preview token")
    .fill(process.env.CALENDAR_TEST_TOKEN);
  await Promise.all([
    page.waitForResponse(r => r.url().includes("/calendar/data?") && r.ok()),
    button(page, "Open calendar").click(),
  ]);
  await button(page, "New entry").waitFor();
  return page;
}
async function save(page) {
  await button(page, "Save").click();
  await page.getByRole("dialog").waitFor({ state: "hidden" });
  await page
    .locator("summary")
    .or(page.locator("article").first())
    .first()
    .waitFor();
}
async function create(page, kind, title) {
  await page.locator("button.primary").click();
  await page.getByLabel("Type").selectOption(kind);
  await page.getByLabel("Title").fill(title);
  await save(page);
  await page.getByText(title, { exact: true }).first().waitFor();
}
const widthOK = async (p) =>
  assert.equal(
    await p.evaluate(() => document.documentElement.scrollWidth <= innerWidth),
    true,
  );
try {
  const desk = await open(1440);
  await create(desk, "event", "Planning");
  async function delaySave(status, change) {
    let release, started;
    const pending = new Promise(resolve => { release = resolve; });
    const ready = new Promise(resolve => { started = resolve; });
    await desk.route("**/calendar/data", async route => {
      const response = status === 204 ? await route.fetch() : null;
      started();
      await pending;
      await route.fulfill(response ? {response} : {status});
    }, {times:1});
    await button(desk, "Save").click();
    await ready;
    try { await change(); } finally { release(); }
    await desk.locator("dialog button.primary:enabled").waitFor();
  }
  await button(desk, "New entry").click();
  await desk.getByLabel("Title").fill("First version");
  await delaySave(204, () => desk.getByLabel("Title").fill("Later input"));
  await desk.getByText(/New changes are unsaved/).waitFor();
  assert.equal(await desk.getByLabel("Title").inputValue(), "Later input");
  const writing = desk.waitForRequest(r => r.method()==="POST" && r.url().endsWith("/calendar/data"));
  await save(desk);
  assert.equal((await writing).postDataJSON().Action,"edit");
  await desk.getByText("Later input",{exact:true}).waitFor();
  assert.equal(await desk.getByText("First version",{exact:true}).count(),0);
  for (const status of [204,422,500]) {
    await desk.getByText("Later input",{exact:true}).click();
    await delaySave(status, async () => {
      desk.once("dialog", d=>d.accept());
      await desk.keyboard.press("Escape");
      await desk.getByText("Planning",{exact:true}).click();
      await desk.getByLabel("Title").fill("Separate editor");
    });
    assert.equal(await desk.getByLabel("Title").inputValue(),"Separate editor");
    assert.equal(await desk.locator("dialog [role=alert]").count(),0);
    desk.once("dialog", d=>d.accept());
    await button(desk,"Close").click();
  }
  await desk.getByText("Later input",{exact:true}).click();
  await delaySave(422, () => desk.getByLabel("Title").fill("Still typing"));
  assert.equal(await desk.getByLabel("Title").inputValue(),"Still typing");
  desk.once("dialog", d=>d.accept());
  await button(desk,"Close").click();
  const phone = await open(390);
  for (const p of [desk, phone]) {
    await p.getByText("Planning", { exact: true }).click();
    await p.getByLabel("Title").fill(p === desk ? "Team meeting" : "Old edit");
  }
  await save(desk);
  await button(phone, "Save").click();
  await phone
    .getByRole("alert")
    .getByText(/Changed on another device/)
    .waitFor();
  phone.once("dialog", d=>d.accept());
  await button(phone, "Close").click();
  await phone.getByText("Team meeting").waitFor();
  await create(phone, "personal_task", "Pick up books");
  await phone
    .locator("article")
    .filter({ hasText: "Pick up books" })
    .getByText("Done")
    .click();
  await button(phone, "Reopen").waitFor();
  await phone.getByText("Pick up books").click();
  phone.once("dialog", (d) => d.accept());
  await button(phone, "Delete").click();
  await phone.getByRole("dialog").waitFor({ state: "hidden" });
  await phone.getByText("Team meeting").waitFor();
  assert.equal(await phone.getByText("Pick up books").count(), 0);
  await create(phone, "recurring_task", "Morning walk");
  await phone.locator(".recurring_task").first().getByText("Done").click();
  await phone.locator(".recurring_task.done").waitFor();
  assert.equal(await phone.locator(".recurring_task.done").count(), 1);
  assert.equal(await phone.locator(".recurring_task:not(.done)").count(), 13);
  await phone.getByLabel("Filter").selectOption("project");
  await phone.locator("summary").click();
  await phone.locator(".ticket .summary").click();
  const today = await phone.evaluate(() => {
    const d = new Date();
    return new Date(+d - d.getTimezoneOffset() * 60000)
      .toISOString()
      .slice(0, 10);
  });
  await phone.getByLabel("Due date", {exact:true}).fill(today);
  await save(phone);
  await phone.locator(".agenda .ticket").waitFor();
  assert.equal(await phone.locator(".ticket.done").count(), 0);
  await phone.getByLabel("Filter").selectOption("personal");
  await phone.getByText("Team meeting").click();
  await button(phone, "Queue test reminder at saved start").click();
  await phone.getByText(/Reminder .*Test only .*pending.*Phone display unconfirmed/).waitFor();
  await phone.getByLabel("Filter").selectOption("all");
  for (const p of [desk, phone]) {
    for (const view of ["Today", "Agenda", "Week", "Month"]) {
      await button(p, view).click();
      await p
        .locator(
          view === "Month" ? ".month" : view === "Week" ? ".week" : ".agenda",
        )
        .waitFor();
      await widthOK(p);
      if (process.env.CALENDAR_SCREEN_DIR)
        await p.screenshot({
          path:
            process.env.CALENDAR_SCREEN_DIR +
            "/" +
            view +
            p.viewportSize().width +
            ".png",
        });
    }
    assert.equal(await p.locator(".month button").count(), 42);
  }
  await button(phone, "Agenda").click();
  const nextWalk = phone.locator(".recurring_task:not(.done) .summary").first();
  await nextWalk.click();
  await phone.getByLabel("Apply to").selectOption("future");
  await phone.getByLabel("Frequency").selectOption("FREQ=WEEKLY");
  await save(phone);
  await nextWalk.waitFor();
  assert.equal(await phone.locator(".recurring_task:not(.done)").count(), 2);
  await nextWalk.click();
  await phone.getByLabel("Apply to").selectOption("future");
  assert.equal(
    await phone.getByLabel("Frequency").inputValue(),
    "FREQ=WEEKLY",
  );
  phone.once("dialog", d=>d.accept());
  await button(phone, "Close").click();
  const small = await browser.newPage({
    locale: "zh-CN",
    viewport: { width: 320, height: 740 },
    hasTouch: true,
  });
  await small.goto(process.env.CALENDAR_TEST_URL + "/calendar");
  await small.getByLabel("预览访问令牌").fill(process.env.CALENDAR_TEST_TOKEN);
  await button(small, "打开日历").click();
  await small.locator(".agenda .ticket").waitFor();
  await widthOK(small);
  await button(small, "月").click();
  await small.locator(".month").waitFor();
  await widthOK(small);
  await checkCreateRecovery(await open(390),process.env.CALENDAR_TEST_TOKEN);
  assert.deepEqual(errors, []);
  console.log(
    "Edge desktop/mobile calendar CRUD, optimistic conflict, ticket due, filters, recurrence and four views passed",
  );
} finally {
  await browser.close();
}

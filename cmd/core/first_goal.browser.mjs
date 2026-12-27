import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { chromium } from "playwright-core";

const origin = process.env.OWNER_TEST_ORIGIN;
const password = readFileSync(0, "utf8");
const browser = await chromium.launch({
  channel: process.platform === "win32" ? "msedge" : "chrome",
  headless: true,
  args: ["--ignore-certificate-errors-spki-list=" + process.env.OWNER_TEST_SPKI],
});
const started = performance.now();
const errors = [], writes = [], commands = [];
const goal = "Check the README installation steps";
const step = name => console.log(name, Math.round(performance.now()-started), "ms");
try {
  const touch = process.argv[2] === "touch";
  const context = await browser.newContext({
    locale: "en-GB", hasTouch:touch, serviceWorkers:"block",
    viewport: touch ? {width:390,height:844} : {width:1440,height:900},
  });
  const page = await context.newPage();
  page.setDefaultTimeout(8000);
  context.on("weberror", e => errors.push(e.error().name));
  context.on("request", r => {
    if (r.method() !== "POST") return;
    if (r.url() === origin+"/app/board") writes.push(r.postDataJSON().ID);
    if (r.url() === origin+"/owner/assistant") commands.push(r.postDataJSON().action);
  });
  const button = name => page.getByRole("button", {name,exact:true});
  await page.goto(origin+"/owner/");
  await page.getByLabel("Owner password").fill(password);
  await button("Sign in").click();
  await page.getByText("Open board",{exact:true}).click();
  const panel = page.locator(".workspace-setup");
  await panel.getByLabel("Project name",{exact:true}).fill("Trial");
  const board = () => page.evaluate(async () => (await fetch("/app/board")).json());
  assert.equal((await board()).length,0);
  step("empty workspace signed in");
  await panel.getByRole("button",{name:"Create project",exact:true}).click();
  await panel.getByText("Open board",{exact:true}).click();
  await button("Add task").waitFor();
  const projects = await board();
  assert.equal(projects.length,1);
  assert.equal(projects[0].Name,"Trial");
  await page.locator("button[aria-pressed]").getByText("Overview",{exact:true}).first().click();
  const next=page.locator(".next-work");
  await next.getByLabel("Work goal").fill(goal);
  assert.equal(writes.length,0);
  step("project created without Git");
  // Forward the real request and lose only its successful response.
  await page.evaluate(() => {
    const original = window.fetch.bind(window);
    window.fetch = async (...args) => {
      const response = await original(...args);
      if (response.url === location.origin + "/app/board" && response.status === 204 && !window.lostAck) {
        window.lostAck = true;
        throw new TypeError("Simulated connection loss after commit");
      }
      return response;
    };
  });
  await next.getByRole("button",{name:"Record goal",exact:true}).click();
  await next.getByRole("button",{name:"Verify and retry",exact:true}).click();
  await next.locator(".work-result").getByText(goal,{exact:false}).first().waitFor();
  assert.equal(await page.evaluate(() => window.lostAck), true);
  step("lost acknowledgement reconciled");
  const overview=page.url();
  await page.close();
  const reopened = await context.newPage();
  reopened.setDefaultTimeout(8000);
  await reopened.goto(overview);
  const recovered = reopened.locator(".next-work");
  await recovered.locator(".work-result button").filter({hasText:goal}).waitFor();
  const cards=await reopened.evaluate(async id=>(await fetch("/app/board/"+id)).json(),projects[0].ID);
  assert.equal(cards.length,1);
  assert.equal(cards[0].Title,goal);
  assert.equal(cards[0].State,"todo");
  await recovered.getByLabel("How to work").selectOption("manual");
  await recovered.getByText("Read-only instructions",{exact:true}).click();
  await recovered.locator("details[open]").filter({hasText:goal}).waitFor();
  assert.match(readFileSync("../../README.md","utf8"),/npm ci --ignore-scripts[\s\S]*npm run check[\s\S]*npm run dev/);
  assert.deepEqual(writes,[cards[0].ID]);
  assert.ok(commands.every(c=>["presence","list","project-summary","projectHealth"].includes(c)));
  assert.deepEqual(errors,[]);
  step("goal recovered, README instructions confirmed, one goal write, no dispatch");
} catch (error) {
  // Browser transport exceptions can contain request headers.
  console.error("First goal failed",error.name,error.stack?.split("\n").find(s=>s.includes("first_goal.browser.mjs:"))?.trim());
  process.exitCode = 1;
} finally {
  await browser.close();
}

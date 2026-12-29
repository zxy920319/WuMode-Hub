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
  await page.goto(origin+"/owner/#access");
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

  await reopened.locator(".next-overview").getByRole("button",{name:"Open board",exact:true}).click();
  const card = cards[0];
  const tile = reopened.locator('[data-card="'+card.ID+'"]').first();
  await tile.waitFor();
  await reopened.waitForTimeout(500); // initial WebSocket sync
  const csrf = await reopened.evaluate(async () => (await (await fetch("/owner/sessions")).json()).csrf);
  const reads = [];
  reopened.on("request", r => {
    if(r.method()==="GET" && r.url().includes("/app/board")) reads.push(r.url());
  });
  const project = projects[0].ID;
  const setDue = ({ID,Version},Start) => reopened.evaluate(async ({csrf,project,ID,Version,Start}) => {
    const response = await fetch("/app/data", {
      method:"POST",
      headers:{"Content-Type":"application/json","X-CSRF-Token":csrf,"X-WuMode-Project":project},
      body:JSON.stringify({Action:"due",Row:{ID,Version,Start}}),
    });
    return response.status;
  },{csrf,project,ID,Version,Start});
  const start = performance.now();
  assert.equal(await setDue(card,"2027-01-03"),204);
  await tile.getByText(/2027-01-03/).waitFor();
  console.log("calendar write to visible date",Math.round(performance.now()-start),"ms");
  assert.deepEqual(reads,[]);

  // A burst may coalesce into a full read, but must never lose either change.
  const second = await reopened.evaluate(async ({project,csrf}) => {
    const ID = crypto.randomUUID();
    const r = await fetch("/app/board",{
      method:"POST", headers:{"Content-Type":"application/json","X-CSRF-Token":csrf},
      body:JSON.stringify({ID,Project:project,Title:"Second task"}),
    });
    if(r.status !== 204) throw Error("capture failed");
    return ID;
  },{project,csrf});
  const other = reopened.locator('[data-card="'+second+'"]').first();
  await other.waitFor();
  const current = await reopened.evaluate(async project =>
    (await fetch("/app/board/"+project+"?index=1")).json(), project);
  assert.deepEqual(await Promise.all([
    setDue(current.find(c=>c.ID===card.ID),"2027-01-04"),
    setDue(current.find(c=>c.ID===second),"2027-01-05"),
  ]),[204,204]);
  await tile.getByText(/2027-01-04/).waitFor();
  await other.getByText(/2027-01-05/).waitFor();
  assert.match(await tile.innerText(),/2027-01-04/);

  // The hidden board still receives the delta. Only expanding the goal needs its full text.
  const detail = origin + "/app/board/" + project + "/" + card.ID;
  const before = reopened.waitForResponse(detail);
  await reopened.locator(".next-tabs").getByRole("button",{name:"Overview",exact:true}).click();
  const [selected] = await (await before).json();
  await recovered.getByRole("button",{name:"Later",exact:true}).click();
  const detailReads = () => reads.filter(url => url === detail).length;
  const count = detailReads();
  assert.equal(await setDue(selected,"2027-01-06"),204);
  await tile.getByText(/2027-01-06/).waitFor({state:"attached"});
  assert.equal(detailReads(),count);
  const after = reopened.waitForResponse(detail);
  await recovered.getByRole("button",{name:"Continue",exact:true}).click();
  assert.equal((await (await after).json())[0].Due,"2027-01-06");
  assert.equal(detailReads(),count+1);
  assert.deepEqual(errors,[]);
} catch (error) {
  // Browser transport exceptions can contain request headers.
  console.error("First goal failed",error.name,error.stack?.split("\n").find(s=>s.includes("first_goal.browser.mjs:"))?.trim());
  process.exitCode = 1;
} finally {
  await browser.close();
}

// Temporary test browser only. Never pass the password in arguments or logs.
import assert from "node:assert/strict";
import { createHash, X509Certificate } from "node:crypto";
import { readFileSync } from "node:fs";
import { chromium } from "playwright-core";

const [origin, cert, phase] = process.argv.slice(2);
assert.match(origin, /^https:\/\/(?:127\.0\.0\.1|(?:10|192\.168|172\.(?:1[6-9]|2\d|3[01])|100\.(?:6[4-9]|[7-9]\d|1[01]\d|12[0-7]))\.[\d.]+):\d+$/);
assert.ok(new X509Certificate(readFileSync(cert)).checkIP(new URL(origin).hostname));
const key = new X509Certificate(readFileSync(cert)).publicKey.export({ type: "spki", format: "der" });
const pin = createHash("sha256").update(key).digest("base64");
let step = "launch";
let browser;
try {
  const channel = process.platform === "win32" ? "msedge" : "chrome";
  browser = await chromium.launch({ channel, headless: true,
    args: ["--ignore-certificate-errors-spki-list=" + pin] });
  const context = await browser.newContext({ locale: "en-GB", viewport: { width: 1280, height: 800 } });
  const page = await context.newPage();
  page.setDefaultTimeout(15000);
  await context.route("**/*", route => new URL(route.request().url()).origin === origin
    ? route.continue() : route.abort());
  step = "login";
  await page.goto(origin + "/owner/#access");
  const expectedBuild = process.env.WM_SMOKE_STATUS;
  if (expectedBuild) {
    assert.equal(await page.evaluate(async () => (await fetch("/owner/maintenance")).status), 401);
  }
  assert.equal(await page.evaluate(async () => (await fetch("/app/board")).status), 401);
  await page.getByLabel("Owner password").fill(readFileSync(0, "utf8"));
  await page.getByRole("button", { name: "Sign in" }).click();
  await page.getByText("Open board", { exact: true }).click();
  step = "project";
  const projects = () => page.evaluate(async () => (await fetch("/app/board")).json());
  const title = "Review the local installation";
  const messages = process.env.WM_SMOKE_MESSAGES === "1";
  const cursor = () => page.evaluate(async () => (await (await fetch("/app/messenger/changes")).json()).board);
  if (messages) {
    step = "notice";
    await page.waitForFunction(async () => {
      const notice = await fetch("/app/messenger/active");
      return notice.ok && (await notice.text()).includes("Offline delivery test");
    });
  }
  if (phase === "fresh") {
    const panel = page.locator(".workspace-setup");
    await panel.getByLabel("Project name", { exact: true }).fill("Smoke project");
    assert.deepEqual(await projects(), []);
    await panel.getByRole("button", { name: "Create project", exact: true }).click();
    await panel.getByText("Open board", { exact: true }).click();
    step = "task";
    let observer;
    if (messages) {
      step = "observer";
      observer = await context.newPage();
      observer.setDefaultTimeout(15000);
      await observer.goto(origin + "/app/#board?project=" + (await projects())[0].ID);
      await observer.getByLabel("New ticket", { exact: true }).first().waitFor();
      assert.equal(await observer.getByText(title, { exact: true }).count(), 0);
    }
    step = "task";
    const field = page.getByLabel("New ticket", { exact: true }).first();
    await field.fill(title);
    const previous = messages && await cursor();
    await field.press("Enter");
    await page.getByText(title, { exact: true }).first().waitFor();
    if (messages) {
      step = "board_event";
      assert.match(previous, /^[a-f0-9]{32}$/);
      await page.waitForFunction(async last => {
        const { board } = await (await fetch("/app/messenger/changes")).json();
        return board && board !== last;
      }, previous);
      step = "board_refresh";
      await observer.getByText(title, { exact: true }).first().waitFor();
      await observer.close();
    }
  }
  step = "readback";
  const rows = await projects();
  assert.equal(rows.length, 1);
  assert.equal(rows[0].Name, "Smoke project");
  const board = await page.evaluate(async id => (await fetch("/app/board/" + id)).json(), rows[0].ID);
  assert.ok(JSON.stringify(board).includes(title));
  step = "memory";
  const memory = await page.evaluate(async ({ Project, phase }) => {
    const { csrf, current } = await (await fetch("/owner/sessions")).json();
    const post = (path, body) => fetch(path, { method: "POST",
      headers: { "Content-Type": "application/json", "X-CSRF-Token": csrf },
      body: JSON.stringify({ Project, ...body }) });
    const lessons = () => post("/owner/personal-memory", { Action: "lessons", Query: "offline marker" });
    if ((await lessons()).status !== 403) throw Error("unexpected access");
    if ((await post("/app/board/memory", { Action: "enable" })).status !== 204) throw Error("enable");
    let saved;
    if (phase === "fresh") {
      saved = await (await post("/owner/personal-memory", {
        Action: "save", ID: crypto.randomUUID(), RequestID: crypto.randomUUID(), Revision: 0,
        Category: "lesson", Title: "Offline test", Body: "offline marker", Evidence: "smoke-test"
      })).json();
      if (saved.Status !== "searchable") throw Error("save");
    }
    const { Items } = await (await lessons()).json();
    if (!current || Items.length !== 1 || Items[0].Body !== "offline marker" ||
        Items[0].Evidence !== "smoke-test" || Items[0].Scope !== "project" ||
        (saved && Items[0].Commit !== saved.Commit)) throw Error("readback");
    return { commit: Items[0].Commit, session: current };
  }, { Project: rows[0].ID, phase });
  assert.match(memory.commit, /^[a-f0-9]{40}$/);
  if (expectedBuild) {
    step = "maintenance";
    const data = await page.evaluate(async () => {
      const r = await fetch("/owner/maintenance", {cache:"no-store"});
      if (!r.ok || r.headers.get("cache-control") !== "no-store") throw Error();
      return r.json();
    });
    assert.deepEqual(Object.keys(data).sort(), ["backup","certificate","checked_at","expires_at","files","memory","revision"]);
    assert.equal(data.revision, expectedBuild);
    assert.equal(data.files, "reachable");
    assert.equal(data.memory, "indexed");
    assert.equal(data.certificate, "within_validity");
    assert.equal(data.backup, "check_on_host");
    const settings = await context.newPage();
    settings.setDefaultTimeout(9000);
    await settings.setViewportSize(phase==="fresh" ? {width:1280,height:800} : {width:390,height:844});
    await settings.goto(origin + "/app/#projects?settings=services");
    const panel = settings.locator(".maintenance");
    await panel.getByText(expectedBuild.slice(0,12), {exact:true}).waitFor();
    await panel.getByText(/Local index matches/).waitFor();
    await panel.getByText(/--backup-status/).waitFor();
    assert.ok(await panel.evaluate(e=>e.scrollWidth<=e.clientWidth));
    const refresh = panel.getByRole("button",{name:"Check server"});
    for (const [status, message] of [[403,/Sign in as the owner/],[503,/Status unavailable/],[200,/Status expired/]]) {
      await settings.route("**/owner/maintenance", r=>r.fulfill({status,json:{...data,checked_at:"2000-01-01T00:00:00Z"}}),{times:1});
      await refresh.click();
      await panel.getByText(message).waitFor();
      assert.equal(await panel.locator("dl").count(),0);
    }
    await refresh.click();
    await panel.getByText(expectedBuild.slice(0,12),{exact:true}).waitFor();
    await settings.close();
  }
  await page.goto(origin + "/app/#board?project=" + rows[0].ID);
  await page.getByText(title, { exact: true }).first().waitFor();
  step = "calendar";
  await page.goto(origin + "/app/#calendar?project=" + rows[0].ID);
  await page.getByRole("button", { name: "New entry", exact: true }).waitFor();
  console.log(JSON.stringify({ browser: channel + " " + browser.version(), commit: memory.commit, maintenance:!!expectedBuild,
    sessionHash: createHash("sha256").update(memory.session).digest("hex") }));
} catch {
  console.error(step);
  process.exitCode = 1;
} finally {
  await browser?.close();
}

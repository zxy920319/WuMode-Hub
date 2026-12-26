import assert from "node:assert/strict";
import { readFileSync } from "node:fs";

export async function checkAccess(page, projects, mobile) {
  const owner = "https://fixture.invalid/owner/";
  const core = name => readFileSync(new URL("../../../cmd/core/" + name, import.meta.url), "utf8");
  const html = core("owner.html").replace("/* hub-theme */", core("hub.css"))
    .replace(/<form hidden id="login"[\s\S]*?<\/form>/, "");
  const sessions = Array.from({length: 17}, (_, i) => ({
    id: "demo" + String(1000 + i),
    created: "2026-12-26T06:25:08Z",
    expires: "2027-01-26T06:25:08Z",
  }));
  const devices = ["工作电脑", "家庭服务器"].map((label, i) => ({
    id: "device" + i, manager: "device" + i, session_id: "session" + i,
    profile: i ? "CLI" : "Codex", label, project_id: projects[i].ID,
  }));
  const grants = devices.map(({session_id}, i) => ({
    id: "grant" + i, session_id, scopes: ["read","claim"],
    memory_read: !i, unified_device: true, codex_device: true,
    expires_at: "9999-12-31T00:00:00Z",
  }));
  let reads = 0, writes = 0, status = 403, release, unavailable = false;
  await page.route("**/owner/", r => r.fulfill({ contentType:"text/html; charset=utf-8", body:html }));
  await page.route("**/owner/sessions", r => r.fulfill({json:{
    current:sessions[0].id, csrf:"test", calendar:true, sessions,
  }}));
  await page.route("**/owner/devices", r => r.fulfill(unavailable ? {status:429} : {json:{
    revision:1, can_issue:true, devices, grants, pending:[], activity:[],
    projects:projects.map(({ID,Name}, i) => ({id:ID, key:["HUB","VAULT","HOME"][i], name:Name})),
  }}));
  await page.route("**/owner/evidence", r => {
    reads++;
    const {Ticket} = r.request().postDataJSON();
    return r.fulfill({json:Ticket ? {Ticket, Steps:[], Observations:[], Legacy:[]} :
      [{ID:"ticket-1",Label:"HUB-1 · 检查构建结果"}]});
  });
  await page.route("**/owner/agent-access", async r => {
    writes++;
    assert.equal(r.request().postDataJSON().Label, "新名称");
    if (status === 200) {
      await new Promise(resolve => { release = resolve; });
      devices[0].label = "新名称";
    }
    await r.fulfill({status, json:{}});
  });
  const el = selector => page.locator(selector).first();
  const press = selector => mobile ? el(selector).tap() : el(selector).click();
  const visible = selector => el(selector).waitFor({state:"visible"});
  const shot = async name => {
    if (process.env.WUMODE_ACCESS_SHOTS)
      await page.screenshot({path:process.env.WUMODE_ACCESS_SHOTS + "/access-" + name + ".png"});
  };
  const fits = async () => assert.equal(await page.evaluate(() =>
    [document.documentElement, ...document.querySelectorAll("dialog[open]")].every(
      e => e.scrollWidth <= e.clientWidth + 1)), true);
  for (const width of mobile ? [390,320] : [1440,1060,768]) {
    await page.setViewportSize({width,height:mobile ? 844 : 900});
    if (width >= 1060) {
      await page.goto("https://fixture.invalid/app/#home");
      const brand = el(".next-rail .hub-brand");
      await brand.waitFor({state:"visible"});
      assert.equal(await brand.textContent(), "WuMode Hub");
      assert.ok(await brand.evaluate(node => {
        const word = node.querySelector(".hub-name").getBoundingClientRect();
        const mark = node.querySelector("img").getBoundingClientRect();
        return word.right <= node.closest(".next-rail").getBoundingClientRect().right &&
          Math.abs(word.y + word.height/2 - mark.y - mark.height/2 - 2) <= 1;
      }));
      if (process.env.WUMODE_ACCESS_SHOTS)
        await brand.screenshot({path:process.env.WUMODE_ACCESS_SHOTS + "/access-brand-" + width + ".png"});
      await visible('.next-rail a[href="/owner/"]:has-text("访问管理")');
    }
    await page.goto(owner);
    await visible(".device");
    assert.equal(await page.locator(".device").count(),2);
    assert.equal(await el("#browsers").isVisible(),false);
    assert.match(await el("#identity").textContent(),/Tailscale/);
    await fits();
    await shot("devices-" + width);
    await press('[aria-controls="browsers"]');
    assert.equal(await el("#other-sessions").getAttribute("open"),null);
    await shot("sessions-" + width);
    await press("#other-sessions summary");
    assert.equal(await page.locator("#session-list article").count(),6);
    await press("#session-list > button");
    assert.equal(await page.locator("#session-list article").count(),12);
    await fits();
    let warning;
    page.once("dialog", async d => { warning = d.message(); await d.dismiss(); });
    await press("#sessions button");
    await page.waitForFunction(() => !document.querySelector("#sessions button").disabled);
    assert.match(warning,/Tailscale/);
    await press('[aria-controls="agents"]');
    await press(".device header button");
    await press("#settings-modal .access-project summary");
    await shot("rights-" + width);
    if (width === 320) await page.addStyleTag({content:
      "#settings-modal :is(label,summary,span,button,legend,p){font-size:28px!important}"});
    await fits();
    await el("#settings-modal fieldset:last-of-type").scrollIntoViewIfNeeded();
    for (const id of ["#confirm","#cancel"]) await el(id).click({trial:true});
    await press("#cancel");
  }
  assert.equal(reads,0);
  await page.goto(owner);
  const rename = async () => {
    if (!await el(".device-more").evaluate(e => e.open)) await press(".device-more summary");
    await press('.device-actions button:text-is("重命名")');
    await el("#settings-modal input").fill("新名称");
    await press("#confirm");
  };
  await visible(".device");
  await rename();
  await visible("#settings-error:text('权限不足')");
  assert.equal(await el("#confirm").isVisible(), false);
  await press("#cancel");
  status = 429;
  await rename();
  await visible("#settings-error:text('频繁')");
  status = 200;
  const saving = page.waitForRequest("**/owner/agent-access");
  await press("#confirm");
  await saving;
  await visible("#settings-progress");
  assert.ok(await el("#confirm").isDisabled());

  release();
  await visible("#message:text('已保存')");
  assert.equal(writes,3);
  assert.match(await el(".device header").textContent(), /新名称/);
  unavailable = true;
  await press("#refresh");
  await visible("#devices p:text('频繁')");
  await press('[aria-controls="browsers"]');
  await visible("#sessions button");
  unavailable = false;
  await el("#language").selectOption("en");
  await visible('html[lang="en"] #agents');
  assert.equal(await el("h1:visible").textContent(),"Access management");
  await fits();
  await el("#language").selectOption("zh");
  await visible('html[lang="zh-CN"] #agents');
  await page.goto(owner + "#" + projects[0].ID + "/ticket-1");
  await page.reload();
  await visible("#trace-status:text('已读取证据')");
  assert.equal(await el(".ledger").getAttribute("open"),null);
  assert.equal(await el("#trace-rows").getAttribute("aria-live"),null);
  assert.equal(reads,2);
  await page.goto(owner + "#grant=" + projects[1].ID);
  await page.reload();
  await visible("#devices > p:has-text('WuMode Vault')");
  await press(".device header button");
  assert.ok(await el("#settings-modal .access-project:nth-child(2) input").isChecked());
  await press("#cancel");
  await page.goto(owner + "#connect=" + "a".repeat(64));
  await page.reload();
  await visible("[data-consent]");
  await press('[data-consent] button:text-is("取消")');
  assert.equal(await el("[data-consent]").count(),0);
  assert.equal(writes,3);
  console.log("Verified access, session paging, consent feedback, locale and evidence", mobile ? "touch" : "desktop");
}

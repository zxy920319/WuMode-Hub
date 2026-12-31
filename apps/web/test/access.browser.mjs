import assert from "node:assert/strict";
import {checkLogin} from "./login-target.browser.mjs";
import { readFileSync } from "node:fs";

export async function checkAccess(page, projects, mobile, ticket) {
  const owner = "https://fixture.invalid/owner/";
  await checkLogin(page,owner,projects[0].ID,mobile,ticket);
  const core = name => readFileSync(new URL("../../../cmd/core/" + name, import.meta.url), "utf8");
  const html = core("owner.html").replace("/* hub-theme */", core("hub.css"))
    .replace(/<form hidden id="login"[\s\S]*?<\/form>/, "");
  const sessions = Array.from({length: 17}, (_, i) => ({
    id: "demo" + String(1000 + i),
    created: "2026-12-26T06:25:08Z",
    expires: "2027-01-26T06:25:08Z",
  }));
  const devices = ["工作电脑", "家庭服务器", "到期设备", "撤销设备"].map((label, i) => ({
    id: "device" + i, manager: "device" + i, session_id: "session" + i,
    profile: i ? "CLI" : "Codex", actor_id:"actor"+i, business_access:false,
    previous_access:["","","expired","revoked"][i], label, project_id: projects[i%2].ID,
  }));
  // One agent, two conversations. Neither a partial nor a full project
  // selection may be treated as an explicit business decision.
  devices.push({...devices[0],session_id:"chat2"});
  const grants = devices.slice(0,2).map(({session_id}, i) => ({
    id: "grant" + i, session_id, scopes: i ? ["read","claim","execution:start","execution:report","execution:complete",
      "plan:write","instruction:publish","spec:publish","vault:manage","calendar:read",
      "calendar:write","project:manage","review:write","project:create"] : ["read","claim"],
    memory_read: true, unified_device: true, codex_device: true,
    expires_at: "9999-12-31T00:00:00Z",
  }));
  let revision = 1, decisions = 0, reads = 0, writes = 0, status = 403, release, unavailable = false;
  // Session display order differs from grant order. Use the newest eligible grant.
  devices.unshift(devices.pop());
  grants.splice(1,0,{...grants[0],id:"older",session_id:"chat2"});
  await page.route("**/owner/", r => r.fulfill({ contentType:"text/html; charset=utf-8", body:html }));
  await page.route("**/owner/sessions", r => r.fulfill({json:{
    current:sessions[0].id, csrf:"test", calendar:true, sessions,
  }}));
  await page.route("**/owner/devices", r => r.fulfill(unavailable ? {status:429} : {json:{
    revision, can_issue:true, devices, grants, pending:[
      {Device:"device1",Anchor:"grant1",Project:projects[0].ID,Expires:"9999-12-31T00:00:00Z"},
      {Device:"device1",Anchor:"grant1",Project:projects[2].ID,Expires:"2031-02-05T05:30:00Z"},
    ], activity:[],
    projects:projects.map(({ID,Name}, i) => ({id:ID, key:["HUB","VAULT","HOME"][i], name:Name})),
  }}));
  await page.route("**/owner/evidence", r => {
    reads++;
    const {Ticket} = r.request().postDataJSON();
    return r.fulfill({json:Ticket ? {Ticket, Steps:[], Observations:[], Legacy:[]} :
      [{ID:"ticket-1",Label:"HUB-1 · 检查构建结果"}]});
  });
  await page.route("**/owner/agent-access", async r => {
    const input=r.request().postDataJSON();
    if (typeof input.Business === "boolean") {
      decisions++;
      assert.deepEqual(input,{Device:"device0",Session:"session0",Revision:revision,Business:decisions!==3});
      if (decisions===1) {
        revision++;
        return r.fulfill({status:400});
      }
      await new Promise(resolve=>{ release=resolve; });
      revision++;
      for (const device of devices.filter(d=>d.id==="device0")) {
        device.business_access=input.Business;
        device.business_revoked=!input.Business;
      }
      if (!input.Business) grants.splice(0,2);
      return r.abort();
    }
    writes++;
    assert.equal(r.request().postDataJSON().Label, "新名称");
    if (status === 200) {
      await new Promise(resolve => { release = resolve; });
      for (const device of devices.filter(d => d.id === input.Device)) device.label = input.Label;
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
    assert.equal(await page.locator(".device").count(),4);
    assert.equal(await page.locator('[role="switch"][aria-checked=false]').count(),3);
    assert.ok(await page.locator(".device").filter({hasText:"到期设备"}).getByRole("switch").isDisabled());
    const retired=page.locator(".device").filter({has:page.locator(".device-name",{hasText:"撤销设备"})});
    assert.equal(await retired.getByRole("switch").count(),0);
    assert.match(await retired.innerText(),/无法重新开启/);
    assert.match(await el('#devices').innerText(),/已过期/);
    assert.match(await el('#devices').innerText(),/已撤销/);
    assert.equal(await el("#browsers").isVisible(),false);
    assert.match(await el("#identity").textContent(),/Tailscale/);
    await fits();
    await shot("devices-" + width);
    const pickup = page.locator(".device").filter({hasText:"家庭服务器"}).locator(".device-more");
    await pickup.locator(":scope > summary").click();
    await pickup.getByText(/有效期至撤销/).waitFor();
    assert.match(await pickup.innerText(),/到期时间 .*2031/);
    assert.doesNotMatch(await pickup.innerText(),/24 小时/);
    assert.equal(await pickup.getByRole("button",{name:"取消领取"}).count(),2);
    await fits();
    await pickup.locator(":scope > summary").click();
    await el("#device-state").selectOption("scoped");
    assert.equal(await page.locator(".device:visible").count(),2);
    assert.equal(await page.locator(".access-state.scoped:visible").count(),2);
    await el("#device-state").selectOption("");
    assert.equal(await page.locator(".device:visible").count(),4);
    await el("#device-search").fill("codex");
    assert.equal(await page.locator(".device:visible").count(),1);
    await el("#device-state").selectOption("expired");
    await visible("#no-devices");
    assert.equal(await el("#device-count").innerText(),"0 / 4");
    await press("#no-devices button");
    assert.equal(await page.locator(".device:visible").count(),4);
    await el("#device-state").selectOption("revoked");
    assert.equal(await page.locator(".device:visible").count(),1);
    assert.equal(await retired.isVisible(),true);
    await el("#device-state").selectOption("");
    await press('[aria-controls="browsers"]');
    assert.equal(await el("#other-sessions").getAttribute("open"),null);
    await shot("sessions-" + width);
    await press("#other-sessions summary");
    assert.equal(await page.locator("#session-list article").count(),6);
    await press("#session-list > button");
    assert.equal(await page.locator("#session-list article").count(),12);
    await fits();
    await press("#sessions button");
    await visible("#session-confirm[open]");
    assert.match(await el("#session-confirm").innerText(),/Tailscale/);
    await fits();
    await shot("end-session-" + width);
    await page.keyboard.press("Escape");
    await el("#session-confirm").waitFor({state:"hidden"});
    assert.ok(await el("#sessions button").evaluate(node=>node===document.activeElement));
    await press('[aria-controls="agents"]');
    await press(".device header button");
    assert.match(await el("#settings-modal").innerText(), /现有和未来的活跃项目.*共享资源.*直到你撤销/);
    assert.equal(await page.locator("#settings-modal input").count(),0);
    await shot("rights-" + width);
    if (width === 320) await page.addStyleTag({content:
      "#settings-modal :is(label,summary,span,button,legend,p){font-size:28px!important}"});
    await fits();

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
  await press('.device:has-text("家庭服务器") .device-more > summary');
  await visible('.device:has-text("家庭服务器") details details[open] > small');
  await rename();
  assert.equal(await el('.device:has-text("工作电脑")').locator("details details[open]").count(),0);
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
  assert.equal(await el("#message").innerText(),"");
  assert.equal(await el("#device-search").isVisible(),false);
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
  assert.equal(decisions,0);
  const computer=page.locator(".device").filter({has:page.locator(".device-name",{hasText:"新名称"})});
  assert.equal(await computer.locator(".device-more details").count(),0);
  assert.ok(await computer.getByRole("button",{name:"撤销项目授权"}).isVisible());
  await computer.getByRole("button",{name:"撤销项目授权"}).click();
  await visible("#settings-modal");
  let scopedBody;
  await page.route("**/owner/agent-access", async route => {
    scopedBody=route.request().postDataJSON();
    await route.fulfill({status:400});
  },{times:1});
  await press("#confirm");
  await page.waitForFunction(()=>!document.querySelector("#cancel").disabled);
  assert.deepEqual(scopedBody,{Device:"device0",Revision:revision,RevokeProjects:"actor0"});
  await press("#cancel");
  const control = () => computer.getByRole("switch");
  const checkAccessState = async on => {
    if (on) assert.equal(await control().getAttribute("aria-checked"),"true");
    else {
      assert.equal(await control().count(),0);
      assert.match(await computer.innerText(),/已撤销/);
    }
  };
  const activate = async () => mobile ? control().tap() : control().press("Space");
  await activate();
  await el("#confirm").press("Enter");
  await visible("#message:text('核对已刷新的设备列表')");
  assert.equal(await control().getAttribute("aria-checked"),"false");
  for (const on of [true,false]) {
    await activate();
    const sent=page.waitForRequest("**/owner/agent-access");
    release=undefined;
    await el("#confirm").press("Enter");
    await sent;
    await visible("#settings-progress");
    assert.ok(await el("#confirm").isDisabled());
    assert.equal(await control().getAttribute("aria-checked"),String(!on));
    await page.keyboard.press("Escape");
    assert.ok(await el("#settings-modal").isVisible());
    release();
    await visible("#message:text('已核实')");
    await checkAccessState(on);
    await page.reload();
    await visible(".device");
    await checkAccessState(on);
  }
  assert.equal(decisions,3);
  assert.match(await computer.innerText(),/无法重新开启/);
  await page.goto(owner + "#connect=" + "a".repeat(64));
  await page.reload();
  await visible("[data-consent]");
  assert.equal(await page.locator("[data-consent] input[type=checkbox], [data-consent] select").count(),0);
  await press('[data-consent] button:text-is("取消")');
  assert.equal(await el("[data-consent]").count(),0);
  assert.equal(writes,3);
  const revoked=[];
  await page.route("**/owner/revoke",r=>{
    const {id}=r.request().postDataJSON();
    assert.ok(id!==sessions[0].id&&sessions.some(s=>s.id===id));
    revoked.push(id);
    sessions.splice(sessions.findIndex(s=>s.id===id),1);
    return r.fulfill({status:204});
  });
  await page.goto(owner);
  await press('[aria-controls="browsers"]');
  await press("#other-sessions summary");
  const first=page.locator("#session-list article").first();
  const id=(await first.innerText()).match(/demo\d+/)[0];
  for(const action of ["cancel","revoke"]){
    await first.locator("button").click();
    await page.locator("#session-confirm").getByText(/其他浏览器会话与 Agent 授权不受影响/).waitFor();
    assert.deepEqual(revoked,[]);
    await press("#session-confirm [data-"+action+"]");
  }
  await visible("#message:text('已撤销该浏览器会话')");
  assert.deepEqual(revoked,[id]);
  assert.equal(decisions,3);
  console.log("Verified access, session paging, consent feedback, locale and evidence", mobile ? "touch" : "desktop");
}

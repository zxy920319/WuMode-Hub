import { checkControlCenter } from "./control-center.browser.mjs";
import { readFileSync } from "node:fs";
import { chromium } from "playwright-core";
import assert from "node:assert/strict";
import { fileURLToPath } from "node:url";
// Catch stale bundles even when no switch is visible in the rendered page.
for (const asset of ["index.html","calendar.css","assets/calendar.js","sw.js"]) {
  const built=readFileSync(new URL("../calendar-dist/"+asset, import.meta.url),"utf8");
  assert.ok(!/\/app\/classic\b|\bview-swap\b|\bnotice-summary\b|\bmobile-brand\b/.test(built),asset);
}
const browser = await chromium.launch({ channel: process.platform === "win32" ? "msedge" : "chrome", headless: true });
try {
  const context = await browser.newContext({
    locale: "zh-CN",
    timezoneId: "Asia/Shanghai",
    hasTouch: (process.env.WUMODE_STREAM_TEST || process.env.WUMODE_INBOX_TEST || process.env.WUMODE_PANEL_TEST || process.env.WUMODE_UX_TEST || process.env.WUMODE_SETUP_TEST || process.env.WUMODE_ACCESS_TEST || process.env.WUMODE_COLLECTION_TEST || process.env.WUMODE_DETAIL_TEST || process.env.WUMODE_PROJECT_TEST || process.env.WUMODE_P1_TEST || process.env.WUMODE_DRAFT_TEST) === "mobile",
    serviceWorkers: "block",
  });
  const page=await context.newPage();
  page.setDefaultTimeout(4000);
  async function checkRail(selector = ".hub-rail") {
    const rail = page.locator(selector);
    for (const [route, icon] of [
      ["home", "house"],
      ["board", "columns-3"],
      ["calendar", "calendar-days"],
    ]) {
      const svg = rail.locator(`a[href*="#${route}"] svg.lucide-${icon}`);
      await svg.waitFor();
      assert.equal(await svg.getAttribute("stroke-width"), "1.75");
      assert.equal(await svg.getAttribute("aria-hidden"), "true");
      assert.equal((await svg.boundingBox()).width, 18);
    }
  }
  const projects = ["WuMode Hub", "WuMode Vault", "Home Assistant"].map(
    (Name, i) => ({ Name, ID: "11111111-1111-4111-8111-11111111111" + i }),
  );
  let emptyDay = false;
  const eventID = "22222222-2222-4222-8222-222222222222";
  const errors = [];
  page.on(
    "pageerror",
    (e) => errors.push(e.message) && console.error(e.stack?.slice(0, 350)),
  );
  const rows = projects.map((p, i) => [
    {
      ID: crypto.randomUUID(),
      Title: ["检查日历同步", "确认备份目录", "调整客厅照明"][i],
      State: ["blocked", "todo", "in_progress"][i],
      Due: i === 1 ? "2026-01-08" : "",
      Tags: [],
      Evidence: [],
      Criteria: [],
      Key: "WU-0" + i,
      Description: "",
      Reason: "",
      Progress: "",
      Activity: [],
      Specs: [],
      Dependencies: [],
      Summary: "",
      Commit: "",
      Assignee: "",
      Priority: "",
      Parent: null,
    },
  ]);
  let visibleProjects = projects;
  let captures = 0;
  // The concurrent editing scenario opens two tabs sharing the same fixture.
  const routes=process.env.WUMODE_IA4_TEST==="editing"?page.context():page;
  await routes.route("**/*", (r) => {
    const req = r.request(),
      path = new URL(req.url()).pathname;
    const core = (name) =>
      readFileSync(
        new URL("../../../cmd/core/" + name, import.meta.url),
        "utf8",
      );
    if (path === "/owner/")
      return r.fulfill({
        contentType: "text/html; charset=utf-8",
        body: core("owner.html").replace("/* hub-theme */", core("hub.css")),
      });
    if (path === "/owner/app.js")
      return r.fulfill({
        contentType: "text/javascript; charset=utf-8",
        body: core("session-drafts.js") + core("dialog-dismiss.js") + core("owner.js"),
      });
    if (path === "/owner/devices")
      return r.fulfill({ json: { projects: [], devices: [], grants: [] } });
    const asset = {
      "/app/": "index.html",
      "/app/calendar.js": "assets/calendar.js",
      "/app/runtime.js":"assets/runtime.js","/app/g6.js":"assets/g6.js",
      "/app/calendar.css": "calendar.css",
    }[path];
    if (asset)
      return r.fulfill({
        path: fileURLToPath(
          new URL("../calendar-dist/" + asset, import.meta.url),
        ),
      });
    if (path === "/owner/sessions")
      return r.fulfill({
        json: {
          current: "fixture",
          csrf: "test",
          calendar: true,
          sessions: [{ id: "fixture", created: new Date().toISOString() }],
        },
      });
    if (path.startsWith("/app/data/")) {
      if (!path.includes("/agenda/") && req.headers()["x-wumode-project"] !== projects[1].ID)
        return r.fulfill({json:[]});
      return r.fulfill({
        json: emptyDay ? [] : [
          {
            ID: eventID, Version:1, Status:"pending", Project:true,
            ProjectID:projects[1].ID, ProjectName:projects[1].Name,
            Title: "项目讨论",
            Start: path.slice(-10) + "T14:00:00",
            Kind: "event",
            Zone: "Europe/London",
          },
        ],
      });
    }
    if(path==="/app/board/find"){
      const q=req.postDataJSON().query.toUpperCase();
      return r.fulfill({json:visibleProjects.flatMap(p=>rows[projects.indexOf(p)].filter(c=>c.Key===q).map(c=>({
        id:c.ID,title:c.Title,state:c.State,key:c.Key,name:p.Name,project:p.ID
      })))});
    }
    if (path.startsWith("/app/board/home/")) {
      return r.fulfill({json:visibleProjects.map(p=>({...p,Cards:rows[projects.indexOf(p)]}))});
    }
    for (const [i, p] of projects.entries()) {
      const prefix = "/app/board/" + p.ID + "/";
      if (path.startsWith(prefix)) return r.fulfill({ json: rows[i].filter(c=>c.ID===path.slice(prefix.length)) });
    }
    if(path==="/app/board/memory")return r.fulfill({status:403})
    if (path === "/app/board") {
      if (req.method() === "POST") {
        const body = req.postDataJSON();
        rows[projects.findIndex((p) => p.ID === body.Project)].push({
          ...body,
          State: "todo",
          Due: "",
        });
        if (++captures === 1) return r.abort();
        return r.fulfill({ status: 204 });
      }
      return r.fulfill({ json: visibleProjects });
    }
    const params = new URL(req.url()).searchParams;
    const projectRows = rows[projects.findIndex(p=>path==="/app/board/"+p.ID)] || [];
    if(params.has("q")) return r.fulfill({json:projectRows.filter(c=>
      [c.Key,c.Title,c.Description].join(" ").includes(params.get("q"))).map(c=>c.ID)});
    if(params.has("page")) return r.fulfill({json:params.get("page").split(",").map(ID=>({ID,FileCount:0}))});
    return r.fulfill({
      json:
        rows[projects.findIndex((p) => path === "/app/board/" + p.ID)] || [],
    });
  });
  if(process.env.WUMODE_IA4_TEST){
    const {check}=await import("./ia4-"+process.env.WUMODE_IA4_TEST+".browser.mjs");
    await check(page,projects,rows);
    assert.deepEqual(errors,[]);
    await browser.close();
    process.exit(0);
  }
  if(process.env.WUMODE_IA3_TEST){
    const {checkNotebook}=await import("./ia3.browser.mjs");
    await checkNotebook(page,projects);
    assert.deepEqual(errors,[]);
    await browser.close();
    process.exit(0);
  }
  if (process.env.WUMODE_IA2_TEST) {
    const {checkIA2}=await import("./ia2.browser.mjs");
    await checkIA2(page,projects,rows);
    assert.deepEqual(errors,[]);
    await browser.close();
    process.exit(0);
  }
  if (process.env.WUMODE_IA_TEST) {
    const {checkIA} = await import("./ia.browser.mjs");
    await checkIA(page, projects, rows);
    assert.deepEqual(errors, []);
    await browser.close();
    process.exit(0);
  }
  if (process.env.WUMODE_SCREENSHOTS) {
    const {screenSweep}=await import("./screen-sweep.browser.mjs");
    await screenSweep(page,projects,rows);
    assert.deepEqual(errors,[]);
    await browser.close();
    process.exit(0);
  }
  if (process.env.WUMODE_DELTA_TEST) {
    const {ID: project} = projects[1], card = rows[1][0];
    card.Version = 1;
    let socket;
    const reads = [];
    page.on("request", r => {
      if (r.url().includes("/app/board")) reads.push(r.url());
    });
    await page.routeWebSocket("**/app/board/stream", ws => { socket = ws; ws.send("sync"); });
    await page.goto("https://fixture.invalid/app/#board?project=" + project);
    const tile = page.locator('[data-card="' + card.ID + '"]').first();
    await tile.getByText(/2026-01-08/).waitFor();
    await page.waitForTimeout(450);
    reads.length = 0;
    socket.send("due:" + project + ":" + card.ID + ":2:2026-12-30");
    await tile.getByText(/2026-12-30/).waitFor();
    socket.send("due:" + projects[0].ID + ":" + card.ID + ":3:2026-12-31");
    await page.waitForTimeout(350);
    assert.deepEqual(reads, []);
    assert.match(await tile.innerText(), /2026-12-30/);
    card.Version = 4;
    card.Due = "2027-01-01";
    socket.send("due:" + project + ":" + card.ID + ":4:2027-01-01");
    await tile.getByText(/2027-01-01/).waitFor();
    assert.ok(reads.some(url => url.endsWith(project + "?index=1")));
    assert.deepEqual(errors, []);
    console.log("Calendar delta, unrelated project and version gap passed");
    await browser.close();
    process.exit(0);
  }
  if (process.env.WUMODE_LABEL_TEST) {
    const {checkLabels}=await import("./labels.browser.mjs");
    await checkLabels(page,projects[0],rows[0]);
    assert.deepEqual(errors,[]);
    await browser.close();
    process.exit(0);
  }
  if (process.env.WUMODE_PREVIEW_TEST) {
    await checkControlCenter(page,projects,rows);
    assert.deepEqual(errors,[]);
    console.log("Control center and handoff preview journeys passed");
    await browser.close();
    process.exit(0);
  }
  if (process.env.WUMODE_PANEL_TEST) {
    const {checkPanel} = await import("./workspace-panel.browser.mjs");
    await checkPanel(page, projects, rows, process.env.WUMODE_PANEL_TEST === "mobile");
    assert.deepEqual(errors, []);
    await browser.close();
    process.exit(0);
  }
  if(process.env.WUMODE_UX_TEST) {
    const {checkUX}=await import("./ux.browser.mjs");
    await checkUX(page,projects,rows,process.env.WUMODE_UX_TEST==="mobile");
    assert.deepEqual(errors,[]);
    await browser.close();
    process.exit(0);
  }
  if (process.env.WUMODE_MEMORY_ACCESS_TEST) {
    const {checkMemoryAccess}=await import("./memory-access.browser.mjs");
    await checkMemoryAccess(page,projects[0]);
    assert.deepEqual(errors,[]);
    await browser.close();
    process.exit(0);
  }
  if (process.env.WUMODE_SETUP_TEST === "local") {
    const {checkLocalSetup}=await import("./setup.browser.mjs");
    await checkLocalSetup(page);
    assert.deepEqual(errors, []);
    console.log("Local Hub session and first project passed");
    await browser.close();
    process.exit(0);
  }
  if (process.env.WUMODE_SETUP_TEST) {
    const {checkSetup}=await import("./setup.browser.mjs");
    await checkSetup(page, rows[0][0],process.env.WUMODE_SETUP_TEST==="mobile");
    assert.deepEqual(errors,[]);
    await browser.close();
    process.exit(0);
  }
  if (process.env.WUMODE_ACCESS_TEST) {
    const { checkAccess } = await import("./access.browser.mjs");
    await checkAccess(page, projects, process.env.WUMODE_ACCESS_TEST === "mobile", rows[0][0]);
    assert.deepEqual(errors, []);
    await browser.close();
    process.exit(0);
  }
  if (process.env.WUMODE_COLLECTION_TEST) {
    const {checkCollections} = await import("./collections.browser.mjs");
    await checkCollections(page,projects,process.env.WUMODE_COLLECTION_TEST === "mobile");
    assert.deepEqual(errors,[]);
    await browser.close();
    process.exit(0);
  }
  if (process.env.WUMODE_DETAIL_TEST) {
    const {checkTaskReader} = await import("./task-reader.browser.mjs");
    await checkTaskReader(page,projects[0],rows[0],process.env.WUMODE_DETAIL_TEST==="mobile");
    assert.deepEqual(errors,[]);
    await browser.close();
    process.exit(0);
  } else if (process.env.WUMODE_PROJECT_TEST) {
    const id = projects[0].ID;
    const base = "https://fixture.invalid/app/";
    const parent = rows[0][0];
    Object.assign(parent, { State: "todo", Due:"2020-01-01", Title:"项目与交付回归".repeat(7) });
    const create = (State, Parent=null) => ({
      ...parent, ID:crypto.randomUUID(), State, Parent, Title:"状态测试 · "+State,
    });
    rows[0].push(create("cancelled"), create("done"), create("todo",parent.ID),create("cancelled",parent.ID));
    const at="2026-03-29T04:00:00Z";
    const sessions=[false,true].map((ended,i)=>({session:"example-"+i,bound:!ended,ended:ended?at:null,provider:"test",profile:"local",started:at,tickets:[parent.ID],ticket_keys:{[parent.ID]:parent.Key},path:"/example/"+i,branch:"branch-"+i}));
    const feeds=[];
    let writes=0, rejectFact=false, loseFeedResponse=false;
    await page.addInitScript(()=>Object.defineProperty(navigator,"clipboard",{value:{writeText:async text=>{
      if(!text.endsWith("&change=pr-1")) throw Error();
      window.copied=text;
    }}}));
    await page.route("**/owner/feeds",r=>{
      const req=r.request().postDataJSON();
      writes++;
      if(req.Revoke) feeds.splice(feeds.findIndex(f=>f.id===req.Revoke),1);
      else feeds.push({at,id:crypto.randomUUID()});
      if (loseFeedResponse) { loseFeedResponse=false; return r.abort(); }
      return r.fulfill({json:{token:crypto.randomUUID()}});
    });
    const changes=[1,2].map(Number=>({ID:"pr-"+Number,Number,URL:"https://fixture.invalid/"+Number,Merged:at,Status:"merged",Data:{Title:"Merge "+Number},Notes:[],Facts:[]}));
    let unavailable=true;
    await page.route("**/app/board/workspace/changes/*",r=>{
      const q=new URL(r.request().url()).searchParams;
      switch(q.get("view")){
        case "merges":
          if(q.get("query")==="missing"||q.get("offset")==="20")return r.fulfill({json:{items:[]}});
          return r.fulfill({json:{items:[{id:"pr-1",linked:["WU-01"],merge:{summary:"调整照明",merged_at:at,sha:"a".repeat(40),pr:1,url:changes[0].URL,target:"main"}}],next_offset:20}});
        case "requirements":
          return r.fulfill({json:{History:[{Original:"a",Successor:"b",At:at,Reason:"减少误报",Relation:"replace"}],Tickets:{a:{Key:"WU-01",Title:"原照明"},b:{Key:"WU-02",Title:"新照明"}},Effective:["b"],Review:[]}});
        case "evidence":
          if(unavailable){unavailable=false;return r.fulfill({status:503})}
          return r.fulfill({json:{records:[{At:at,Revision:8,Product:"Lamp",Action:"rollback",Evidence:"回退凭据"}]}});
        default:return r.fulfill({json:changes});
      }
    });
    await page.route("**/app/board/workspace",r=>{
      if(r.request().method()==="POST"){
        const body=r.request().postDataJSON();
        if(rejectFact) return r.fulfill({status:409});
        changes[0].Facts.push({ID:body.ID,Fact:JSON.parse(body.Note),At:at});
        return r.fulfill({json:{}});
      }
      return r.fulfill({json:projects.map((x,i)=>({
      id:x.ID, name:x.Name, project_key:"APP"+i, description:"项目目标", row_version:1,
      repository:{ Branch:"main", Strategy:"merge", URL:"", Version:0 },
      }))});
    });
    await page.route("**/app/board/workspace/activity/*",r=>r.fulfill({json:{sessions,repos:[],tools:[],reports:[],feeds,files:[]}}));
    await page.route("**/app/board/workspace/overview/*",r=>r.fulfill({json:{Principles:[],Spaces:[],Repository:{}}}));
    await page.route("**/app/board/workspace/records/*",r=>r.fulfill({json:{items:[],tasks:[]}}));
    const button = (root,name) => root.getByRole("button",{name,exact:true});
    const menu = button(page,"菜单");
    const pop = page.locator("#project-menu");
    const focused = () => page.waitForFunction(()=>document.activeElement?.getAttribute("aria-label")==="菜单");
    const fits = () => page.evaluate(()=>document.documentElement.scrollWidth <= innerWidth);
    for(const width of (process.env.WUMODE_PROJECT_TEST==="mobile"?[320,390]:[768,1060,1440])){
      await page.setViewportSize({width,height:844});
      {
        await page.goto("about:blank");
        await page.goto(base+"#board?project="+id+"&history=1");
        await page.locator(".card .late").first().waitFor({state:"attached"});
        assert.equal(await page.locator(".card time").count(),3);
        assert.equal(await page.locator(".card .late").count(),1);
        assert.ok(await fits(),String(width));
        await menu.click();
        assert.equal(await menu.getAttribute("aria-controls"),"project-menu");
        assert.equal(await menu.getAttribute("aria-expanded"),"true");
        await page.keyboard.press("Tab");
        assert.ok(await pop.evaluate(el=>el.contains(document.activeElement)));
        await page.keyboard.press("Escape");
        await focused();
        await menu.click();
        assert.equal(await pop.getByText("重置筛选").count(),0);
        if(width===390)await pop.getByText(/向下滚动查看更多/).waitFor();
        const last=button(pop,"导出看板 JSON");
        await last.scrollIntoViewIfNeeded();
        await last.focus();
        assert.ok(await last.evaluate(el=>el.getBoundingClientRect().bottom<=innerHeight));
        await button(pop,"关闭").click();
        await focused();
        await page.locator(".board-refine summary").click();
        await page.locator(".board-refine").getByLabel("包含下级").focus();
        await page.keyboard.press("Escape");
        assert.ok(await page.locator(".board-refine summary").evaluate(e=>e===document.activeElement));
        await menu.click();
        await button(pop,"关于此项目").click();
        const panel = page.locator("dialog.workspace-panel[open]");
        await panel.locator('[data-area=about][open]').waitFor();
        {
          const nav = panel.locator(".workspace-jumps");
          await button(nav,"项目设置").click();
          const name=panel.getByLabel("项目名称");
          await name.waitFor();
          await button(nav,"文档").click();
          await panel.locator("[data-area=docs]").waitFor();
          assert.equal(await panel.locator(".project-fields").isVisible(),false);
          assert.equal(await panel.getByText("归档项目",{exact:true}).isVisible(),false);
          await button(nav,"交付记录").click();
          await panel.locator(".project-changes").waitFor();
          const log=panel.locator(".change-timeline");
          await log.getByText("部署情况未知").waitFor();
          await log.getByText(/需求沿革/).click();
          await log.getByText(/减少误报/).waitFor();
          await button(log,"下一页").click();
          await log.getByText("没有匹配的记录").waitFor();
          await button(log,"上一页").click();
          await button(log,"交付与回滚证据").click();
          if(await button(log,"重试").isVisible()||width===320||width===768)await button(log,"重试").click();
          await log.getByText("回退凭据").waitFor();
          assert.ok(await fits());
          await button(panel,"管理来源与导入 PR").click();
          for(const n of [1,2]){
            const entry=panel.locator("#change-pr-"+n);
            await entry.locator(":scope > summary").click();
            await button(entry,"复制链接").click();
            if(n===2){
              const manual=entry.getByRole("dialog",{name:"手动复制"});
              const input=manual.locator("textarea");
              await input.waitFor();
              assert.equal(await input.inputValue(),base+"#board?project="+id+"&change=pr-2");
              assert.ok(await input.evaluate(el=>document.activeElement===el&&el.selectionStart===0&&el.selectionEnd===el.value.length));
              await button(manual,"关闭").click();
            }
            await entry.getByText(n===1?"已复制":"复制失败，重试",{exact:true}).waitFor();
            assert.equal(await page.evaluate(()=>window.copied),base+"#board?project="+id+"&change=pr-1");
            await entry.locator(":scope > summary").click();
          }
          assert.ok(!await name.isVisible());
          await button(nav,"全部").click();
          await name.waitFor();
        }
        const section=async name=>{
          const summary=panel.locator("summary").filter({hasText:name}).first();
          await summary.click();
          return summary.locator("..");
        };
        const agents=await section("Agent 与工作区");
        await agents.getByText(/活动状态未知/).first().waitFor();
        await agents.getByText(/已结束/).first().waitFor();
        const feed=await section("日历订阅");
        const issue=button(feed,"生成项目日历订阅密码");
        const before=writes;
        await issue.click();
        await feed.locator('input[type=password]').waitFor();
        assert.ok(await issue.isDisabled());
        await button(feed,"复制并隐藏").click();
        await feed.locator('input[type=text]').waitFor();
        await button(feed,"完成并隐藏").click();
        await button(feed,"撤销").waitFor();
        page.once("dialog",d=>d.dismiss());
        await issue.click();
        assert.equal(writes,before+1);
        page.once("dialog",d=>d.accept());
        await button(feed,"撤销").click();
        await feed.getByText("已撤销订阅").waitFor();
        assert.equal(writes,before+2);
        await button(feed,"撤销").waitFor({state:"detached"});
        if (before===0) {
          loseFeedResponse=true;
          await issue.click();
          await button(feed,"撤销").waitFor();
          assert.equal(await feed.locator("input").count(),0);
          page.once("dialog",d=>d.dismiss());
          await issue.click();
          assert.equal(writes,before+3);
          page.once("dialog",d=>d.accept());
          await button(feed,"撤销").click();
          await button(feed,"撤销").waitFor({state:"detached"});
        }
        {
          const change=await section("#1 · Merge 1");
          await change.getByText("补充证据或关联票据").click();
          const form=change.locator("section form");
          const target=form.locator("[name=Ticket]");
          const reason=form.locator("[name=Summary]");
          const record=button(form,"记录");
          const submit=async(kind,i)=>{
            await form.locator("select").first().selectOption(kind);
            if(kind==="rollback") await form.locator("[name=Reverts]").selectOption("pr-2");
            else {
              await target.selectOption(rows[0][i].ID);
              await form.locator("[name=Criterion]").fill("AC-"+i);
            }
            if(kind!=="unlink") await form.locator("[name=Evidence]").fill(base);
            await reason.fill("proof");
            if(kind==="link" && i===1){
              rejectFact=true;
              await record.click();
              await panel.getByText(/来源有变化/).waitFor();
              assert.equal(await reason.inputValue(),"proof");
              rejectFact=false;
            }
            await record.click();
            await form.getByText(/已记录/).waitFor();
            assert.equal(await target.inputValue(),"");
            return changes[0].Facts.at(-1);
          };
          const first=await submit("link",0);
          const second=await submit("link",1);
          assert.equal(second.Fact.Ticket,rows[0][1].ID);
          assert.equal(second.Fact.Previous,undefined);
          assert.equal((await submit("unlink",0)).Fact.Previous,first.ID);
          assert.equal((await submit("rollback",0)).Fact.Reverts,"pr-2");
          changes[0].Facts=[];
        }
        await page.keyboard.press("Escape");
        await focused();
        {
          const enter=page.locator(".open-children");
          assert.match(await enter.innerText(),/0\/2/);
          await enter.click();
          await page.locator('.project-path [aria-current="page"]').waitFor();
          assert.ok(await fits());
          await page.locator(".work .scope-up").first().click();
          await enter.waitFor();
          assert.ok(await page.locator(".board-location a").isVisible());
          const picker = page.locator(".project-picker h1 button");
          await picker.click();
          const search = page.locator("#project-options input");
          await search.fill("vault");
          assert.equal(await page.locator("#project-options button").count(),1);
          await search.press("Escape");
          assert.ok(await picker.evaluate(el=>document.activeElement===el));
        }
        console.log("Project menu, dates and board",width);
      }
    }
    if(process.env.WUMODE_PROJECT_TEST==="desktop") {
      const tasks = Array.from({length:9},(_,i)=>({...create("todo"),Title:"任务 "+i,Key:"WI-"+i}));
      const blocked = {...create("blocked"),Key:"WI-10",Reason:"设备未连接"};
      rows[0] = [...tasks,blocked];
      await page.goto("about:blank");
      await page.setViewportSize({width:1280,height:900});
      await page.goto(base+"#board?project="+id);
      const blockedCard = page.locator('[data-card="'+blocked.ID+'"]');
      assert.equal(await blockedCard.locator(".card-reason").innerText(),blocked.Reason);
      const todo = page.locator('.column[data-lane="0"] .card');
      const source = todo.last();
      await source.focus();
      const writes=[];
      await page.route("**/app/board/edit",route=>{
        writes.push(route.request().postDataJSON().ID);
        return route.fulfill({status:204});
      });
      const target = page.locator(".column").nth(2);
      const neighbor = todo.nth(-2);
      await page.emulateMedia({reducedMotion:"reduce"});
      await source.hover();
      const surface = () => source.evaluate(el => {
        const style = getComputedStyle(el);
        return {color:style.backgroundColor, height:el.offsetHeight, duration:style.transitionDuration};
      });
      const hover = await surface();
      await page.mouse.down();
      const pressed = await surface();
      assert.notEqual(pressed.color,hover.color);
      assert.equal(pressed.height,hover.height);
      assert.equal(pressed.duration,"0s");
      const box = await neighbor.boundingBox();
      await page.mouse.move(box.x+20,box.y+12,{steps:10});
      await page.mouse.move(box.x+22,box.y+12);
      await page.locator('[data-drop="before"]').waitFor();
      await page.mouse.move(10,10,{steps:8});
      await page.locator("[data-drop],[data-end]").first().waitFor({state:"detached"});
      await page.keyboard.press("Escape");
      await page.mouse.up();
      assert.deepEqual(writes,[]);
      await page.emulateMedia({reducedMotion:"no-preference"});
      await Promise.all([page.waitForResponse("**/app/board/edit"),source.dragTo(target,{targetPosition:{x:12,y:12}})]);
      assert.deepEqual(writes,[tasks.at(-1).ID]);
      console.log("Long column drag submitted the pressed task");
    }
    assert.deepEqual(errors,[]);
    await browser.close();
    process.exit(0);
  }
  if (process.env.WUMODE_STREAM_TEST) {
    const {checkNoticeStream}=await import("./notice-stream.browser.mjs");
    await checkNoticeStream(page,process.env.WUMODE_STREAM_TEST==="mobile");
    assert.deepEqual(errors,[]);
    await browser.close();
    process.exit(0);
  }
  if (process.env.WUMODE_INBOX_TEST) {
    const {checkInbox}=await import("./inbox.browser.mjs");
    await checkInbox(page,process.env.WUMODE_INBOX_TEST==="mobile");
    assert.deepEqual(errors,[]);
    await browser.close();
    process.exit(0);
  }
  if (process.env.WUMODE_P1_TEST) {
  const {checkPriority} = await import("./priority.browser.mjs");
  await checkPriority(page, projects, rows, process.env.WUMODE_P1_TEST === "mobile");
  assert.deepEqual(errors, []);
  await browser.close();
  process.exit(0);
}
if (process.env.WUMODE_DRAFT_TEST) {
    const {checkDrafts} = await import("./drafts.browser.mjs");
    await checkDrafts(page, projects, process.env.WUMODE_DRAFT_TEST === "mobile");
    assert.deepEqual(errors, []);
    await browser.close();
    process.exit(0);
  }
  if(process.env.WUMODE_QUEUE_TEST==="1"){
    const base="https://fixture.invalid/app/";
    const project=projects[0].ID;
    const task=rows[0][0];
    let answers=0;
    await page.route("**/owner/assistant",r=>{
      const body=r.request().postDataJSON();
      const awaiting=answers===0;
      const item={project,name:projects[0].Name,device:"fixture",model:"dev",online:true,needs:awaiting?[task.Key]:[]};
      switch(body.action){
        case "project-summary":return r.fulfill({json:{project_id:project}});
        case "presence":return r.fulfill({json:[item]});
        case "list":return r.fulfill({json:[]});
        case "history":return r.fulfill({json:{reviews:[],version:"v1",dispatch:{id:"request",device:"fixture",sequence:7,agent:"codebuddy",state:awaiting?"needs_input":"answered",question:awaiting?{text:"使用哪个时区？",options:["UTC","Local"]}:undefined}}});
        case "answerDevelopment":
          assert.equal(body.sequence,7);
          assert.equal(body.ticketId,task.ID);
          assert.equal(body.projectId,project);
          assert.equal(body.requestId,"request");
          assert.equal(body.reply,"UTC");
          answers++;
          return r.fulfill({json:{ok:true}});
        default:throw Error("unexpected write: "+body.action);
      }
    });
    const checkSize=async (name,width)=>{
      assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),true,name+" "+width);
      if(process.env.HOME_SHOTS&&[1440,390].includes(width))await page.screenshot({animations:"disabled",path:process.env.HOME_SHOTS+"/"+name+"-"+width+".png"});
    };
    for(const width of [1440,1280,1024,768,390,360]){
      answers=0;
      await page.setViewportSize({width,height:900});
      await page.goto(base+"#home");
      const action=page.locator(".next-needs a.wh-row[href*='pending?']").first();
      await action.waitFor();
      await checkSize("today",width);
      await action.click();
      const reply=page.getByRole("textbox",{name:"你的回答"});
      await reply.fill("UTC");
      await checkSize("request",width);
      await page.locator(".queue-next").click();
      await page.locator(".queue-next").click();
      assert.equal(await reply.inputValue(),"UTC");
      await page.getByRole("button",{name:"回答并继续",exact:true}).click();
      await page.getByText(/回答已保存/).waitFor();
      assert.equal(answers,1);
      await page.goto(base+"#home");
      await page.locator(".next-projects a").first().click();
      await page.locator(".work:visible .columns").waitFor();
      assert.equal(await page.locator(".next-overview").count(),0);
      assert.equal(await page.getByRole("button",{name:width<=660?"按状态":"三列",exact:true}).getAttribute("aria-pressed"),"true");
      await page.locator(".next-tabs").getByText("概况",{exact:true}).click();
      await page.locator(".next-overview").waitFor();
      await checkSize("overview",width);
      await page.locator(".next-tabs").getByText("复盘",{exact:true}).click();
      await page.locator(".next-reviews .review-new").click();
      await page.locator(".review-dialog[open] textarea").waitFor();
      await page.keyboard.press("Escape");
      await page.locator(".next-tabs").getByText("看板",{exact:true}).click();
      await page.locator(".work:visible").waitFor();
      assert.ok((await page.locator(".project-board > section").first().boundingBox()).width>width*0.65);
      await page.locator("#queue .queue-row").first().click();
      const detail=page.locator("dialog.detail[open]");
      await detail.waitFor();
      assert.equal(await page.locator("a[href*='/classic/']").count(),0);
      assert.ok(page.url().includes("ticket="+task.ID));
      await checkSize("task",width);
      await page.reload();
      await detail.waitFor();
      assert.ok(await detail.getByText(task.Title,{exact:true}).count());
      await page.goto("about:blank");
    }
    assert.deepEqual(errors,[]);
    console.log("Deep links, overview, task, queue OK");
    await browser.close();
    process.exit(0);
  }
  if (process.env.WUMODE_BOARD_LOADING_TEST === "1") {
    const done = Array.from({length:25}, (_,i)=>({
      ...rows[0][0], ID:crypto.randomUUID(), Key:"FIN-"+(101+i), Title:"Finish "+i,
      CompletedAt:new Date(2026,0,i+1).toISOString(), State:"done",
    }));
    const pages = [];
    const searches = [];
    await page.route("**/app/board/"+projects[0].ID+"?*", r=>{
      const params = new URL(r.request().url()).searchParams;
      if(params.has("q")){
        searches.push(params.get("q"));
        if (params.get("q")==="unavailable") return r.fulfill({status:503});
        return r.fulfill({json:[done[0].ID]});
      }
      if(params.has("page")){
        const ids = params.get("page").split(",");
        pages.push(ids);
        return r.fulfill({json:ids.map(ID=>({ID,FileCount:2}))});
      }
      return r.fulfill({json:[...rows[0],...done.map((c,i)=>i<15?c:{...c,Preview:{ID:c.ID,FileCount:0}})]});
    });
    await page.goto("https://fixture.invalid/app/#board?project="+projects[0].ID);
    const lane = page.locator('[data-lane="2"] .card-title');
    await lane.first().waitFor({state:"attached"});
    assert.equal(await lane.count(),10);
    assert.equal(await lane.first().textContent(),"Finish 24");
    await page.locator(".board-more").click();
    await lane.nth(19).waitFor({state:"attached"});
    const search=page.locator(".project-board .search input");
    await search.fill("desc");
    await search.fill("description-only");
    await page.getByText("搜索中…").waitFor({state:"hidden"});
    await lane.filter({hasText:/^Finish 0$/}).waitFor({state:"attached"});
    assert.equal(await lane.count(),1);
    assert.deepEqual(searches,["description-only"]);
    const searchTop = (await search.boundingBox()).y;
    await search.fill("unavailable");
    await page.locator(".search-retry").waitFor();
    assert.equal((await search.boundingBox()).y, searchTop);
    assert.equal(await page.locator(".search-context").innerText(), "上次搜索结果");
    assert.equal(await lane.count(),1);
    assert.equal(await page.locator(".column .empty").count(),0);
    await search.fill("description-only");
    await page.locator(".search-state").waitFor({state:"hidden"});
    assert.ok(!page.url().includes("description-only"));
    await page.reload();
    await lane.filter({hasText:/^Finish 0$/}).waitFor({state:"attached"});
    assert.equal(await search.inputValue(),"description-only");
    await page.getByText("搜索中…").waitFor({state:"hidden"});
    assert.equal(await lane.count(),1);
    await search.fill("");
    await page.locator(".board-more").click();
    await lane.nth(19).waitFor({state:"attached"});
    await page.locator(".board-more").click();
    await lane.nth(24).waitFor({state:"attached"});
    assert.equal(await page.locator(".board-more").count(),0);
    assert.equal(pages[0].length,10);
    assert.ok(pages.every(ids=>ids.length<=10));
    assert.deepEqual(errors,[]);
    console.log("Board pagination, search and restore passed");
    await browser.close();
    process.exit(0);
  } else if (process.env.WUMODE_WAZA_TEST === "1") {
    let rows = [], combos = [];
    const {workspace}=await import("./waza-receiver.mjs");
    const {exercisePairing}=await import("./waza-local.browser.mjs");
    const effect={id:"e",name:"Flash",version:1,latest:1,size:400,sha256:"a".repeat(64),refs:[]};
    await page.addInitScript(()=>Object.defineProperty(navigator,"clipboard",{value:{writeText:async text=>{if(window.failWrite)throw Error("clipboard");window.copied=text}}}));
    await page.route("**/app/board/waza", route => {
      const input = route.request().postDataJSON();
      if(input.kind==="effect_list")return route.fulfill({json:[effect]});
      if(input.kind==="effect_bind"){
        assert.equal(input.id,rows[0].id);
        assert.equal(input.version,rows[0].version);
        assert.ok(input.request_id);
        rows[0].version++;
        effect.refs=input.effect.id?[{id:input.id,title:rows[0].title}]:[];
        return route.fulfill({json:{ok:true}});
      }
      if(input.kind==="choices")return route.fulfill({json:rows});
      if(input.kind==="get")return route.fulfill({json:rows.find(p=>p.id===input.id).body});
      if(input.combo){
        if(input.kind==="list")return route.fulfill({json:combos});
        combos=input.kind==="delete"?[]:[{id:input.id,title:input.title,steps:input.steps,version:1}];
        return route.fulfill({json:{ok:true}});
      }
      if (input.kind === "list") return route.fulfill({headers:{"X-WuMode-Workspace":workspace}, json: rows.filter(row => row.body.includes(input.query)) });
      rows = input.kind === "delete" ? [] : [{id: input.id, title: input.title, body: input.body, version: input.version+1}];
      return route.fulfill({ json: {ok:true} });
    });
    for (const width of [1280,390,320]) {
      await page.setViewportSize({width,height:820});
      await page.goto("https://fixture.invalid/app/#home");
      if(width<=660)await page.locator(".next-bottom button").click();
      await page.locator('a[data-dest="waza"]:visible').click();
      const main = page.locator(".pocket");
      await main.locator(".primary").click();
      await main.locator("form input").fill("Review");
      await main.locator("textarea").fill("Check 中文");
      await main.locator(".primary").click();
      await main.locator("article").getByText("Check 中文").waitFor();
      await page.reload();
      await main.locator("article").getByText("Check 中文").waitFor();
      const fx=main.locator(".waza-effects");
      await fx.locator("select").selectOption("e/1");
      await fx.getByRole("button",{name:"绑定",exact:true}).click();
      await fx.getByText("解除绑定").waitFor();
      await main.locator(".waza-copy").click();
      await page.waitForFunction(()=>window.copied==="Check 中文");
      if(width===1280)await exercisePairing(page,rows[0]);
      await main.locator("nav").getByText("特效库").click();
      await fx.getByText(/引用招式.*Review/).waitFor();
      assert(await fx.getByText("删除版本").isDisabled());
      assert(await fx.evaluate(el=>el.scrollWidth<=el.clientWidth+1));
      await main.locator("nav").getByText("招式",{exact:true}).click();
      await fx.getByText("解除绑定").click();
      await fx.getByText("未绑定").waitFor();
      assert.deepEqual(effect.refs,[]);
      await main.getByRole("button",{name:"用于任务",exact:true}).click();
      const composer=page.locator("dialog.next-compose[open]");
      await composer.locator("select").selectOption(projects[0].ID);
      await composer.getByText("编辑草稿").click();
      assert.equal(await composer.locator(".edit-ticket input").first().inputValue(),"Review");
      assert.equal(await composer.getByRole("textbox",{name:"说明",exact:true}).inputValue(),"Check 中文");
      await composer.getByRole("button",{name:"关闭",exact:true}).click();
      await main.locator("article").getByRole("button",{name:"编辑",exact:true}).click();
      await main.locator("textarea").fill("Updated");
      await main.locator(".primary").click();
      await main.locator("article").getByText("Updated").waitFor();
      await main.locator("input[type=search]").fill("missing");
      await main.locator("article").waitFor({state:"detached"});
      await main.locator("input[type=search]").fill("Updated");
      await main.locator("article").getByText("Updated").waitFor();
      page.once("dialog", dialog => dialog.accept());
      await main.locator("article > button").last().click();
      await main.locator("article").waitFor({state:"detached"});
      assert.deepEqual(rows,[]);
      rows=[{id:"1",title:"Audit",body:"Review UI"},{id:"2",title:"Redesign",body:"Design UI"}];
      await main.locator("nav").getByText("组合技",{exact:true}).click();
      await main.locator(".primary").click();
      await main.locator("form input").fill("Design");
      await main.locator("select").selectOption("2");
      await main.locator("select").selectOption("1");
      const steps=main.locator("fieldset section");
      const up=steps.last().getByRole("button",{name:"上移"});
      assert.ok(await steps.last().evaluate(el=>el.scrollWidth<=el.clientWidth+1));
      const rect=await up.boundingBox();
      assert.ok(rect.width>=44 && rect.height>=44);
      if(width>500) {
        await steps.last().dragTo(steps.first());
        assert.equal(await main.locator("[data-drop]").count(),0);
      } else {
        await up.press("Enter");
        const down=steps.first().getByRole("button",{name:"下移"});
        assert.ok(await down.evaluate(el=>el===document.activeElement));
        await down.press("Enter");
        await up.click();
      }
      await main.locator(".primary").click();
      await main.locator("summary").first().waitFor();
      assert.deepEqual(combos[0].steps,["1","2"]);
      await page.reload();
      await main.locator("nav").getByText("组合技",{exact:true}).click();
      await main.locator("summary").first().click();
      await main.getByText("Review UI").waitFor();
      await main.locator("li button").last().click();
      await page.waitForFunction(()=>window.copied==="Design UI");
      page.once("dialog", dialog => dialog.accept());
      await main.locator("article > button").last().click();
      await main.locator("article").waitFor({state:"detached"});
      assert.deepEqual(combos,[]);
      rows=[];
      await page.goto("about:blank");
    }
    assert.deepEqual(errors,[]);
    await browser.close();
    process.exit(0);
  }
  if(process.env.WUMODE_IDEA_TEST==="1"){
   for(const width of [1280,390]){
    await page.setViewportSize({width,height:820});
    let failure=403;
    const records=[];
    await page.route("**/app/board/ideas",r=>{
     const x=r.request().postDataJSON();
     if(x.kind==="idea_search")return r.fulfill({json:{total:records.length,items:records}});
     if(x.kind==="idea_get")return r.fulfill({json:{...records[0],original:"original",context:[{kind:"thought",attribution:"user",section:"resume",text:"**Next** ![bad](https://bad.invalid/) <script>bad()</script>",version:1}]}});
     if(x.kind==="idea_links"||x.kind==="idea_history")return r.fulfill({json:[]});
     if(x.kind==="idea_export")return r.fulfill({json:{markdown:"offline"}});
     if(x.task?.note){records[0].version=2;records[0].title="Other change";return r.fulfill({status:409})}
     if(failure){const status=failure;failure=0;return r.fulfill({status})}
     assert.equal(x.task.link?.target,x.project_id);
     records.push({id:x.object_id,version:1,title:x.task.original,status:"Inbox",tags:[],projects:x.project_id?[x.project_id]:[],updated_at:new Date().toISOString()});
     return r.fulfill({json:records[0]});
    });
    await page.goto("https://fixture.invalid/app/#ideas?project="+projects[0].ID);
    await page.locator(".pocket p").first().waitFor();
    const item=rows[0][0];
    Object.assign(item,{Key:"QT-001",Title:"检查 中文内容",State:"todo"});
    for (const term of ["QT-001","检查 中文内容","受限 任务 & #?"]) {
      await page.keyboard.press("Control+k");
      await page.locator("dialog[open] input[type=search]").fill(term);
      await page.getByText("在看板查找「"+term+"」",{exact:true}).click();
      const field=page.locator(".project-board .search input");
      await field.waitFor({state:"attached"});
      await page.waitForFunction(t=>document.querySelector(".project-board .search input")?.value===t,term);
      if(term.startsWith("受限")){
        await page.getByText(/当前看板范围内没有匹配/).waitFor();
        assert.equal(await page.locator("[data-card]").count(),0);
        await page.getByText("清除搜索和筛选").click();
        assert.equal(await field.inputValue(),"");
      }else{
        await page.locator('[data-card="'+item.ID+'"]').waitFor({state:"attached"});
        assert.ok(new URL(page.url()).hash.includes(projects[0].ID));
      }
      await page.goto("https://fixture.invalid/app/#ideas?project="+projects[0].ID);
      await page.locator(".pocket p").first().waitFor();
    }
    const input=page.locator(".pocket textarea");
    const destination = page.locator(".idea-destination select");
    const list=page.locator(".pocket .filters select");
    await list.selectOption(projects[1].ID);
    assert.equal(await destination.inputValue(),projects[0].ID);
    await input.fill("Keep thinking");
    await list.selectOption("");
    await page.getByText("记到 WuMode Hub",{exact:true}).waitFor();
    page.once("dialog", d=>d.dismiss());
    await destination.selectOption("");
    assert.equal(await input.inputValue(),"Keep thinking");
    assert.equal(await destination.inputValue(),projects[0].ID);
    page.once("dialog", d=>d.accept());
    await destination.selectOption("");
    await list.selectOption(projects[1].ID);
    await page.getByText("记录独立想法",{exact:true}).waitFor();
    // Both widths use the same session, including the independent draft left offline.
    assert.equal(await input.inputValue(),width===390 ? "Offline draft" : "");
    await input.fill("");
    if (width === 390) {
      await input.focus();
      await page.setViewportSize({width,height:430});
      await page.waitForFunction(() => {
        const save = document.querySelector(".pocket form .primary").getBoundingClientRect();
        const nav = document.querySelector(".next-bottom").getBoundingClientRect();
        return save.bottom <= nav.top && document.querySelector(".pocket textarea").getBoundingClientRect().top >= 56;
      });
      await page.setViewportSize({width,height:820});
    }
    await destination.selectOption(projects[0].ID);
    assert.equal(await input.inputValue(),"Keep thinking");
    await input.press("Control+Enter");
    await page.locator(".pocket [role=status]").filter({hasText:/无权|denied/}).waitFor();
    assert.equal(await input.inputValue(),"Keep thinking");
    await page.locator(".pocket .primary").click();
    await page.locator(".pocket article").waitFor();
    assert.deepEqual(records[0].projects,[projects[0].ID]);
    assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),true);
    await page.locator(".idea-title").press("Enter");
    const dialog=page.locator(".idea-detail");
    await dialog.locator("strong").first().waitFor();
    assert.equal(await dialog.locator("script,img").count(),0);
    assert(await dialog.evaluate(el=>el.scrollWidth<=el.clientWidth+1));
    await dialog.locator("textarea").first().fill("My draft");
    await dialog.locator(".primary").click();
    await dialog.locator("pre").filter({hasText:"Other change"}).waitFor();
    assert.equal(await dialog.locator("textarea").first().inputValue(),"My draft");
    const download=page.waitForEvent("download");
    await dialog.getByText("下载 Markdown").click();
    assert.match((await download).suggestedFilename(),/v1\.md$/);
    page.once("dialog", d=>d.dismiss());
    await page.keyboard.press("Escape");
    assert.equal(await dialog.locator("textarea").first().inputValue(),"My draft");
    page.once("dialog", d=>d.accept());
    await page.keyboard.press("Escape");
    await dialog.waitFor({state:"detached"});
    await destination.selectOption("");
    await input.fill("No project");
    await list.selectOption(projects[2].ID);
    assert.equal(await input.inputValue(),"No project");
    await page.getByText("记录独立想法",{exact:true}).click();
    await page.getByText("No project",{exact:true}).waitFor();
    assert.deepEqual(records[1].projects,[]);
    await input.fill("Offline draft");
    await page.evaluate(()=>window.dispatchEvent(new Event("offline")));
    await page.locator(".pocket [role=status]").filter({hasText:/离线|Offline/}).waitFor();
    assert.equal(await input.inputValue(),"Offline draft");
    await page.unroute("**/app/board/ideas");
    await page.goto("about:blank");
   }
   assert.deepEqual(errors,[]);
   await browser.close();
   process.exit(0);
  }
  {
    const errors=[]
    const onError=err=>errors.push(err.message)
    page.on("pageerror",onError)
    await page.route("**/app/board/memory",route=>{
      assert.equal(route.request().method(),"POST")
      const Nodes=["knowledge","decision","lesson","Ticket"].map((Kind,i)=>({ID:"n"+i,Kind,Title:"Memory "+i,Origin:projects[0].ID,Path:i===3?"":"data/demo.md",Updated:"2026-12-17",Revision:"1"}))
      return route.fulfill({json:{library:{Nodes,Edges:[{From:"n0",To:"n1",Kind:"引用",Evidence:"fixture"}]},snapshot:"fixture",commit:"a".repeat(40),markdown:"Example body",hits:["n0"]}})
    })
    await page.goto("https://fixture.invalid/app/#board?project="+projects[0].ID)
    await page.getByRole("button",{name:"菜单",exact:true}).click()
    await page.locator("#project-menu").getByRole("button",{name:"项目知识库",exact:true}).click()
    await page.getByText("知识图谱",{exact:true}).click()
    for(const layout of ["force","radial","antv-dagre","circular","combo"]){
      await page.locator('[aria-label="布局"]').selectOption(layout)
      await page.locator(".mem-canvas canvas").first().waitFor()
      await page.waitForTimeout(500)
      assert.equal(await page.getByText("请使用列表视图").count(),0,layout)
    }
    await page.locator(".mem-map").getByText("knowledge · Memory 0",{exact:true}).click()
    await page.getByText("Example body").waitFor()
    assert.deepEqual(errors,[])
    console.log("Memory graph browser OK")
    await page.goto("about:blank")
    page.off("pageerror",onError)
    await page.unroute("**/app/board/memory")
  }
  // A denied owner session must not redirect to login or look like an outage.
  const refused = r => r.fulfill({status:403});
  await page.route("**/owner/sessions", refused);
  await page.goto("https://fixture.invalid/app/#home");
  await page.getByText(/访问受限，请核对工作区权限/).waitFor();
  assert.equal(new URL(page.url()).pathname,"/app/");
  await page.unroute("**/owner/sessions", refused);
  await page.goto("about:blank");
  // Four temporary failures used to leave an online browser stranded.
  let checks = 0, boardReads = 0;
  const sessionRoute = async r => ++checks <= 4 ? r.fulfill({status:503}) : r.fallback();
  const boardRoute = async r => {
    assert.equal(r.request().method(), "GET");
    return ++boardReads === 1 ? r.fulfill({status:401}) : r.fallback();
  };
  await page.route("**/owner/sessions",sessionRoute);
  await page.route("**/app/board", boardRoute);
  await page.goto("https://fixture.invalid/app/#board?project="+projects[0].ID);
  await page.waitForResponse(r=>r.url().endsWith("/owner/sessions") && r.status()===200,{timeout:25000});
  await page.getByText(rows[0][0].Title,{exact:true}).first().waitFor({timeout:8000}).catch(async e=>{
    console.error("Session recovery",checks,boardReads,page.url(),(await page.locator("body").innerText()).slice(0,400));
    throw e;
  });
  assert.ok(checks>=6 && boardReads>=2);
  assert.equal(new URL(page.url()).pathname,"/app/");
  await page.goto("about:blank");
  await page.unroute("**/owner/sessions",sessionRoute);
  await page.unroute("**/app/board",boardRoute);
  await checkControlCenter(page, projects, rows);
  await page.clock.install({time:new Date("2026-03-11T15:59:00Z")});
  if (process.env.WUMODE_TEST_HOME_SCALE === "1") {
    page.setDefaultTimeout(30000);
    for (const count of [1,10,100]) {
      for (const n of [1000,10000]) {
        const summary = Array.from({length:count}, (_,i)=>({
          ID:crypto.randomUUID(),Name:"Fixture " + i,
          Cards:Array.from({length:n/count/10}, (_,j)=>({
            ID:crypto.randomUUID(),Title:"Running "+i+"-"+j,State:"in_progress",Due:"",
          })),
        }));
        let calls = 0;
        const route = "**/app/board/home/**";
        await page.route(route,r=>{calls++;return r.fulfill({json:summary});});
        const start = performance.now();
        await page.goto("https://fixture.invalid/app/#home");
        await page.getByText("Running 0-0",{exact:true}).waitFor();
        const loaded=performance.now();
        const field=page.getByRole("textbox",{name:"新任务"});
        await field.fill("test");
        assert.equal(await field.inputValue(),"test");
        const typed=performance.now();
        assert.equal(calls,1);
        console.log("HOME_BROWSER",count,n,Math.round(loaded-start),Math.round(typed-loaded));
        const visible = page.waitForRequest(r => r.url().includes("/app/board/home/"));
  await page.evaluate(() => document.dispatchEvent(new Event("visibilitychange")));
  await visible;
  await field.fill("");
        await page.unroute(route);
        await page.goto("about:blank");
      }
    }
    for (const n of [1000,10000]) {
      const fixture=Array.from({length:n},(_,i)=>({...rows[0][0],ID:crypto.randomUUID(),
        State:"todo",Title:"Ticket "+i,Key:"WU-"+i,Parent:null}));
      for (let i=100;i<n;i++) fixture[i].Parent=fixture[i%100].ID;
      // Share the fixture between the index, paged previews and search responses.
      const original=rows[0];
      rows[0]=fixture;
      const start=performance.now();
      await page.goto("https://fixture.invalid/app/#board?project="+projects[0].ID);
      await page.getByText("Ticket 0",{exact:true}).first().waitFor();
      const loaded=performance.now();
      await page.locator(".board-toolbar input").fill("Ticket "+(n-1));
      await page.getByText("Ticket "+(n-1),{exact:true}).first().waitFor();
      console.log("BOARD_BROWSER",n,Math.round(loaded-start),Math.round(performance.now()-loaded));
      await page.goto("about:blank");
      rows[0]=original;
    }
    page.setDefaultTimeout(4000);
  }
  let stream, available = true;
  let homeReads = 0;
  page.on("request", r => { if (r.url().includes("/app/board/home/")) homeReads++; });
  await page.routeWebSocket("**/app/board/stream", ws => {
    stream = ws;
    if (available) ws.send("sync");
  });
  await page.goto("https://fixture.invalid/app/");
  await page.getByText("检查日历同步").waitFor();
  const meeting = page.locator("a.wh-row").filter({hasText:"项目讨论"});
  await meeting.getByText(projects[1].Name).waitFor();
  assert.ok((await meeting.getAttribute("href")).includes("day=2026-03-11"));
  const tomorrow = page.waitForRequest(r => r.url().endsWith("/app/data/agenda/2026-03-12"));
  await page.clock.fastForward(61000);
  await tomorrow;
  await page.locator('a.wh-row[href*="day=2026-03-12"]').waitFor();
  await meeting.click();
  await page.locator("dialog[open]").waitFor();
  assert.ok(page.url().includes("project=" + projects[1].ID));
  await page.locator("dialog[open]").getByText("项目讨论",{exact:true}).waitFor();
  assert.equal(await page.locator("dialog[open] input").count(),0);
  await page.getByRole("button",{name:"编辑",exact:true}).click();
  assert.equal(await page.locator("dialog input").first().inputValue(), "项目讨论");
  const calendarRead = () => page.waitForRequest(r => r.url().includes("/app/data/") && !r.url().includes("/agenda/"));
  await page.locator("dialog input").first().fill("未保存日程");
  stream.send("calendar");
  await page.clock.runFor(350);
  assert.equal(await page.locator("dialog input").first().inputValue(), "未保存日程");
  page.once("dialog", dialog => dialog.dismiss());
  await page.keyboard.press("Escape");
  assert.equal(await page.locator("dialog[open] input").first().inputValue(), "未保存日程");
  page.once("dialog", dialog => dialog.accept());
  const calendarUpdate = calendarRead();
  await page.keyboard.press("Escape");
  await calendarUpdate;
  emptyDay = true;
  await page.goto("https://fixture.invalid/app/#home");
  await page.getByText("今天暂无日程").waitFor();
  emptyDay = false;
  await page.reload();
  await meeting.waitFor();
  await checkRail();
  // Count actual projection reads, including the fallback interval, under a virtual clock.
  await page.clock.runFor(400);
  const field = page.getByRole("textbox", { name: "新任务" });
  await field.fill("未提交");
  const idle = homeReads;
  stream.send("vault");
  await page.clock.fastForward(16000);
  await page.clock.runFor(300);
  assert.equal(homeReads, idle);
  available = false;
  const previous = stream;
  await previous.close();
  await page.waitForTimeout(100);
  const fallback = page.waitForRequest(r => r.url().includes("/app/board/home/"));
  await page.clock.fastForward(16000);
  await page.clock.runFor(400);
  await fallback;
  assert.notEqual(stream, previous);
  available = true;
  const catchup = page.waitForRequest(r => r.url().includes("/app/board/home/"));
  stream.send("sync");
  await catchup;
  const healthy = homeReads;
  await page.clock.fastForward(16000);
  await page.clock.runFor(300);
  assert.equal(homeReads, healthy);
  assert.equal(await field.inputValue(), "未提交");
  assert.ok(await field.evaluate(e => e === document.activeElement));
  await field.fill("");
  for (const width of [1280, 390, 320]) {
    await page.setViewportSize({ width, height: 840 });
    assert(
      await page.evaluate(
        () => document.documentElement.scrollWidth <= innerWidth,
      ),
    );
    if (process.env.HOME_SHOTS)
      await page.screenshot({
        path: process.env.HOME_SHOTS + "/home-" + width + ".png",
        fullPage: true,
      });
  }
  await (await import("./notification.browser.mjs")).testNotices(page,projects[0].ID);
  const picker = page.getByRole("combobox",{name:"项目",exact:true});
  const title = page.getByRole("textbox", { name: "新任务" });
  const add = page.getByRole("button", {name:"添加", exact:true});
  await picker.selectOption(projects[2].ID);
  await title.fill("保留标题");
  // Only the submit-time project check sees the removal. A background home
  // refresh must not disable the button before the user can submit.
  await page.route("**/app/board", route => {
    assert.equal(route.request().method(),"GET");
    visibleProjects = projects.slice(0,1);
    return route.fulfill({json:visibleProjects});
  }, {times:1});
  await add.click();
  await page.getByText(/标题已保留/).waitFor();
  assert.equal(await title.inputValue(),"保留标题");
  assert.equal(await picker.inputValue(),"");
  assert.ok(await add.isDisabled());
  assert.equal(captures,0);
  await picker.selectOption(projects[0].ID);
  assert.ok(await add.isEnabled());
  await title.fill("");
  visibleProjects = projects;
  await page.reload();
  await picker.selectOption(projects[1].ID);
  await page.getByRole("textbox", { name: "新任务" }).fill("整理资料");
  const beforeSave = await add.boundingBox();
  let release;
  const slow = new Promise(resolve => { release = resolve; });
  await page.route("**/app/board", async route => {
    await slow;
    return route.fallback();
  }, {times:1});
  await add.click();
  const saving = page.locator('.wh form button[aria-busy="true"]');
  assert.equal(await saving.innerText(), "保存中…");
  assert.equal((await saving.boundingBox()).width, beforeSave.width);
  assert.ok(await saving.isDisabled());
  release();
  await page.getByText(/保存结果未知/).waitFor();
  assert.equal((await page.locator(".wh form button").boundingBox()).width, beforeSave.width);
  assert.equal(rows[1][1]?.Project, projects[1].ID);
  const pendingID = rows[1][1].ID;
  assert.ok(pendingID);
  const draft = () => page.evaluate(() =>
    JSON.parse(sessionStorage.getItem("wumode-draft::fixture:home")));
  assert.equal((await draft()).project, projects[1].ID);
  assert.equal((await draft()).pending, pendingID);
  visibleProjects = projects.slice(0,1);
  await page.reload();
  await page.getByText(/原项目不可用/).waitFor();
  assert.equal((await draft()).pending, pendingID);
  assert.equal((await draft()).project, projects[1].ID);
  assert.equal(await title.inputValue(),"整理资料");
  assert.ok(await picker.isDisabled());
  await page.getByRole("button",{name:"仅核对"}).click();
  await page.getByText(/原项目已不可用/).waitFor();
  assert.equal(captures,1);
  visibleProjects = projects;
  await page.reload();
  await page.locator(".wh form").getByRole("button",{name:"重试"}).click();
  await page.getByText("已添加任务").waitFor();
  assert.equal(captures, 1);
  assert.equal(rows[1][1].Title, "整理资料");
  assert.equal(rows[1][1].ID, pendingID);
  assert.equal(await draft(), null);
  await picker.selectOption(projects[2].ID);
  await title.fill("断线时输入");
  await page.context().setOffline(true);
  await page.getByText(/离线 · 内容可能已过期/).waitFor();
  visibleProjects = projects.slice(0,1);
  await page.context().setOffline(false);
  await page.getByText(/标题已保留/).waitFor();
  assert.equal(await title.inputValue(),"断线时输入");
  assert.ok(await add.isDisabled());
  assert.equal(captures,1);
  await title.fill("");
  assert.equal(await picker.inputValue(), "", "unavailable project must not default to the first project");
  visibleProjects = projects;
  await page.reload();
  await page.getByText("检查日历同步").click();
  await page.waitForURL("**/#board?project=*&ticket=*");
  await page.setViewportSize({ width: 1280, height: 840 });
  await page.locator(".project-board .rail").waitFor();
  await checkRail(".project-board .rail");
  assert.equal(
    await page
      .locator(".project-board .rail")
      .evaluate((el) => getComputedStyle(el).backgroundColor),
    "rgb(33, 24, 52)",
  );
  assert.equal(
    await page
      .locator(".heading .primary")
      .evaluate((el) => getComputedStyle(el).backgroundColor),
    "rgb(97, 66, 184)",
  );
  const detail = page.locator("dialog.detail[open]");
  assert.equal(await page.locator("html").evaluate(el => getComputedStyle(el).overflow), "hidden");
  await detail.locator("#tab-activity").click();
  await detail.locator(".task-activity").getByText("WuMode Deck", { exact: true }).waitFor();
  assert.equal(await detail.getByText(/使用本机 Codex|Run with local Codex/).count(), 0);
  const box = await detail.boundingBox();
  assert.ok(Math.abs(box.x * 2 + box.width - 1280) < 2);
  assert.ok(box.height <= 840 * 0.9);
  await page.mouse.move(box.x + 40, box.y + 20);
  await page.mouse.down();
  await page.mouse.move(5, 5);
  await page.mouse.up();
  assert.ok(await detail.isVisible());
  const task = rows[0][0];
  const copy = detail.getByRole("button", { name: "复制链接" });
  assert.equal(await copy.count(), 1);
  await page.evaluate(() => Object.defineProperty(navigator, "clipboard", {
    configurable: true, value: { writeText: async url => { window.copiedTask = url; } },
  }));
  await copy.click();
  await detail.getByText("链接已复制").waitFor();
  const copied = await page.evaluate(() => window.copiedTask);
  const params = new URLSearchParams(new URL(copied).hash.split("?")[1]);
  assert.equal(params.get("ticket"), task.Key);
  assert.equal(params.get("project"), projects[0].ID);
  await page.evaluate(() => Object.defineProperty(navigator, "clipboard", {value: undefined}));
  await copy.click();
  assert.equal(await detail.locator(".manual-link input").inputValue(), copied);
  await page.keyboard.press("Escape");
  assert.ok(await detail.isVisible());
  await page.evaluate(() => delete navigator.clipboard);
  await detail.locator("#tab-overview").click();
  assert.ok(await detail.locator(".task-activity").isHidden());

  const before = {...task};
  for (const [State, Progress, Summary] of [
    ["in_progress", "Agent started", ""],
    ["in_progress", "Agent reported", ""],
    ["done", "", "Agent finished"],
  ]) {
    Object.assign(task, {State, Progress, Summary});
    stream.send("board");
    await detail.locator("#reader-overview").getByText(Progress || Summary, {exact:true}).waitFor();
  }
  Object.assign(task, before);
  stream.send("board");
  await page.waitForFunction(()=>!document.querySelector("dialog.detail[open]")?.textContent.includes("Agent finished"));
  await page.locator("dialog.detail[open] .modal-close").click();
  await detail.waitFor({state:"hidden"});
  assert.ok(!await page.locator("html.hub-modal-open").count());
  await page.locator(".notice-bell:visible").first().click();
  await page.locator(".notice-drawer[open]").waitFor();
  await page.mouse.click(5, 100);
  await page.locator(".notice-drawer[open]").waitFor({ state: "hidden" });
  const menuButton = page.getByRole("button", { name: "菜单", exact: true });
  await menuButton.click();
  await page.getByText("完整新建任务").click();
  await detail.locator(".edit-ticket input").first().fill("保留我的草稿");
  assert.equal(await copy.count(), 0);
  await page.mouse.click(5, 100);
  await detail.waitFor({ state: "hidden" });
  await menuButton.click();
  await page.getByText("继续草稿 · 保留我的草稿").click();
  assert.equal(await detail.locator(".edit-ticket input").first().inputValue(), "保留我的草稿");
  await page.goBack();
  await detail.waitFor({ state: "hidden" });
  const quick = page.locator(".capture input");
  await quick.fill("未提交草稿");
  await page.locator('.rail a[href="#home"]').click();
  const recentLink=page.locator('.hub-rail a[data-dest="board"]');
  await recentLink.getByText("最近看板",{exact:false}).waitFor();
  assert.ok((await recentLink.getAttribute("href")).includes("project="));
  await recentLink.click();
  await page.waitForFunction(
    () => document.querySelector(".capture input")?.value === "未提交草稿",
  );
  await quick.fill("");
  await page.setViewportSize({ width: 390, height: 844 });
  assert.equal(await page.locator(".vault-panel").count(), 0);
  await vaultLive(page, () => stream);
  const search = page.locator(".board-toolbar input");
  await search.fill("同步");
  await page.locator(".column[data-active] .card").waitFor();
  await page.locator(".heading .primary").click();
  await quick.press("Escape");
  assert.equal(await search.inputValue(), "同步");
  await page.locator(".column[data-active] .card").click();
  await page.locator("dialog.detail[open]").waitFor();
  assert.equal((await detail.boundingBox()).width, 390);
  const entry = detail.locator(".subboard-link");
  assert.equal(await entry.count(), 0);
  const child = { ...task, ID: crypto.randomUUID(), Parent: task.ID, Title: "检查日期", Key: "WU-40", State: "todo" };
  rows[0].push(child,
    { ...child, ID: crypto.randomUUID(), Title: "核对时区", Key: "WU-41", State: "done" },
    { ...child, ID: crypto.randomUUID(), Title: "已取消", Key: "WU-42", State: "cancelled" },
    { ...child, ID: crypto.randomUUID(), Parent: child.ID, Title: "设置格式", Key: "WU-43", State: "done" },
  );
  stream.send("board");
  await entry.getByText("1 / 3 已完成").waitFor();
  assert.equal(await detail.locator(".card").count(), 0);
  await page.setViewportSize({width: 1280, height: 360});
  const mainPane = detail.locator(".task-main");
  await mainPane.evaluate(el => { el.scrollTop = 48; });
  // Playwright may scroll the button into view before dispatching a click,
  // changing the position we are testing. Exercise pointer navigation below.
  await entry.evaluate(el => el.focus({preventScroll:true}));
  assert.equal(await mainPane.evaluate(el => el.scrollTop), 48);
  await page.keyboard.press("Enter");
  await page.getByRole("button", { name: /返回上一级/ }).click();
  await entry.waitFor();
  await page.waitForFunction(() => document.querySelector(".task-main")?.scrollTop === 48);
  await page.setViewportSize({width: 390, height: 844});
  await entry.click();
  const firstChild = page.locator(".cards .card").filter({hasText:child.Title});
  await firstChild.waitFor();
  assert.equal(await search.inputValue(), "");
  assert.equal(await page.locator(".cards .card").filter({hasText:"设置格式"}).count(), 0);
  await firstChild.click();
  await entry.getByText("1 / 1 已完成").waitFor();
  await entry.click();
  await page.locator(".cards .card").filter({hasText:"设置格式"}).waitFor();
  await page.locator(".project-path").getByText(child.Title).waitFor();
  await page.getByRole("button", {name:/返回上一级/}).click();
  await detail.getByRole("heading", {name:child.Title}).waitFor();
  await page.keyboard.press("Escape");
  await firstChild.waitFor();
  await page.waitForURL(url => !url.hash.includes("ticket="));
  await page.goBack();
  await entry.getByText("1 / 3 已完成").waitFor();
  assert.equal(await search.inputValue(), "同步");
  await page.goBack();
  await page.locator("dialog.detail[open]").waitFor({ state: "hidden" });
  assert.equal(await search.inputValue(), "同步");
  assert.ok(page.url().includes("#board"));
  if (process.env.HOME_SHOTS) {
    await search.fill("");
    for (const width of [390, 1440]) {
      await page.setViewportSize({ width, height: 900 });
      await page.screenshot({
        path: process.env.HOME_SHOTS + "/board-" + width + ".png",
      });
    }
  }
  for (const [route, selector] of [
    ["app/#calendar", ".calendar-content h1"],
    ["owner/", "#account.hub-shell h1"],
  ]) {
    await page.goto("https://fixture.invalid/" + route);
    await page.locator(selector).waitFor();
    for (const width of [1280, 390, 320]) {
      await page.setViewportSize({ width, height: 840 });
      const size = await page.evaluate(() => [
        innerWidth,
        document.documentElement.scrollWidth,
      ]);
      assert.equal(size[0], size[1], route + " " + size);
      if (width === 1280) await checkRail();
      assert.equal(
        await page
          .locator(".hub-rail")
          .evaluate((el) => getComputedStyle(el).backgroundColor),
        "rgb(33, 24, 52)",
      );
      if (process.env.HOME_SHOTS)
        await page.screenshot({
          path:
            process.env.HOME_SHOTS +
            "/" +
            (route === "owner/" ? "account" : "calendar") +
            "-" +
            width +
            ".png",
        });
    }
  }
  assert.deepEqual(errors, []);
  console.log("Home checks passed");
} finally {
  await browser.close();
}

async function vaultLive(page, stream) {
  // Mock only the Vault API. A delayed response deliberately ignores abort.
  await page.evaluate(() => {
    const original = window.fetch;
    const device = {Device:"Fixture Vault",Online:true,Revoked:false,Codex:true,Business:true,Seen:new Date().toISOString(),Project:"11111111-1111-4111-8111-111111111110"};
    const timer = window.setTimeout;
    const fixture = window.vaultFixture = {original, timer, count:0};
    // Drive the Vault timeout explicitly in this fixture.
    window.setTimeout = (fn, delay, ...args) => {
      if (delay === 8000) {
        fixture[delay] = () => { void fn(...args); };
        return timer(() => {}, delay);
      }
      return timer(fn, delay, ...args);
    };
    window.fetch = async (path, options) => {
      if (path !== "/app/board/vault") return original(path, options);
      if (options.method === "POST") {
        fixture.post = JSON.parse(options.body);
        device.Revoked = true;
        return Response.json(true);
      }
      switch (++fixture.count) {
        case 1:
          return new Promise((_, reject) => options.signal.addEventListener("abort", () => reject(Error("timeout"))));
        case 2: return Response.json([]);
        case 3: return Response.json([device, {...device, Device:"Spare", Online:false}]);
        case 4:
        case 6:
          return new Promise(resolve => {
            fixture.release = () => resolve(Response.json([{...device,Revoked:false}]));
          });
        case 7: return new Response(null,{status:503});
        default: return Response.json([device]);
      }
    };
  });
  await page.getByRole("button", {name:"菜单",exact:true}).click();
  await page.locator("#project-menu").getByRole("button", {name:"设置",exact:true}).click();
  const settings = page.getByRole("dialog",{name:"设置"});
  const panel = settings.locator(".vault-panel");
  await panel.getByText(/设备管理/).waitFor();
  const toggle = panel.locator("summary");
  await toggle.click();
  await panel.getByText("正在读取设备…").waitFor();
  await page.evaluate(() => window.vaultFixture[8000]());
  await panel.getByText(/设备读取失败/).waitFor();
  const retry = panel.getByRole("button",{name:"重试"});
  await retry.click();
  await panel.getByText(/暂无 Vault 连接/).waitFor();
  const reopen = async () => {
    await toggle.click();
    await panel.locator("section").waitFor({state:"detached"});
    await toggle.click();
  };
  await reopen();
  await panel.getByText(/离线/).waitFor();
  const connected = panel.locator(".vault-device").filter({hasText:"Fixture Vault"});
  await connected.getByText(/已开启统一授权/).waitFor();
  await connected.getByText(/本机项目/).waitFor();
  const revoke = connected.getByRole("button",{name:"断开 Vault 连接"});
  await revoke.waitFor();
  await panel.getByText(/在线/).waitFor();
  page.once("dialog", dialog => {
    assert.match(dialog.message(), /Agent 授权保持不变/);
    assert.match(dialog.message(), /本机确认/);
    return dialog.dismiss();
  });
  await revoke.click();
  assert.equal(await page.evaluate(() => window.vaultFixture.post), undefined);
  assert.equal(await revoke.count(), 1);
  assert.equal(await page.evaluate(() => window.vaultFixture.count), 3);
  stream().send("vault");
  await page.waitForFunction(() => window.vaultFixture.count === 4);
  page.once("dialog", dialog => dialog.accept());
  await revoke.click();
  await page.waitForFunction(() => window.vaultFixture.count === 5);
  assert.deepEqual(await page.evaluate(() => window.vaultFixture.post), {action:"revoke",device:"Fixture Vault"});
  await page.evaluate(() => window.vaultFixture.release());
  await panel.getByText(/已撤销.*本机停止未确认/).waitFor();
  stream().send("vault");
  await page.waitForFunction(() => window.vaultFixture.count === 6);
  await reopen();
  await panel.getByText(/设备刷新失败/).waitFor();
  await page.evaluate(() => window.vaultFixture.release());
  assert.equal(await revoke.count(),0);
  await retry.click();
  await retry.waitFor({state:"detached"});
  await toggle.click();
  await panel.locator("section").waitFor({state:"detached"});
  await page.evaluate(() => {
    window.setTimeout = window.vaultFixture.timer;
    window.fetch = window.vaultFixture.original;
    delete window.vaultFixture;
  });
  await settings.getByRole("button",{name:"关闭"}).click();
  await panel.waitFor({state:"detached"});
}

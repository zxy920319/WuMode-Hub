// After building the web app, run node apps/web/test/calendar-workspace.browser.mjs.
// All requests and live updates stay in the browser fixture.
import assert from "node:assert/strict";
import {fileURLToPath} from "node:url";
import {chromium} from "playwright-core";

const browser = await chromium.launch({channel: process.platform === "win32" ? "msedge" : "chrome"});
const project = "11111111-1111-4111-8111-111111111111";
const ticket = "22222222-2222-4222-8222-222222222222";
const base = "https://fixture.invalid/app/#calendar?day=2026-12-30&project=" + project;
const errors = [];
const task = {
  ID: ticket, Key:"UX-27", Title:"跨年演示 · Review", State:"in_progress", Version:1,
  Due:"2026-12-30", Tags:[], Evidence:[], Criteria:[], Activity:[], Specs:[], Dependencies:[],
  Parent:null, Assignee:"Owner", Description:"", Reason:"", Progress:"", Summary:"", Commit:"", Priority:"",
};

async function open(width, locale) {
  const page = await browser.newPage({
    locale, timezoneId:"Asia/Shanghai", viewport:{width,height:width < 700 ? 844 : 960},
    hasTouch:width < 700, serviceWorkers:"block", reducedMotion:"reduce",
  });
  page.setDefaultTimeout(5000);
  page.on("pageerror", e => errors.push(e.message));
  await page.clock.setFixedTime(new Date("2026-12-29T04:00:00Z"));
  const entries = [
    { Title:"Roadmap workshop", Start:"2026-12-28T15:00:00", End:"2026-12-30T12:00:00", Zone:"Europe/London" },
    { Title:"设计评审", Start:"2026-12-29T10:30:00", Project:true },
    { Title:"晨间计划", Start:"2026-12-30T09:00:00", Kind:"recurring_task", Zone:"America/New_York", Occurrence:crypto.randomUUID() },
    { Title:"设计系统交接与材料整理", Start:"2026-12-30T09:00:00", End:"2026-12-30T11:00:00" },
    { Title:"与产品团队同步", Start:"2026-12-30T14:00:00", Kind:"personal_task" },
    { Title:"跨年假期", Start:"2026-12-31", End:"2027-01-03", AllDay:true },
    { Title:"Q1 plan", Start:"2027-01-02T18:00:00", Project:true },
    { ID:ticket, Title:"UX-27 · " + task.Title, Start:task.Due, AllDay:true, Kind:"ticket", Project:true },
    { Title:"UX-28 · 归档文档", Start:"", AllDay:true, Kind:"ticket", Project:true },
  ].map(item=>({ID:crypto.randomUUID(),Version:1,Kind:"event",Status:"pending",Zone:"Asia/Shanghai",...item}));
  await page.routeWebSocket("**/app/board/stream", ws=>ws.send("sync"));
  await page.route("**/*",route=>{
    const request = route.request();
    const path = new URL(request.url()).pathname;
    const file = {
      "/app/":"index.html", "/app/calendar.js":"assets/calendar.js",
      "/app/runtime.js":"assets/runtime.js","/app/calendar.css":"calendar.css",
    }[path];
    if(file) return route.fulfill({path:fileURLToPath(new URL("../calendar-dist/"+file,import.meta.url))});
    if(path==="/owner/sessions") return route.fulfill({json:{current:"fixture",csrf:"test"}});
    if(path==="/app/board") return route.fulfill({json:[{Name:"WuMode Hub",ID:project}]});
    if(path==="/app/board/"+project || path==="/app/board/"+project+"/"+ticket)
      return route.fulfill({json:[task]});
    if(path.startsWith("/app/data/")) return route.fulfill({json:entries, headers:{"X-WuMode-Project":project}});
    if(path==="/app/data") {
      const {Action,Row}=request.postDataJSON();
      assert.equal(Action,"due");
      const item=entries.find(e=>e.ID===Row.ID);
      item.Start=Row.Start;
      item.Version++;
      return route.fulfill({status:204});
    }
    return route.fulfill({json:[]});
  });
  return page;
}

async function check(page, name) {
  const {width} = page.viewportSize();
  assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth), name+" overflow at "+width);
  if(process.env.CALENDAR_SCREEN_DIR)
    await page.screenshot({path:process.env.CALENDAR_SCREEN_DIR+"/"+name+"-"+width+".png"});
}

try {
  for(const width of [1440,390,320,768,1024]) {
    const page = await open(width, width===320 ? "en-GB" : "zh-CN");
    for (const [view, name] of [[0,"day"],[1,"agenda"],[2,"week"],[3,"month"]]) {
      await page.goto(base+"&view="+view);
      await page.locator(view===3 ? ".month button[data-selected]" : view===2 ? ".week .ticket" : ".agenda .ticket").waitFor();
      await check(page,name);
      if(view===2){
        await page.locator(".schedule-tools nav select").selectOption("project");
        await page.waitForURL(/filter=project/);
        await page.locator(".week [data-cal-ticket]").first().click();
        await page.locator("dialog.task-reader[open]").waitFor();
        assert.ok(page.url().includes("ticket="+ticket));
        await page.goBack();
        await page.locator(".week [data-cal-ticket]").first().waitFor();
        const restored=new URLSearchParams(new URL(page.url()).hash.split("?")[1]);
        assert.equal(restored.get("day"),"2026-12-30");
        assert.equal(restored.get("project"),project);
        assert.equal(restored.get("view"),"2");
        assert.equal(restored.get("filter"),"project");
      }
      if(view===3){
        const date=page.locator(".month [data-selected]");
        assert.ok(Number(await date.getAttribute("data-entries"))>=5);
        await date.click();
        await page.locator(".agenda .event .summary").first().click();
        await page.locator(".calendar-preview .primary").click();
        await page.locator(".calendar-editor[open]").waitFor();
        await page.keyboard.press("Escape");
        await page.locator(".calendar-editor").waitFor({state:"hidden"});
        await page.locator(".undated summary").click();
        const search=page.locator(".undated input");
        await search.fill("missing");
        await page.locator(".undated [role=status]").waitFor();
        await search.fill("UX-28");
        await page.locator(".undated .summary").click();
        await page.locator(".calendar-editor input[type=date]").fill("2026-12-30");
        await page.locator(".calendar-editor footer .primary").click();
        await page.locator(".agenda [data-cal-ticket]").filter({hasText:"UX-28"}).waitFor();
        assert.equal(await page.locator(".undated .ticket").count(),0);
        await page.goto(base.replace("2026-12-30","2027-03-01")+"&view=3");
        await page.locator(".month button[data-selected]").waitFor();
        assert.equal(await page.locator(".month button[data-entries]").count(),0);
      }
    }
    await page.close();
  }
  assert.deepEqual(errors,[]);
  console.log("Workspace calendar views passed");
} finally {
  await browser.close();
}

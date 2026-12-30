import { strict as assert } from "node:assert";
import { chromium } from "playwright-core";
import { fileURLToPath } from "node:url";
import { join } from "node:path";

const browser = await chromium.launch({ channel: process.platform === "win32" ? "msedge" : "chrome" });
try {
  for (const width of [1440, 1024, 768, 390, 320]) {
    const mobile = width < 660;
    const context = await browser.newContext({
      locale: width === 768 || width === 320 ? "en-US" : "zh-CN",
      hasTouch: mobile, viewport: { width, height: mobile ? 810 : 900 },
      serviceWorkers: "block", reducedMotion: "reduce",
    });
    const page = await context.newPage();
    const errors = [];
    page.on("pageerror", e => errors.push(e.message));
    page.setDefaultTimeout(5000);
    const project = { ID: crypto.randomUUID(), Name: "WuMode Hub" };
    const second = { ID: crypto.randomUUID(), Name: "WuMode Memory" };
    const titles = ["修复未读通知计数", "检查设备状态与同步进度", "建立自动回归测试", "收集最近两周的失败原因", "长标题回归 · 保留原先筛选与定位 · Review project permissions"];
    const cards = Array.from({length: 37}, (_, i) => ({
      ID: crypto.randomUUID(), Key: "WU-" + (100 + i), Version: 1,
      Title: titles[i % titles.length], Reason: i === 1 ? "等待设备重新连接" : "",
      State: i === 1 ? "blocked" : ["todo","in_progress","done"][i%3],
      Assignee: ["Owner","codex","Agent"][i%3], Editable: true,
      Activity: [], Criteria: [], Tags: [], Evidence: [], Dependencies: [], Specs: [],
      Priority: "", Due: "", Description: "检查当前会话在工作区内的权限。", Progress: "", Summary: "", Commit: "",
    }));
    const parent = cards[21];
    cards.push(...["done","cancelled","todo"].map((State,i)=>({
      ...cards[0], State, Key:"SUB-"+i, Title:"子任务 "+i, ID:crypto.randomUUID(), Parent:parent.ID,
    })));
    const root = "/app/board/" + project.ID;
    await context.routeWebSocket("**/app/messenger/stream",()=>{});
    await context.routeWebSocket("**/app/board/stream", ws=>ws.send("sync"));
    await context.route("**/*",route=>{
      const {pathname,searchParams} = new URL(route.request().url());
      const file = {
        "/app/":"index.html", "/app/calendar.js":"assets/calendar.js",
        "/app/runtime.js":"assets/runtime.js","/app/g6.js":"assets/g6.js","/app/calendar.css":"calendar.css",
      }[pathname];
      if(file) return route.fulfill({ path: fileURLToPath(new URL("../calendar-dist/"+file,import.meta.url)) });
      const json = data=>route.fulfill({json:data});
      if(pathname==="/owner/sessions") return json({current:"fixture",csrf:"test",calendar:true,sessions:[]});
      if(pathname==="/app/board") return json([project,second]);
      if(pathname===root) {
        if(searchParams.has("q")) return json(cards.filter(c=>c.Title.includes(searchParams.get("q"))).map(c=>c.ID));
        if(searchParams.has("page")) return json(searchParams.get("page").split(",").map(ID=>({ID,FileCount:0})));
        return json(cards);
      }
      if(pathname.startsWith(root+"/")) return json(cards.filter(c=>c.ID===pathname.slice(root.length+1)));
      return json([]);
    });
    const capture=async name=>{
      if(process.env.BOARD_SHOTS) await page.screenshot({path:join(process.env.BOARD_SHOTS,name+"-"+width+".png")});
    };
    await page.goto("https://fixture.invalid/app/#board?project="+project.ID);
    const lane = page.locator('.column[data-lane="0"] .cards');
    const card = page.locator('.card[data-card="'+parent.ID+'"]');
    await card.waitFor({state:"attached"});
    await capture("board");
    const picker=page.locator(".project-picker h1 button");
    await picker.click();
    await page.locator("#project-options input").waitFor();
    await capture("switch");
    await page.keyboard.press("Escape");
    assert.ok(await picker.evaluate(el=>document.activeElement===el));
    await card.scrollIntoViewIfNeeded();
    const previous = await lane.evaluate(el=>el.scrollTop);
    await card.click();
    const sub = page.locator("dialog[open] .subboard-link");
    await sub.waitFor();
    assert.match(await sub.innerText(),/1\s*\/\s*3/);
    await sub.click();
    await page.locator(".scope-up").waitFor();
    if(width===1440 || width===390) {
      const leaf = cards.at(-1);
      const child = page.locator('.card[data-card="'+leaf.ID+'"]');
      await child.click();
      await page.waitForURL("**/*ticket="+leaf.ID+"*");
      const deepLink=page.url();
      const tab=await context.newPage();
      tab.setDefaultTimeout(5000);
      await tab.goto(deepLink);
      await tab.locator("dialog[open]").getByText(leaf.Title,{exact:true}).first().waitFor();
      await tab.reload();
      await tab.locator("dialog[open]").getByText(leaf.Title,{exact:true}).first().waitFor();
      assert.equal(tab.url(),deepLink);
      await tab.close();
      await page.goBack();
      await page.locator("dialog[open]").waitFor({state:"detached"});
      await child.waitFor();
      await page.goForward();
      await page.locator("dialog[open]").getByText(leaf.Title,{exact:true}).first().waitFor();
      await page.goBack();
      await page.locator("dialog[open]").waitFor({state:"detached"});
      await child.waitFor();
    }
    await page.goBack();
    await sub.waitFor();
    await page.keyboard.press("Escape");
    await page.locator("dialog[open]").waitFor({state:"detached"});
    await page.waitForFunction(()=>!history.state?.boardDetail && !location.hash.includes("ticket="));
    assert.equal(page.url(),"https://fixture.invalid/app/#board?project="+project.ID);
    if(!mobile) await page.waitForFunction(id=>document.activeElement?.dataset.card===id,parent.ID);
    await capture("return");
    assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth <= innerWidth+1),width+" page overflow");
    if(!mobile) assert.ok(Math.abs((await lane.evaluate(el=>el.scrollTop))-previous)<2,width+" lane scroll was lost");
    if(width===1440){
      await page.setViewportSize({width,height:520});
      await page.locator(".recent-boards button").first().waitFor();
      assert.ok(await page.locator(".next-foot").evaluate(foot=>
        foot.getBoundingClientRect().top>=foot.previousElementSibling.getBoundingClientRect().bottom));
      await page.setViewportSize({width,height:900});
    }
    await page.keyboard.press("Control+k");
    const jump=page.locator(".next-finder input");
    await jump.fill(second.Name);
    assert.equal(await page.locator("[data-enter]").getAttribute("href"),"#board?project="+second.ID);
    await jump.press("Enter");
    await page.locator(".work:visible .columns").waitFor();
    await picker.filter({hasText:second.Name}).waitFor();
    assert.ok(!page.url().includes("overview"));
    assert.deepEqual(errors,[]);
    await context.close();
    console.log("Board navigation",width,"passed");
  }
} finally {
  await browser.close();
}

import assert from "node:assert/strict";
import { mkdirSync, writeFileSync } from "node:fs";

export async function screenSweep(page,projects,rows) {
  const dir=process.env.WUMODE_SCREENSHOTS;
  mkdirSync(dir,{recursive:true});
  const base="https://fixture.invalid/app/";
  const project=projects[0].ID;
  const board="#board?project="+project;
  const ticket=board+"&ticket="+rows[0][0].ID;
  await page.route("**/app/board/ideas",r=>r.fulfill({json:{total:0,items:[]}}));
  await page.route("**/app/board/automation",r=>r.fulfill({json:
    r.request().postDataJSON().kind==="options"
      ? {projects:projects.map(({ID,Name})=>({id:ID,name:Name})),devices:[],policies:[],revisions:[]}
      : []}));
  await page.route("**/app/board/waza",r=>r.fulfill({json:r.request().postDataJSON().kind==="effect_list"?[]:[
    {id:"1",title:"检查交付细节",body:"核对项目要求、代码变更和测试证据。",version:1},
    {id:"2",title:"Review a change",body:"Check the affected screens for regressions.",version:1}
  ]}));
  await page.route("**/owner/personal-memory",r=>r.fulfill({json:{Items:[],More:false}}));
  await page.routeWebSocket("**/app/board/stream", ws=>ws.send("sync"));
  const catalog=projects.map((p,i)=>({
    id:p.ID,name:p.Name,project_key:"DEMO"+i,category:"工具",description:"项目进展与任务管理",
    updated:"2026-12-26T04:30:00Z",archived:false,attention:i,running:i,agents:1,background:"",
  }));
  const report=[];
  for(const width of [1440,390,320,768,1024,640,641,660,661]){
    await page.setViewportSize({width,height:width>=768?900:844});
    for(const [name,route] of Object.entries({
      home:"#home",search:"#home",pending:"#pending",projects:"#projects",
      board,overview:board+"&overview=1",ticket,calendar:"#calendar",ideas:"#ideas",
      reviews:"#board?reviews=1",waza:"#waza",automation:"#automation",inbox:"#notifications",access:"/owner/",
      sessions:"/owner/",evidence:"/owner/",memory:"#home",deck:"#home",create:"#projects",directory:"#projects"
    })){
      const endpoint="**/app/board/workspace/catalog";
      if(name==="directory") await page.route(endpoint,r=>r.fulfill({json:catalog}));
      await page.goto("about:blank");
      await page.goto(route.startsWith("/")?"https://fixture.invalid"+route:base+route);
      await page.waitForFunction(()=>document.body.innerText.trim().length>20);
      if(name==="search"){
        await page.locator(".next-projects .wh-row").first().waitFor();
        await page.keyboard.press("Control+k");
      }
      if(name==="memory")await page.locator(".personal-entry button").click();
      if(name==="deck")await page.locator("button.wa-presence").first().click();
      if(name==="sessions"||name==="evidence")
        await page.locator('.access-tabs [aria-controls="'+(name==="sessions"?"browsers":"evidence")+'"]').click();
      if(name==="create")await page.getByRole("button",{name:"新建项目",exact:true}).click();
      if(name==="directory")await page.locator(".next-board-link").first().waitFor();
      if(["memory","deck","create","search","reviews","ticket","inbox"].includes(name))
        await page.locator("dialog[open]").first().waitFor();
      await page.evaluate(()=>document.fonts.ready);
      await page.waitForTimeout(220);
      const info=await page.evaluate(()=>({
        overflow:document.documentElement.scrollWidth-innerWidth,
        dialogs:[...document.querySelectorAll("dialog[open]")].map(d=>d.className),
        text:document.body.innerText.slice(0,500),
        missing:[...document.querySelectorAll("button,a[href]")].filter(b=>b.checkVisibility()&&!b.innerText.trim()&&!b.getAttribute("aria-label")&&!b.title&&!b.getAttribute("aria-labelledby")).map(b=>b.outerHTML.slice(0,125)),
      }));
      if(name==="directory")await page.unroute(endpoint);
      report.push({name,width,...info});
      if(width===1440||width===390||info.overflow>0)
        await page.screenshot({path:dir+"/"+name+"-"+width+".png"});
      writeFileSync(dir+"/screens.json",JSON.stringify(report,null,2));
    }
  }
  console.log("Rendered", report.length,"screens, page overflow",report.filter(r=>r.overflow>0).map(r=>[r.name,r.width,r.overflow]));
  assert.deepEqual(report.filter(r=>r.overflow>0||r.missing.length).map(({name,width,overflow,missing})=>({name,width,overflow,missing})),[]);
}

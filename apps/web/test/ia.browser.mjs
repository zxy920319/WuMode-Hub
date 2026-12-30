import assert from "node:assert/strict";

export async function checkIA(page,projects,rows) {
  const url = "https://fixture.invalid/app/";
  if (process.env.WUMODE_IA_TEST==="timing") return timeHome(page,url);
  await page.addInitScript(()=>{
    if (location.origin==="https://fixture.invalid" && localStorage.getItem("wumode.ia.history")===null)
      localStorage.setItem("wumode.ia.history","on");
  });
  const personal = [];
  const note = {ID:crypto.randomUUID(),Revision:2,Category:"note",Title:"海边声音",Body:"录音十秒",SavedAt:new Date().toISOString()};
  let saved;
  await page.route("**/owner/personal-memory", route => {
    const body = route.request().postDataJSON();
    personal.push(body);
    if (body.Action === "save") {
      saved={...body,Revision:body.Revision+1};
      return route.fulfill({json:saved});
    }
    return route.fulfill({json:{Items:saved?[saved,note]:[note], Settings:{Mode:"off",Preferences:false,Revision:0}}});
  });
  const modal = page.locator("dialog.personal-memory[open]");
  const rail = page.locator(".next-rail .personal-shortcut");
  const more = page.locator(".next-bottom button");
  const closeMemory = async back => {
    await modal.getByText(note.Title).waitFor();
    assert.equal(await page.locator("dialog[open]").count(),1);
    if (back) await page.goBack();
    else await page.keyboard.press("Escape");
    await modal.waitFor({state:"detached"});
  };
  await page.goto(url+"#home");
  await rail.waitFor();
  assert.equal(personal.length,0);
  assert.deepEqual(await page.locator(".next-rail > [data-dest]").evaluateAll(nodes=>nodes.map(x=>x.dataset.dest)),
    ["home","pending","projects","ideas","reviews","waza","automation","calendar","board"]);
  await page.setViewportSize({width:1440,height:480});
  const foot=page.locator('.next-foot a[href="/owner/"]');
  await foot.focus();
  assert.ok(await foot.evaluate(node=>node.getBoundingClientRect().bottom<=innerHeight+1));
  await page.setViewportSize({width:1440,height:900});
  await rail.click();
  await closeMemory(false);
  await page.waitForSelector(".next-rail .personal-shortcut:focus");
  await page.locator(".personal-entry button").click();
  await closeMemory(true);
  await page.keyboard.press("Control+k");
  await page.locator(".next-finder input").fill("记忆");
  await page.keyboard.press("Enter");
  await closeMemory(false);
  for (const width of [390,320]) {
    await page.setViewportSize({width,height:700});
    assert.equal(await page.locator(".next-bottom > :nth-child(4)").getAttribute("data-dest"),"calendar");
    await more.click();
    assert.deepEqual(await page.locator(".next-dialog[open] [data-dest]").evaluateAll(list=>list.map(x=>x.dataset.dest)),
      ["ideas","reviews","waza","automation"]);
    for(const href of ["/owner/","#projects?settings=services"])
      assert.equal(await page.locator('.next-dialog[open] a[href="'+href+'"]').count(),1);
    await page.locator(".next-dialog .personal-shortcut").click();
    await closeMemory(true);
    await page.waitForSelector(".next-bottom button:focus");
    assert.ok(page.url().endsWith("#home"));
  }
  assert.ok(!personal.some(x=>x.Action==="save"));
  await page.setViewportSize({width:1366,height:768});
  const capture = page.locator(".capture-options").locator("xpath=preceding-sibling::form[1]//input").first();
  await capture.fill("task draft");
  await page.context().setOffline(true);
  await page.context().setOffline(false);
  assert.equal(await capture.inputValue(),"task draft");
  await capture.evaluate(e=>e.setSelectionRange(2,5));
  await page.getByText("写笔记",{exact:true}).click();
  assert.equal(await modal.getByLabel("标题",{exact:true}).inputValue(),"");
  assert.equal(await modal.getByLabel("内容",{exact:true}).inputValue(),"");
  await page.keyboard.press("Escape");
  await modal.waitFor({state:"detached"});
  assert.equal(await capture.inputValue(),"task draft");
  assert.deepEqual(await capture.evaluate(e=>[e.selectionStart,e.selectionEnd]),[2,5]);
  await page.reload();
  await capture.waitFor();
  assert.equal(await capture.inputValue(),"task draft");
  await capture.fill("");
  const overview = url+"#board?project="+projects[0].ID+"&overview=1";
  const log = [];
  let failEvidence = true;
  const changes = Array.from({length:22},(_,id)=>({
    id:"m"+id,linked:id===0?[rows[0][0].Key]:[], mentioned:["REF-89"],
    evidence:id===0?[{id:"check",kind:"check",coverage:"mock-check",at:"2026-03-31T12:00:00Z",sha:"a".repeat(40)},
      {id:"wrong",kind:"deployment",coverage:"wrong-sha",at:"2026-03-31T12:00:00Z",sha:"b".repeat(40)}]:[],
    merge:{pr:id+101,url:"https://fixture.invalid/pr/"+(id+101),sha:"a".repeat(40),target:"main",
      merged_at:id<19?"2026-03-30T23:30:00Z":"2026-03-29T23:30:00Z",
      summary:id===1?"长文字".repeat(60):"想法变化 "+id}
  }));
  await page.route("**/app/board/workspace/changes/**",r=>{
    const params=new URL(r.request().url()).searchParams;
    log.push(params);
    assert.equal(r.request().method(),"GET");
    if (params.get("view")==="evidence") {
      if (failEvidence) { failEvidence=false; return r.fulfill({status:503}); }
      return r.fulfill({json:{records:["rollback","result","result"].map((Action,i)=>({
        Action,Stage:["","部署","检查"][i],Product:"Hub",Version:"v2",Environment:i===2?"test":"staging",Revision:3-i,Evidence:"证据 "+i,At:"2026-03-30T12:00:00Z"
      })),more:false}});
    }
    if (params.get("view")==="manage")
      return r.fulfill({json:[{ID:params.get("id"),Data:{Title:"变更说明",Body:"原文证据"},Notes:[]}]});
    if(params.has("ticket") || params.has("pr")) return r.fulfill({json:{items:[changes[0]]}});
    return r.fulfill({json:params.get("offset")==="20"?{items:changes.slice(19)}:{items:changes.slice(0,20),next_offset:20}});
  });
  await page.goto(overview);
  const resources = page.locator(".overview-resources");
  assert.equal(await resources.locator("a").getAttribute("href"),"#ideas?project="+projects[0].ID);
  const past = page.locator("#project-history");
  const openHistory = page.getByText("项目历程",{exact:true}).first();
  assert.equal(log.length,0);
  await openHistory.click();
  await past.getByText(/已载入 20 条/).waitFor();
  await past.getByText("重试",{exact:true}).click();
  await past.getByText(/交付与回滚证据 · 已载入 3/).click();
  await past.getByText("Hub · 回滚",{exact:true}).waitFor();
  assert.equal(await past.locator(".history-evidence article").count(),3);
  assert.equal(await past.getByText(/staging/).count(),2);
  assert.equal(await past.getByText(/test · v2/).count(),1);
  await past.locator(".history-evidence summary").click();
  if (process.env.WUMODE_IA_CAPTURE) await page.screenshot({path:process.env.WUMODE_IA_CAPTURE});
  await past.getByText("查看更早").click();
  await past.getByText(/已载入 22 条/).waitFor();
  await past.locator(".history-days button").last().press("Enter");
  await past.locator(".history-days [aria-pressed=true] b").waitFor();
  assert.equal(await past.locator(".history-group article").count(),3);
  await past.getByText("从最早看").click();
  await past.getByText("全部日期").click();
  assert.equal(await past.locator(".history-group article").count(),22);
  assert.match(await past.locator(".history-group h3").first().innerText(),/3\/30/);
  await page.setViewportSize({width:320,height:680});
  assert.ok(await past.evaluate(el=>el.scrollWidth<=el.clientWidth+1));
  await page.setViewportSize({width:1366,height:768});
  for (const [q,field] of [["#101","pr"],[rows[0][0].Key,"ticket"],["想法","query"]]) {
    const input=past.getByLabel("查找合并记录");
    await input.fill(q);
    await input.press("Enter");
    await past.getByText(field==="query"?/已载入 20 条/:/已载入 1 条/).waitFor();
    assert.equal(log.at(-1).get(field),q.replace("#",""));
  }
  await past.getByText("查看更早").click();
  await past.getByText(/已载入 22 条/).waitFor();
  await past.locator(".history-days button").nth(1).click();
  await past.getByText("想法变化 0",{exact:true}).click();
  await past.getByText("原文证据").waitFor();
  await past.getByText("部署情况未知").waitFor();
  await past.getByText(/检查 · mock-check/).waitFor();
  assert.equal(await past.getByText(/wrong-sha/).count(),0);
  assert.equal(await past.locator(".history-detail button").count(),1);
  await past.getByRole("button",{name:/打开任务/}).click();
  await page.waitForURL("**/*ticket="+rows[0][0].ID);
  await page.goBack();
  await past.getByText("原文证据").waitFor();
  assert.equal(await past.getByLabel("查找合并记录").inputValue(),"想法");
  assert.equal(await past.locator(".history-group article").count(),19);
  await past.getByText(/已载入 22 条/).waitFor();
  await past.locator(".history-detail button:focus").waitFor();
  await past.getByRole("button",{name:"关闭历程"}).click();
  await resources.getByText("项目知识库").click();
  await page.locator(".memory-dialog .mem").waitFor();
  await page.keyboard.press("Escape");
  await page.locator(".memory-dialog").waitFor({state:"detached"});
  await page.keyboard.press("Control+k");
  await page.locator(".next-finder input").fill("Memory");
  await page.getByRole("option",{name:"项目知识库"}).click();
  await page.locator(".memory-dialog .mem").waitFor();
  await page.keyboard.press("Escape");
  const idea = {id:crypto.randomUUID(),title:"散步灵感",original:"给路线录一段声音",tags:[],status:"Inbox",
    projects:projects.slice(0,2).map(p=>p.ID),updated_at:new Date().toISOString(),version:1,context:[]};
  const link = (kind,target,label="")=>({kind,target,label,src:idea.id});
  const writes = [];
  await page.route("**/app/board/ideas",r=>{
    const {kind} = r.request().postDataJSON();
    if (kind==="idea_write") writes.push(kind);
    return r.fulfill({json:kind==="idea_get"?idea:kind==="idea_search"?{total:1,items:[idea]}:
      kind==="idea_links"?[...idea.projects.map(id=>link("project",id)),link("project",crypto.randomUUID()),
        link("ticket",rows[0][0].ID,"可用任务"),link("ticket",crypto.randomUUID(),"失效任务")]:[]});
  });
  await resources.locator("a").click();
  const search = page.locator(".pocket .filters input[type=search]");
  await search.fill("声音");
  await page.locator(".idea-title").click();
  const detail = page.locator(".idea-detail");
  await detail.getByText("给路线录一段声音").waitFor();
  await detail.getByText(/查看关联/).click();
  await detail.getByText("打开概况",{exact:true}).first().waitFor();
  await detail.getByText(/项目暂不可用/).waitFor();
  assert.equal(await detail.getByText("打开概况",{exact:true}).count(),2);
  await detail.getByText("打开概况",{exact:true}).first().click();
  await resources.waitFor();
  assert.equal(page.url(),overview);
  await page.goBack();
  await detail.getByText("打开概况",{exact:true}).first().waitFor();
  await detail.getByText("来源",{exact:true}).click();
  await detail.getByText("打开任务",{exact:true}).last().click();
  await detail.getByText(/无法确认任务/).waitFor();
  await detail.getByText("打开任务",{exact:true}).first().click();
  await page.waitForURL("**/*ticket="+rows[0][0].ID);
  await page.goBack();
  await detail.getByText("打开任务",{exact:true}).first().waitFor();
  await detail.getByText("关闭",{exact:true}).click();
  await page.waitForSelector(".idea-title:focus");
  assert.equal(await search.inputValue(),"声音");
  await page.getByText("返回项目概况",{exact:true}).click();
  await page.waitForSelector(".overview-resources a:focus");
  assert.equal(page.url(),overview);
  assert.deepEqual(writes,[]);
  await linkFromConversation(page,url,projects);
  await page.goto("about:blank");
  await page.route("**/owner/setup", r=>r.fulfill({json:{preferences:{version:0},authentication:"local",has_projects:false}}));
  await page.route("**/app/board/workspace/catalog",r=>r.fulfill({json:[]}));
  await page.goto(url+"#projects");
  await page.getByText("先写笔记",{exact:true}).click();
  await modal.getByLabel("标题",{exact:true}).fill("无项目笔记");
  await modal.getByLabel("内容",{exact:true}).fill("没有项目也能写");
  await modal.getByText("保存笔记",{exact:true}).click();
  await modal.getByText("无项目笔记").waitFor();
  await closeMemory(false);
  await rail.click();
  await modal.getByText("无项目笔记").waitFor();
  assert.equal(personal.filter(x=>x.Action==="save").length,1);
  assert.ok(page.url().endsWith("#projects"));
  await closeMemory(false);
  console.log("IA memory, keyboard, mobile back and focus OK");
  await checkFallbacks(page,url,projects,overview);
}

async function linkFromConversation(page,url,projects) {
  const idea={id:crypto.randomUUID(),title:"林间声音",original:"清晨的鸟鸣",tags:[],status:"Inbox",
    projects:[],updated_at:new Date().toISOString(),version:1,context:[]};
  const ids=projects.slice(0,2).map(p=>p.ID);
  const links=[{kind:"conversation",target:crypto.randomUUID(),src:idea.id,label:"散步对话"}];
  const catalog=ids.map((id,i)=>({id,project_key:"SOUND-"+(i+1),name:"同名项目"}));
  const readProjects=r=>r.fulfill({json:catalog.map(p=>({ID:p.id,Name:p.name}))});
  const readKeys=r=>r.fulfill({json:catalog});
  const handle=r=>{
    const x=r.request().postDataJSON();
    if(x.kind==="idea_search") {
      const match=!x.task.project || idea.projects.includes(x.task.project);
      return r.fulfill({json:{total:Number(match),items:match?[idea]:[]}});
    }
    assert.equal(x.object_id,idea.id);
    if(x.kind==="idea_write") {
      assert.deepEqual(Object.keys(x.task),["link"]);
      assert.equal(x.task.link.kind,"project");
      assert.equal(x.task.link.target,ids[idea.projects.length]);
      assert.equal(x.project_id,x.task.link.target);
      assert.equal(x.row_version,idea.version);
      idea.projects.push(x.project_id);
      idea.version++;
      links.push({...x.task.link,src:idea.id});
    }
    return r.fulfill({json:x.kind==="idea_links"?links:x.kind==="idea_history"?[]:idea});
  };
  await page.route("**/app/board",readProjects);
  await page.route("**/app/board/workspace/catalog",readKeys);
  await page.route("**/app/board/ideas",handle);
  await page.goto(url+"#ideas");
  await page.locator(".pocket .filters input[type=search]").fill("声音");
  await page.locator(".idea-title").click();
  const detail=page.locator(".idea-detail");
  await detail.getByText(idea.original).waitFor();
  await detail.getByText(/查看关联/).click();
  const scope=detail.getByLabel("引用项目",{exact:true});
  for(const [i,id] of ids.entries()) {
    await scope.selectOption(id);
    await detail.getByLabel("关系",{exact:true}).selectOption("project");
    await detail.getByText("添加关联",{exact:true}).click();
    await detail.getByText("打开概况",{exact:true}).nth(i).waitFor();
  }
  await detail.locator("strong").filter({hasText:"同名项目 · SOUND-2"}).waitFor();
  await scope.selectOption("");
  await detail.getByText("关闭",{exact:true}).click();
  await detail.waitFor({state:"detached"});
  for(const id of ids) {
    await page.goto(url+"#board?project="+id+"&overview=1");
    await page.locator(".overview-resources a").click();
    await page.locator(".idea-title").click();
    await detail.getByText(idea.original).waitFor();
    assert.ok(page.url().includes("id="+idea.id));
    await detail.getByText(/查看关联/).click();
    await detail.getByText("打开概况",{exact:true}).nth(ids.indexOf(id)).click();
    await page.locator(".overview-resources").waitFor();
    assert.equal(page.url(),url+"#board?project="+id+"&overview=1");
  }
  assert.deepEqual(idea.projects,ids);
  assert.equal(idea.status,"Inbox");
  await page.unroute("**/app/board",readProjects);
  await page.unroute("**/app/board/workspace/catalog",readKeys);
  await page.unroute("**/app/board/ideas",handle);
}

async function checkFallbacks(page,url,projects,overview) {
  const panel=page.locator("#project-history");
  const button=page.getByText("项目历程",{exact:true}).first();
  const first=projects[0].ID, second=projects[1].ID;
  let mode="delivery", release, requests=0;
  const delayed = new Promise(resolve=>{release=resolve});
  await page.route("**/app/board/workspace/changes/**",async r=>{
    requests++;
    const req=new URL(r.request().url());
    if (mode==="failed") return r.fulfill({status:503});
    if (req.searchParams.get("view")==="evidence") return r.fulfill({json:{records:mode==="delivery" ? [
      {Revision:5,Action:"result",Product:"手册",Stage:"交付",At:"2026-03-20T13:00:00Z",Evidence:"文档交付回执"}
    ]:[],more:false}});
    if(mode==="slow" && req.pathname.endsWith(first)) {
      await delayed;
      return r.fulfill({json:{items:[{id:"stale",merge:{summary:"不应串项目",merged_at:"2026-03-21T00:00:00Z"}}]}}).catch(()=>{});
    }
    return r.fulfill({json:{items:[]}});
  });
  const activity=Array.from({length:501},(_,i)=>({ticket:String(i),key:"LOG-"+i,at:"2026-03-20T13:00:00Z",
    actor:"test",role:"owner",action:"ticket.edit",subject:"edit"}));
  await page.route("**/app/board/workspace/timeline/**",r=>r.fulfill({json:activity.slice(0,500)}));
  await page.route("**/owner/setup",r=>r.fulfill({json:{preferences:{version:0},has_projects:true}}));
  await page.goto(overview);
  await button.click();
  const empty=panel.getByText("暂无合并记录");
  await empty.waitFor();
  await panel.locator("summary").click();
  await panel.getByText("文档交付回执").waitFor();
  await panel.getByText("查看最近项目动态").click();
  await page.locator(".activity-log li").nth(499).waitFor({state:"attached"});
  await page.locator(".activity-dialog input[type=search]").fill("LOG-500");
  await page.locator(".activity-dialog").getByText(/这里无法查询更早的动态/).waitFor();
  await page.locator(".activity-dialog").getByRole("button",{name:"关闭",exact:true}).click();
  await page.locator(".activity-dialog").waitFor({state:"detached"});
  await panel.getByLabel("关闭历程").click();
  mode="failed";
  await button.click();
  await panel.getByText(/暂时没能读取变更/).waitFor();
  assert.equal(await empty.count(),0);
  mode="empty";
  await panel.getByText("重新加载",{exact:true}).click();
  await empty.waitFor();
  await panel.getByText("重试",{exact:true}).click();
  await panel.locator("summary").click();
  await panel.getByText("暂无交付证据").waitFor();
  await panel.getByLabel("关闭历程").click();
  mode="slow";
  const started=page.waitForRequest(r=>r.url().includes(first+"?view=merges"));
  await button.click();
  await started;
  await page.goto(overview.replace(first,second));
  await button.waitFor();
  if(!await panel.isVisible())await button.click();
  await empty.waitFor();
  release();
  await page.waitForLoadState("domcontentloaded");
  assert.equal(await panel.getByText("不应串项目").count(),0);
  for (const key of ["history","projects","memory"]) {
    const before=requests;
    await page.evaluate(k=>localStorage.setItem("wumode.ia."+k,"off"),key);
    await page.reload();
    await page.getByText("查看项目动态",{exact:true}).waitFor();
    assert.equal(await button.count(),0);
    assert.equal(await page.locator(".overview-resources").count(),Number(key==="history"));
    assert.equal(await page.locator(".next-rail .personal-shortcut").count(),Number(key!=="memory"));
    assert.equal(requests,before);
  }
  mode="empty";
  const prior=requests;
  await page.reload();
  await page.getByText("查看项目动态",{exact:true}).waitFor();
  assert.equal(await page.locator("#project-history,.overview-resources,.personal-shortcut").count(),0);
  assert.equal(await button.count(),0);
  assert.equal(requests,prior);
  await page.goto(url+"#home");
  await page.locator(".personal-entry button").click();
  await page.locator("dialog.personal-memory[open]").getByText("无项目笔记").waitFor();
  await page.keyboard.press("Escape");
  await page.evaluate(()=>{
    localStorage.setItem("witchup-language","en");
    for(const k of ["history","memory","projects"]) localStorage.removeItem("wumode.ia."+k);
  });
  await page.setViewportSize({width:1440,height:900});
  await page.reload();
  await page.getByText("Write a note",{exact:true}).waitFor();
  await page.evaluate(()=>document.documentElement.style.zoom="200%");
  await page.goto(overview);
  await page.getByText("Project history",{exact:true}).click();
  await panel.getByText("No merge records").waitFor();
  assert.ok(await panel.evaluate(el=>el.scrollWidth<=el.clientWidth+1));
  assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1));
  console.log("IA no repository, activity limit, failure, stale response, rollback and English OK");
}

async function timeHome(page,url) {
  const times={off:[],on:[]};
  const prefetched=[];
  page.on("request",r=>{
    if (/personal-memory|workspace\/changes\/|board\/ideas/.test(r.url())) prefetched.push(new URL(r.url()).pathname);
  });
  await page.setViewportSize({width:1366,height:768});
  await page.goto(url+"#home");
  await page.locator(".next-projects .wh-row").first().waitFor();
  for(let i=0;i<10;i++) for(const mode of (i%2?["off","on"]:["on","off"])) {
    await page.evaluate(value=>{
      for(const k of ["quickNote","previews","recent","search"]) localStorage.setItem("wumode.ia."+k,value);
    },mode);
    await page.reload({waitUntil:"commit"});
    const ms=await page.evaluate(()=>new Promise((resolve,reject)=>{
      function check(){
        if(document.querySelector(".next-projects .wh-row") && document.querySelector(".capture-options") &&
          document.querySelector("form input:not(:disabled)")) return resolve(Math.round(performance.now()));
        if(performance.now()>5000) return reject(Error("Home not interactive"));
        requestAnimationFrame(check);
      }
      check();
    }));
    times[mode].push(ms);
  }
  assert.deepEqual(prefetched,[]);
  console.log(JSON.stringify({times,prefetched}));
}

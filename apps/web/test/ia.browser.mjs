import assert from "node:assert/strict";

export async function checkIA(page,projects,rows) {
  const url = "https://fixture.invalid/app/";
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
    await page.locator(".next-dialog .personal-shortcut").click();
    await closeMemory(true);
    await page.waitForSelector(".next-bottom button:focus");
    assert.ok(page.url().endsWith("#home"));
  }
  assert.ok(!personal.some(x=>x.Action==="save"));
  await page.setViewportSize({width:1366,height:768});
  const capture = page.locator(".capture-options").locator("xpath=preceding-sibling::form[1]//input").first();
  await capture.fill("task draft");
  await capture.evaluate(e=>e.setSelectionRange(2,5));
  await page.getByText("写笔记",{exact:true}).click();
  assert.equal(await modal.getByLabel("标题",{exact:true}).inputValue(),"");
  assert.equal(await modal.getByLabel("内容",{exact:true}).inputValue(),"");
  await page.keyboard.press("Escape");
  await modal.waitFor({state:"detached"});
  assert.equal(await capture.inputValue(),"task draft");
  assert.deepEqual(await capture.evaluate(e=>[e.selectionStart,e.selectionEnd]),[2,5]);
  await capture.fill("");
  const overview = url+"#board?project="+projects[0].ID+"&overview=1";
  const log = [];
  let failEvidence = true;
  const changes = Array.from({length:22},(_,id)=>({
    id:"m"+id,linked:id===0?[rows[0][0].Key]:[], mentioned:["REF-89"],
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
      return r.fulfill({json:{records:["rollback","deployment","check"].map((Action,i)=>({
        Action,Product:"Hub",Version:"v2",Environment:"staging",Revision:3-i,Evidence:"证据 "+i,At:"2026-03-30T12:00:00Z"
      })),more:false}});
    }
    if (params.get("view")==="manage")
      return r.fulfill({json:[{ID:params.get("id"),Data:{Title:"变更说明",Body:"原文证据"},Notes:[]}]});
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
  assert.equal(await past.getByText(/staging/).count(),3);
  await past.locator(".history-evidence summary").click();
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
    await past.getByText(/已载入 20 条/).waitFor();
    assert.equal(log.at(-1).get(field),q.replace("#",""));
  }
  await past.getByText("查看更早").click();
  await past.getByText(/已载入 22 条/).waitFor();
  await past.getByText("想法变化 0",{exact:true}).click();
  await past.getByText("原文证据").waitFor();
  await past.getByText("部署情况未知").waitFor();
  assert.equal(await past.locator(".history-detail button").count(),1);
  await past.getByRole("button",{name:/打开任务/}).click();
  await page.waitForURL("**/*ticket="+rows[0][0].ID);
  await page.goBack();
  await past.getByText("原文证据").waitFor();
  assert.equal(await past.getByLabel("查找合并记录").inputValue(),"想法");
  assert.equal(await past.locator(".history-group article").count(),22);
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
}

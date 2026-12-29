import assert from "node:assert/strict";

export async function checkPriority(page, projects, rows, mobile){
  const project=projects[0].ID;
  const task=rows[0][0];
  const click=async target=>mobile?target.tap():target.click();
  const button=(name)=>page.getByRole("button",{name,exact:true});
  await page.setViewportSize(mobile?{width:390,height:844}:{width:1440,height:940});
  let history=[],writes=[],moves=[],stops=[];
  let loaded=false;
  const row={Product:"Hub",Target:{Environment:"RP4",FullName:"org/hub",Branch:"main",Repository:1},Pending:1,Running:"runtime-1",Build:"image-2",VerifiedAt:"2026-01-02T03:04:05Z",Main:[
    {SHA:"a".repeat(40),PR:88,Ticket:task.ID,Status:"pending",Reason:"owner",At:"2026-01-03T03:04:05Z"},
    {SHA:"b".repeat(40),PR:87,Ticket:"",Status:"delivered",Reason:"probe",At:"2026-01-02T03:04:05Z"}
  ]};
  await page.route("**/app/board/"+project+"/delivery",r=>{
    if(!loaded){loaded=true;return r.fulfill({status:503})}
    return r.fulfill({json:{ProjectStage:"in_use",Inventory:[row,{...row,Product:"Desktop",Target:{Environment:"Win"},Main:null,Pending:0}],Plans:{},Releases:{
    batch:{Product:"Hub",Version:"vTest",Target:{Environment:"RP4"},Tickets:[task.ID],Decision:"pending"}
  }}})});
  await page.route("**/app/board/workspace/reviews?*",r=>r.fulfill({json:history}));
  await page.route("**/app/board/workspace",r=>{
    const v=r.request().postDataJSON();
    if(v.Action==="stop"){
      stops.push(v);
      return r.fulfill({status:403});
    }
    if(v.Action!=="review")return r.fallback();
    writes.push(v);
    history.push({id:v.Key,note:v.Note,kind:v.Kind,version:1,at:new Date().toISOString()});
    return r.abort();
  });
  await page.route("**/app/board/edit",r=>{
    moves.push(r.request().postData());
    if(moves.length%2)return r.abort();
    task.State="in_progress";
    task.Version++;
    return r.fulfill({status:204});
  });
  {
    const path="/app/";
    const base="https://fixture.invalid"+path+"#board?project="+project;
    Object.assign(task,{State:"done",Version:1,Editable:true,CanStop:false,Preview:{ID:task.ID,FileCount:0}});
    history=[];writes=[];moves=[];stops=[];
    await page.goto(base);
    {
      await click(page.locator(".delivery-summary").getByRole("button",{name:"重试",exact:true}));
      await page.locator(".release-inventory").waitFor({state:"attached"});
      await click(page.locator(".next-tabs").getByText("交付",{exact:true}));
      const compare=page.locator(".release-inventory");
      await compare.getByText("runtime-1").first().waitFor();
      await compare.getByLabel("目标").selectOption({index:1});
      await compare.getByLabel("状态").selectOption("delivered");
      await compare.getByText("PR #87").waitFor();
      assert.equal(await compare.locator(".release-line").count(),1);
      for(const width of (mobile?[320,390]:[768,1060,1440])){
        await page.setViewportSize({width,height:844});
        assert.ok(await compare.evaluate(el=>el.scrollWidth<=el.clientWidth+1));
      }
      await compare.getByLabel("状态").selectOption("pending");
      await compare.getByText("PR #88").waitFor();
      await click(compare.getByText("准备部署"));
      const form=page.locator(".batch-editor");
      await form.getByText(/必须包含上列变更/).waitFor();
      assert.equal(await form.getByText("提交待授权").isDisabled(),true);
      await form.locator("textarea").fill("a".repeat(40));
      await click(form.getByText("保存草稿"));
      await click(form.getByText("取消准备"));
      await click(compare.getByText("准备部署"));
      await click(form.getByText("读取草稿"));
      assert.equal(await form.locator("textarea").inputValue(),"a".repeat(40));
      await click(form.getByText("取消准备"));
      await page.getByText("Hub · vTest · RP4").waitFor();
      await click(page.locator(".delivery-summary button").filter({hasText:task.Key}).first());
    }
    const modal=page.locator("dialog[open]").last();
    await modal.getByText("相关记忆",{exact:true}).first().waitFor();
    assert.equal(await modal.getByText("相关记忆",{exact:true}).count(),1);
    await click(modal.getByText("成果历史与后续",{exact:true}));
    await modal.getByLabel("新任务标题").fill("独立需求");
    await click(button("另建任务"));
    await modal.getByText("已核对复核记录").waitFor();
    assert.equal(writes.length,1);
    assert.equal(await modal.getByText("相关记忆",{exact:true}).count(),1);
    await page.goto("about:blank");
    Object.assign(task,{State:"todo",CanStop:true,Scope:{items:[{id:"one",text:"尚需验证"}]}});
    await page.goto(base);
    await click(page.locator(".next-tabs").getByText("看板",{exact:true}));
    const card=page.locator("[data-card]").first();
    await card.waitFor();
    const search=page.locator(".project-board .search input");
    await search.fill("同步");
    await page.getByText("搜索中…").waitFor({state:"hidden"});
    await search.fill("同");
    await page.getByText("搜索中…").waitFor();
    assert.ok(await card.isVisible());
    await search.fill("");
    const grip=page.getByRole("button",{name:"移动 "+task.Key,exact:true});
    await click(grip);
    await page.locator(".move-dialog[open] select").first().selectOption("1");
    await click(button("取消"));
    assert.equal(moves.length,0);
    assert.ok(await grip.evaluate(e=>document.activeElement===e));
    await card.press("Alt+ArrowRight");
    await click(button("按原请求重试移动"));
    assert.equal(moves.length,2);
    assert.equal(moves[0],moves[1]);
    await page.locator('[data-lane="1"] [data-card]').first().waitFor();
    await page.waitForFunction(()=>document.activeElement?.matches('[data-lane="1"] [data-card]'));
    await click(card);
    await click(modal.getByText("按现状关闭",{exact:true}));
    await modal.getByText("尚需验证",{exact:true}).first().waitFor();
    const note=modal.getByLabel("说明（选填）");
    await note.fill("保留说明");
    await click(button("确认按现状关闭"));
    await modal.getByText("无权关闭任务").waitFor();
    assert.equal(await note.inputValue(),"保留说明");
    assert.equal(stops.length,1);
    await page.goto("about:blank");
    console.log(path, mobile?"touch":"desktop", "board, delivery, receipt, move and closure passed");
  }
  for(const stage of ["developing","archived"]){
    await page.route("**/app/board/"+project+"/delivery",r=>r.fulfill({json:{ProjectStage:stage,Plans:{},Inventory:[],Releases:{}}}),{times:1});
    await page.goto("https://fixture.invalid/app/#board?project="+project);
    const panel=page.locator(".delivery-summary");
    await panel.getByText("还没有同步主线或运行证据。").waitFor({state:"attached"});
    await click(page.locator(".next-tabs").getByText("交付",{exact:true}));
    if(stage==="developing")await panel.getByText("准备首次部署").waitFor();
    else assert.equal(await panel.locator(".template-editor,.release-toolbar button").count(),0);
    await page.goto("about:blank");
  }
  let fail=false;
  const seen=[];
  await page.route("**/app/data/*",r=>{
    const project=r.request().headers()["x-wumode-project"]||"default";
    seen.push(project);
    if(fail)return r.fulfill({status:503});
    return r.fallback();
  });
  {
    const path="/app/";
    const base="https://fixture.invalid"+path;
    await page.goto(base+"#calendar");
    const scope=page.getByLabel("日历项目");
    await scope.waitFor();
    assert.equal(await scope.inputValue(),"");
    await scope.selectOption(project);
    await page.getByText("暂无日程",{exact:true}).waitFor();
    assert.equal(seen.at(-1),project);
    await scope.selectOption(projects[1].ID);
    await page.getByText("项目讨论",{exact:true}).waitFor();
    fail=true;
    await scope.selectOption(project);
    await page.getByText(/日历加载失败/).waitFor();
    assert.equal(await page.getByText("项目讨论",{exact:true}).count(),0);
    assert.equal(await page.getByText("暂无日程",{exact:true}).count(),0);
    fail=false;
    await click(button("重试"));
    await page.getByText("暂无日程",{exact:true}).waitFor();
    if(mobile) await page.setViewportSize({width:320,height:410});
    await click(button("新建日程"));
    const editor=page.locator("dialog[open]").last();
    await editor.getByText(/日历范围.*WuMode Hub/).waitFor();
    await editor.getByLabel("标题",{exact:true}).fill("保留会议");
    const times=editor.locator('input[type="datetime-local"]');
    const allDay=editor.getByLabel("全天");
    const type=editor.getByLabel("类型");
    const writes=[];
    const record=req=>{if(req.method()==="POST" && new URL(req.url()).pathname==="/app/data")writes.push(req.url())};
    page.on("request",record);
    await times.first().fill("2026-12-30T14:30");
    await times.last().fill("2026-12-30T16:00");
    await allDay.check();
    const dates=editor.locator('input[type="date"]');
    await dates.last().fill("2027-01-02");
    await allDay.uncheck();
    assert.equal(await times.first().inputValue(),"2026-12-30T14:30");
    assert.equal(await times.last().inputValue(),"2026-12-30T16:00");
    await type.selectOption("personal_task");
    assert.equal(await times.count(),1);
    await times.first().fill("2026-12-30T18:00");
    await type.selectOption("event");
    assert.equal(await times.first().inputValue(),"2026-12-30T14:30");
    assert.equal(await times.last().inputValue(),"2026-12-30T16:00");
    await allDay.check();
    assert.equal(await dates.last().inputValue(),"2027-01-02");
    await allDay.uncheck();
    await type.selectOption("recurring_task");
    assert.equal(await times.first().inputValue(),"2026-12-30T18:00");
    await type.selectOption("event");
    assert.equal(await times.last().inputValue(),"2026-12-30T16:00");
    page.off("request",record);
    assert.deepEqual(writes,[]);
    await editor.locator('input[type="datetime-local"]').last().fill("2020-01-02T03:04");
    await editor.getByText("结束时间必须晚于开始时间").waitFor();
    await editor.getByRole("button",{name:"取消"}).scrollIntoViewIfNeeded();
    await editor.getByLabel("类型").selectOption("recurring_task");
    await editor.getByLabel("重复频率").selectOption("FREQ=WEEKLY");
    assert.equal(await editor.getByLabel("重复规则").inputValue(),"FREQ=WEEKLY");
    page.once("dialog", d=>d.accept());
    await click(editor.getByRole("button",{name:"关闭",exact:true}));
    await click(page.getByRole("button",{name:"月",exact:true}));
    await page.locator('.month button[aria-label*="打开后新建"]').first().waitFor();
    assert.equal(await page.locator(".month button").count(),42);
    await page.reload();
    await page.locator(".month button").first().waitFor();
    await click(page.locator(".month button").nth(12));
    await page.locator(".agenda").waitFor();
    await page.goBack();
    await page.locator(".month button").first().waitFor();
    await page.goto("about:blank");
    console.log(path, "calendar scope, error recovery, dates and rules passed");
  }
  await page.route("**/app/board/waza",r=>{
    const body=r.request().postDataJSON();
    return r.fulfill({json:body.kind==="choices"?[{id:"A",title:"A"},{id:"B",title:"B"}]:[]});
  });
  await page.goto("https://fixture.invalid/app/#waza");
  const waza=page.locator(".pocket");
  await click(waza.locator("nav button").last());
  await click(waza.locator(".primary"));
  await waza.locator("form input").fill("组合测试");
  for(const id of ["A","B","A"]) await waza.locator("select").selectOption(id);
  await page.reload();
  assert.equal(await waza.locator("form input").inputValue(),"组合测试");
  assert.equal(await waza.locator("form section[draggable]").count(),3);
  assert.equal(await waza.locator(".primary").isEnabled(),true);
  page.once("dialog", d=>d.dismiss());
  await click(waza.getByText("取消",{exact:true}));
  assert.equal(await waza.locator("form section[draggable]").count(),3);
  page.once("dialog", d=>d.accept());
  await click(waza.getByText("取消",{exact:true}));
  await page.goto("about:blank");
  console.log("Waza repeat steps and recovery passed");
  let decisions=0, failRead=true;
  const notice={id:"decision",revision:9,source:"Test owner",project,ticket:task.ID,
    title:"需要选择",message:"允许执行此任务",type:"ticket.decision",state:"active",priority:"high",
    actions:[{id:"yes",label:"同意试运行"}],expires_at:"2099-01-01T00:00:00Z"};
  await page.route("**/app/messenger/*",async r=>{
    const route=r.request().url().split("/").pop();
    if(route==="active" && failRead)return r.fulfill({status:503});
    if(route==="state"){
      const body=r.request().postDataJSON();
      assert.equal(body.revision,9);assert.equal(body.action,"respond");
      decisions++;
      return r.abort();
    }
    return r.fulfill({json:route==="active"&&!decisions?[notice]:[]});
  });
  const base="https://fixture.invalid/app/";
  await page.goto(base+"#home");
  await click(page.locator(".notice-bell").first());
  const drawer=page.locator(".notice-drawer[open]");
  await drawer.getByText(/通知暂不可用/).waitFor();
  assert.equal(await drawer.getByText("暂无通知").count(),0);
  failRead=false;
  await click(drawer.getByRole("button",{name:"重试",exact:true}));
  page.once("dialog", d=>d.dismiss());
  await click(button("同意试运行"));
  assert.equal(decisions,0);
  page.once("dialog",d=>{assert.match(d.message(),/v9/);return d.accept()});
  await click(button("同意试运行"));
  await drawer.getByText(/更改未确认/).waitFor();
  assert.equal(decisions,1);
  assert.equal(await drawer.getByText(/仅重试未确认项/).count(),0);
  await page.goto("about:blank");
  let queued=0;
  await page.route("**/owner/assistant",r=>{
    const body=r.request().postDataJSON();
    if(body.action==="presence")return r.fulfill({json:["PC","Mac"].map(device=>({device,project,name:"Hub",online:true,model:"test",needs:["MISS-4"]}))});
    if(body.action==="list") return r.fulfill({json:[{deviceId:"external",model:"API · local fixture",available:true,leaseId:"test"}]});
    if(body.action==="history")return r.fulfill({json:{reviews:[],version:"v1"}});
    queued++;return r.fulfill({json:{}});
  });
  await page.route("**/app/board/release-summary",r=>r.fulfill({json:{[project]:[{...row,Pending:3,Attention:["pending"]},{...row,Product:"Desktop",Target:{Environment:"Win"},Attention:["failed"]}]}}));
  await page.goto(base+"#pending");
  const group=page.locator(".release-groups details");
  await group.locator("summary").waitFor();
  assert.equal(await group.count(),1);
  await click(group.locator("summary"));
  assert.equal(await group.locator("a").count(),2);
  assert.match(await group.textContent(),/差异 4/);
  const targetURL=await group.locator("a").first().getAttribute("href");
  const missing=page.locator(".next-missing");
  await missing.first().waitFor();
  assert.equal(await missing.count(),1);
  await page.getByLabel("事项类型").selectOption("1");
  assert.equal(await missing.count(),0);
  assert.equal(await group.count(),0);
  await page.goto(base+targetURL);
  await page.locator(".delivery-summary[open] .release-inventory").waitFor();
  assert.match(await page.locator(".release-inventory").getByLabel("目标").inputValue(),/RP4/);
  await page.goto("about:blank");
  let memoryFailed=true;
  await page.route("**/app/board/memory",r=>{
    const q=r.request().postDataJSON();
    if(q.Action==="search"&&memoryFailed)return r.fulfill({status:503});
    return r.fulfill({json:{snapshot:"fixture",library:{Nodes:[],Edges:[]},hits:[]}});
  });
  await page.route("**/app/board/files",r=>r.fulfill({json:{context:[]}}));
  const idea={id:crypto.randomUUID(),title:"设计对照",version:1,context:[],tags:[],original:"原文",status:"Inbox",projects:[project],updated_at:new Date().toISOString()};
  let created,createdCount=0,links=0;
  await page.route("**/app/board/ideas",r=>{
    const v=r.request().postDataJSON();
    if(v.kind==="idea_search")return r.fulfill({json:{total:1,items:[idea]}});
    if(v.kind==="idea_links" || v.kind==="idea_history")return r.fulfill({json:[]});
    if(v.kind==="idea_write"){
      assert.equal(v.task.link.target,created.ID);
      links++;
      if(links===1)return r.fulfill({status:403});
      idea.version++;
    }
    return r.fulfill({json:idea});
  });
  await page.route("**/app/board/edit",r=>{
    const input=r.request().postDataJSON();
    createdCount++;
    created={...task,ID:input.ID,Key:"WU-888",Version:input.Version+1,Title:input.Title};
    return r.fulfill({status:204});
  });
  await page.route("**/app/board/"+project+"/*",r=>created && r.request().url().endsWith(created.ID)?r.fulfill({json:[created]}):r.fallback());
  const ideaURL=base+"#ideas?project="+project+"&id="+idea.id;
  await page.goto(ideaURL);
  await click(button("转为任务"));
  const compose=page.locator("dialog.next-compose[open]");
  await compose.getByLabel("目标项目").selectOption(project);
  await click(compose.getByText("编辑草稿"));
  await click(compose.getByText("保存修改"));
  await compose.getByText(/WU-888/).waitFor();
  await click(compose.getByText("关联这张任务与想法"));
  await compose.getByText(/只需补关联/).waitFor();
  await click(compose.getByText("关闭",{exact:true}));
  await page.reload();
  await click(page.getByRole("button",{name:/继续关联.*WU-888/}));
  await click(compose.getByText("关联这张任务与想法"));
  await compose.waitFor({state:"detached"});
  assert.equal(links,2);
  assert.equal(createdCount,1);
  console.log("Task receipt survived denied association and reload · one creation");
  await page.goto("about:blank");
  task.Description="上传失败时保留的任务正文";
  await page.addInitScript(()=>{Object.defineProperty(window,"localStorage",{get(){throw new DOMException("Denied","SecurityError")}})});
  await page.goto(base+"#board?project="+project+"&ticket="+task.ID);
  const detail=page.locator("dialog[open]").last();
  await click(detail.locator("#tab-activity"));
  const device=detail.getByLabel("已配对设备");
  await device.locator("option").last().waitFor({state:"attached"});
  assert.equal(await device.inputValue(),"");
  await device.selectOption("external");
  const sent=page.waitForResponse(r=>r.url().endsWith("/owner/assistant")&&r.request().postDataJSON().action==="review");
  await click(button("仅评审工单"));
  assert.equal((await sent).request().postDataJSON().confirmEndpoint,"API · local fixture");
  assert.equal(queued,1);
  await click(detail.locator("#tab-delivery"));
  await click(detail.locator("summary").filter({hasText:"附件"}).first());
  const drop=detail.locator(".file-drop").first();
  const chooser=page.waitForEvent("filechooser");
  await drop.press("Enter");
  await (await chooser).setFiles([]);
  const {checkUploads}=await import("./file-upload.browser.mjs");
  await checkUploads(page, drop, task.ID);
  const search=detail.getByRole("searchbox",{name:"搜索文件"}).first();
  const types=detail.getByRole("combobox",{name:"本页文件类型"}).first();
  assert.equal(await types.getByRole("option",{name:"图片"}).getAttribute("value"),"image/");
  await search.fill("proof");
  await click(detail.locator("summary").filter({hasText:"附件"}).first());
  await click(detail.locator("summary").filter({hasText:"附件"}).first());
  assert.equal(await search.inputValue(),"proof");
  await click(detail.getByText("相关记忆",{exact:true}));
  const knowledge=detail.getByPlaceholder("搜索知识与原文");
  await knowledge.fill("test");
  await detail.getByText(/记忆读取失败/).waitFor();
  memoryFailed=false;
  await click(detail.locator(".mem").getByRole("button",{name:"重试",exact:true}));
  await detail.getByText(/记忆读取失败/).waitFor({state:"hidden"});
  assert.equal(await knowledge.inputValue(),"test");
  console.log("Notices, queue deduplication, storage denial, file picker and memory recovery passed");
}

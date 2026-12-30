import assert from "node:assert/strict";
import {join} from "node:path";

export async function checkTaskReader(page, project, rows, mobile) {
  const task=rows[0], base="https://fixture.invalid/app/";
  const hash="#board?project="+project.ID+"&ticket="+task.ID;
  const dialog=page.locator("dialog.task-reader[open]");
  const tab=id=>dialog.locator("#tab-"+id);
  const press=locator=>mobile?locator.tap():locator.click();
  let calls=3, denied=false;
  await page.route("**/app/board/activity?*",r=>{
   if(!new URL(r.request().url()).searchParams.has("ticket_id"))return r.fallback();
   if(denied)return r.fulfill({status:403});
   return r.fulfill({json:{executions:[{Execution:"fixture-run",Session:"fixture-session",State:"completed",Started:new Date().toISOString(),Review:{Calls:calls,Failures:1,Retries:1,Incomplete:1,ActiveMS:8000,WaitMS:5000,ObservedMS:11000,OverlapMS:2000,Turns:1,Spans:[]}}]}})
  });
  await page.route("**/app/board/context-preview",r=>{
    assert.deepEqual(r.request().postDataJSON(),{Project:project.ID,Ticket:task.ID,Purpose:"handoff"});
    return r.fulfill({status:404});
  });
  const memory=tab("memory"), pos=async()=>Math.round((await memory.boundingBox()).y);
  const snapshot=async name=>{
    if(process.env.DETAIL_SCREENSHOTS)
      await page.screenshot({path:join(process.env.DETAIL_SCREENSHOTS,name+".png")});
  };
  Object.assign(task,{
    Title:"按设备查看备份进度、最近结果与同步异常",
    State:"in_progress", Priority:"P1", Version:1, Type:"code", Assignee:"codex",
    Tags:["文件同步","设备管理"], Editable:true, Prepared:true, WorkBranch:"feature/backups", TargetBranch:"main",
    Goal:"在多台电脑使用同一份备份计划时，可以分辨各自的进度，找到需要重新同步的文件。",
  });
  const progress="已按设备分开显示备份记录。取消后保留上次成功的时间，并显示跳过的文件和原因。";
  let release,gate,requests,ws,status,reads,contributionReads;
  const contributions=r=>r.url().endsWith("/workspace/changes/"+project.ID);
  page.on("request",r=>{if(contributions(r)) contributionReads++});
  const full={...task, Progress:progress, Description:"设置中可按已连接的设备查看执行情况。".repeat(36),
    Activity:[task.Key+" · 2026-12-26 00:43:18.446894+00 · "+progress,"核对设备清单"],
    Criteria:["不同设备独立显示。","区分未连接与未收到事件。","撤权后不再显示明细。"],
    Checks:["在两台电脑分别暂停、恢复同步，核对中断记录与最近成功时间。"], Evidence:["已核对设备隔离"]};
  await page.routeWebSocket("**/app/board/stream",s=>{ ws=s; s.send("sync"); });
  await page.route("**/app/board/"+project.ID+"/delivery",r=>r.fulfill({json:{
    Plans:{[task.ID]:{Git:"main",Units:{Desktop:{Stage:"waiting",Next:"build",Step:0,
      Target:{Kind:"desktop",Environment:"Windows"},Since:new Date().toISOString()}}}},
    Templates:{},Releases:{},History:[],
  }}));
  await page.route("**/app/board/"+project.ID+"/"+task.ID,async r=>{
    reads++;await gate;
    return r.fulfill({json:[full]});
  });
  await page.route("**/app/board/memory",r=>{
    requests++;
    return status===200 ? r.fulfill({json:{snapshot:"example",library:{Nodes:[],Edges:[]},hits:[]}}) : r.fulfill({status});
  });

  let run;
  await page.route("**/app/board/vault/history/"+task.ID,r=>r.fulfill({json:[run]}));
  await page.route("**/app/board/vault/control",r=>{
    assert.deepEqual(r.request().postDataJSON(), {id:run.id,action:"stop"});
    run.control="stop";
    return r.fulfill({json:true});
  });
  for(const width of mobile?[390,320]:[1440,1060,768]){
    run={id:"run-1",device:"local",project_id:project.ID,actor:"Agent",file:"notes/guide.md",
      created:new Date().toISOString(),expires:new Date(Date.now()+60000).toISOString(),
      state:"running",offered:true,revoked:false,online:true};
    await page.goto("about:blank");
    await page.setViewportSize({width,height:width===320?690:mobile?844:900});
    for (const card of [task,full]) Object.assign(card,{State:"in_progress",Reason:""});
    requests=0;reads=0;status=503;contributionReads=0;
    gate=new Promise(resolve=>{release=resolve});
    await page.goto(base+hash,{waitUntil:"domcontentloaded"});
    await memory.waitFor();
    const y=await pos();
    assert.equal(await dialog.getByRole("tab").count(),5);
    assert.equal(await dialog.locator(".reader-review").count(),1);
    await tab("overview").focus();
    await page.keyboard.press("End");
    assert.ok(await memory.evaluate(el=>document.activeElement===el));
    assert.equal(requests,0);
    release();
    await dialog.locator(".reader-latest").waitFor();
    await dialog.locator(".reader-now").getByText(/Windows/).waitFor();
    assert.equal(await pos(),y);
    assert.equal(requests,0);
    await tab("overview").blur();
    await memory.blur();
    await snapshot("reader-"+width);
    await press(dialog.locator(".reader-more"));
    await dialog.getByRole("button",{name:"添加同级任务"}).waitFor();
    assert.ok(await dialog.locator("#reader-actions").evaluate(el=>{
      const r=el.getBoundingClientRect();
      return r.left>=0 && r.right<=innerWidth && r.top>=0 && r.bottom<=innerHeight;
    }));
    await page.keyboard.press("Escape");
    assert.ok(await dialog.isVisible());
    await press(dialog.locator(".reader-source summary"));
    await dialog.locator(".task-main").evaluate(el=>el.scrollTop=80);
    await press(tab("checks"));
    await dialog.getByText("已核对设备隔离",{exact:true}).waitFor();
    const vault=dialog.locator(".vault-panel");
    await press(vault.locator("summary").first());
    await vault.getByText(/Codex · 运行中/).waitFor();
    page.once("dialog", async confirmation=>{
      assert.match(confirmation.message(), /需等待设备确认/);
      await confirmation.accept();
    });
    const afterStop=page.waitForResponse(r=>r.url().endsWith("/vault/history/"+task.ID));
    await press(vault.getByRole("button",{name:"停止",exact:true}));
    await vault.getByText(/已请求，等待设备确认/).waitFor();
    await afterStop;
    assert.equal(run.control,"stop");
    Object.assign(run,{revoked:true,online:false,observation:"observation_lost"});
    ws.send("vault");
    await vault.getByText(/本机停止未确认/).waitFor();
    assert.equal(await vault.getByText(/已停止/).count(),0);
    await press(vault.locator("summary").first());
    assert.equal(contributionReads,0);
    const history=page.waitForResponse(contributions);
    await press(tab("delivery"));
    await history;
    assert.equal(contributionReads,1);
    await dialog.locator(".delivery-detail").waitFor();
    await dialog.getByText("附件",{exact:true}).first().waitFor();
    await press(tab("activity"));
    const review=dialog.locator("summary").filter({hasText:"执行复盘"});
    await press(review);
    await press(dialog.locator("summary").filter({hasText:/completed · 1/}));
    await dialog.getByText(/已观测墙钟时间 11 s/).waitFor();
    await dialog.getByText(/有据重试 1/).waitFor();
    calls++;
    ws.send("activity");
    const metric=dialog.getByText("调用 "+calls+" ·");
    await metric.waitFor({timeout:5000});
    denied=true;
    ws.send("activity");
    await review.locator("..").getByRole("alert").waitFor();
    assert.equal(await metric.count(),0);
    denied=false;
    await press(review);
    await press(dialog.getByRole("button",{name:"交接预览"}));
    await dialog.getByText(/此 Hub 暂无预览/).waitFor();
    assert.equal(await dialog.getByText("仅复制票号指引").count(),0);
    await press(dialog.getByRole("button",{name:"关闭预览"}));
    const first=dialog.locator(".reader-log details").first();
    await press(first.locator("summary"));
    assert.ok(await first.evaluate(el=>el.open));
    assert.equal(requests,0);
    await press(memory);
    await dialog.getByText("记忆暂不可用 · 重试").waitFor();
    await dialog.getByText(/项目记忆服务暂不可用/).waitFor();
    await press(tab("overview"));
    assert.ok(await dialog.getByRole("button",{name:"编辑任务",exact:true}).isEnabled());
    await press(memory);
    status=200;
    await press(dialog.getByText("记忆暂不可用 · 重试"));
    const search=dialog.getByPlaceholder("搜索知识与原文");
    await search.fill("设备隔离");
    const previous=reads;
    full.Activity.unshift("更新 "+width);
    ws.send("board");
    await dialog.locator(".reader-log button").waitFor({state:"attached"});
    assert.ok(reads>previous);
    await tab("activity").locator(".reader-new").waitFor();
    assert.equal(await pos(),y);
    assert.equal(await search.inputValue(),"设备隔离");
    assert.equal(await dialog.getByText("相关记忆",{exact:true}).count(),1);
    await press(tab("activity"));
    assert.ok(await first.evaluate(el=>el.open));
    assert.equal(await dialog.locator(".reader-new").count(),0);
    await press(dialog.locator(".reader-log button"));
    await dialog.locator(".reader-log summary").getByText("更新 "+width,{exact:true}).waitFor();
    await press(tab("overview"));
    assert.ok(await dialog.locator(".reader-source").evaluate(el=>el.open));
    assert.equal(await dialog.locator(".task-main").evaluate(el=>el.scrollTop),80);
    await press(memory);
    assert.equal(await search.inputValue(),"设备隔离");
    status=403;
    await page.evaluate(id=>{const c=new BroadcastChannel("witchup-memory-scope");c.postMessage(id);c.close()},project.ID);
    await dialog.getByText(/读取被拒绝，请核对浏览器登录和项目/).waitFor();
    assert.equal(await search.count(),0);
    assert.equal(await pos(),y);
    assert.ok(await dialog.evaluate(el=>[el,...el.querySelectorAll(".modal-bar,.reader-tabs,.reader-pane")].every(node=>node.scrollWidth<=node.clientWidth+1)));
    assert.equal(await dialog.locator("a[href*='/classic/']").count(),0);
    const count=requests;
    await press(dialog.locator(".modal-close"));
    await dialog.waitFor({state:"hidden"});
    await page.waitForURL(u=>!u.hash.includes("ticket="));
    await page.goto(base+hash);
    await dialog.locator(".reader-latest").waitFor();
    assert.equal(await tab("overview").getAttribute("aria-selected"),"true");
    assert.equal(await dialog.locator(".mem").count(),0);
    assert.equal(requests,count);
    const reason = "设备尚未完成配对。\n下一步：连接设备后恢复任务。";
    for (const card of [task,full]) Object.assign(card,{State:"blocked",Reason:reason});
    await page.goto("about:blank");
    await page.goto(base+hash);
    const blocker=dialog.locator(".reader-now .reader-attention");
    await blocker.waitFor();
    assert.equal(await blocker.textContent(),reason);
    await dialog.locator(".reader-latest").waitFor();
    assert.equal(await blocker.textContent(),reason);
    assert.ok(await blocker.evaluate(el=>el.getBoundingClientRect().top < innerHeight));
    assert.equal(await dialog.locator(".reader-attention").count(),1);
    for (const card of [task,full]) Object.assign(card,{State:"done",Reason:"",Native:true,Prepared:false});
    full.CompletionMove={at:"2026-12-26T14:00:00Z",owner:true};
    await page.reload();
    const completion=dialog.locator("#reader-overview .reader-latest").filter({hasText:"完成记录"});
    await completion.getByText(/本人手动标记完成/).waitFor();
    assert.equal(await completion.locator("time").getAttribute("datetime"),full.CompletionMove.at);
    assert.match(await completion.textContent(),/不代表验收通过.*尚未记录成果摘要/);
    assert.equal(await dialog.getByText("尚未准备执行").count(),0);
    delete full.CompletionMove;
    for (const card of [task,full]) Object.assign(card,{Native:false,Prepared:true});
    for (const card of [task,full]) Object.assign(card,{State:"in_progress",Reason:""});
    await page.goto("about:blank");
    await page.goto(base+hash);
    await dialog.locator(".reader-latest").waitFor();
    assert.equal(await blocker.count(),0);
    console.log("Task reader",width,"memory y",y,"stable, loading, retry, revoke, tabs, live activity passed");
  }
  for(const card of [task,full]) Object.assign(card,{State:"todo",Prepared:false,Assignee:"",Description:"",Goal:"",Criteria:[]});
  const actions=[];
  await page.route("**/owner/assistant",r=>{
    const {action}=r.request().postDataJSON();actions.push(action);
    return r.fulfill({json:action==="list"?[]:{reviews:[],version:"v1",ready:false}});
  });
  await page.addInitScript(()=>Object.defineProperty(navigator,"clipboard",{value:{writeText:async text=>{window.copied=text}}}));
  await page.reload();
  const next=dialog.locator(".reader-next");
  await next.getByText("复制核对要求").click();
  assert.equal(await page.evaluate(()=>window.copied),undefined);
  const preview=await next.locator("section p").textContent();
  assert.ok(preview.includes(task.Key+" · "+task.Title+"\n仅做只读核对")&&preview.endsWith(hash));
  await next.getByText("复制要求",{exact:true}).click();
  assert.equal(await page.evaluate(()=>window.copied),preview);
  page.once("dialog",d=>d.dismiss());
  await next.getByText("我来做").click();
  assert.ok(!actions.includes("history"));
  await next.getByText("从 Hub 派发").click();
  await dialog.getByText(/当前任务尚不满足派发条件/).waitFor();
  assert.equal(task.State,"todo");
  assert.equal(task.Assignee,"");
  full.Dependencies=[crypto.randomUUID(),crypto.randomUUID()];
  for(const size of [2,4,6,7]){
    full.TaskScope=Array.from({length:size},(_,i)=>"范围 "+(i+1));
    await page.reload();
    await dialog.locator(".reader-next").getByText("从 Hub 派发").click();
    const estimate=dialog.locator(".work-estimate");
    await estimate.locator("summary").click();
    await estimate.getByText(new RegExp("依赖 2 · 范围条目 "+size)).waitFor();
    await estimate.getByText(/仅供规划/).waitFor();
    assert.equal(await estimate.locator("li").count(),Math.min(4,size));
    const more=estimate.getByRole("link",{name:"查看完整范围"});
    assert.equal(await more.count(),Number(size>4));
    if(size>4){
      await more.click();
      await dialog.locator("#task-scope").waitFor();
      assert.deepEqual(await dialog.locator("#task-scope li").allTextContents(),full.TaskScope);
      await dialog.getByText("返回派发估算").click();
      await more.waitFor();
      assert.ok(await more.evaluate(el=>el===document.activeElement));
    }
  }
  assert.ok(actions.every(a=>["presence","history","list","project-summary"].includes(a)),JSON.stringify(actions));
}

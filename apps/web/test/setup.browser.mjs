import assert from "node:assert/strict";

// An isolated host can reach its own Hub even with no default network route.
export async function checkLocalSetup(page) {
  const root = "https://fixture.invalid/app/";
  await page.addInitScript(() => Object.defineProperty(navigator, "onLine", { value: false }));
  const projects = [];
  let probes = 0, setups = 0;
  await page.route("**/owner/sessions", route => {
    probes++;
    return route.fallback();
  });
  await page.route("**/owner/setup", route => {
    setups++;
    return route.fulfill({ json: {
      preferences: { version: 0 }, authentication: "local", has_projects: projects.length > 0,
    } });
  });
  await page.route("**/app/board/workspace/catalog", route => route.fulfill({ json: projects }));
  await page.route("**/app/board", route => route.fulfill({
    json: projects.map(p => ({ ID: p.id, Name: p.name })),
  }));
  await page.route(/\/app\/board\/[a-f0-9-]{36}$/, route => route.fulfill({ json: [] }));
  await page.route("**/app/board/workspace", route => {
    const { Project, Name, Key } = route.request().postDataJSON();
    projects.push({ id: Project, name: Name, project_key: Key, row_version: 1 });
    return route.fulfill({ status: 204 });
  });
  await page.goto(root + "#board");
  const panel = page.locator(".workspace-setup");
  await panel.getByLabel("项目名称", { exact: true }).fill("本机验证");
  assert.equal(new URL(page.url()).hash, "#projects");
  await panel.getByRole("button", { name: "创建项目", exact: true }).click();
  await panel.getByText("打开看板", { exact: true }).waitFor();
  assert.deepEqual(projects.map(p => p.name), ["本机验证"]);

  await page.evaluate(() => sessionStorage.clear());
  await page.route("**/owner/sessions", route => route.abort(), { times: 1 });
  await page.goto("about:blank");
  await page.goto(root + "#board");
  const retry = page.getByRole("button", { name: "重试", exact: true });
  await retry.waitFor();
  assert.equal(await panel.count(), 0);
  const checked = page.waitForResponse(r => r.url().endsWith("/owner/setup"));
  await retry.click();
  await checked;
  await retry.waitFor({ state: "hidden" });
  await page.waitForURL(root + "#board?project=" + projects[0].id);
  assert.equal(await panel.count(), 0);
  assert.ok(probes >= 2);

  const before = setups;
  await page.route("**/owner/sessions", route => route.fulfill({ status: 401 }), { times: 1 });
  await page.reload();
  await page.waitForURL(/\/owner\/#return=/);
  assert.equal(setups, before);
  assert.equal(projects.length, 1);
}

export async function checkSetup(page,fixture,mobile){
  const root="https://fixture.invalid/app/";
  const projects=[], cards=[], writes=[], actions=[];
  const width=mobile?320:1440;
  await page.setViewportSize({width,height:844});
  await page.addInitScript(()=>Object.defineProperty(navigator,"clipboard",{value:{writeText:async text=>{window.copied=text}}}));
  await page.route("**/app/board/workspace/catalog",r=>r.fulfill({json:projects}));
  await page.route("**/app/board/workspace",r=>{
    if(r.request().method()==="GET")return r.fulfill({json:projects});
    const p=r.request().postDataJSON();
    projects.push({id:p.Project,name:p.Name,description:p.Description,project_key:p.Key,repository:p.Repository,row_version:1});
    return r.fulfill({status:204});
  });
  let machines=[], doctor={run_id:"",state:""};
  await page.route("**/owner/assistant",r=>{
    const input=r.request().postDataJSON();
    actions.push(input.action);
    if(input.action==="list")return r.fulfill({json:machines});
    if(input.action==="presence")return r.fulfill({json:[]});
    if(input.action==="doctorStatus")return r.fulfill({json:doctor});
    if(input.action==="doctorRepair"){
      assert.equal(input.deviceId,machines[0].deviceId);
      doctor={state:"awaiting_event",action:input.action,run_id:input.requestId,observed_at:Math.floor(Date.now()/1000),rollback:"none"};
      return r.abort();
    }
    if(input.action==="doctorResume"){
      assert.equal(input.requestId,doctor.run_id);
      doctor.state="verified";return r.fulfill({json:doctor});
    }
    if(input.action==="projectHealth"){
      const observed_at=Math.floor(Date.now()/1000);
      const checks=(input.operation==="repository"?
        [["PR_ENFORCED","off","review_rules"],["TICKET_ENFORCED","unknown","check_access"]]:
        [["DEVICE_LEASE","no_device","manual"]]).map(([code,reason,next_action])=>({
          code,reason,next_action,source:"Hub",scope:"main",revision:1,observed_at
        }));
      return r.fulfill({json:{project_id:input.projectId,device_id:input.deviceId,operation:input.operation,checks,expires_at:observed_at+30}});
    }
    if(input.action==="project-summary")return r.fulfill({json:{project_id:input.projectId,repository:null,policy:null}});
    return r.fulfill({status:403});
  });
  await page.route("**/app/board",r=>{
    if(r.request().method()==="GET")return r.fulfill({json:projects.map(x=>({ID:x.id,Name:x.name}))});
    const input=r.request().postDataJSON();
    writes.push(input.ID);
    cards.push({...fixture,...input,Key:"PR-001",State:"todo"});
    return r.abort();
  });
  await page.route(/\/app\/board\/[a-f0-9-]{36}/,r=>r.fulfill({json:cards}));
  const ledger={Revision:1,Templates:{Hub:{Kind:"service",Environment:"lab"}},Plans:{},Releases:{},History:[]};
  let attempt=0,previous;
  await page.route("**/app/board/*/delivery",r=>r.fulfill({json:ledger}));
  await page.route("**/app/board/delivery",r=>{
    const body=r.request().postDataJSON();
    if(++attempt===1)return r.fulfill({status:403});
    if(attempt===2)return r.fulfill({status:409});
    if(attempt===3){previous=body.Request;return r.abort()}
    assert.equal(body.Request,previous);
    ledger.Revision++;ledger.Templates=body.Change.Targets;
    return r.fulfill({status:204});
  });
  await page.goto(root+"#projects");
  await page.getByRole("button",{name:"新建项目",exact:true}).click();
  const dialog=page.getByRole("dialog",{name:"新建项目",exact:true});
  const idea=dialog.getByLabel("用一句话介绍这个项目");
  await idea.waitFor();
  assert.equal(await dialog.getByLabel("管理项目").count(),0);
  assert.equal(await dialog.locator("details[open]").count(),0);
  assert.ok(await dialog.getByRole("button",{name:"保存项目"}).isDisabled());
  await idea.fill("整理搬家清单");
  assert.equal(await dialog.getByLabel("项目名称",{exact:true}).inputValue(),"整理搬家清单");
  assert.equal(await dialog.getByLabel("项目编号").inputValue(),"PR");
  const footer=dialog.locator(".project-footer");
  for (const section of ["外观","代码仓库"]) {
    await dialog.locator("summary").filter({hasText:section}).click();
  }
  // An inline form can fit the page while wrapping help and inputs onto unrelated rows.
  const layout=await dialog.evaluate(root=>{
    const rect=selector=>root.querySelector(selector).getBoundingClientRect();
    const name=rect("#workspace-name"), key=rect(".project-key input");
    const content=root.querySelector(".modal-content");
    const footer=rect(".project-footer");
    return {
      stacked:key.top>=name.bottom,
      aligned:Math.abs(key.top-name.top)<2,
      contained:content.scrollWidth<=content.clientWidth+1,
      labels:[...root.querySelectorAll(".project-fields label, .project-idea")].every(el=>getComputedStyle(el).display==="grid"),
      footer:footer.top>=content.getBoundingClientRect().bottom-1 && footer.bottom<=innerHeight+1,
      hint:rect("#project-key-help").top>=key.bottom,
    };
  });
  assert.deepEqual(layout,{stacked:mobile,aligned:!mobile,contained:true,labels:true,footer:true,hint:true});
  await dialog.getByLabel("主仓库地址").scrollIntoViewIfNeeded();
  await dialog.locator(".modal-content").evaluate(el=>el.scrollTop=el.scrollHeight);
  assert.ok(await footer.evaluate(el=>el.getBoundingClientRect().bottom<=innerHeight));
  await dialog.getByLabel("项目编号").fill("1");
  await dialog.locator("#project-key-help[data-invalid=true]").waitFor();
  assert.ok(await footer.getByRole("button",{name:"保存项目"}).isDisabled());
  await dialog.getByLabel("项目编号").fill("PR");
  assert.equal(await page.getByRole("checkbox",{name:/创建后选择 Agent/}).count(),0);
  if(process.env.WUMODE_FOUNDATIONS_TEST){
    await dialog.getByLabel(/创建后整理协作草稿/).check();
    let draft={items:{},version:0}, saved=0, creates=0;
    await page.route("**/app/board/workspace",r=>{
      if(r.request().method()==="GET")return r.fulfill({json:projects});
      const p=r.request().postDataJSON();
      assert.equal(p.Action,"project");
      creates++;
      projects.push({id:p.Project,name:p.Name,description:p.Description,project_key:p.Key,repository:p.Repository,row_version:1});
      return r.abort();
    });
    await page.route("**/app/board/workspace/*",r=>r.fulfill({json:[]}));
    await page.route("**/app/board/workspace/activity/*",r=>r.fulfill({json:{reports:[],feeds:[],files:[],repos:[],tools:[],sessions:[]}}));
    await page.route("**/app/board/workspace/foundation-draft/*",r=>{
      if(r.request().method()==="GET")return r.fulfill({json:draft});
      const body=r.request().postDataJSON();
      if(++saved>1)return r.fulfill({status:409});
      draft={...body,version:body.version+1};
      return r.abort();
    });
    const shared={document_id:"spec",source_project:"owner",revision:2,title:"交接方式",body:"先预览共享变更",space_id:"wumode"};
    await page.route("**/app/board/workspace/overview/*",r=>r.fulfill({json:{Principles:[shared,{...shared,space_id:undefined,slot:"inherited"}]}}));
    const commit="a".repeat(40);
    let opens=0;
    await page.route("**/app/board/memory",r=>{
      const {Action,Snapshot}=r.request().postDataJSON();
      if(Action==="library")return r.fallback();
      if(Action==="charter")return opens?r.fulfill({status:403}):r.fulfill({json:{snapshot:"s",shared_charter:{commit,status:"verified",document_id:"ref"}}});
      assert.equal(Action,"document");
      assert.equal(Snapshot,"s");
      opens++;
      return r.fulfill({json:{snapshot:"s",commit,markdown:"原文只读"}});
    });
    await dialog.getByRole("button",{name:"保存项目"}).click();
    const editor=page.locator(".foundation-editor");
    await editor.getByRole("button",{name:"保存审阅结果"}).waitFor();
    await editor.getByText(/交接方式 · v2 · 跟随 wumode .*继承固定/).click();
    assert.equal(await editor.getByText("先预览共享变更").count(),1);
    assert.equal(opens,0);
    await editor.getByText(/共享记忆 · aaaa/).click();
    await editor.getByText("原文只读").waitFor();
    assert.equal(opens,1);
    assert.equal(creates,1);
    assert.equal(await editor.getByLabel(/项目使命/).first().inputValue(),"整理搬家清单");
    await editor.locator("select").nth(0).selectOption("accept");
    await editor.locator(".foundation-row textarea").nth(1).fill("待澄清的用户");
    await editor.locator("select").nth(1).selectOption("defer");
    await editor.getByRole("button",{name:"保存审阅结果"}).click();
    await editor.getByText("已核实保存结果。").waitFor();
    await editor.getByRole("button",{name:"重新读取"}).click();
    await editor.getByRole("button",{name:"将已保存的采纳项加入指令草稿"}).click();
    const markdown=await page.getByLabel("Markdown 正文").inputValue();
    assert.match(markdown,/整理搬家清单/);
    assert.doesNotMatch(markdown,/待澄清的用户/);
    assert.doesNotMatch(markdown+JSON.stringify(draft),/先预览共享变更|原文只读/);
    await editor.getByRole("button",{name:"重新核对来源"}).click();
    await editor.getByText(/核对当前浏览器的读取授权/).waitFor();
    assert.equal(await editor.getByText("原文只读").count(),0);
    assert.equal(await editor.locator("select").nth(1).inputValue(),"defer");
    await editor.locator(".foundation-row textarea").nth(1).fill("保留修改");
    await editor.getByRole("button",{name:"保存审阅结果"}).click();
    await editor.getByText(/有人先保存了新版/).waitFor();
    assert.equal(await editor.locator(".foundation-row textarea").nth(1).inputValue(),"保留修改");
    assert.ok(await editor.evaluate(el=>el.scrollWidth<=el.clientWidth+1));
    assert.equal(creates,1);
    assert.equal(writes.length,0);
    console.log("Foundation editor, dropped receipts and conflict passed",width);
    return;
  }
  await page.getByRole("button",{name:"保存项目"}).click();
  await page.waitForURL(/#board\?project=/);
  await page.locator(".work:visible .columns").waitFor();
  assert.ok(!page.url().includes("overview"));
  await page.getByRole("button",{name:"概况",exact:true}).click();
  await page.locator('.board-location [aria-current="page"]').filter({hasText:"概况"}).waitFor({state:"attached"});
  assert.equal(await page.locator(".board-location span").textContent(),projects[0].name);
  assert.equal(await page.locator(".next-rail [aria-current=page]").getAttribute("data-dest"),"projects");
  assert.equal(projects.length,1);
  assert.equal(projects[0].repository.URL,"");
  const next=page.locator(".next-work");
  const button=name=>next.getByRole("button",{name,exact:true});
  await button("稍后再说").click();
  await page.reload();
  await button("继续设置").click();
  assert.equal(writes.length,0);
  await page.locator(".template-editor").waitFor({state:"attached"});
  await button("设置默认安装或发布位置（可跳过）").click();
  const editor=page.locator(".template-editor");
  await editor.getByText(/只合并代码或在本机试用，可以跳过/).waitFor();
  const env=editor.locator('[name="env"]');
  assert.equal(await env.inputValue(),"lab");
  await env.fill("staging");
  const save=editor.getByRole("button",{name:"保存模板"});
  for(const msg of [/本人权限/,/版本冲突/,/结果未知/]){
    await save.click();
    await editor.getByRole("alert").filter({hasText:msg}).waitFor();
    assert.equal(await env.inputValue(),"staging");
  }
  await editor.getByRole("button",{name:"核对并重试"}).click();
  await editor.getByText(/已保存并回读.*staging/).waitFor();
  assert.equal(attempt,4);
  await editor.locator('[name="kind"]').selectOption("git");
  assert.equal(await env.isVisible(),false);
  assert.equal(await editor.locator('[name="automatic"]').isVisible(),false);
  assert.equal(await next.getByLabel("工作方式").count(),0);
  await next.locator(".project-health > summary").click();
  await next.getByLabel("核对内容").selectOption("manual");
  await button("记录工作目标").click();
  assert.ok(await next.getByLabel("工作目标").evaluate(e=>e===document.activeElement));
  await next.getByLabel("工作目标").fill("核对 README 安装步骤");
  await button("记录目标").click();
  await button("核对并重试").click();
  await next.getByText(/PR-001/).filter({visible:true}).first().waitFor();
  assert.equal(writes.length,1);
  await next.getByLabel("工作方式").selectOption("manual");
  await next.locator(".work-result summary").click();
  await button("复制要求").click();
  const expected=await page.evaluate(()=>window.copied);
  assert.equal(await next.locator(".work-result details p").textContent(),expected);
  await next.getByLabel("工作方式").selectOption("dispatch");
  await button("复制要求").click();
  assert.equal(await page.evaluate(()=>window.copied),expected);
  await page.locator("button.wa-presence:visible").first().click();
  const deck=page.locator("dialog[open] .deck-handoff");
  await deck.getByLabel("选择任务").selectOption(cards[0].ID);
  await deck.getByText("只读核对要求").waitFor();
  await deck.getByText("安装指南").click();
  await deck.getByText(/管理员获取/).waitFor();
  await deck.getByText("重新核对").click();
  await deck.getByText("只读核对要求").waitFor();
  assert.equal(await deck.locator("section p").textContent(),expected);
  await page.evaluate(()=>window.copied="");
  await deck.getByText("复制要求",{exact:true}).click();
  assert.equal(await page.evaluate(()=>window.copied),expected);
  machines=[{computer:"Studio",deviceId:crypto.randomUUID(),model:"",online:false,lastReport:new Date().toISOString()}];
  await deck.getByText("重新核对").click();
  const reports=page.locator("dialog[open] .assistant-review");
  await reports.getByText("最近上报").click();
  await reports.getByText(/Studio · /).waitFor();
  machines[0].online=true;
  await reports.locator("details[open]").filter({hasText:"最近上报"}).getByText("重新核对").click();
  await reports.getByText("模型未就绪").waitFor();
  assert.equal(await deck.getByLabel("选择任务").inputValue(),cards[0].ID);
  machines=[];
  await page.keyboard.press("Escape");
  await next.locator(".work-result > button").first().click();
  const reader=page.locator(".reader-next");
  await reader.getByText("复制核对要求").click();
  assert.equal(await reader.locator("section p").textContent(),expected);
  await page.evaluate(()=>window.copied="");
  await reader.getByText("复制要求",{exact:true}).click();
  assert.equal(await page.evaluate(()=>window.copied),expected);
  await page.keyboard.press("Escape");
  await next.waitFor();
  const overview=page.url();
  await page.goto(root+"#home");
  await page.locator("button.wa-presence:visible").first().click();
  await deck.getByLabel("选择项目").selectOption(projects[0].id);
  await deck.getByLabel("选择任务").selectOption(cards[0].ID);
  await deck.getByText("只读核对要求").waitFor();
  assert.equal(await deck.locator("section p").textContent(),expected);
  await page.keyboard.press("Escape");
  cards[0].State="done";
  await page.goto(overview);
  const readme=await import("node:fs").then(fs=>fs.readFileSync(new URL("../../../README.md",import.meta.url),"utf8"));
  assert.match(readme,/npm ci --ignore-scripts[\s\S]*npm run check[\s\S]*npm run dev/);
  cards[0].Outcomes=[{Summary:"已核对安装步骤，见 README.md 的 npm ci、check 和 dev 命令。"}];
  await page.reload();
  await next.getByText(/已核对安装步骤/).waitFor();
  await next.getByLabel("工作方式").selectOption("manual");
  await button("复制要求").click();
  assert.match(await page.evaluate(()=>window.copied),/核对 README 安装步骤.*\n.*只读/);
  await next.getByLabel("工作方式").selectOption("dispatch");
  await next.getByText(/缺少授权/).waitFor();
  await next.getByText(/暂无可用电脑/).waitFor();
  assert.equal(await next.getByRole("link",{name:"连接电脑"}).getAttribute("href"),"/owner/#access");
  assert.equal(await next.getByText(/DEVICE_LEASE/).isVisible(),false);
  machines=[{computer:"Studio",deviceId:crypto.randomUUID(),online:true}];
  await next.getByLabel("核对内容").selectOption("hook");
  const doctorPanel=next.locator(".hook-doctor");
  await doctorPanel.getByText("仅检查注册").waitFor();
  assert.ok(!actions.includes("doctorRepair"));
  await doctorPanel.getByText("修复会话注册").click();
  await doctorPanel.getByText(/请先刷新记录/).waitFor();
  await doctorPanel.getByText("刷新修复记录").click();
  await doctorPanel.getByText(/请在 Cursor/).waitFor();
  assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth));
  await doctorPanel.getByText("继续复验",{exact:true}).click();
  await doctorPanel.getByText(/通过新会话复验/).waitFor();
  assert.equal(actions.filter(a=>a==="doctorRepair").length,1);
  machines=[];
  await next.getByText(/CLI Hook 上报/).waitFor();
  await next.getByLabel("核对内容").selectOption("manual");
  await button("预览核对要求").click();
  await next.locator(".work-result details[open] p").waitFor();
  assert.equal(await next.getByLabel("工作方式").inputValue(),"manual");
  await next.getByLabel("核对内容").selectOption("repository");
  await next.getByText(/目标分支未保护/).waitFor();
  await next.getByText(/未知.*核对规则读取权限/).waitFor();
  assert.equal(writes.length,1);
  assert.ok(actions.every(a=>["presence","project-summary","list","projectHealth","doctorStatus","doctorRepair","doctorResume"].includes(a)),JSON.stringify(actions));
  assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth));
  await page.route("**/owner/setup",r=>r.fulfill({json:{preferences:{version:0},authentication:"tailnet",has_projects:true}}));
  await page.route("**/app/board/home-health",r=>r.fulfill({json:{service:"disabled"}}));
  await page.route("**/owner/assistant",r=>r.fulfill({json:[]}));
  await page.goto(root+"#projects?settings=services");
  await page.reload();
  const guide=page.locator(".service-guide");
  await guide.getByText("暂无可见设备").waitFor();
  assert.equal(await guide.locator("article.maintenance").count(),1);
  assert.deepEqual(await guide.locator("article:not(.maintenance) > div:first-child > strong").allTextContents(),
    ["Deck","CLI / Hook","Messenger","MQTT","项目记忆","文件存储","Vault","Home Assistant","Git","PWA"]);
  await guide.getByText("未接入",{exact:true}).waitFor();
  await page.route("**/owner/setup",r=>r.fulfill({json:{preferences:{version:0},authentication:"tailnet",has_projects:true,
    services:{git:true,reminders:false,mqtt:true,files:false,memory:true}}}),{times:1});
  await guide.getByText("刷新状态").click();
  await guide.getByText("提醒未启用").waitFor();
  await guide.locator("article").filter({hasText:"Git"}).getByText(/已配置，访问待核对/).waitFor();
  await guide.locator("article").filter({hasText:"文件存储"}).getByText("未配置").waitFor();
  await page.getByLabel("工作区默认语言").waitFor();
  await page.route("**/owner/setup",r=>r.fulfill({status:403}),{times:1});
  await guide.getByText("刷新状态").click();
  await guide.getByText(/仅展示说明/).waitFor();
  assert.equal(await page.locator(".workspace-setup form").count(),0);
  await page.getByText("收起设置",{exact:true}).click();
  await page.waitForURL("**/#projects");
  assert.equal(await guide.count(),0);
  let issued=0;
  const start=Date.now();
  await page.clock.install({time:start});
  await page.route("**/owner/mobile-recovery",r=>{
    const n=++issued;
    return r.fulfill({json:{project:r.request().postDataJSON().Project,origin:new URL(root).origin,
      workspace:"Demo",name:"Project",devices:[],qr:"AA==",link:"fixture-"+n,
      expires:n===4?"invalid":new Date(start+n*300000).toISOString()}});
  });
  await page.goto(root+"#projects");
  await page.reload();
  await page.locator(".setup-bar button").click();
  const panel=page.locator(".mobile-recovery");
  await panel.locator("summary").click();
  const address=panel.getByLabel("新 Hub 地址");
  const checkAddress=panel.getByRole("button",{name:"核对地址"});
  const previews=[];
  const preview=async dialog=>{previews.push(dialog.message());await dialog.dismiss()};
  page.on("dialog",preview);
  const originalURL=page.url();
  for(const entry of ["http://hub.example","https://u:p@hub.example","https://hub.example/a","https://hub.example/a/..","https://hub.example?","https://hub.example/#x"]){
    await address.fill(entry);
    await checkAddress.click();
    await panel.getByRole("alert").waitFor();
  }
  assert.equal(previews.length,0);
  for(const entry of ["https://hub.example","https://hub.example/"]){
    await address.fill(entry);
    await checkAddress.click();
    assert.equal(page.url(),originalURL);
  }
  page.off("dialog",preview);
  assert.equal(previews.length,2);
  assert.equal(previews[0],previews[1]);
  assert.ok(previews[0].endsWith("https://hub.example"));
  assert.equal(await panel.getByRole("alert").count(),0);
  const generate=panel.getByRole("button",{name:/生成恢复二维码/});
  const link=panel.locator("a[download]");
  async function checkExpired(count){
    await panel.getByRole("status").filter({hasText:"已过期"}).waitFor();
    assert.equal(await panel.locator("img, a[download]").count(),0);
    assert.equal(issued,count);
  }
  await generate.click();
  await panel.locator("img").waitFor();
  assert.match(await link.getAttribute("href"),/fixture-1/);
  await page.clock.fastForward(300000);
  await checkExpired(1);
  await generate.click();
  assert.match(await link.getAttribute("href"),/fixture-2/);
  await page.clock.setSystemTime(start+600001);
  await page.evaluate(()=>document.dispatchEvent(new Event("visibilitychange")));
  await checkExpired(2);
  await generate.click();
  await link.waitFor();
  await page.clock.setSystemTime(start+900001);
  assert.equal(await link.evaluate(a=>a.dispatchEvent(new MouseEvent("click",{bubbles:true,cancelable:true}))),false);
  await checkExpired(3);
  await generate.click();
  await checkExpired(4);
  console.log("Hub-only capture and recovery passed",width);
}

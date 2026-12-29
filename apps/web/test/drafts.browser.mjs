import assert from "node:assert/strict";

export async function checkDrafts(page, projects, mobile) {
  const width = mobile ? 390 : 1440;
  await page.setViewportSize({width, height:mobile ? 844 : 920});
  const project = projects[0].ID, board = "#board?project=" + project;
  let accept = false, prompts = 0;
  page.on("dialog", async d => {
    prompts++;
    if (accept || d.type()==="beforeunload") await d.accept();
    else await d.dismiss();
  });
  const button = (where, name) => where.getByRole("button",{name,exact:true});
  const leave = async () => {
    accept = true;
    await page.keyboard.press("Escape");
    accept = false;
  };
  const modal = page.locator(".idea-detail");
  const review = page.locator(".review-dialog[open],.review-page");
  const panel = page.locator(".workspace-panel[open]");
  const prefs = page.locator(".notice-settings");
  const text = "本地长篇草稿".repeat(300);
  let idea, reports, prefsData, saved, failRead, writes, ideaRequests;
  await page.route("**/app/board/ideas",r=>{
    const x=r.request().postDataJSON();
    if(x.kind==="idea_write"){
      ideaRequests.push(x);
      if(ideaRequests.length===1)return r.abort();
      idea={...idea,...x.task,version:2};
      return r.fulfill({json:idea});
    }
    return r.fulfill({json:x.kind==="idea_search"?{total:1,items:[idea]}:x.kind==="idea_get"?idea:[]});
  });
  await page.route("**/app/board/workspace/retrospectives**",r=>reports?r.fulfill({json:reports}):r.fulfill({status:503}));
  await page.route("**/app/board/workspace/overview/*",r=>r.fulfill({json:{Principles:[],Spaces:[],Repository:{}}}));
  await page.route("**/app/board/memory",r=>r.fulfill({status:403}));
  await page.route("**/app/board/workspace/activity/*",r=>r.fulfill({json:{
    sessions:[],repos:[],tools:[],reports:[],feeds:[],files:[]
  }}));
  await page.route("**/app/board/workspace/records/*",r=>{
    if (failRead) return r.fulfill({status:503});
    return r.fulfill({json:{items:saved?[saved]:[],tasks:[]}});
  });
  await page.route("**/app/board/workspace",async r=>{
    if(r.request().method()==="GET")return r.fulfill({json:projects.map(x=>({
      id:x.ID, name:x.Name, description:"", project_key:"APP", row_version:1,
      repository:{Branch:"main",Strategy:"merge",URL:"",Version:0}
    }))});
    const x=r.request().postDataJSON();
    if(x.Action==="retro"){
      await new Promise(resolve=>setTimeout(resolve,300));
      if(x.Version===1){
        reports.unshift({...reports[0],revision:2,body:"远端修改"});
        return r.fulfill({status:409});
      }
      reports.unshift({id:x.ID,title:x.Title,project:x.Project,body:x.Body,revision:x.Version+1,at:new Date().toISOString()});
    } else {
      writes++;
      saved={id:x.ID,version:1,title:x.Title,kind:x.Kind,source:x.Note,body:x.Body};
      failRead=true;
    }
    return r.fulfill({status:204});
  });
  await page.route("**/app/messenger/preferences",async r=>{
    if(r.request().method()==="POST"){
      prefsData=r.request().postDataJSON();
      await new Promise(resolve=>setTimeout(resolve,400));
    }
    return r.fulfill({json:prefsData});
  });
  {
    const base="https://fixture.invalid/app/";
    const go=async path=>{await page.goto("about:blank");await page.goto(base+path)};
    idea={id:crypto.randomUUID(),title:"构思",summary:"",status:"Inbox",version:1,projects:[],tags:[],original:"原文",
      context:[{section:"resume",version:1,kind:"thought",attribution:"user",text:"续谈一次"}]};
    reports=[{id:crypto.randomUUID(),project,title:"复盘测试",revision:1,body:"原始内容",at:new Date().toISOString()}];
    saved=null;writes=0;failRead=false;ideaRequests=[];prefsData={channels:["phone"]};
    console.log("drafts", width);
    await go("#home");
    await page.locator(".notice-bell:visible").first().waitFor();
    await page.evaluate(()=>location.hash="#ideas");
    await page.locator(".idea-title").first().click();
    await modal.getByText("续谈一次",{exact:true}).waitFor();
    await modal.getByText("原文",{exact:true}).waitFor();
    await button(modal,"转为任务").waitFor();
    const advanced=modal.locator("summary").filter({hasText:"高级选项"});
    await modal.getByLabel("内容",{exact:true}).fill("保留输入");
    await advanced.click();
    assert.equal(await modal.getByLabel("类型",{exact:true}).locator("option:checked").innerText(),"想法");
    await modal.getByLabel("依据",{exact:true}).fill("参考");
    await advanced.click();
    assert.equal(await modal.getByLabel("内容",{exact:true}).inputValue(),"保留输入");
    await advanced.click();
    assert.equal(await modal.getByLabel("依据",{exact:true}).inputValue(),"参考");
    await advanced.click();
    const meta=modal.locator('details').filter({hasText:"基本信息"});
    await meta.locator("summary").click();
    const title=meta.locator('[name="title"]');
    await title.fill("新标题");
    await page.keyboard.press("Escape");
    assert.equal(await title.inputValue(),"新标题");
    await page.goBack();
    assert.equal(await title.inputValue(),"新标题");
    await modal.locator("textarea").first().fill("先留一条备注");
    await button(modal,"关联").click();
    await modal.locator('[aria-label="UUID"]').fill(crypto.randomUUID());
    await modal.locator("header button").first().click();
    await button(modal,"上下文").click();
    if(!await title.isVisible())await meta.locator("summary").click();
    assert.equal(await title.inputValue(),"新标题");
    await button(meta,"保存").click();
    await button(modal,"按原请求重试").click();
    await modal.getByText("已保存",{exact:true}).waitFor();
    assert.equal(ideaRequests[0].request_id,ideaRequests[1].request_id);
    assert.equal(await modal.locator("textarea").first().inputValue(),"先留一条备注");
    await leave();
    await modal.waitFor({state:"detached"});
    console.log("ideas OK");
    const original=reports;
    reports=null;
    await go(board+"&reviews=1");
    await review.getByText(/加载复盘失败/).waitFor();
    assert.equal(await review.locator(".empty").count(),0);
    reports=[];
    await button(review,"重试").click();
    await review.getByText(/还没有复盘/).waitFor();
    await review.locator(".review-new").waitFor();
    await page.locator(".board-location [aria-current=page]").filter({hasText:"复盘"}).waitFor();
    assert.equal(await review.locator(".review-new").isDisabled(),true);
    await review.getByLabel("复盘归属项目（必选）").selectOption(projects[1].ID);
    await review.locator(".review-new").click();
    assert.equal(await review.locator("h2").innerText(),projects[1].Name+" · 复盘");
    await review.getByRole("textbox",{name:"标题",exact:true}).fill("跨项目归属");
    await review.getByRole("textbox",{name:"复盘内容"}).fill("验证已选项目");
    await review.locator(".review-save").click();
    await review.waitFor({state:"hidden"});
    assert.equal(reports[0].project,projects[1].ID);
    reports=[...original,{...original[0],id:crypto.randomUUID(),project:projects[1].ID,kind:"success"}];
    await go(board+"&reviews=1");
    await review.getByLabel("按项目筛选复盘").selectOption(project);
    await review.getByLabel("类型",{exact:true}).selectOption("success");
    await review.getByText(/没有符合筛选条件的复盘/).waitFor();
    assert.ok((await review.locator(".empty").innerText()).includes(projects[0].Name+" · 成功"));
    await button(review,"清除筛选").click();
    assert.equal(await review.locator(".review-item").count(),2);
    reports=original;
    await go(board+"&reviews=1");
    await review.locator(".review-item").first().click();
    await review.getByRole("textbox",{name:"复盘内容"}).fill(text);
    await review.locator(".review-save").click();
    await page.keyboard.press("Escape");
    await review.getByText(/版本冲突/).waitFor();
    await review.locator("button").filter({hasText:"全部复盘"}).click();
    await review.locator(".review-item").first().click();
    assert.equal(await review.getByRole("textbox",{name:"复盘内容"}).inputValue(),text);
    await page.keyboard.press("Escape");
    await review.waitFor({state:"hidden"});
    await go(board+"&reviews=1");
    await review.locator(".review-item").first().click();
    assert.equal(await review.getByRole("textbox",{name:"复盘内容"}).inputValue(),text);
    await button(review,"按最新版继续编辑草稿").click();
    await review.locator(".review-save").click();
    await review.waitFor({state:"hidden"});
    assert.equal(reports[0].revision,3);
    assert.equal(reports[0].body,text);
    assert.equal(reports[1].body,"远端修改");
    {
      await go(board);
      const tabs=page.locator(".next-tabs");
      for(const [label,key] of [["概况","overview"],["文档","docs"],["设置","settings"],["交付","delivery"]]){
        await button(tabs,label).click();
        await page.waitForURL("**/*"+key+"*");
        if(["docs","settings"].includes(key)){
          await page.locator(".project-inline [data-area="+key+"]").waitFor();
          assert.equal(await page.locator("dialog[open]").count(),0);
          assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1));
        }
      }
      await page.reload();
      await page.locator(".next-tabs [aria-pressed=true]").filter({hasText:"交付"}).waitFor();
      await page.goBack();
      await page.locator(".project-inline [data-area=settings]").waitFor();
      await page.goBack();
      await page.locator(".project-inline [data-area=docs]").waitFor();
      await button(tabs,"复盘").click();
      const create=page.locator(".next-reviews .review-new");
      await create.click();
      await review.getByRole("textbox",{name:"标题",exact:true}).fill("新建草稿");
      await review.getByRole("textbox",{name:"复盘内容"}).fill(text);
      await button(review,"关闭").click();
      await review.waitFor({state:"hidden"});
      await create.click();
      assert.equal(await review.getByRole("textbox",{name:"复盘内容"}).inputValue(),text);
      accept=true;
      await button(review,"放弃草稿").click();
      await review.waitFor({state:"hidden"});
      accept=false;
      await create.click();
      assert.equal(await review.getByRole("textbox",{name:"复盘内容"}).inputValue(),"");
      await button(review,"关闭").click();
    }
    console.log("reviews OK");
    await go(board);
    await button(page,"菜单").first().click();
    await button(page.locator(".pop"),"项目与文档").click();
    await panel.getByText(/项目指令（Instructions）/).waitFor();
    await panel.getByText(/需求规格（Spec）/).waitFor();
    await panel.getByText(/保存草稿不会发布/).waitFor();
    const records=panel.locator("details").filter({has:page.locator("summary").filter({hasText:"资料、工具与复盘行动"})}).last();
    await records.locator(":scope > summary").click();
    const form=records.locator(":scope > fieldset");
    await form.locator("input").first().fill("资料草稿");
    await form.locator("input").last().fill("来源");
    await form.locator("textarea").fill("说明");
    await form.locator("select").first().selectOption("tool");
    assert.equal(await form.locator("select").first().inputValue(),"reference");
    await button(form,"保存记录").click();
    const check=button(records,"核对已保存版本");
    await check.waitFor();
    assert.equal(await form.locator("textarea").inputValue(),"说明");
    failRead=false;
    await check.click();
    await check.waitFor({state:"hidden"});
    assert.equal(writes,1);
    assert.equal(await form.locator("textarea").inputValue(),"");
    const spec = {
      id:crypto.randomUUID(), kind:"spec", title:"规格 A", body:"首行\n已发布正文", row_version:2, published:1,
      revisions:[{revision:1, title:"规格 A", body:"首行\n已发布正文", at:"2026-03-01T10:00:00Z", note:"初版"}],
    };
    await page.route("**/app/board/workspace/"+project, r=>r.fulfill({json:[spec]}));
    await page.route("**/app/board/workspace/"+project+"/"+spec.id, r=>r.fulfill({json:[spec]}));
    await leave();
    await panel.waitFor({state:"hidden"});
    await button(page,"菜单").first().click();
    await button(page.locator(".pop"),"项目与文档").click();
    await button(panel,"规格 A · v1").click();
    const specTitle=panel.getByLabel("规格标题"), source=panel.getByLabel("Markdown 正文");
    const restore=button(panel,"恢复为草稿");
    const preview=panel.getByRole("dialog",{name:"恢复 v1 为草稿"});
    await specTitle.fill("未保存标题");
    await source.fill("首行\n未保存正文");
    await restore.click();
    assert.equal(await source.inputValue(),"首行\n未保存正文");
    await preview.getByText("未保存标题",{exact:true}).waitFor();
    await preview.getByText("未保存正文",{exact:true}).waitFor();
    await preview.getByText("已发布正文",{exact:true}).waitFor();
    await button(preview,"取消").click();
    assert.equal(await specTitle.inputValue(),"未保存标题");
    assert.equal(await source.inputValue(),"首行\n未保存正文");
    await restore.click();
    await button(preview,"保留副本并替换").click();
    assert.equal(await specTitle.inputValue(),spec.title);
    assert.equal(await source.inputValue(),spec.body);
    await button(panel,"撤销恢复").click();
    assert.equal(await specTitle.inputValue(),"未保存标题");
    assert.equal(await source.inputValue(),"首行\n未保存正文");
    await restore.click();
    await button(preview,"保留副本并替换").click();
    await source.fill("恢复后又写了一段");
    const undoPreview=panel.getByRole("dialog",{name:"取回上一个草稿"});
    await button(panel,"撤销恢复").click();
    await undoPreview.getByText("恢复后又写了一段",{exact:true}).waitFor();
    await page.keyboard.press("Escape");
    assert.equal(await source.inputValue(),"恢复后又写了一段");
    await button(panel,"撤销恢复").click();
    await button(undoPreview,"保留副本并替换").click();
    assert.equal(await source.inputValue(),"首行\n未保存正文");
    await button(panel,"撤销恢复").click();
    assert.equal(await source.inputValue(),"恢复后又写了一段");
    assert.equal(writes,1);
    await leave();
    await panel.waitFor({state:"hidden"});
    await button(page,"菜单").first().click();
    await button(page.locator(".pop"),"项目与文档").click();
    await button(panel,"规格 A · v1").click();
    assert.equal(await source.inputValue(),spec.body);
    assert.equal(await button(panel,"撤销恢复").count(),0);
    await button(panel,projects[0].Name).click();
    await button(panel,"Spec").last().click();
    const md=panel.locator("textarea").last();
    await md.fill("旧正文");
    const file=panel.locator('input[accept=".md,.txt"]');
    const attach=()=>file.setInputFiles({name:"notes.md",mimeType:"text/markdown",buffer:Buffer.from("新正文")});
    await attach();
    await page.waitForFunction(()=>!document.querySelector('.workspace-panel fieldset:disabled'));
    assert.equal(await md.inputValue(),"旧正文");
    accept=true;
    await attach();
    await page.waitForFunction(()=>document.querySelector(".workspace-panel textarea")?.value==="新正文");
    await leave();
    console.log("records OK");
    await go("#home");
    await page.locator(".notice-bell:visible").first().click();
    await button(page,"通知设置").click();
    const save=button(prefs,"保存设置");
    await save.waitFor();
    assert(await save.isDisabled());
    await page.evaluate(()=>Object.defineProperty(window,"Notification",{configurable:true,value:{permission:"denied",requestPermission:async()=>"denied"}}));
    await prefs.getByLabel("桌面",{exact:true}).check();
    await save.click();
    await prefs.getByText(/所有设置均未保存/).waitFor();
    assert.deepEqual(prefsData.channels,["phone"]);
    await prefs.getByLabel("桌面",{exact:true}).uncheck();
    assert(await save.isDisabled());
    await prefs.locator("select").selectOption("ticket.blocked");
    assert.match(await prefs.locator("option:checked").innerText(),/任务受阻/);
    await prefs.getByLabel("延迟提醒").check();
    await prefs.getByText("开始",{exact:true}).waitFor();
    await prefs.getByText("结束",{exact:true}).waitFor();
    const end=prefs.getByLabel("结束",{exact:true});
    await end.fill("08:30");
    await end.blur();
    assert.equal(await end.inputValue(),"08:30");
    assert.ok(await save.isEnabled());
    await page.keyboard.press("Escape");
    assert(await prefs.isVisible());
    await save.click();
    assert(await prefs.getByLabel("延迟提醒").isDisabled());
    assert(await prefs.getByLabel("通知时区").isDisabled());
    await page.keyboard.press("Escape");
    assert(await prefs.isVisible());
    await prefs.getByText("已保存",{exact:true}).waitFor();
    assert(await save.isDisabled());
    assert.equal(prefsData.quiet.start,"22:00");
    assert.equal(prefsData.quiet.end,"08:30");
    await prefs.getByLabel("桌面",{exact:true}).first().check();
    await end.fill("09:15");
    await save.click();
    await button(prefs,"返回编辑").click();
    assert.equal(await end.inputValue(),"09:15");
    assert.equal(prefsData.quiet.end,"08:30");
    await save.click();
    await button(prefs,"关闭桌面通知并保存其余设置").click();
    await prefs.getByText("已保存",{exact:true}).waitFor();
    assert.deepEqual(prefsData.channels,["phone"]);
    assert.equal(prefsData.quiet.end,"09:15");
    await button(page,"关闭通知").click();
    await page.locator(".notice-bell:visible").first().click();
    await button(page,"通知设置").click();
    await end.waitFor();
    assert.equal(await end.inputValue(),"09:15");
    assert.ok(!await prefs.getByLabel("桌面",{exact:true}).isChecked());
    assert(prompts>0);
    await prefs.getByLabel("通知时区").selectOption("America/New_York");
    await prefs.getByLabel(/每日定时摘要/).check();
    await prefs.getByLabel("摘要时间").fill("09:15");
    await save.click();
    await prefs.getByText("已保存",{exact:true}).waitFor();
    await button(page,"关闭通知").click();
    await page.locator(".notice-bell:visible").first().click();
    await button(page,"通知设置").click();
    await prefs.getByText(/下次计划摘要.*09:15 America\/New_York/).waitFor();
    assert.equal(prefsData.digest_zone,"America/New_York");
    assert.equal(prefsData.quiet.zone,prefsData.digest_zone);
    assert.equal(prefsData.digest,555);
    console.log("preferences OK");
  }
}

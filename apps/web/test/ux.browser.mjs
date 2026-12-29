import assert from "node:assert/strict";
export async function checkUX(page,projects,rows,mobile) {
  const task=rows[0][0], id=projects[0].ID;
  const click=async target=>mobile?target.tap():target.click();
  const button=name=>page.getByRole("button",{name,exact:true});
  const checkDialog=async dialog=>{
    await dialog.waitFor();
    assert.deepEqual(await dialog.evaluate(el=>{
      const problems=[];
      if(el.scrollWidth>el.clientWidth+1) problems.push("overflow");
      for(const field of el.querySelectorAll("button,select,input:not([type=checkbox])")){
        const box=field.getBoundingClientRect();
        const style=getComputedStyle(field);
        if(box.width && style.color===style.backgroundColor) problems.push("invisible text");
        if(box.width && (box.height<43.9 || box.left<0 || box.right>innerWidth+1))
          problems.push([field.outerHTML.slice(0,90),box.width,box.height]);
      }
      return problems;
    }),[]);
  };
  task.Tags=["Alpha"];
  await page.route("**/app/board/properties",r=>r.fulfill({json:{Version:1,Data:{
    Labels:[], Fields:[{Name:"Size",Kind:"text"}],Values:{[task.ID]:{Size:"medium"}}
  }}}));
  const agenda="**/app/data/agenda/*";
  await page.route(agenda,r=>r.fulfill({status:503}));
  await page.goto("https://fixture.invalid/app/#home");
  await page.getByText("今日 · 刷新失败").waitFor();
  await page.locator(".next-projects .wh-row").first().waitFor();
  assert.equal(await page.getByText("今天暂无日程").count(),0);
  await page.unroute(agenda);
  await click(button("重试"));
  await page.getByText("项目讨论").first().waitFor();
  await click(button("搜索或跳转"));
  const search = page.locator("dialog[open] input[type=search]");
  assert.ok(await search.evaluate(el=>el===document.activeElement));
  await search.fill("访问管理");
  assert.equal(await page.locator("[data-enter]").getAttribute("href"),"/owner/");
  await search.fill(task.Key.toLowerCase());
  assert.ok((await page.locator("[data-enter]").getAttribute("href")).includes(task.ID));
  await search.fill("no-result-fixture");
  assert.equal(await page.locator("dialog[open] [data-enter]").count(), 0);
  await search.fill(projects[0].Name);
  await page.locator("dialog[open]").getByText(projects[0].Name+" · 概况",{exact:true}).waitFor();
  assert.equal(await page.locator("dialog[open]").getByText(projects[0].Name+" · 看板",{exact:true}).locator("..").getAttribute("href"),"#board?project="+id);
  const first = page.locator("dialog[open] a").first();
  const enterHint = () => first.evaluate(el => getComputedStyle(el.lastElementChild).visibility);
  assert.equal(await first.innerText(), projects[0].Name+" · 看板");
  assert.equal(await enterHint(), "visible");
  await search.dispatchEvent("keydown", {key:"Enter", isComposing:true});
  assert.ok(await search.isVisible());
  await search.press("ArrowDown");
  assert.equal(await page.locator("[data-enter]").getAttribute("href"),"#board?project="+id+"&overview=1");
  await search.press("ArrowUp");
  assert.equal(await search.getAttribute("aria-activedescendant"),"jump-0");
  await page.keyboard.press("Tab");
  assert.ok(await first.evaluate(el => el === document.activeElement));
  assert.equal(await enterHint(), "hidden");
  await page.keyboard.press("Escape");
  if (mobile) {
    await page.setViewportSize({width:320,height:844});
    assert.deepEqual(await page.locator(".next-bottom > *").allTextContents(),["首页","待处理","项目","日历","更多"]);
    await click(page.locator(".next-bottom button"));
    const links = await page.locator("dialog[open] > a").evaluateAll(els =>
      els.map(el => el.getBoundingClientRect().toJSON()));
    assert.ok(links.length >= 3);
    links.forEach((rect, i) => {
      assert.ok(rect.height >= 44);
      if (i) assert.ok(rect.top >= links[i-1].bottom);
    });
    await page.keyboard.press("Escape");
  }
  const picker=page.locator(".wh form select");
  assert.equal(await picker.inputValue(),"");
  assert.match(await picker.locator("option:checked").innerText(),/必选/);
  await page.locator("#quick-task").fill("完整新建样例");
  await page.locator("#quick-task").press("Enter");
  await page.getByText("请先选择项目，标题已保留。",{exact:false}).first().waitFor();
  await click(button("完整新建任务"));
  const step=page.locator("dialog.capture-project[open]");
  await checkDialog(step);
  assert.equal(await step.getByLabel("标题").inputValue(),"完整新建样例");
  await step.locator("select").selectOption(id);
  await click(button("继续填写"));
  await step.waitFor({state:"detached"});
  await page.waitForFunction(()=>Array.from(document.querySelectorAll("dialog[open] input")).some(el=>el.value==="完整新建样例"));
  await page.keyboard.press("Escape");
  await page.waitForURL("**/#home");
  await page.waitForFunction(() => document.activeElement?.matches(".capture-options button"));
  assert.equal(await page.locator("#quick-task").inputValue(),"完整新建样例");
  await page.locator("#quick-task").fill("");
  const homePattern="**/app/board/home/**";
  const single=r=>r.fulfill({json:[{...projects[0],Cards:[]}]});
  await page.route(homePattern,single);
  await page.reload();
  await page.waitForFunction(id=>document.querySelector(".home-capture select")?.value===id,id);
  assert.equal(await picker.locator("option:checked").innerText(),projects[0].Name);
  await page.unroute(homePattern,single);
  const calls=[];
  const assistant=r=>{
    const body=r.request().postDataJSON();calls.push(body.action);
    return r.fulfill({json:body.action==="project-summary"?{project_id:id,repository:null,policy:null}:[]});
  };
  await page.route("**/owner/assistant",assistant);
  let created;
  await page.route("**/app/board/edit",r=>{
    const body=r.request().postDataJSON();
    assert.ok(body.Create&&body.Project===id&&!created);
    created={...task,ID:body.ID,Title:body.Title,Description:body.Description,Key:"QT-003",State:"todo",Version:body.Version+1,Editable:true};
    rows[0].push(created);
    return r.fulfill({status:204});
  },{times:1});
  await page.locator("#quick-task").fill("整理收据");
  await click(button("完整新建任务"));
  const form=page.locator("dialog[open] .edit-ticket");
  await form.getByLabel("说明",{exact:true}).fill("保留纸质收据");
  assert.equal(await form.getByLabel("任务标题").inputValue(),"整理收据");
  assert.equal(await form.getByLabel("优先级").isVisible(),false);
  await click(form.getByText("补充设置"));
  await form.getByLabel("优先级").waitFor();
  await click(form.getByText("补充设置"));
  await click(button("创建任务"));
  await page.getByText(/已创建 QT-003/).waitFor();
  await click(page.getByRole("link",{name:"查看 QT-003"}));
  const reader=page.locator("dialog.task-reader[open]");
  await reader.getByText("保留纸质收据",{exact:true}).waitFor();
  assert.equal(new URLSearchParams(new URL(page.url()).hash.split("?")[1]).get("ticket"),created.ID);
  await page.reload();
  await reader.getByText("QT-003",{exact:true}).first().waitFor();
  await click(button("编辑任务"));
  await button("保存修改").waitFor();
  assert.ok(calls.every(a=>["presence","project-summary","list"].includes(a)),JSON.stringify(calls));
  await page.unroute("**/owner/assistant",assistant);
  await page.goto("about:blank");
  await page.goto("https://fixture.invalid/app/#home");

  const notices = Array.from({length: 10}, (_, i) => ({
    id: String(i), revision: 1, project: id, ticket: i === 4 ? task.ID : crypto.randomUUID(),
    type: "ticket.progress", source: "Hub", title: "进展 " + i, message: "已检查",
    actions: [], priority: "low", state: "active", updated: 1773130200 - i * 60,
    expires_at: "2099-01-01T00:00:00Z", read: false, acknowledged: false,
  }));
  const messenger = "**/app/messenger/*";
  await page.route(messenger, r => r.fulfill({json: r.request().url().endsWith("/active") ? notices : []}));
  const bell = page.locator(".notice-bell:visible").first();
  const drawer = page.locator(".notice-drawer[open]");
  await page.emulateMedia({reducedMotion:"reduce"});
  await click(bell);
  const target = drawer.locator('a[href*="' + task.ID + '"]');
  await target.waitFor();
  assert.equal(await drawer.evaluate(el => getComputedStyle(el).animationName), "none");
  await target.evaluate(el => el.scrollIntoView({block:"center"}));
  const position = await drawer.evaluate(el => el.scrollTop);
  assert.ok(position > 0);
  await click(target);
  await page.locator(".task-reader[open]").waitFor();
  await page.goBack();
  await target.waitFor();
  await page.waitForFunction(y => document.querySelector(".notice-drawer[open]")?.scrollTop === y, position);
  await page.keyboard.press("Escape");
  await page.waitForFunction(() => document.activeElement?.matches(".notice-bell"));
  await page.emulateMedia({reducedMotion:"no-preference"});
  await page.unroute(messenger);

  await page.goto("https://fixture.invalid/app/#calendar?view=3&day=2026-12-30&project="+id);
  const selectedDay = page.locator(".calendar-content button[data-selected]");
  await selectedDay.waitFor();
  assert.match(await selectedDay.getAttribute("aria-label"), /2026-12-30/);
  await click(button("周"));
  await page.locator(".week button[data-selected]").waitFor();
  assert.match(await selectedDay.getAttribute("aria-label"), /2026-12-30/);
  assert.equal(new URLSearchParams(new URL(page.url()).hash.split("?")[1]).get("project"),id);
  await click(button("月"));
  await page.locator(".month button[data-selected]").focus();
  await page.keyboard.press("Control+k");
  await search.fill("首页");
  await search.press("Enter");
  await page.locator(".next-needs h2").waitFor();
  assert.equal(new URL(page.url()).hash, "#home");
  await checkAutomationRevision(page, click);
  await page.goto("about:blank");
  const b={...task,ID:crypto.randomUUID(),Key:"WU-80",Title:"第二个任务"};
  const event=(batch,action,actor=null)=>({batch,action,actor,ticket:task.ID,key:"WU-79",at:"2026-12-30T12:00Z",role:actor?"owner":"system"});
  await page.route("**/app/board/workspace/timeline/*",route=>route.fulfill({json:[
    event(2,"ticket.changed"),event(2,"ticket.edit","owner"),
    {...event(2,"ticket.move","owner"),previous:{state:"todo"},props:{state:"in_progress"}},
    event(1,"ticket.registered"),event(1,"ticket.capture","owner"),
    {...event(3,"ticket.edit","one"),role:"agent"}, {...event(3,"ticket.changed","two"),role:"agent"},
  ]}));
  const c={...task,ID:crypto.randomUUID(),Key:"WU-81",Title:"第三个任务"};
  const archived={...task,ID:crypto.randomUUID(),State:"done",Archived:true,Key:"WU-82",Title:"归档样本"};
  const done={...task,ID:crypto.randomUUID(),State:"done",Key:"WU-83",Title:"缺省样本"};
  delete done.Archived;
  rows[0].push(archived,done);
  b.Archived=false;
  b.Dependencies=[c.ID];task.Dependencies=[b.ID];
  rows[0].push(b,c);
  for(const other of [b,c])await page.route("**/app/board/"+id+"/"+other.ID,r=>r.fulfill({json:[other]}));
  for (const width of mobile?[390,320]:[1440,1060,768]) {
    await page.setViewportSize({width,height:840});
    {
      const entry="/app/";
      const base="https://fixture.invalid"+entry;
      await page.goto(base+"#board?project="+id);
      const menu=page.locator('.project-board button[aria-label="菜单"]');
      if(mobile){
        for(const target of await page.locator(".next-bar button:visible,.notice-bell:visible,.next-bottom a:visible").all()){
          const box=await target.boundingBox();
          if(box) assert.ok(box.width>=43.9 && box.height>=43.9,JSON.stringify([await target.getAttribute("class"),box]));
        }
      }
      for(const item of ["项目动态","设置","标签管理","自定义字段","已归档内容"]){
        await click(menu);
        await click(page.locator("#project-menu").getByRole("button",{name:item,exact:true}));
        const dialog=page.locator("dialog.settings-dialog[open]");
        await dialog.getByRole("heading",{name:item,exact:true}).waitFor();
        if(item==="项目动态"){
          const list=dialog.locator(".activity-log li");
          await dialog.getByText("WU-79 从待办移至进行中").waitFor();
          assert.equal(await list.count(),4);
          assert.match(await list.nth(1).innerText(),/所有者.*[\s\S]*创建任务/);
          await list.first().locator("summary").click();
          assert.equal(await list.first().locator("code:visible").count(),3);
          await list.first().locator("summary").click();
        }
        if(item==="已归档内容") {
          const filter=dialog.getByLabel("归档状态");
          const row=key=>dialog.locator("label").filter({hasText:key});
          await row("WU-82").waitFor();
          assert.equal(await row("WU-83").count(),0);
          await filter.selectOption("false");
          assert.equal(await row("WU-82").count(),0);
          assert.ok(await row("WU-80").locator("input").isDisabled());
          assert.match(await row("WU-80").textContent(),/请先完成或取消/);
          await row("WU-83").locator("input").check();
          await dialog.getByText("归档 · 1",{exact:true}).waitFor();
        }
        await checkDialog(dialog);
        if(item==="自定义字段"){
          const field=dialog.getByLabel("字段名称"), type=dialog.getByLabel("字段类型");
          const options=dialog.getByLabel("选项",{exact:true});
          await field.fill("紧急程度");
          await type.selectOption("select");
          await options.fill("高，中，低");
          await type.selectOption("text");
          assert.equal(await options.count(),0);
          await type.selectOption("multi");
          assert.equal(await options.inputValue(),"高，中，低");
          await type.selectOption("select");
          assert.equal(await field.inputValue(),"紧急程度");
          const attempts=[];
          const save=r=>{
            const body=r.request().postDataJSON();
            if(!body.Data)return r.fallback();
            attempts.push(body.Data.Fields.at(-1));
            return r.fulfill({status:attempts.length===1 ? 409 : 204});
          };
          await page.route("**/app/board/properties",save);
          await click(button("添加字段"));
          await dialog.getByText(/内容已变化/).waitFor();
          assert.equal(await options.inputValue(),"高，中，低");
          await click(button("添加字段"));
          await dialog.getByText("已添加",{exact:true}).waitFor();
          assert.equal(await options.inputValue(),"");
          assert.deepEqual(attempts[1],{Name:"紧急程度",Kind:"select",Options:["高","中","低"]});
          await page.unroute("**/app/board/properties",save);
        }
        await click(dialog.getByRole("button",{name:"关闭",exact:true}));
        await dialog.waitFor({state:"hidden"});
      }
      await click(page.locator(".board-refine summary"));
      await page.getByLabel("按字段排序").selectOption("Size");
      await page.getByLabel("所有标签").selectOption("Alpha");
      await page.getByPlaceholder("筛选字段值").fill("XL");
      await page.keyboard.press("Escape");
      await button("移除 Size ∋ XL").waitFor();
      await button("移除 #Alpha").waitFor();
      assert.equal(await page.locator("[data-card]").count(),0);
      await click(button("清除筛选 (2)"));
      await page.locator("[data-card]").first().waitFor({state:"attached"});
      assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth));
      const card=page.locator('[data-card="'+task.ID+'"]').first();
      await card.evaluate(c=>c.click());
      const detail=page.locator("dialog.detail[open]");
      await detail.waitFor();
      const heading=detail.locator("#board-detail-title");
      for(const row of [b,c]){
        await detail.getByText(new RegExp("依赖.*"+row.Key)).first().evaluate(e=>e.click());
        await heading.getByText(row.Title,{exact:true}).or(heading.filter({hasText:row.Title})).first().waitFor();
      }
      await page.goBack();
      await heading.filter({hasText:b.Title}).waitFor();
      await page.goBack();
      await heading.filter({hasText:task.Title}).waitFor();
      await detail.getByText("移动或排序",{exact:true}).evaluate(e=>e.click());
      const move=page.locator(".move-dialog[open]");
      await checkDialog(move);
      const locked=()=>page.evaluate(()=>getComputedStyle(document.documentElement).overflowY==="hidden");
      assert.ok(await locked());
      await page.keyboard.press("Escape");
      await move.waitFor({state:"hidden"});
      assert.ok(await locked());
      await page.keyboard.press("Escape");
      await detail.waitFor({state:"hidden"});
      assert.ok(!await locked());
      // The dialog closes before its history.go() finishes. Wait for the board
      // entry or the next click can open reviews from the board instead of home.
      await page.waitForFunction(()=>!history.state?.boardDetail && !location.hash.includes("ticket="));
      await page.goto(base+"#home");
      await page.locator("html.home-page").waitFor();
      if(await page.locator(".next-bottom").isVisible())await click(page.locator(".next-bottom button"));
      const reviews=page.locator('a[href="#board?reviews=1"]:visible').first();
      await click(reviews);
      await page.getByRole("dialog",{name:"复盘",exact:true}).waitFor();
      await page.keyboard.press("Escape");
      await page.waitForURL("**/#home").catch(async e=>{
        console.log(page.url(),await page.evaluate(()=>[history.state?.reviewReturn,document.querySelector("dialog[open]")?.className]));
        throw e;
      });
      await page.goto("about:blank");
      console.log(width,entry,"field, tag and empty result passed");
    }
  }
}

async function checkAutomationRevision(page, click) {
  const definition = {
    id: crypto.randomUUID(), title: "发布检查", version: 3,
    revisions: [crypto.randomUUID(), crypto.randomUUID()],
  };
  const [active, prior] = definition.revisions;
  const responses = {
    options: {projects:[{id:crypto.randomUUID(),name:"示例项目"}], devices:[], interactive:[], interactive_active:false},
    catalog: [{...definition, active}],
    get: {draft:definition, snapshot:definition, version:3, active},
    preview: {preview:"fixture", InFlight:2},
  };
  const endpoint = "**/app/board/automation";
  await page.route(endpoint, route => {
    const {kind} = route.request().postDataJSON();
    assert.ok(Object.hasOwn(responses, kind), kind);
    return route.fulfill({json:responses[kind]});
  });
  await page.goto("https://fixture.invalid/app/#automation");
  await click(page.locator("[data-definition]"));
  const state = page.locator(".revision-state");
  assert.match(await state.innerText(), /已保存的草稿/);
  const versions = page.locator(".auto-detail select").first();
  await versions.selectOption(active);
  await state.getByText("已启用修订", {exact:true}).waitFor();
  await versions.selectOption(prior);
  await state.getByText("已发布修订 · 未启用", {exact:true}).waitFor();
  assert.ok((await state.innerText()).includes(active));
  assert.equal(await versions.inputValue(), prior);
  await click(page.getByRole("button", {name:"模拟",exact:true}));
  await page.locator(".auto-preview").getByText(/未执行变更/).waitFor();
  assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth));
  await click(page.locator(".automation-center").getByRole("button",{name:"新建",exact:true}));
  const detail=page.locator(".auto-detail");
  await detail.getByLabel("触发条件").selectOption("label");
  await detail.getByLabel("触发标签",{exact:true}).fill("就绪");
  await detail.getByLabel("执行动作 · 追加标签").fill("待复核");
  await click(detail.getByText("高级 JSON",{exact:true}));
  const json=detail.getByLabel("定义 JSON");
  const source=await json.inputValue();
  const recipe=JSON.parse(source);
  assert.deepEqual(recipe.projects[responses.options.projects[0].id],{on_label:"就绪",label:"待复核"});
  await json.fill(JSON.stringify({...recipe,default_label:"复杂配置"}));
  assert.ok(await detail.getByText("返回普通表单").isDisabled());
  assert.match(await json.inputValue(),/复杂配置/);
  await json.fill(source);
  await click(detail.getByText("返回普通表单"));
  assert.equal(await detail.getByLabel("触发标签",{exact:true}).inputValue(),"就绪");
  assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth));
  await page.unroute(endpoint);
}

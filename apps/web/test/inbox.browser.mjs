import assert from "node:assert/strict";

export async function checkInbox(page,mobile) {
  await page.setViewportSize({width:mobile?390:1440,height:840});
  await checkHomeNotices(page);
  const pattern="**/app/messenger/active";
  for (const [status,hint] of [[403,"没有通知访问权限"],[401,"登录已过期"],["off","通知未启用"],[503,"通知暂不可用"],["timeout","通知暂不可用"]]) {
    const handler=r=>status==="timeout"?r.abort("timedout"):r.fulfill(status==="off"?{status:503,headers:{"X-WuMode-Messenger":"disabled"}}:{status});
    await page.route(pattern,handler);
    await page.goto("https://fixture.invalid/app/#home");
    await page.locator(".notice-bell:visible").first().click();
    const panel=page.locator(".notice-drawer[open]");
    await panel.getByText(new RegExp(hint)).waitFor();
    assert.equal(await panel.getByText("暂无通知").count(),0);
    assert.equal(await panel.getByRole("button",{name:"重试"}).count(),hint==="通知暂不可用"?1:0);
    await page.unroute(pattern,handler);
    await page.goto("about:blank");
  }
  const calls=[];
  let failure="preferences";
  await page.route("**/app/messenger/*",r=>{
    const name=r.request().url().split("/").at(-1);
    calls.push(name);
    if(failure===name)return r.fulfill({status:503});
    return r.fulfill({json:name==="preferences"?{channels:["inbox"]}:[]});
  });
  await page.goto("https://fixture.invalid/app/#home");
  const drawer=page.locator(".notice-drawer[open]");
  const button=name=>drawer.getByRole("button",{name,exact:true});
  const open=()=>page.locator(".notice-bell:visible").first().click();
  await open();
  await drawer.getByText("暂无通知").waitFor();
  await button("通知设置").click();
  await drawer.getByText(/无法读取设置/).waitFor();
  calls.length=0;
  failure="";
  await button("重试").click();
  await drawer.locator(".notice-settings").waitFor();
  assert.deepEqual(calls.filter(n=>n!=="push"),["preferences"]);
  await drawer.getByLabel("延迟提醒").check();
  await drawer.getByLabel("开始",{exact:true}).fill("21:15");
  failure="active";
  await page.evaluate(()=>window.dispatchEvent(new Event("online")));
  await page.waitForFunction(()=>document.querySelector(".notice-bell")?.dataset.stale==="true");
  assert.equal(await drawer.getByLabel("开始",{exact:true}).inputValue(),"21:15");
  page.once("dialog",d=>d.accept());
  await button("返回").click();
  await drawer.getByText(/通知暂不可用/).waitFor();
  calls.length=0;
  failure="";
  await button("重试").click();
  await drawer.getByText("暂无通知").waitFor();
  assert.deepEqual(calls,["active"]);
  failure="history";
  await button("关闭通知").click();
  await open();
  await button("历史").click();
  await drawer.getByText(/无法读取通知历史/).waitFor();
  calls.length=0;
  failure="";
  await button("重试").click();
  await drawer.getByText("暂无通知").waitFor();
  assert.deepEqual(calls,["history"]);
  const sample={id:"sample",revision:1,source:"test",type:"ticket.progress",priority:"normal",actions:[],title:"当前通知样本",message:"已保存",read:1,updated:1};
  for(const rows of [[],[sample]]){
    await button("关闭通知").click();
    failure="history";
    await page.route("**/app/messenger/active",r=>r.fulfill({json:rows}));
    await open();
    await button("历史").click();
    await drawer.getByText(/无法读取通知历史/).waitFor();
    assert.equal(await drawer.getByText("暂无通知").count(),0);
    await button("全部").click();
    await drawer.getByText(rows.length?"当前通知样本":"暂无通知",{exact:true}).waitFor();
    assert.equal(await drawer.getByText(/无法读取通知历史/).count(),0);
    calls.length=0;
    await button("历史").click();
    failure="";
    await button("重试").click();
    await drawer.getByText("暂无通知").waitFor();
    assert.deepEqual(calls,["history"]);
  }
  console.log("Independent inbox retries passed",mobile);
}

async function checkHomeNotices(page) {
  const home="**/app/board/home/**",active="**/app/messenger/active";
  let projectReads=0,broken=true;
  const project=r=>{
    projectReads++;
    return r.fulfill({json:[{ID:"11111111-1111-4111-8111-111111111110",Name:"WuMode Hub",Cards:[
      {ID:"11111111-1111-4111-8111-111111111119",Key:"WU-20",Title:"继续现有项目",State:"in_progress",Due:"",Activity:[],Tags:[]}
    ]}]});
  };
  const notices=r=>r.fulfill(broken?{status:503}:{json:[]});
  await page.route(home,project);
  await page.route(active,notices);
  await page.goto("https://fixture.invalid/app/#home");
  const area=page.locator(".next-needs");
  await area.getByText("项目事项 0").waitFor();
  await area.getByText(/通知未能加载/).waitFor();
  await page.getByRole("link",{name:/继续现有项目/}).first().waitFor();
  await page.locator(".next-projects a").first().waitFor();
  const before=projectReads;
  broken=false;
  await area.getByRole("button",{name:"重试通知"}).click();
  await area.getByText("待处理通知 · 0").waitFor();
  assert.equal(projectReads,before);
  broken=true;
  await page.evaluate(()=>window.dispatchEvent(new Event("online")));
  await area.getByText(/上次核对.*待处理 0/).waitFor();
  await page.goto("about:blank");
  await page.unroute(home,project);
  await page.unroute(active,notices);
}

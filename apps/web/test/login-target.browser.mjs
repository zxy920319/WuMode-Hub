import assert from "node:assert/strict";

export async function checkLogin(page,owner,project,mobile,ticket) {
  await page.setViewportSize({width:mobile?390:1440,height:840});
  const app="https://fixture.invalid/app/";
  let valid=false;
  const session=r=>valid?r.fallback():r.fulfill({status:401});
  const login=r=>{valid=true;return r.fulfill({status:204})};
  const devices=r=>r.fulfill({json:{can_issue:false,projects:[],devices:[],grants:[],pending:[],activity:[]}});
  await page.route("**/owner/sessions",session);
  await page.route("**/owner/login",login);
  await page.route("**/owner/devices",devices);
  const board=app+"#board?project="+project;
  const task=board+"&ticket="+ticket.ID;
  for (const [source,dest] of [[owner,app+"#home"],[board,board],[task,task],[owner+"#return=https%3A%2F%2Fother.invalid",app+"#home"],[owner+"#access",owner+"#access"]]){
    valid=false;
    await page.goto("about:blank");
    await page.goto(source);
    await page.locator("#password").fill("login-fixture");
    await page.locator("#login button").click();
    await page.waitForURL(dest);
    if(dest===task){
      const reader=page.locator("dialog.task-reader[open]");
      await reader.getByText(ticket.Title,{exact:true}).first().waitFor();
      valid=false;
      await page.reload();
      await page.locator("#password").fill("login-fixture");
      await page.locator("#login button").click();
      await page.waitForURL(task);
      await reader.getByText(ticket.Title,{exact:true}).first().waitFor();
    }
    if(dest===board)await page.locator(".project-board").waitFor();
    if(dest.endsWith("#home"))await page.locator(".next-needs").waitFor();
  }
  await page.getByRole("link",{name:"返回工作区"}).waitFor();
  await page.getByText(/仍可在网页记录任务/).waitFor();
  await page.getByText(/未启用新 Agent 授权码/).waitFor();
  assert.equal(await page.locator("#add-agent").isVisible(),false);
  assert.equal(await page.locator("#account .hub-rail a").count(),10);
  assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth));
  await page.getByRole("link",{name:"返回工作区"}).click();
  await page.locator(".next-needs").waitFor();
  await page.goto("about:blank");
  await page.unroute("**/owner/sessions",session);
  await page.unroute("**/owner/login",login);
  await page.unroute("**/owner/devices",devices);
  console.log("Login, return route, access deep link and disabled devices passed",mobile);
}

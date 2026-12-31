import assert from "node:assert/strict";

export async function previewFixture(page,center,projects,rows,session){
 const path="**/app/board/context-preview";
 let version="v1", denied=false, hold=false;
 const late=Promise.withResolvers();
 const calls=[];
 const pointer=i=>projects[i].ID+" · "+rows[i][0].Key+" · handoff · 请按自身权限读取当前 context。";
 await page.route(path,async route=>{
  const r=route.request(), input=r.postDataJSON();
  const i=projects.findIndex(p=>p.ID===input.Project);
  assert.equal(r.method(),"POST");
  assert.equal(r.headers()["x-csrf-token"],"test");
  assert.equal(input.Ticket,rows[i][0].ID);
  assert.equal(input.Purpose,"handoff");
  calls.push(input);
  if(denied)return route.fulfill({status:403});
  const ticket=rows[i][0];
  const common={
   schema:"wumode.context-package/1",
   content_id:version,
   restrictions:["no_egress","requires_fresh_context","preview_only"],
   missing:[],omitted:[],
  };
  const block={id:"goal",kind:"goal",authority:"requirement",text:"goal-"+i+" <img src=x onerror=alert()>",refs:[{source:"hub",locator:"goal",object_id:ticket.ID,version:"2"}]};
  const json={
   unknown:["merge","deployment"],
   generated_at:new Date().toISOString(),
   session_availability:!input.Session?"none":input.Session===session?"linked":"ended",
   preview:{...common,mode:"preview",status:"partial",basis:{project_id:input.Project,ticket_id:ticket.ID,state:ticket.State},payload:[block]},
   pointer:{...common,mode:"pointer",status:"complete",basis:{project_id:input.Project,ticket_id:ticket.Key},payload:[{kind:"pointer",text:pointer(i)}]},
  };
  if(hold){hold=false;late.resolve(()=>route.fulfill({json}));return}
  await route.fulfill({json});
 });
 await page.evaluate(()=>{
  window.previewWrites=[];
  window.failCopy=false;
  Object.defineProperty(navigator,"clipboard",{configurable:true,value:{writeText:async text=>{
   if(window.failCopy)throw Error("denied");
   window.previewWrites.push(text)
  }}});
 });
 const button=label=>center.getByRole("button",{name:label,exact:true});
 const writes=()=>page.evaluate(()=>window.previewWrites);
 const copy=button("仅复制票号指引");
 return {
  async sessions(){
   const buttons=button("交接预览");
   assert.equal(await buttons.count(),2);
   await buttons.last().focus();
   await page.keyboard.press("Enter");
   await center.getByText(/原会话已结束/).waitFor();
   assert.notEqual(calls.at(-1).Session,session);
   assert.equal(await center.locator(".handoff-content img").count(),0);
   await copy.focus();
   await page.keyboard.press("Escape");
   assert.equal(await copy.count(),0);
   assert.ok(await buttons.last().evaluate(b=>b===document.activeElement));
   hold=true;
   await buttons.first().click();
   await late.promise;
   assert.equal(calls.at(-1).Session,session);
  },
  async noSession(){
   await button("交接预览").click();
   await copy.waitFor();
   assert.equal(calls.at(-1).Session,undefined);
   await (await late.promise)();
   assert.equal(await center.getByText(/goal-0/).count(),0);
   assert.equal(await center.locator(".handoff-content code").textContent(),pointer(2));
   assert.deepEqual(await writes(),[]);
   await page.evaluate(()=>window.failCopy=true);
   await copy.click();
   await center.getByText(/无法写入剪贴板/).waitFor();
   assert.equal(await center.getByText(/已复制到剪贴板/).count(),0);
   await page.evaluate(()=>window.failCopy=false);
   version="v2";
   await copy.click();
   await center.getByText(/工单或会话已变化/).waitFor();
   assert.equal(await copy.count(),0);
   assert.deepEqual(await writes(),[]);
   await button("刷新预览").click();
   await copy.click();
   await center.getByText("已复制到剪贴板。").waitFor();
   assert.deepEqual(await writes(),[pointer(2)]);
   denied=true;
   await copy.click();
   await center.getByText(/当前账号无权读取此工单/).waitFor();
   assert.equal(await center.locator(".handoff-content").count(),0);
   assert.deepEqual(await writes(),[pointer(2)]);
   denied=false;
   await button("交接预览").first().click();
   await center.locator(".handoff-content code").waitFor();
   assert.deepEqual(await writes(),[pointer(2)]);
   await center.locator(".handoff-tools button[aria-expanded=true]").click();
  },
  async english(){
   await button("Handoff preview").first().click();
   await button("Copy ticket pointer only").waitFor();
   await center.getByText(/Sources and evidence/).click();
   await center.getByText(/Local workspace and Memory/).waitFor();
   assert.ok(await center.evaluate(el=>el.scrollWidth<=el.clientWidth));
   await page.unroute(path);
  },
 };
}

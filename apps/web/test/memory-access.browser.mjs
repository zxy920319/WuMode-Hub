import assert from "node:assert/strict";

export async function checkMemoryAccess(page, project) {
  let state="browser_disabled",enabled=0;
  const outbound = [];
  await page.route(/^https?:\/\/(?!fixture\.invalid\/)/, route => {
    outbound.push(route.request().resourceType());
    return route.abort();
  });
  const sourceURL = "https://github.com/example-team/independent-library/blob/" + "a".repeat(40) + "/data/demo.md";
  let local = false;
  await page.route("**/app/board/memory",route=>{
    const {Project,Action}=route.request().postDataJSON();
    assert.equal(Project,project.ID);
    if(Action==="enable"||Action==="disable"){
      if(Action==="enable")enabled++;
      state=Action==="enable"?"ready":"browser_disabled";
      return route.fulfill({status:204});
    }
    if(state==="changed")return route.fulfill({status:409,json:{code:"snapshot_changed"}});
    if(state!=="ready")return route.fulfill({
      status:state==="denied"||state==="browser_disabled"?403:503,
      headers:state==="denied"||state==="down"?{}:{"WuMode-Memory-State":state}
    });
    const entry={ID:"one",Title:"Protected lesson",Kind:"knowledge",Origin:project.ID,Path:"data/demo.md",Updated:"2026-12-17",Revision:"1"};
    return route.fulfill({json:{library:{Nodes:[entry],Edges:[]},snapshot:"active",commit:"a".repeat(40),markdown:"Private document",hits:["one"],local,source_url:Action==="document"?sourceURL:undefined}});
  });
  const personal=[];
  await page.route("**/owner/personal-memory",route=>{
    const action=route.request().postDataJSON().Action;
    personal.push(action);
    return route.fulfill({json:{Items:[],Settings:{Mode:"off",Preferences:false,Revision:0}}});
  });
  await page.goto("https://fixture.invalid/app/#board?project="+project.ID);
  await page.getByRole("button",{name:"菜单",exact:true}).click();
  await page.locator("#project-menu").getByRole("button",{name:"Memory",exact:true}).click();
  const panel=page.locator(".memory-dialog .mem");
  const enable=panel.getByRole("button",{name:/允许本次浏览器会话读取/});
  const visible=async text=>panel.getByText(text).first().waitFor();
  await visible(/Agent 授权在设备管理中单独设置/);
  assert.ok((await enable.innerText()).includes(project.Name));
  assert.equal(enabled,0);
  await enable.click();
  await panel.getByRole("button",{name:"设置",exact:true}).click();
  await visible(/偏好控制自动记录/);
  await panel.getByRole("searchbox",{name:"搜索知识与原文"}).waitFor();
  await panel.getByRole("combobox",{name:"知识分类"}).waitFor();
  await panel.getByText("Protected lesson").first().click();
  await visible("Private document");
  assert.equal(await panel.locator("aside a").getAttribute("href"),sourceURL);
  local = true;
  // A sibling tab changes the browser privacy control. An old open document
  // must disappear without waiting for a poll or offering a device re-pair.
  const notify=()=>page.evaluate(id=>{
    const channel=new BroadcastChannel("witchup-memory-scope");
    channel.postMessage(id);
    channel.close();
  },project.ID);
  for(const [next,message] of [["index_lag",/索引尚未追上.*稍后刷新/],["changed",/快照已变化.*核对版本/],["down",/记忆服务暂不可用/],["denied",/读取被拒绝/]]){
    state=next;
    await notify();
    await visible(message);
    if(next==="changed"){
      assert.equal(await panel.getByText(/等待同步/).count(),0);
      state="ready";
      await panel.getByRole("button",{name:"重新加载记忆"}).click();
      await visible("Protected lesson");
      assert.equal(enabled,1);
    }
    if(next==="down"){
      await panel.getByText("检查项目记忆存储与索引").click();
      await visible("/core memory-status");
      await visible(/仍可编辑任务/);
      assert.ok(!personal.includes("save"));
    }
    assert.equal(await panel.getByText("Private document").count(),0);
    assert.equal(await enable.count(),0);
  }
  state="ready";
  await notify();
  await visible("Protected lesson");
  await panel.getByText("Protected lesson").first().click();
  await visible("Private document");
  assert.equal(await panel.locator("aside a").count(),0);
  await page.context().setOffline(true);
  await page.getByText(/离线/).first().waitFor();
  assert.equal(await panel.getByText("Protected lesson").count(),0);
  await page.context().setOffline(false);
  await page.getByText(/离线/).first().waitFor({state:"hidden"});
  if(!await panel.isVisible()){
    await page.getByRole("button",{name:"菜单",exact:true}).click();
    await page.locator("#project-menu").getByRole("button",{name:"Memory",exact:true}).click();
  }
  await visible("Protected lesson");
  assert.equal(enabled,1);
  await panel.getByRole("button",{name:"知识图谱",exact:true}).click();
  const layout=panel.getByRole("combobox",{name:"布局"});
  assert.equal(await layout.getByRole("option",{name:"层级布局"}).getAttribute("value"),"antv-dagre");
  for(const name of ["返回上一中心","放大","缩小"]){
    const button=panel.getByRole("button",{name,exact:true});
    const rect=await button.boundingBox();
    assert.ok(rect.width>=44 && rect.height>=44);
  }
  await panel.getByRole("button",{name:"全部知识",exact:true}).click();
  assert.equal(await panel.locator(".mem-canvas").count(),0);
  // A new scope result can arrive while a minimap draw is still queued.
  await panel.getByRole("button",{name:"知识图谱",exact:true}).click();
  await panel.locator(".mem-canvas canvas").first().waitFor();
  state="changed";
  await notify();
  await visible(/快照已变化/);
  assert.equal(await panel.locator(".mem-canvas").count(),0);
  state="ready";
  await panel.getByRole("button",{name:"重新加载记忆"}).click();
  await visible("Protected lesson");
  await panel.getByRole("button",{name:/关闭本次浏览器会话读取/}).click();
  await enable.waitFor();
  assert.equal(await panel.getByText("Protected lesson").count(),0);
  assert.deepEqual(outbound, []);
  state="down";
  await page.goto("https://fixture.invalid/app/#home");
  await page.locator(".personal-entry button").click();
  await page.getByText(/记下偏好、习惯/).waitFor();
  assert.ok(personal.includes("list")&&!personal.includes("save"));
  console.log("Memory browser privacy, offline clearing, index lag, denial and recovery passed");
}

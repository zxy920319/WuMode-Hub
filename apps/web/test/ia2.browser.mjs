import assert from "node:assert/strict";
const url="https://fixture.invalid/app/";
export async function checkIA2(page,projects,rows) {
  if(process.env.WUMODE_IA2_TEST==="notes")return checkNotes(page,projects,rows);
  if(process.env.WUMODE_IA2_TEST==="scale")return scale(page);
  const [a,b]=projects;
  const task=rows[0][0];
  task.Key="WU-21";
  const input=page.locator(".next-finder input");
  const open=async query=>{
    await page.locator(".next-find").click();
    await input.fill(query);
  };
  for(const hash of ["#home","#ideas","#calendar","#board?project="+a.ID,"#board?project="+b.ID]){
    await page.goto(url+hash);
    await open("wu-21");
    if(hash==="#home"){
      const result=page.locator("[data-enter]");
      assert.match(await result.innerText(),/WuMode Hub.*blocked/s);
    }
    await input.press("Enter");
    await page.locator(".task-reader[open]").getByText(task.Title,{exact:true}).first().waitFor();
    assert.equal(page.url(),url+"#board?project="+a.ID+"&ticket="+task.ID);
    await page.goBack();
    await input.waitFor();
    assert.equal(page.url(),url+hash);
    assert.equal(await input.inputValue(),"wu-21");
    await input.press("Escape");
    await input.waitFor({state:"hidden"});
    assert.equal(page.url(),url+hash);
    console.log("WU-21 and Back",hash);
  }
  for(const [status,label] of [[403,"无权查询"],[503,"任务查询失败"],[200,"没有匹配的任务编号"]]){
    await page.route("**/app/board/find",r=>r.fulfill({status,json:[]}));
    await open("WU-21");
    await page.locator("#finder-status").filter({hasText:label}).waitFor();
    assert.equal(await page.locator("[data-enter]").count(),0);
    await input.press("Escape");
    await page.unroute("**/app/board/find");
  }
  await page.goto(url+"#home");
  const note={ID:crypto.randomUUID(),Revision:1,Body:"备份正文",Title:"备份",Category:"note",Disabled:false};
  const idea={id:crypto.randomUUID(),title:"备份声音",projects:[a.ID]};
  let stale;
  const delayed=new Promise(resolve=>{stale=resolve});
  const read=r=>r.request().postDataJSON();
  await page.route("**/app/board/find",async r=>{
    const term=read(r).query;
    if(term==="文档"){
      stale();
      await new Promise(resolve=>setTimeout(resolve,700));
      return r.fulfill({json:[{kind:"project",id:b.ID,project:b.ID,title:term,key:"WB"}]});
    }
    if(term==="备份")return r.fulfill({status:503});
    return r.fulfill({json:[a,b].map(p=>({kind:"ticket",id:crypto.randomUUID(),project:p.ID,name:p.Name,key:"WU-1",state:"todo",title:"同名"}))});
  });
  await page.route("**/app/board/ideas",r=>r.fulfill({json:{items:read(r).task?.Query==="备份"?[idea,idea]:[]}}));
  await page.route("**/owner/personal-memory",r=>{
    const x=read(r);
    return r.fulfill({json:x.Action==="open_note" && x.ID===note.ID?note:x.Query==="备份"?[{id:note.ID,title:note.Title}]:[]});
  });
  await page.setViewportSize({width:390,height:780});
  await open("文档");await delayed;
  await input.fill("备份");
  const status=page.locator("#finder-status");
  await status.filter({hasText:"读取失败"}).waitFor();
  await page.waitForTimeout(800);
  const hits=page.locator("#finder-results [role=option]");
  assert.equal(await hits.count(),2);
  assert.match(await hits.first().innerText(),/备份.*我的记忆/s);
  await input.dispatchEvent("keydown",{key:"Enter",isComposing:true});
  assert.ok(await input.isVisible());
  await input.press("ArrowDown");
  assert.match(await page.locator("[data-enter]").innerText(),/备份声音/);
  await input.press("ArrowUp");
  await input.press("Enter");
  const modal=page.locator("dialog.personal-memory[open]");
  await modal.getByLabel("内容",{exact:true}).waitFor();
  assert.equal(await modal.getByLabel("内容",{exact:true}).inputValue(),note.Body);
  await page.keyboard.press("Escape");
  await input.waitFor();
  assert.equal(await input.inputValue(),"备份");
  await input.fill("同名");
  await hits.nth(1).waitFor();
  assert.match(await hits.first().innerText(),/WuMode Hub/);
  assert.match(await hits.nth(1).innerText(),/WuMode Vault/);
  await input.press("Escape");
  await page.unroute("**/owner/personal-memory");
  await page.unroute("**/app/board/ideas");
  await page.unroute("**/app/board/find");
  console.log("Sources, deduplication, delayed and failed responses, IME, keyboard, note return passed");
}

async function checkNotes(page,projects,rows){
  const task=rows[0][0],project=projects[0].ID;
  task.Key="WU-21";
  const modal=page.locator("dialog.personal-memory[open]");
  const write=page.getByText("写笔记",{exact:true});
  const body=modal.locator("textarea");
  const save=modal.getByRole("button",{name:"保存笔记",exact:true});
  const close=async()=>{await page.keyboard.press("Escape");await modal.waitFor({state:"detached"})};
  const calls=[],writes=[];
  let saved,conflict=false;
  const at=new Date().toISOString();
  const external={id:crypto.randomUUID(),title:"助手乙",external:true,saved_at:at};
  const linked={id:crypto.randomUUID(),title:"项目想法",saved_at:at};
  await page.route("**/app/board/ideas",r=>{
    const x=r.request().postDataJSON();
    if(x.kind==="idea_recent")calls.push(x);
    return r.fulfill({json:[linked]});
  });
  await page.route("**/owner/personal-memory",r=>{
    const x=r.request().postDataJSON();
    calls.push(x);
    if(x.Action==="note_titles")return r.fulfill({json:[external,...(saved?[{id:saved.ID,title:saved.Title,saved_at:at}]:[])]});
    if(x.Action==="save"){
      writes.push(x);
      if(conflict){conflict=false;return r.fulfill({status:409})}
      saved={...x,Revision:x.Revision+1,SavedAt:at};
      if(writes.length===1)return r.abort();
      return r.fulfill({json:saved});
    }
    if(x.Action==="receipt")return r.fulfill({json:saved});
    if(x.Action==="open_note")return r.fulfill({json:saved});
    return r.fulfill({json:{Items:saved?[saved]:[],Settings:{Mode:"off",Preferences:false,Revision:0}}});
  });
  await page.goto(url+"#board?project="+project+"&ticket="+task.ID);
  await page.locator(".task-reader[open]").waitFor();
  await page.waitForFunction(()=>JSON.parse(localStorage.getItem("wu-recent:fixture")||"[]")[0]?.ticket);
  const visits=await page.evaluate(()=>JSON.parse(localStorage.getItem("wu-recent:fixture")));
  assert.deepEqual(Object.keys(visits[0]).sort(),["at","project","ticket"]);
  rows[2][0].Key="WU-99";rows[2][0].Title="助手刚更新";
  await page.evaluate(()=>sessionStorage.clear());
  await page.goto("about:blank");
  await page.goto(url+"#home");
  const first=page.locator(".recent-visits a").first();
  assert.match(await first.innerText(),/WU-21.*打开于/s);
  await page.locator(".recent-captures").getByText("助手乙").waitFor();
  assert.match(await page.locator(".recent-captures").innerText(),/助手写入/);
  assert.equal(calls.length,2);
  await first.click();
  await page.locator(".task-reader[open]").getByText(task.Title,{exact:true}).first().waitFor();
  await page.goBack();
  await write.click();
  await body.waitFor();
  assert.ok(await body.evaluate(el=>el===document.activeElement));
  await body.fill("   ");
  assert.ok(await save.isDisabled());
  await body.dispatchEvent("keydown",{key:"Enter",isComposing:true});
  await body.press("Enter");
  assert.equal(writes.length,0);
  await body.fill("字".repeat(16385));
  assert.equal((await body.inputValue()).length,16385);
  assert.ok(await save.isDisabled());
  const original="\n  声音记录  \n**无损**\n- 海浪";
  await body.fill(original);
  await modal.getByLabel(/来源/).fill("书摘");
  await save.click();
  await modal.getByText("核对并重试").click();
  await modal.getByText("声音记录",{exact:true}).first().waitFor();
  assert.equal(writes.length,1);
  assert.equal(saved.Title,"声音记录");
  assert.equal(saved.Body,original);
  assert.equal(calls.find(x=>x.Action==="receipt").Receipt,saved.RequestID);
  await modal.getByText("编辑",{exact:true}).first().click();
  const mine="我的新稿";
  await body.fill(mine);
  conflict=true;
  saved={...saved,Body:"另一会话修改",Revision:2,Disabled:true};
  await save.click();
  await modal.getByText("另一会话修改",{exact:true}).waitFor();
  assert.equal(await body.inputValue(),mine);
  await modal.getByText(/保留草稿，基于此版本/).click();
  assert.ok(await modal.getByLabel(/停用并保留/).isChecked());
  await save.click();
  await modal.getByText(mine,{exact:true}).waitFor();
  assert.deepEqual([saved.Revision,saved.Category,saved.Origin,saved.Disabled],[3,"note","书摘",true]);
  const download=page.waitForEvent("download");
  await modal.getByText("导出 JSON").click();
  assert.match((await download).suggestedFilename(),/-v3.json$/);
  assert.equal(calls.filter(x=>x.Action==="note_titles").length,1);
  await close();
  await page.locator(".recent-captures").getByText("助手乙").waitFor();
  assert.equal(calls.filter(x=>x.Action==="note_titles").length,2);
  console.log("Body first, length, lost receipt, conflict, disabled state, export, recent visit and previews passed");
  const overview="#board?project="+project+"&overview=1";
  await page.goto(url+overview);
  await page.locator(".idea-preview summary").click();
  await page.locator(".idea-preview a").waitFor();
  assert.equal(calls.find(x=>x.task?.project)?.task.project,project);
  for(const key of ["quickNote","previews","recent","search"]){
    await page.evaluate(k=>localStorage.setItem("wumode.ia."+k,"off"),key);
    await page.goto(url+"#home");
    await page.reload();
    await write.waitFor();
    if(key==="quickNote"){
      await write.click();
      await modal.getByLabel("类别").waitFor();
      await close();
    }else if(key==="previews")assert.equal(await page.locator(".recent-captures").count(),0);
    else if(key==="recent")assert.equal(await page.getByText("最近打开").count(),0);
    else{
      const before=calls.length;
      await page.keyboard.press("Control+k");
      await page.locator(".next-finder input").fill("声音");
      await page.waitForTimeout(320);
      assert.equal(calls.length,before);
      await page.keyboard.press("Escape");
    }
    await page.evaluate(k=>localStorage.removeItem("wumode.ia."+k),key);
  }
  await page.addInitScript(()=>Object.defineProperty(window,"localStorage",{get(){throw new Error("storage denied")}}));
  await page.reload();
  await page.locator(".recent-visits").getByText("本次浏览").waitFor();
  assert.equal(writes.length,3);
  console.log("Project previews, independent rollback, restricted storage passed");
}

async function scale(page){
  const payload=Array.from({length:1000},(_,i)=>({ID:crypto.randomUUID(),Name:"项目 "+i,Cards:[]}));
  const requests=[];
  const data=[];
  const started=Date.now();
  await page.route("**/app/board/home/**",r=>r.fulfill({json:payload}));
  const hold=async r=>{
    requests.push(r.request().postDataJSON());
    await new Promise(resolve=>setTimeout(resolve,1300));
    return r.fulfill({json:[]});
  };
  await page.route("**/owner/personal-memory",hold);
  await page.route("**/app/board/ideas",hold);
  await page.goto(url+"#home");
  await page.locator(".next-projects .wh-row").first().waitFor();
  await page.locator(".recent-captures [role=status]").first().waitFor();
  await page.waitForRequest(r=>r.url().endsWith("/owner/personal-memory"));
  await page.getByText("写笔记",{exact:true}).click();
  const field=page.locator("dialog.personal-memory textarea");
  await field.fill("文".repeat(16000));
  assert.equal(await page.locator(".recent-captures [role=status]").count(),1);
  for(let i=0;i<10;i++){
    data.push(await field.evaluate(async el=>{
      const start=performance.now();
      document.execCommand("insertText",false,"字");
      await new Promise(resolve=>requestAnimationFrame(()=>requestAnimationFrame(resolve)));
      return Math.round(performance.now()-start);
    }));
  }
  assert.equal((await field.inputValue()).length,16010);
  await page.locator(".recent-captures [role=status]").first().waitFor({state:"detached"});
  assert.equal(requests.length,2);
  console.log(JSON.stringify({projects:payload.length,elapsed:Date.now()-started,requests,frames:data}));
}

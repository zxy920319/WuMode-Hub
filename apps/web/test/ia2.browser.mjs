import assert from "node:assert/strict";
const url="https://fixture.invalid/app/";
export async function checkIA2(page,projects,rows) {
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

import assert from "node:assert/strict";
export async function checkNotebook(page,projects){
  const url="https://fixture.invalid/app/";
  const [a,b]=projects;
  const note={ID:crypto.randomUUID(),Title:"访谈方法",Body:"原文",Revision:1,Category:"note",SavedAt:new Date().toISOString()};
  const idea={id:crypto.randomUUID(),title:"林间声音",original:"第一句。第二句。第三句。",tags:[],status:"Inbox",projects:[],updated_at:note.SavedAt,version:1,context:[]};
  const groups=[],members=new Set();
  const excerpts=[],report={project:a.ID,id:crypto.randomUUID(),title:"复盘测试",revision:1,body:idea.original,at:note.SavedAt};
  await page.route("**/retrospectives",r=>r.fulfill({json:[report]}));
  let receipt;
  const pairs=new Set(),writes=[];
  let mode="write",lost=true;
  const catalog=projects.map((p,i)=>({id:p.ID,title:"同名项目",label:"P"+i}));
  await page.route("**/owner/sessions",r=>r.fulfill({json:{current:"fixture",csrf:"test",calendar:true,sessions:[],notebook:mode}}));
  await page.route("**/app/board/ideas",r=>{
    const {kind}=r.request().postDataJSON();
    return r.fulfill({json:kind==="idea_search"?{total:1,items:[idea]}:kind==="idea_get"?idea:[]});
  });
  await page.route("**/owner/personal-memory",r=>{
    const x=r.request().postDataJSON(),n=x.Notebook;
    if(x.Action==="excerpt"){
      excerpts.push({...x,Source:{...n,Available:true},Revision:1,SavedAt:note.SavedAt});
      receipt={Revision:1,ID:x.ID,RequestID:x.RequestID};
      return excerpts.length===1?r.abort():r.fulfill({json:receipt});
    }
    if(x.Action==="receipt"){assert.equal(x.Receipt,receipt.RequestID);return r.fulfill({json:receipt})}
    if(x.Action==="notebook_list")return r.fulfill({json:{Groups:groups,Items:!n.Group||members.has(n.Group)?[{...note,Groups:[...members]},...(n.Group?[]:excerpts)]:[]}});
    if(x.Action==="set_view"||x.Action==="set_day"){
      if(x.Action==="set_view")groups.find(g=>g.ID===n.Group).View=n.View;
      else note.Day=note.ReadingDay=n.Day;
      return r.fulfill({json:{Status:x.Action}});
    }
    if(x.Action.endsWith("_group")){
      if(x.Action==="make_group")groups.push({ID:n.Group,Name:n.Name,Revision:1});
      if(x.Action==="join_group")members.add(n.Group);
      if(x.Action==="remove_group"){groups.splice(groups.findIndex(g=>g.ID===n.Group),1);members.delete(n.Group)}
      if(x.Action==="rename_group")groups.find(g=>g.ID===n.Group).Name=n.Name;
      return r.fulfill({json:{Status:x.Action}});
    }
    if(x.Action==="references"){
      const rows=n.Target?[{id:note.ID,title:note.Title,revision:note.Revision}]:n.Kind==="idea"?[idea]:catalog;
      return r.fulfill({json:rows.map(row=>({...row,linked:pairs.has(n.Target||row.id)}))});
    }
    if(["link_record","unlink_record"].includes(x.Action)){
      writes.push(x);
      assert.equal(x.ID,note.ID);
      if(x.Action==="link_record")pairs.add(n.Target);else pairs.delete(n.Target);
      if(lost){lost=false;return r.abort()}
      return r.fulfill({json:{Status:x.Action}});
    }
    if(x.Action==="open_note")return r.fulfill({json:note});
    if(x.Action==="note_titles")return r.fulfill({json:[]});
    return r.fulfill({json:{Items:[note],Settings:{Mode:"off",Preferences:false,Revision:0}}});
  });
  const modal=page.locator("dialog.personal-memory[open]");
  const panel=page.locator(".notebook-panel");
  const button=(where,name)=>where.getByRole("button",{name,exact:true});
  const close=async()=>{await page.keyboard.press("Escape");await modal.waitFor({state:"detached"})};
  await page.goto(url+"#home");
  await page.locator(".personal-entry button").click();
  await panel.locator("summary").click();
  await button(panel,"关联已有记录").click();
  for(const key of ["P0","P1"]){
    const row=panel.locator(".nb-row").filter({hasText:key});
    await button(row,"关联").click();
    if(key==="P0"){
      await button(panel,"按原请求重试").click();
      assert.deepEqual(writes[0],writes[1]);
    }
    await button(row,"解除关联").waitFor();
  }
  await panel.locator("select").selectOption("idea");
  await button(panel.locator(".nb-row").filter({hasText:idea.title}),"关联").click();
  await button(panel,"解除关联").waitFor();
  assert.equal(pairs.size,3);
  await close();
  note.Revision++;note.Body="修改的原文";
  for(const hash of ["#board?project="+b.ID+"&overview=1","#ideas?id="+idea.id,"#board?project="+a.ID+"&overview=1"]){
    await page.goto(url+hash);
    await panel.locator("summary").click();
    await panel.locator(".nb-title").click();
    await modal.locator("textarea").waitFor();
    assert.equal(await modal.locator("textarea").inputValue(),note.Body);
    await close();
    assert.equal(page.url(),url+hash);
    await panel.locator(".nb-title").waitFor();
  }
  page.once("dialog",d=>d.dismiss());
  await button(panel,"解除关联").click();
  assert.equal(writes.length,4);
  page.once("dialog",d=>d.accept());
  await button(panel,"解除关联").click();
  await panel.getByText("还没有关联记录").waitFor();
  assert.deepEqual([...pairs],[b.ID,idea.id]);
  let created;
  let creates=0;
  await page.route("**/app/board/workspace",r=>{
    if(r.request().method()==="GET")return r.fulfill({json:created?[created]:[]});
    const x=r.request().postDataJSON();
    creates++;
    created={id:x.Project,name:x.Name,project_key:x.Key,title:x.Name,label:x.Key};
    catalog.push(created);
    return r.abort();
  });
  await page.goto(url+"#home");
  await page.locator(".personal-entry button").click();
  await panel.locator("summary").click();
  await panel.locator(".nb-create summary").click();
  const description=panel.getByLabel("用一句话介绍这个项目");
  assert.equal(await description.inputValue(),"");
  await description.fill("Sample Project");
  assert.equal(await panel.getByLabel("项目编号").inputValue(),"SP");
  await button(panel,"创建项目").click();
  await button(panel,"核对并重试创建").click();
  await panel.getByText("尚未关联笔记").waitFor();
  assert.ok(!pairs.has(created.id));
  lost=true;
  await button(panel,"关联这条笔记").click();
  await button(panel,"按原请求重试").click();
  await panel.getByText("笔记已关联").waitFor();
  assert.equal(creates,1);
  assert.ok(pairs.has(created.id));
  await close();
  await page.locator(".personal-entry button").click();
  const select=modal.getByLabel("分组",{exact:true});
  for(let i=0;i<2;i++){
    if(i===0)await modal.getByText("管理分组").click();
    await modal.getByLabel("分组名称").fill("访谈");
    await button(modal,"新建分组").click();
    await select.locator("option").nth(i+1).waitFor({state:"attached"});
    await modal.getByText("所属分组 · "+i).click();
    await modal.locator("article details input[type=checkbox]").nth(i).click();
    await modal.getByText("所属分组 · "+(i+1)).waitFor();
  }
  assert.notEqual(...(await select.locator("option").allTextContents()).slice(1));
  assert.equal(members.size,2);
  const view=modal.getByLabel("阅读视图");
  await select.selectOption(groups[0].ID);
  await view.selectOption("cards");
  await modal.locator(".nb-cards article").waitFor();
  await select.selectOption(groups[1].ID);
  await view.selectOption("date");
  await modal.locator(".nb-date article").waitFor();
  await modal.getByText("发生日 · 选填").click();
  await modal.getByLabel("发生日",{exact:true}).fill("2024-12-01");
  await button(modal,"保存日期").click();
  await modal.getByText("2024-12-01",{exact:true}).waitFor();
  await page.reload();
  await page.locator(".personal-entry button").click();
  await select.selectOption(groups[1].ID);
  await modal.locator(".nb-date article").waitFor();
  await select.selectOption(groups[0].ID);
  await modal.locator(".nb-cards article").waitFor();
  await page.setViewportSize({width:320,height:680});
  await modal.getByRole("searchbox").fill("方法");
  await page.waitForTimeout(300);
  await button(modal,"编辑").click();
  await button(modal,"返回").click();
  await modal.locator(".nb-cards article").waitFor();
  assert.equal(await modal.getByRole("searchbox").inputValue(),"方法");
  assert.ok(await modal.evaluate(e=>e.scrollWidth<=e.clientWidth+1));
  await page.setViewportSize({width:1366,height:768});
  await modal.getByText("管理分组").click();
  page.once("dialog",d=>d.dismiss());
  await button(modal,"移除分组").click();
  assert.equal(groups.length,2);
  page.once("dialog",d=>d.accept());
  await button(modal,"移除分组").click();
  await modal.getByText("所属分组 · 1").waitFor();
  assert.equal(groups.length,1);
  assert.ok(pairs.has(created.id));
  await close();
  await page.goto(url+"#ideas?id="+idea.id);
  const clip=button(page,"摘成新笔记");
  async function pick(){
    await page.locator("dialog.idea-detail pre").filter({hasText:idea.original}).evaluate(el=>{
      const r=document.createRange();r.setStart(el.firstChild,0);r.setEnd(el.firstChild,8);
      window.getSelection().removeAllRanges();window.getSelection().addRange(r);
    });
    await clip.click();
    assert.equal(await modal.locator("textarea").inputValue(),idea.original.slice(0,8));
  }
  await pick();
  page.once("dialog",d=>d.accept());
  await close();
  assert.equal(excerpts.length,0);
  await pick();
  await modal.locator("textarea").fill("自己的话");
  await button(modal,"保存笔记").click();
  await button(modal,"核对并重试").click();
  await modal.locator("a[href*='ideas?id=']").waitFor();
  assert.equal(excerpts.length,1);
  assert.equal(excerpts[0].Body,"自己的话");
  await close();
  await page.goto(url+"#board?project="+a.ID+"&reviews=1&review="+report.id+"&revision=1");
  await page.reload();
  await page.locator(".review-dialog textarea[rows='8']").evaluate(e=>{e.focus();e.setSelectionRange(0,8)});
  await clip.click();
  assert.equal(await modal.locator("textarea").inputValue(),idea.original.slice(0,8));
  await button(modal,"保存笔记").click();
  await modal.locator("a[href*='review=']").waitFor();
  assert.equal(excerpts[1].Notebook.Target,report.id);
  await close();
  for(mode of ["read","","write"]){
    await page.goto(url+"#home");
    await page.reload();
    await page.locator(".personal-entry button").click();
    await modal.getByText("修改的原文",{exact:true}).waitFor();
    assert.equal(await modal.getByText("管理分组").count(),mode==="write"?1:0);
    assert.equal(await modal.locator(".notebook-panel").count()>0,!!mode);
    if(mode){
      await panel.first().locator("summary").click();
      await panel.first().locator(".nb-row").first().waitFor();
      assert.equal(await button(panel.first(),"关联已有记录").count(),mode==="write"?1:0);
    }
    await close();
  }
  for(const name of ["groups","references","excerpts"]){
    await page.evaluate(n=>localStorage.setItem("wumode.ia."+n,"off"),name);
    await page.reload();
    await page.locator(".personal-entry button").click();
    await modal.getByText("修改的原文",{exact:true}).waitFor();
    assert.equal(await modal.getByText("管理分组").count(),name==="groups"?0:1);
    assert.equal(await modal.locator(".notebook-panel").count()>0,name!=="references");
    await close();
    if(name==="excerpts"){
      await page.goto(url+"#ideas?id="+idea.id);
      await page.locator(".idea-detail pre").filter({hasText:idea.original}).waitFor();
      assert.equal(await clip.count(),0);
      await page.goto(url+"#home");
    }
    await page.evaluate(n=>localStorage.removeItem("wumode.ia."+n),name);
  }
  await page.evaluate(()=>localStorage.setItem("witchup-language","en"));
  for(const [width,height,zoom] of [[1440,900,"200%"],[390,844,"100%"],[320,660,"100%"]]){
    await page.setViewportSize({width,height});
    await page.reload();
    await page.evaluate(z=>document.documentElement.style.zoom=z,zoom);
    const trigger=page.locator(".personal-entry button");
    await trigger.focus();await page.keyboard.press("Enter");
    const groupsControl=modal.getByLabel("Group",{exact:true});
    await groupsControl.focus();
    await page.keyboard.press("ArrowDown");
    await modal.locator(".nb-date article").waitFor();
    assert.ok(await groupsControl.evaluate(e=>document.activeElement===e));
    assert.ok(await modal.locator(".modal-content").evaluate(e=>e.scrollWidth<=e.clientWidth+1));
    const edit=button(modal,"Edit").first();
    await edit.focus();await page.keyboard.press("Enter");
    await button(modal,"Back").focus();await page.keyboard.press("Enter");
    await edit.waitFor();
    await page.waitForFunction(()=>document.activeElement?.hasAttribute("data-edit"));
    await close();
    await page.waitForFunction(()=>document.activeElement?.closest(".personal-entry")!=null);
  }
  console.log("Keyboard group selection, edit return, focus and English zoom passed");
  console.log("Idea & review excerpt preview, cancellation, recovery, provenance passed");
  console.log("Groups and membership passed");
  console.log("Project creation verified by original ID, recovered link only");
  console.log("Note pairs, retries, same-name targets, three paths to current revision, cancel and unlink passed");
}

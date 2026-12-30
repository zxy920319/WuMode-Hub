import assert from "node:assert/strict";
export async function checkNotebook(page,projects){
  const url="https://fixture.invalid/app/";
  const [a,b]=projects;
  const note={ID:crypto.randomUUID(),Title:"访谈方法",Body:"原文",Revision:1,Category:"note",SavedAt:new Date().toISOString()};
  const idea={id:crypto.randomUUID(),title:"林间声音",original:"第一句。第二句。第三句。",tags:[],status:"Inbox",projects:[],updated_at:note.SavedAt,version:1,context:[]};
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
  console.log("Note pairs, retries, same-name targets, three paths to current revision, cancel and unlink passed");
}

import assert from "node:assert/strict";

export async function checkLabels(page, project, cards) {
  const first = cards[0];
  const second = {...first, ID:crypto.randomUUID(), Key:"QT-002", Title:"第二项"};
  cards.push(second);
  const writes = [];
  let reject=false;
  await page.route("**/app/board/properties", r => r.fulfill({json:{
    Version:1, Data:{Labels:[{Name:"待校对",Color:"#487663"}], Fields:[], Values:{}},
  }}));
  await page.route("**/app/board/edit", r => {
    const edit = r.request().postDataJSON();
    writes.push(edit.ID);
    if(reject&&edit.ID===second.ID)return r.fulfill({status:409});
    cards.find(c => c.ID === edit.ID).Tags = edit.Tags;
    return r.fulfill({status:204});
  });
  const dialog = page.locator(".properties-dialog[open]");
  const button = name => dialog.getByRole("button",{name,exact:true});
  for (const width of [1440,390]) {
    await page.setViewportSize({width,height:844});
    for (const add of [true,false]) {
      first.Tags = second.Tags = add ? [] : ["待校对"];
      writes.length = 0;
      await page.goto("about:blank");
      await page.goto("https://fixture.invalid/app/#board?project="+project.ID);
      await page.locator('.project-board button[aria-label="菜单"]').click();
      await page.locator("#project-menu").getByRole("button",{name:"标签管理"}).click();
      await dialog.getByRole("button",{name:/^待校对 ·/}).click();
      await dialog.getByRole("checkbox",{name:new RegExp(first.Key)}).check();
      await dialog.getByLabel("搜索标签或任务").fill(second.Key);
      await dialog.getByText("已选 1 项，其中 1 项已隐藏").waitFor();
      assert(await button("添加标签").isDisabled());
      assert(await button("移除标签").isDisabled());
      await dialog.getByText("查看已选任务").click();
      assert.match(await dialog.locator(".label-selection li").innerText(),/已隐藏/);
      await dialog.getByRole("checkbox",{name:/QT-002/}).check();
      assert(await dialog.getByLabel("仅操作可见项").isChecked());
      await button(add ? "添加标签" : "移除标签").click();
      await dialog.getByText("已更新任务 · 1").waitFor();
      assert.deepEqual(writes,[second.ID]);
      assert.deepEqual(first.Tags,add ? [] : ["待校对"]);
      assert.deepEqual(second.Tags,add ? ["待校对"] : []);
      await dialog.getByLabel("仅操作可见项").uncheck();
      await dialog.getByText("本次操作将包含 1 项隐藏任务。").waitFor();
      await dialog.getByLabel("搜索标签或任务").fill("无匹配");
      assert(await dialog.getByLabel("仅操作可见项").isChecked());
      assert(await button("添加标签").isDisabled());
      await button("清空选择").click();
      await dialog.getByText("已选 0 项，其中 0 项已隐藏").waitFor();
      await dialog.getByLabel("搜索标签或任务").fill("");
      await button("新建标签").click();
      const input=dialog.getByLabel("名称",{exact:true});
      await input.fill("待校对");
      await button("保存").click();
      await dialog.getByText("请使用不重复的标签名").waitFor();
      await input.fill("新标签");
      await button("保存").click();
      await dialog.getByText("已创建标签「新标签」").waitFor();
      await dialog.getByRole("button",{name:/^待校对 ·/}).click();
      await input.fill("已校对");
      await button("保存").click();
      await dialog.getByText("已将「待校对」重命名为「已校对」 · 已更新任务 1").waitFor();
      assert.equal(await dialog.getByText(/已创建标签|请使用不重复/).count(),0);
    }
    console.log("Label selection passed",width);
  }
  const third={...first,ID:crypto.randomUUID(),Key:"QT-003",Title:"第三项"};
  cards.push(third);
  const open=async tab=>{
    await page.locator('.project-board button[aria-label="菜单"]').click();
    await page.locator("#project-menu").getByRole("button",{name:tab}).click();
  };
  const board="https://fixture.invalid/app/#board?project="+project.ID;
  await page.setViewportSize({width:1366,height:768});
  for(const add of [false,true]){
    for(const c of cards){c.Tags=add?[]:["待校对"];c.Version=1}
    writes.length=0;
    await page.goto("about:blank");
    await page.goto(board);
    await open("标签管理");
    await dialog.getByRole("button",{name:/^待校对 ·/}).click();
    for(const c of cards)await dialog.getByRole("checkbox",{name:new RegExp(c.Key)}).check();
    second.Version++;
    const action=button(add?"添加标签":"移除标签");
    await action.click();
    const status=dialog.locator("#label-help");
    await status.getByText("失败 · "+second.Key,{exact:false}).waitFor();
    assert.ok((await status.innerText()).includes("已成功 · "+first.Key));
    assert.ok((await status.innerText()).includes("未尝试 · "+third.Key));
    assert.deepEqual(writes,[first.ID]);
    await dialog.getByText("已选 2 项，其中 0 项已隐藏").waitFor();
    reject=true;
    await action.click();
    await status.getByText(/内容已变化/).waitFor();
    assert.deepEqual(writes,[first.ID,second.ID]);
    reject=false;
    await action.click();
    await dialog.getByText("已更新任务 · 2").waitFor();
    assert.deepEqual(writes,[first.ID,second.ID,second.ID,third.ID]);
    for(const c of cards)assert.deepEqual(c.Tags,add?["待校对"]:[]);
  }
  console.log("C4-02 stale read, repeated write conflict and retry passed");
  const props={Version:1,Data:{Labels:[],Fields:[],Values:{}}};
  await page.route("**/app/board/properties",r=>{
    const {Data}=r.request().postDataJSON();
    if(Data){props.Version++;props.Data=Data}
    return r.fulfill({json:props});
  });
  for(const c of cards)c.Tags=[];
  await page.goto("about:blank");await page.goto(board);
  await open("自定义字段");
  const field=dialog.getByLabel("字段名称"),kind=dialog.getByLabel("字段类型"),options=dialog.getByLabel("选项",{exact:true});
  await field.fill("风险等级");
  await kind.selectOption("select");await options.fill("高，中，低");
  for(const k of ["text","multi","select"])await kind.selectOption(k);
  assert.equal(await field.inputValue(),"风险等级");
  assert.equal(await options.inputValue(),"高，中，低");
  await options.fill("高，中，高");await button("添加字段").click();
  await dialog.getByText("请删除重复或空白选项").waitFor();
  assert.ok(await options.evaluate(e=>document.activeElement===e));
  await options.fill("高，中，低");await button("添加字段").click();
  await dialog.getByText("已添加",{exact:true}).waitFor();
  assert.deepEqual(props.Data.Fields,[{Name:"风险等级",Kind:"select",Options:["高","中","低"]}]);
  await button("关闭").click();
  await open("标签管理");
  for(const name of ["待核对","已核对"]){
    await button("新建标签").click();
    await dialog.getByLabel("名称",{exact:true}).fill(name);
    await button("保存").click();
    await dialog.getByText("已创建标签「"+name+"」").waitFor();
    await dialog.getByLabel("筛选"+name).check();
  }
  await button("关闭").click();
  await page.getByText("#待核对",{exact:false}).first().waitFor();
  assert.equal(await page.locator(".cards .card").count(),0);
  await page.getByRole("button",{name:/清除筛选/}).first().click();
  await page.locator(".cards .card").first().waitFor();
  assert.ok(page.url().includes(project.ID));
  console.log("C4-03 and C4-04 field order, duplicate focus and filter recovery passed");
}

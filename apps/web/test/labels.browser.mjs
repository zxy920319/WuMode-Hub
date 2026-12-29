import assert from "node:assert/strict";

export async function checkLabels(page, project, cards) {
  const first = cards[0];
  const second = {...first, ID:crypto.randomUUID(), Key:"QT-002", Title:"第二项"};
  cards.push(second);
  const writes = [];
  await page.route("**/app/board/properties", r => r.fulfill({json:{
    Version:1, Data:{Labels:[{Name:"待校对",Color:"#487663"}], Fields:[], Values:{}},
  }}));
  await page.route("**/app/board/edit", r => {
    const edit = r.request().postDataJSON();
    writes.push(edit.ID);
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
    }
    console.log("Label selection passed",width);
  }
}

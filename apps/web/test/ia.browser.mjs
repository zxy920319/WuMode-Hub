import assert from "node:assert/strict";

export async function checkIA(page,projects,rows) {
  const url = "https://fixture.invalid/app/";
  const personal = [];
  const note = {ID:crypto.randomUUID(),Revision:2,Category:"note",Title:"海边声音",Body:"录音十秒",SavedAt:new Date().toISOString()};
  await page.route("**/owner/personal-memory", route => {
    const body = route.request().postDataJSON();
    personal.push(body);
    return route.fulfill({json:{Items:[note], Settings:{Mode:"off",Preferences:false,Revision:0}}});
  });
  const modal = page.locator("dialog.personal-memory[open]");
  const rail = page.locator(".next-rail .personal-shortcut");
  const more = page.locator(".next-bottom button");
  const closeMemory = async back => {
    await modal.getByText(note.Title).waitFor();
    assert.equal(await page.locator("dialog[open]").count(),1);
    if (back) await page.goBack();
    else await page.keyboard.press("Escape");
    await modal.waitFor({state:"detached"});
  };
  await page.goto(url+"#home");
  await rail.waitFor();
  assert.equal(personal.length,0);
  await rail.click();
  await closeMemory(false);
  await page.waitForSelector(".next-rail .personal-shortcut:focus");
  await page.locator(".personal-entry button").click();
  await closeMemory(true);
  await page.keyboard.press("Control+k");
  await page.locator(".next-finder input").fill("记忆");
  await page.keyboard.press("Enter");
  await closeMemory(false);
  for (const width of [390,320]) {
    await page.setViewportSize({width,height:700});
    assert.equal(await page.locator(".next-bottom > :nth-child(4)").getAttribute("data-dest"),"calendar");
    await more.click();
    await page.locator(".next-dialog .personal-shortcut").click();
    await closeMemory(true);
    await page.waitForSelector(".next-bottom button:focus");
    assert.ok(page.url().endsWith("#home"));
  }
  assert.ok(!personal.some(x=>x.Action==="save"));
  await page.setViewportSize({width:1366,height:768});
  const overview = url+"#board?project="+projects[0].ID+"&overview=1";
  await page.goto(overview);
  const resources = page.locator(".overview-resources");
  assert.equal(await resources.locator("a").getAttribute("href"),"#ideas?project="+projects[0].ID);
  await resources.getByText("项目知识库").click();
  await page.locator(".memory-dialog .mem").waitFor();
  await page.keyboard.press("Escape");
  await page.locator(".memory-dialog").waitFor({state:"detached"});
  await page.keyboard.press("Control+k");
  await page.locator(".next-finder input").fill("Memory");
  await page.getByRole("option",{name:"项目知识库"}).click();
  await page.locator(".memory-dialog .mem").waitFor();
  await page.keyboard.press("Escape");
  console.log("IA memory, keyboard, mobile back and focus OK");
}

import assert from "node:assert/strict";
import {join} from "node:path";
export async function check(page,projects){
  const paths=["#home","#board?project="+projects[0].ID,"#ideas","#calendar","#pending"];
  const old=process.env.WUMODE_OLD_PWA;
  assert.ok(old);
  const assets=async r=>{
    const f=r.request().url().split("/").pop()||"index.html";
    await r.fulfill({path:join(old,f.endsWith(".js")?"assets":"",f)});
  };
  const entry=/\/app\/(?:calendar\.css|calendar\.js|runtime\.js|g6\.js)?$/;
  const snapshot=async path=>{
    await page.goto("about:blank");await page.goto("https://fixture.invalid/app/"+path);
    const rail=page.locator(".hub-rail");
    await rail.locator("a").first().waitFor();
    if(path.startsWith("#board")){
      await page.locator('.project-board button[aria-label="菜单"]').click();
      await page.locator("#project-menu").getByText("项目设置",{exact:true}).waitFor();
    }
    const keys=await page.locator(".hub-rail a[href],#project-menu button").evaluateAll(els=>
      els.map(e=>e.hash?.split("?")[0]||e.innerText.trim()).filter(Boolean));
    if(await page.locator(".notice-bell:visible").count())keys.push("#notifications");
    return [...new Set(keys)];
  };
  for(const path of paths){
    await page.route(entry,assets);
    const before=await snapshot(path);
    await page.unroute(entry,assets);
    const after=await snapshot(path);
    const diff=before.filter(k=>!after.includes(k));
    console.log("N01",path,before.length,after.length,diff);
    for(const k of before.filter(k=>k.startsWith("#")))assert.ok(after.includes(k),k);
    if(path.startsWith("#board")){
      for(const label of ["项目知识库","WuMode Deck","项目与文档"])assert.ok(after.includes(label));
    }
  }
}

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
}

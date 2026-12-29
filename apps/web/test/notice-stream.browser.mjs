import assert from "node:assert/strict";

export async function checkNoticeStream(page,mobile) {
  await page.setViewportSize({width:mobile?390:1440,height:840});
  let state="off",reads=0,sockets=0,board;
  await page.routeWebSocket("**/app/board/stream",ws=>{board=ws;ws.send("sync")});
  const connected=Promise.withResolvers();
  await page.routeWebSocket("**/app/messenger/stream",ws=>{sockets++;ws.send("refresh");connected.resolve()});
  await page.route("**/app/messenger/active",r=>{
    reads++;
    return r.fulfill(state==="on"?{json:[]}:{status:503,headers:state==="off"?{"X-WuMode-Messenger":"disabled"}:{}});
  });
  await page.clock.install();
  await page.goto("https://fixture.invalid/app/#home");
  const bell=page.locator(".notice-bell:visible").first();
  await page.locator('.notice-bell[title*="通知未启用"]').first().waitFor();
  assert.ok(board);
  board.send("board");
  await page.clock.fastForward(35000);
  assert.equal(reads,1);
  assert.equal(sockets,0);
  const hidden=value=>page.evaluate(value=>{
    Object.defineProperty(document,"hidden",{configurable:true,value});
    document.dispatchEvent(new Event("visibilitychange"));
  },value);
  state="unknown";
  await hidden(true);
  await page.clock.fastForward(60000);
  assert.equal(reads,1);
  await hidden(false);
  await page.locator('.notice-bell[title*="通知暂不可用"]').first().waitFor();
  for (const delay of [3100,6100,12100]) {
    const response=page.waitForResponse("**/app/messenger/active");
    await page.clock.fastForward(delay);
    await response;
    await page.evaluate(()=>new Promise(resolve=>requestAnimationFrame(()=>resolve())));
  }
  await page.clock.fastForward(60000);
  assert.equal(reads,5);
  assert.equal(sockets,0);
  state="on";
  await bell.click();
  await connected.promise;
  await page.locator(".notice-drawer[open]").getByText("暂无通知").waitFor();
  assert.equal(sockets,1);
  state="off";
  await page.evaluate(()=>{
    const c=new BroadcastChannel("wumode-notice-preferences");
    c.postMessage("saved");
    c.close();
  });
  await page.locator('.notice-bell[title*="通知未启用"]').first().waitFor();
  const before=reads;
  assert.ok(await page.locator(".notice-drawer[open]").getByRole("button",{name:"历史"}).isDisabled());
  await page.clock.fastForward(35000);
  assert.equal(reads,before);
  assert.equal(sockets,1);
  console.log("Messenger idle, bounded retries, hidden, manual and configuration recovery passed",mobile);
}

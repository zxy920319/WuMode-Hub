import assert from "node:assert/strict";

// Both real browser fixtures use a disposable PostgreSQL schema. Intercept
// the response only after the actual handler has committed.
export async function checkCreateRecovery(page, previewToken) {
  const preview = Boolean(previewToken);
  const target = preview ? "/calendar/data" : "/app/data";
  const name = preview ? "Recovered web entry" : "Recovered PWA entry";
  const button = name => page.getByRole("button", { name, exact: true });
  const posts = [];
  const capture = r => {
    if (r.method() === "POST" && new URL(r.url()).pathname === target) posts.push(r.postDataJSON());
  };
  page.on("request", capture);
  const reopen = async () => {
    await page.reload();
    if (preview) {
      await page.getByLabel("Owner preview token").fill(previewToken);
      await button("Open calendar").click();
    }
    await button("Review draft").waitFor();
  };

  await page.locator("button.primary").first().click();
  await page.getByLabel("Title", {exact:true}).fill(name);
  await page.evaluate(() => {
    const original = Storage.prototype.setItem;
    Storage.prototype.setItem = function(key, value) {
      if (key.startsWith("wumode-calendar:")) throw new Error("quota");
      return original.call(this,key,value);
    };
    window.restoreStorage = () => { Storage.prototype.setItem = original; };
  });
  await button("Save").click();
  await page.getByText(/Unable to store the draft/).first().waitFor();
  assert.equal(posts.length,0);
  await page.evaluate(() => window.restoreStorage());
  await page.context().setOffline(true);
  await button("Save").click();
  await button("Review draft").waitFor();
  assert.equal(posts.length,0);
  await page.context().setOffline(false);
  await reopen();
  if (!preview) {
    const select=page.getByLabel("Calendar project");
    await select.waitFor();
    const ids=await select.locator("option").evaluateAll(rows=>rows.map(r=>r.value).filter(Boolean));
    const original=await page.evaluate(()=>JSON.parse(localStorage.getItem("wumode-calendar:"+sessionStorage.getItem("wumode-active-session"))).project);
    const other=ids.find(id=>id!==original);
    assert.ok(other);
    await select.selectOption(other);
    await button("Review draft in original project").waitFor();
    assert.equal(await page.getByText(name,{exact:false}).count(),0);
    await button("Review draft in original project").click();
  }
  await button("Review draft").click();
  assert.equal(await page.getByLabel("Title",{exact:true}).inputValue(),name);
  let receipt;
  await page.route("**"+target,async route=>{
    const response=await route.fetch();
    assert.equal(response.status(),204);
    receipt=response.headers()["x-wumode-entry"];
    assert.ok(receipt);
    await route.abort();
  },{times:1});
  await button("Save").click();
  await page.getByText(/Save not confirmed/).first().waitFor();
  assert.equal(posts.length,1);
  assert.ok(posts[0].RequestID);
  await reopen();
  await button("Review draft").click();
  const response=page.waitForResponse(r=>r.request().method()==="POST" && new URL(r.url()).pathname===target);
  await button("Save").click();
  assert.equal((await response).headers()["x-wumode-entry"],receipt);
  await button("Review draft").waitFor({state:"detached"});
  await page.getByRole("dialog").waitFor({state:"hidden"});
  assert.deepEqual(posts,[posts[0],posts[0]]);
  page.off("request",capture);
  console.log(target,"quota, offline create, reload, committed lost receipt and exact replay passed");
}

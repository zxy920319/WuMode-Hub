import {readFileSync} from "node:fs";
import {chromium} from "playwright-core";
import assert from "node:assert/strict";
const {url,project,review,name,value}=JSON.parse(readFileSync(0,"utf8"));
const browser=await chromium.launch({channel:"msedge",headless:true});
try {
 const context=await browser.newContext({locale:"zh-CN",ignoreHTTPSErrors:true,serviceWorkers:"block"});
 await context.addCookies([{name,value,url,secure:true,httpOnly:true}]);
 const page=await context.newPage();
 page.setDefaultTimeout(15000);
 page.on("dialog", d=>d.accept());
 page.on("pageerror", e=>console.error(e.name,e.message.slice(0,120)));
 const base=url+"/app/#board?project="+project;
 await page.goto(base+"&reviews=1&review="+review+"&revision=1");
 const excerpt=page.locator(".review-excerpt");
 await excerpt.locator("summary").click();
 for (const [field,text] of Object.entries({Title:"Recovery",Body:"browserreview497",Context:"retry timeout",Evidence:"run-42"}))
   await excerpt.locator('[name="'+field+'"]').fill(text);
 await excerpt.getByRole("button",{name:"定稿并共享"}).click();
 await excerpt.getByRole("status").waitFor();
 assert.equal(await excerpt.count(),1);
 assert.match(await excerpt.getByRole("status").innerText(),/已共享到项目记忆/);
 await page.goto(base);
 await page.reload();
 const memory=page.getByRole("button",{name:"Memory",exact:true});
 const menu=page.getByRole("button",{name:"菜单",exact:true});
 await menu.or(memory).first().waitFor();
 if(!await memory.first().isVisible())await menu.click();
 await memory.first().click();
 const tools=page.locator(".memory-dialog .pm-tools");
 await tools.getByRole("button",{name:"经验",exact:true}).click();
 await tools.getByRole("searchbox").fill("browserreview497");
 await tools.getByRole("button",{name:"搜索",exact:true}).click();
 await tools.getByText("browserreview497",{exact:false}).first().waitFor();
 const link=tools.getByRole("link",{name:/打开复盘原件/}).first();
 assert.ok((await link.getAttribute("href")).includes(review));
 const original=await Promise.all([context.waitForEvent("page"),link.click()]).then(r=>r[0]);
 await original.locator(".review-excerpt summary").waitFor({timeout:7500});
} finally {await browser.close()}

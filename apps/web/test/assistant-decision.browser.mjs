import { chromium } from "playwright-core";
import { build } from "vite";
import assert from "node:assert/strict";
import { fileURLToPath } from "node:url";

const root=fileURLToPath(new URL("../",import.meta.url));
const bundle=await build({root,configFile:false,logLevel:"error",plugins:[{
  name:"decision-fixture",
  resolveId(id){if(id==="fixture")return root+"src/fixture.tsx"},
  load(id){if(id.endsWith("fixture.tsx"))return `
    import {createRoot} from "react-dom/client";
    import {AssistantReview} from "./assistant-review";
    import {AssistantStatus} from "./assistant-status";
    createRoot(document.querySelector("main")).render(<><AssistantStatus project="p" csrf="test"/><AssistantReview project="p" ticket="t" csrf="test"/></>);
  `}
}],build:{write:false,rollupOptions:{input:"fixture"}}});
const browser=await chromium.launch({channel:"chrome",headless:true});
try{
 const page=await browser.newPage({locale:"zh-CN",viewport:{width:390,height:820}});
 page.setDefaultTimeout(4500);
 const dispatch={id:"dispatch",device:"computer",codexThread:"01901234-abcd-4567-89ab-0123456789ab",state:"needs_input",tests:"unverified",sequence:7,question:{text:"保留历史记录吗？",context:"旧记录仍在使用",options:["保留","删除"],recommended:"保留"}};
 const answers=[];
 page.on("pageerror",err=>console.error(err.message));
 await page.route("**/*",route=>{
   if(route.request().isNavigationRequest())return route.fulfill({contentType:"text/html",body:'<main></main><script type="module" src="/fixture.js"></script>'});
   if(route.request().url().endsWith("fixture.js"))return route.fulfill({contentType:"text/javascript",body:bundle.output.find(f=>f.type==="chunk").code});
   if(!route.request().url().endsWith("/owner/assistant"))return route.abort();
   const body=route.request().postDataJSON();
   const json={presence:[{project:"p",device:"computer",name:"Test",model:"Codex",online:true,needs:["WI-057"]}],list:[{deviceId:"computer",computer:"Office PC",development:true,available:true,model:"Codex"},{deviceId:"next",leaseId:"lease",computer:"Laptop",development:true,canTransfer:true,developmentAgents:["codex"],model:"Codex"}],history:{version:"v1",ticketVersion:5,reviews:[],dispatch}}[body.action];
   if(body.action==="transferDevelopment"){answers.push(body);dispatch.transferring=body.deviceId}
   if(body.action==="answerDevelopment"){answers.push(body);dispatch.state="answered"}
   if(body.action==="controlDevelopment"){answers.push(body);if(body.control==="removeBudget")dispatch.tokenBudget=0;else dispatch.state=body.control==="pause"?"paused":"resuming"}
   return route.fulfill({json:json??{}});
 });
 await page.goto("http://localhost/fixture");
 await page.getByText("保留历史记录吗？").waitFor();
 assert.equal(await page.getByText("在本机 Codex 打开会话").getAttribute("href"),"codex://threads/"+dispatch.codexThread);
 assert.match(await page.locator("main").textContent(),/Office PC/);
 assert.doesNotMatch(await page.locator("main").textContent(),/unverified|测试未核实/);
 assert.equal(await page.getByText("派发到电脑执行").count(),0);
 await page.getByRole("button",{name:"WuMode Deck · 需要你处理 · 1"}).click();
 assert.match(await page.getByRole("link",{name:/WI-057/}).getAttribute("href"),/ticket=WI-057/);
 await page.keyboard.press("Escape");
 await page.getByText("稍后处理").click();
 assert.equal(answers.length,0);
 await page.getByText("查看问题").click();
 const send=page.getByText("回答并继续");
 assert.equal(await send.isDisabled(),true);
 await page.getByText("保留 · 推荐").click();
 assert.equal(await page.locator("textarea").inputValue(),"保留");
 await page.locator("textarea").fill("保留，只隐藏入口");
 await send.click();
 await page.getByText(/回答已保存/).waitFor();
 assert.doesNotMatch(await page.locator("main").textContent(),/unverified|测试未核实/);
 assert.deepEqual(answers.map(a=>[a.requestId,a.sequence,a.ticketId,a.reply]),[["dispatch",7,"t","保留，只隐藏入口"]]);
 dispatch.state="running";
 dispatch.tokenBudget=5000;
 dispatch.events=[{action:"answer",text:"保留",at:new Date().toISOString()}];
 await page.reload();
 await page.getByText(/电脑已收到回答并继续/).waitFor();
 await page.getByText("本轮结束后暂停").click();
 await page.getByText("继续时调整预算").click();
 const cap=page.getByLabel("追加后的总上限");
 await cap.fill("4999");
 assert.equal(await page.getByRole("button",{name:"继续原任务"}).isDisabled(),true);
 await cap.fill("7200");
 await page.getByRole("button",{name:"继续原任务"}).click();
 await page.getByText("等待电脑恢复原任务").waitFor();
 assert.deepEqual(answers.slice(1).map(a=>[a.requestId,a.sequence,a.control]),[["dispatch",7,"pause"],["dispatch",7,"resume"]]);
 assert.equal(answers.at(-1).tokenBudget,7200);
 Object.assign(dispatch,{execution:"old",agent:"codex",state:"unknown",result:{checkpoint:{branch:"codex/test",head:"a".repeat(40),local:2}}});
 await page.reload();
 await page.getByText(/等待原电脑确认停止写入/).waitFor();
 assert.equal(await page.getByText("换一台电脑继续").count(),0);
 dispatch.state="paused";
 await page.reload();
 const release=page.getByRole("button",{name:"解除派发上限，保持暂停"});
 await release.waitFor();
 assert.equal(await page.getByText("换一台电脑继续").count(),0);
 page.once("dialog", d=>d.accept());
 await release.click();
 await page.getByText("换一台电脑继续").waitFor();
 assert.equal(answers.at(-1).control,"removeBudget");
 assert.equal(answers.at(-1).execution,"old");
 await page.getByText("换一台电脑继续").click();
 await page.getByText(/留在原电脑的未提交变更 · 2/).waitFor();
 await page.getByLabel("接手电脑").selectOption("next.lease");
 await page.getByLabel("交接说明").fill("核对保存行为");
 page.once("dialog", d=>d.accept());
 await page.getByRole("button",{name:"确认交接"}).click();
 await page.getByText(/等待目标电脑核对工作树/).waitFor();
 const moved=answers.at(-1);
 assert.deepEqual([moved.dispatch,moved.execution,moved.sequence,moved.deviceId,moved.leaseId,moved.reply],["dispatch","old",7,"next","lease","核对保存行为"]);
 console.log("Assistant decision browser flow passed");
}finally{await browser.close()}

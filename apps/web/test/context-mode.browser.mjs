import { chromium } from "playwright-core";
import { build } from "vite";
import assert from "node:assert/strict";
import { fileURLToPath } from "node:url";

const root=fileURLToPath(new URL("../",import.meta.url));
const bundle=await build({root,configFile:false,logLevel:"error",plugins:[{
  name:"mode-fixture",
  resolveId(id){if(id==="fixture")return root+"src/fixture.tsx"},
  load(id){if(id.endsWith("fixture.tsx"))return `
    import {createRoot} from "react-dom/client";
    import {AssistantReview} from "./assistant-review";

    createRoot(document.querySelector("main")).render(<><AssistantReview project="p" ticket="t" csrf="test"/></>);
  `}
}],build:{write:false,rollupOptions:{input:"fixture"}}});
const browser=await chromium.launch({channel:"chrome",headless:true});
try{
 const page=await browser.newPage({locale:"zh-CN",viewport:{width:390,height:820}});
 page.setDefaultTimeout(4500);
 const writes=[];
 let dispatch=null;
 let reviews=[];
 const caps={"review.local.clean":"v1","review.local.normal":"v1","review.local.native":"v1","develop.codex.normal":"v1","develop.codex.native":"v1"};
 let devices=[{deviceId:"computer",leaseId:"lease",computer:"Office",development:true,developmentAgents:["codex","dsh"],available:true,model:"Local",context_modes:caps}];
 await page.route("**/*",route=>{
   if(route.request().isNavigationRequest())return route.fulfill({contentType:"text/html",body:'<main></main><script type="module" src="/fixture.js"></script>'});
   if(route.request().url().endsWith("fixture.js"))return route.fulfill({contentType:"text/javascript",body:bundle.output.find(f=>f.type==="chunk").code});
   if(!route.request().url().endsWith("/owner/assistant"))return route.abort();
   const body=route.request().postDataJSON();
   if(body.action==="review"||body.action==="develop"){
     writes.push(body);
     const receipt={context_binding:{mode:body.context_mode,version:"v1",compiled:body.context_mode==="normal"}};
     if(body.action==="review") reviews.push({...receipt,reviewId:body.requestId,deviceId:"computer",model:"Local",state:"done",version:"snap",effective_mode:body.context_mode});
     else dispatch={...receipt,id:body.requestId,state:"queued",device:"computer",agent:body.agent};
   }
   return route.fulfill({json:({list:devices,history:{version:"snap",ticketVersion:5,ready:true,reviews,dispatch}})[body.action]??{}});
 });
 await page.goto("http://localhost/fixture");
 await page.getByLabel("已配对设备").selectOption("computer");
 const review=page.getByLabel("评审上下文模式");
 const send=page.getByRole("button",{name:"仅评审工单"});
 assert.equal(await review.inputValue(),"snapshot");
 await review.focus();
 await page.keyboard.press("ArrowDown");
 assert.equal(await review.inputValue(),"clean");
 assert.ok(await send.isDisabled());
 const brief=page.getByLabel("独立评审材料");
 await brief.fill("neutral");
 await review.selectOption("normal");
 await review.selectOption("clean");
 assert.equal(await brief.inputValue(),"neutral");
 for(const mode of ["clean","normal","native"]){
   await review.selectOption(mode);
   await send.click();
   await page.getByText("已生效 "+mode,{exact:false}).first().waitFor({state:"attached"});
   assert.equal(writes.at(-1).context_mode,mode);
   assert.equal(writes.at(-1).clean_brief,mode==="clean"?"neutral":undefined);
 }
 const agent=page.getByLabel("开发 Agent");
 await agent.selectOption("codex");
 const dev=page.getByLabel("开发上下文模式");
 await dev.selectOption("native");
 await agent.selectOption("dsh");
 const run=page.getByRole("button",{name:"派发到电脑执行"});
 assert.ok(await run.isDisabled());
 await agent.selectOption("codex");
 assert.equal(await dev.inputValue(),"native");
 await run.click();
 await page.getByText(/暂未确认生效/).waitFor();
 assert.equal(writes.length,4);
 assert.equal(writes.at(-1).context_mode,"native");
 console.log("Context Mode · 390px, keyboard, restricted tools, draft retention and receipts passed");
}finally{await browser.close()}

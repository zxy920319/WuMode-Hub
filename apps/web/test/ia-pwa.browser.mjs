// Two actual shell builds, one isolated loopback origin. No application server.
import {strict as assert} from "node:assert";
import {createServer} from "node:http";
import {readFileSync} from "node:fs";
import {join} from "node:path";
import {fileURLToPath} from "node:url";
import {createHash} from "node:crypto";
import {chromium} from "playwright-core";

const previous = process.env.WUMODE_OLD_PWA;
assert.ok(previous,"Set WUMODE_OLD_PWA to the previous calendar-dist directory");
const current = fileURLToPath(new URL("../calendar-dist/",import.meta.url));
const sha=dir=>createHash("sha256").update(readFileSync(join(dir,"assets/calendar.js"))).digest("hex");
assert.notEqual(sha(previous),sha(current));
const files=new Map(["index.html","calendar.js","runtime.js","g6.js","calendar.css","sw.js","192.png","512.png","manifest.webmanifest"]
  .map(name=>["/app/"+(name==="index.html"?"":name),name]));
const mime={html:"text/html",js:"text/javascript",css:"text/css",png:"image/png",webmanifest:"application/manifest+json"};
const project={ID:crypto.randomUUID(),Name:"Upgrade demo"};
const rows=[], attempts=[];
let version=previous;
let note,notebook;
const server=createServer(async(req,res)=>{
  const path=new URL(req.url,"http://127.0.0.1").pathname;
  res.setHeader("cache-control","no-store");
  if (files.has(path)) {
    const file=files.get(path);
    res.setHeader("content-type",mime[file.split(".").at(-1)]);
    const asset=file.endsWith(".js") && file!=="sw.js" ? "assets/"+file : file;
    return res.end(readFileSync(join(version,asset)));
  }
  res.setHeader("content-type","application/json");
  const reply=obj=>res.end(JSON.stringify(obj));
  if(path==="/owner/sessions")return reply({current:"fixture",csrf:"test",calendar:true,sessions:[],notebook});
  if(path==="/owner/setup")return reply({has_projects:true,preferences:{version:0}});
  if(path==="/owner/personal-memory"){
    let data="";
    for await(const part of req)data+=part;
    const input=JSON.parse(data);
    if(input.Action==="save"){
      if(input.Revision!==(note?.Revision||0)){res.statusCode=409;return reply({})}
      note={...input,Revision:input.Revision+1,SavedAt:new Date().toISOString()};
      return reply(note);
    }
    if(input.Action==="note_titles")return reply([]);
    return reply({Groups:input.Action==="notebook_list"?[]:undefined,Items:note?[note]:[],Settings:{Mode:"off",Preferences:false,Revision:0}});
  }
  if(path==="/app/board" && req.method==="POST") {
    let body="";
    for await(const part of req)body+=part;
    const input=JSON.parse(body);
    attempts.push(input);
    // Browser transport retries may precede the unknown-result prompt.
    if(!rows.some(row=>row.ID===input.ID))rows.push({...input,State:"todo",Due:"",Key:"FIX-1",Activity:[],Tags:[],Evidence:[],Criteria:[],Specs:[],Dependencies:[]});
    return res.destroy(); // accepted once, lost receipt
  }
  if(path==="/app/board")return reply([project]);
  if(path.startsWith("/app/board/home/"))return reply([{...project,Cards:rows}]);
  if(path==="/app/board/"+project.ID)return reply(rows);
  if(path.startsWith("/app/board/"+project.ID+"/"))return reply(rows.filter(x=>path.endsWith(x.ID)));
  return reply([]);
});
await new Promise(resolve=>server.listen(0,"127.0.0.1",resolve));
const browser=await chromium.launch({channel:process.platform==="win32"?"msedge":"chrome"});
try {
  const context=await browser.newContext({locale:"zh-CN"});
  context.setDefaultTimeout(6000);
  const base="http://127.0.0.1:"+server.address().port+"/app/#home";
  if(process.env.WUMODE_M1_PWA){
    const isolated=await browser.newContext({locale:"zh-CN",serviceWorkers:"block"});
    isolated.setDefaultTimeout(6000);
    notebook="write";
    version=process.env.WUMODE_M1_PWA;
    const earlier=await isolated.newPage();
    await earlier.goto(base);
    await earlier.locator(".personal-entry button").waitFor();
    version=current;
    notebook=undefined;
    const newer=await isolated.newPage();
    await newer.goto(base);
    await newer.getByText("写笔记",{exact:true}).click();
    const modal=p=>p.locator("dialog.personal-memory[open]");
    await modal(newer).locator("textarea").fill("兼容笔记\n原文");
    await modal(newer).getByLabel(/来源/).fill("书摘");
    await modal(newer).getByText("保存笔记").click();
    await modal(newer).getByText("兼容笔记",{exact:true}).waitFor();
    assert.equal(await modal(newer).locator(".notebook-panel").count(),0);
    await modal(newer).getByText("编辑",{exact:true}).first().click();
    await modal(newer).locator("textarea").fill("并发草稿");
    await earlier.locator(".personal-entry button").click();
    await modal(earlier).getByText("编辑",{exact:true}).first().click();
    assert.equal(await modal(earlier).locator("textarea").inputValue(),note.Body);
    await modal(earlier).locator("textarea").fill("旧版编辑");
    await modal(earlier).getByText("保存笔记").click();
    await modal(earlier).getByText("旧版编辑",{exact:true}).waitFor();
    assert.deepEqual([note.Revision,note.Title,note.Origin],[2,"兼容笔记","书摘"]);
    await modal(newer).getByText("保存笔记").click();
    await modal(newer).getByText("旧版编辑",{exact:true}).waitFor();
    assert.equal(await modal(newer).locator("textarea").inputValue(),"并发草稿");
    await modal(newer).getByText(/保留草稿，基于此版本/).click();
    assert.equal(note.Revision,2);
    await modal(newer).getByText("保存笔记").click();
    await modal(newer).getByText("并发草稿",{exact:true}).waitFor();
    assert.equal(note.Revision,3);
    await newer.keyboard.press("Escape");
    await modal(newer).waitFor({state:"detached"});
    const card=key=>({ID:crypto.randomUUID(),Key:key,Title:key+" sample",State:"in_progress",Due:"",Activity:[],Tags:[],Evidence:[],Criteria:[],Specs:[],Dependencies:[]});
    const last=card("WU-21");
    rows.push(last);
    await newer.goto(base.split("#")[0]+"#board?project="+project.ID+"&ticket="+last.ID);
    await newer.locator(".task-reader[open]").waitFor();
    await newer.waitForFunction(()=>JSON.parse(localStorage.getItem("wu-recent:fixture")||"[]")[0]?.ticket);
    await newer.close();
    rows.unshift(card("WU-99"));
    const again=await isolated.newPage();
    await again.goto(base);
    const first=again.locator(".recent-visits a").first();
    assert.match(await first.innerText(),/WU-21/);
    await first.click();
    await again.locator(".task-reader[open]").waitFor();
    assert.ok(again.url().endsWith(last.ID));
    await isolated.close();
    rows.length=0;version=previous;
    console.log("Earlier shell edited newer note with original source. New tab recovered WU-21 before WU-99.");
  }
  const old=await context.newPage();
  const errors=[];
  context.on("weberror",e=>errors.push(e.error().message));
  // Both builds may have the same navigation. Verify the actual bundle.
  const loadShell=async(page,dir)=>{
    const [response]=await Promise.all([page.waitForResponse(r=>new URL(r.url()).pathname==="/app/calendar.js"),page.goto(base)]);
    assert.equal(createHash("sha256").update(await response.body()).digest("hex"),sha(dir));
  };
  await loadShell(old,previous);
  const field=p=>p.locator(".wh form input").first();
  await field(old).fill("旧页草稿");
  await old.waitForFunction(()=>!!navigator.serviceWorker.controller);
  const pending=await context.newPage();
  await pending.goto(base);
  await field(pending).fill("旧页已发");
  await pending.locator(".wh form select").first().selectOption(project.ID);
  await pending.getByRole("button",{name:"添加",exact:true}).click();
  await pending.getByText(/保存结果未知/).waitFor();
  assert.equal(rows.length,1);
  const id=rows[0].ID;
  const before=attempts.length;
  version=current;
  const fresh=await context.newPage();
  await loadShell(fresh,current);
  await fresh.locator(".next-rail .personal-shortcut").waitFor();
  await old.bringToFront();
  await context.setOffline(true);
  await old.getByText(/离线 · 内容可能已过期/).waitFor();
  assert.equal(await field(old).inputValue(),"旧页草稿");
  await context.setOffline(false);
  await old.reload();
  await old.locator(".next-rail .personal-shortcut").waitFor();
  assert.equal(await field(old).inputValue(),"旧页草稿");
  await pending.bringToFront();
  await pending.reload();
  await pending.locator(".next-rail .personal-shortcut").waitFor();
  assert.equal(await field(pending).inputValue(),"旧页已发");
  assert.equal(await pending.evaluate(()=>JSON.parse(sessionStorage.getItem("wumode-draft::fixture:home")).pending),id);
  await pending.locator(".wh form").getByRole("button",{name:"重试"}).click();
  await pending.getByText("已添加任务").waitFor();
  assert.equal(rows.length,1);
  assert.ok(id);
  assert.equal(attempts.length,before);
  for(const payload of attempts)assert.deepEqual(payload,attempts[0]);
  assert.equal(rows[0].Project,project.ID);
  assert.deepEqual(errors,[]);
  console.log("Old and current shell SHA256",sha(previous),sha(current),before,"transport attempts, offline draft and single write passed");
} finally {
  await browser.close();
  server.closeAllConnections();
  server.close();
}

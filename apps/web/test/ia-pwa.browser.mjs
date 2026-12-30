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
  if(path==="/owner/sessions")return reply({current:"fixture",csrf:"test",calendar:true,sessions:[]});
  if(path==="/owner/setup")return reply({has_projects:true,preferences:{version:0}});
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
  const old=await context.newPage();
  const errors=[];
  context.on("weberror",e=>errors.push(e.error().message));
  await old.goto(base);
  const field=p=>p.locator(".wh form input").first();
  await field(old).fill("旧页草稿");
  await old.waitForFunction(()=>!!navigator.serviceWorker.controller);
  assert.equal(await old.locator(".personal-shortcut").count(),0);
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
  await fresh.goto(base);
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
  assert.equal(await pending.evaluate(()=>JSON.parse(sessionStorage.getItem("witchup-draft::fixture:home")).pending),id);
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

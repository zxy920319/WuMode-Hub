import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import vm from "node:vm";

test("push with no Hub window displays count only and click opens the inbox",async()=>{
 const code=readFileSync(new URL("../src/app-sw.js",import.meta.url),"utf8");
 const listeners={};let popup,opened,finished;
 const self={navigator:{language:"zh"},addEventListener:(name,fn)=>listeners[name]=fn,
 registration:{showNotification:async(name,options)=>popup={name,...options}},
 clients:{matchAll:async()=>[],openWindow:async url=>opened=url}};
 vm.runInNewContext(code.slice(code.indexOf("// Only a count"),code.indexOf("const cacheName")),{self,URL});
 const waitUntil=p=>finished=p;
 listeners.push({data:{json:()=>({count:2,title:"private text"})},waitUntil});
 await finished;
 assert.equal(popup.name,"WuMode Hub");
 assert.equal(popup.tag,undefined);
 assert.equal(popup.body,"有 2 条新通知");
 listeners.message({data:{kind:"language",language:"en"},waitUntil});
 await finished;
 listeners.push({data:{json:()=>({count:3,body:"sensitive"})},waitUntil});
 await finished;
 assert.equal(popup.body,"3 new notifications");
 assert.equal(popup.tag,undefined);
 listeners.notificationclick({notification:{close(){}},waitUntil});
 await finished;assert.equal(opened,"/app/#notifications");
 // Only the active workspace may receive the inbox message during an upgrade.
 const calls=[];
 const tab=path=>({
   url:"https://fixture.invalid"+path,
   focus:async()=>calls.push(path),
   postMessage:msg=>calls.push(msg),
 });
 const old=tab("/app/classic/");
 self.clients.matchAll=async()=>[old,tab("/app/#board")];
 opened=undefined;
 listeners.notificationclick({notification:{close(){}},waitUntil});
 await finished;
 assert.deepEqual(calls,["/app/#board","witchup-inbox"]);
 assert.equal(opened,undefined);
 self.clients.matchAll=async()=>[old];
 listeners.notificationclick({notification:{close(){}},waitUntil});
 await finished;
 assert.equal(opened,"/app/#notifications");
 assert.equal(calls.length,2);
});

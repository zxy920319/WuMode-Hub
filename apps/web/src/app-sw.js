import { registerRoute } from "workbox-routing";
import { NetworkFirst } from "workbox-strategies";

// Only public, build-time assets. Session, feed and calendar requests never match.
const shell = [
  "/app/",
  "/app/calendar.js",
  "/app/runtime.js",
  "/app/calendar.css",
  "/app/192.png",
  "/app/512.png",
  "/app/manifest.webmanifest",
];
// Only a count is delivered. Never put ticket content on the lock screen.
const preference="wumode-language";
let preferred;
self.addEventListener("message",event=>{
  const lang=event.data?.language;
  if(event.data?.kind!=="language" || !["zh","en"].includes(lang))return;
  preferred=lang;
  event.waitUntil((async()=>{
    try{await (await caches.open(preference)).put("/app/language",new Response(lang))}catch{}
  })());
});
self.addEventListener("push", event => {
  event.waitUntil((async()=>{
    let count=1;
    try{
      const n=event.data?.json()?.count;
      if(Number.isSafeInteger(n) && n>0)count=n;
    }catch{}
    if(!preferred){
      try{preferred=await (await (await caches.open(preference)).match("/app/language"))?.text()}catch{}
    }
    const zh=(preferred || self.navigator.language).startsWith("zh");
    // Omit tag: distinct deliveries must not replace each other.
    await self.registration.showNotification("WuMode Hub", {
      lang:zh?"zh-CN":"en", body:zh ? "有 "+count+" 条新通知" : count+" new notification"+(count===1?"":"s"),
      icon:"/app/192.png"
    });
  })());
});
self.addEventListener("notificationclick", event => {
  event.notification.close();
  event.waitUntil((async()=>{
    const tabs=await self.clients.matchAll({type:"window"});
    const tab=tabs.find(c=>new URL(c.url).pathname === "/app/");
    if(tab){await tab.focus();tab.postMessage("wumode-inbox");return}
    await self.clients.openWindow("/app/#notifications");
  })());
});
const cacheName = "wumode-shell-v2";
self.addEventListener("install", (event) => {
  event.waitUntil(caches.open(cacheName).then((cache) => cache.addAll(shell)));
});
self.addEventListener("activate", (event) =>
  // Purge obsolete public pages before taking control. Never serve their contents.
  event.waitUntil(caches.delete("witchup-shell-v1").then(() => self.clients.claim())),
);
registerRoute(
  ({ url, sameOrigin }) =>
    sameOrigin && !url.search && shell.includes(url.pathname),
  new NetworkFirst({ cacheName }),
);

import { useEffect, useLayoutEffect, useRef, useSyncExternalStore } from "react";

type LinkState="connected"|"reconnecting"|"offline";
let link:LinkState="connected";
const watchers=new Set<()=>void>();
function update(value:LinkState){
  if(link===value)return;
  link=value;watchers.forEach(fn=>fn());
}
export function useConnection(){
  return useSyncExternalStore(subscribe,()=>link);
}
function subscribe(fn:()=>void){
  watchers.add(fn);return ()=>{watchers.delete(fn)};
}
type Listener = (domain: string) => void;
const listeners = new Set<Listener>();
let stop: (() => void) | undefined;
function connectHub() {
  let closed = false,
    socket: WebSocket | undefined,
    retry = 0,
    handshake = 0,
    delay = 1000,
    deltas = true, healthy = false;
  const emit = (domain: string) => {
    if (!document.hidden) listeners.forEach((fn) => fn(domain));
  };
  function retryLater() {
    if (closed) return;
    healthy = false;
    update(navigator.onLine?"reconnecting":"offline");
    clearTimeout(retry);
    clearTimeout(handshake);
    retry = window.setTimeout(connect, delay + Math.random() * 500);
    delay = Math.min(delay * 2, 30000);
  }
  function connect() {
    if(closed || (socket && socket.readyState<2))return;
    clearTimeout(retry);
    clearTimeout(handshake);
    if(!navigator.onLine || !window.WebSocket){update(navigator.onLine?"reconnecting":"offline");return}
    try {
      const ws = new WebSocket(
        (location.protocol === "https:" ? "wss://" : "ws://") +
          location.host +
          "/app/board/stream",
        deltas ? ["wumode.due.v1"] : [],
      );
      socket = ws;
      handshake = window.setTimeout(() => ws.close(), 12000);
      ws.onmessage = (e) => {
        if (closed || ws!==socket) return;
        if (e.data === "sync") {
          healthy = true;update("connected");
          delay = 1000;
          clearTimeout(handshake);
        }
        if (healthy) emit(e.data);
      };
      ws.onclose = () => {
        if (socket !== ws) return;
        if (!healthy) deltas = false; // old servers do not negotiate a protocol
        retryLater();
      };
    } catch {
      retryLater();
    }
  }
  const recover = () => {
    if (!document.hidden && navigator.onLine) {
      emit("sync");
      if (!socket || socket.readyState>=2) {
        clearTimeout(retry);
        connect();
      }
    }
  };
  const offline=()=>{healthy=false;update("offline");socket?.close();clearTimeout(retry)};
  document.addEventListener("visibilitychange", recover);
  window.addEventListener("offline",offline);
  window.addEventListener("pageshow", recover);
  window.addEventListener("online", recover);
  connect();
  const fallback = setInterval(() => {
    if (!healthy) emit("sync");
  }, 15000);
  return () => {
    closed = true;
    socket?.close();
    clearTimeout(handshake);
    clearTimeout(retry);
    clearInterval(fallback);
    document.removeEventListener("visibilitychange", recover);
    window.removeEventListener("offline",offline);
    window.removeEventListener("pageshow", recover);
    window.removeEventListener("online", recover);
  };
}

// Coalesce bursts. A paused view keeps one pending refresh until interaction ends.
export function useLive(
  domains: string,
  refresh: (delta?: string) => void,
  paused = false,
  enabled = true,
  acceptDue = false,
) {
  const latest = useRef({ refresh, paused });
  const pending = useRef(false);
  useLayoutEffect(() => {
    latest.current = { refresh, paused };
    if (enabled && !paused && pending.current) {
      pending.current = false;
      refresh();
    }
  });
  useEffect(() => {
    if (!enabled) return;
    let timer = 0;
    let delta: string | undefined;
    const listen: Listener = (domain) => {
      const due = domain.startsWith("due:");
      if (domain !== "sync" && !domains.split(" ").includes(due ? "board" : domain)) return;
      // Only a single, uninterrupted event can advance a local cursor.
      delta = acceptDue && !timer && due && !latest.current.paused ? domain : undefined;
      if (timer) return;
      timer = window.setTimeout(() => {
        timer = 0;
        if (latest.current.paused) pending.current = true;
        else latest.current.refresh(delta);
      }, delta ? 16 : 150);
    };
    listeners.add(listen);
    stop ??= connectHub();
    return () => {
      clearTimeout(timer);
      pending.current = false;
      listeners.delete(listen);
      if (!listeners.size) {
        stop?.();
        stop = undefined;
      }
    };
  }, [domains, enabled, acceptDue]);
}

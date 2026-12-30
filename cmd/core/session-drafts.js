// Shared by the server-rendered owner page and the bundled PWA.
if (typeof window !== "undefined") window.witchupDrafts = (() => {
  const marker = "witchup-active-session";
  const calendar = id => "witchup-calendar:" + id;
  let active = "";
  try { active = sessionStorage.getItem(marker) || ""; } catch {}
  function inspect(id, remove = false) {
    if (!id) return false;
    let found = false;
    try {
      for (const key of Object.keys(sessionStorage)) {
        const legacy = key === "witchup-editor" || key === "witchup-board-draft";
        if (legacy) {
          try {
            const item = JSON.parse(sessionStorage.getItem(key));
            if ((item?.sessionID || item?.session) !== id) continue;
          } catch { continue; }
        } else if (!key.startsWith("witchup-draft::" + id + ":")) continue;
        found = true;
        if (remove) sessionStorage.removeItem(key);
      }
      if (remove) sessionStorage.removeItem("wu-recent:" + id);
      if (remove) sessionStorage.removeItem("wu-finder:" + id);
    } catch {}
    try {
      if (remove) localStorage.removeItem("wu-recent:" + id);
      if (localStorage.getItem(calendar(id)) !== null) {
        found = true;
        if (remove) localStorage.removeItem(calendar(id));
      }
      const old = JSON.parse(localStorage.getItem("witchup-draft"));
      if (old?.session === id) {
        found = true;
        if (remove) localStorage.removeItem("witchup-draft");
      }
    } catch {}
    return found;
  }
  let channel;
  try { channel = new BroadcastChannel("witchup-session"); } catch {}
  let onEnd;
  function clear(id = active, notify = true) {
    if (!id) return;
    inspect(id, true);
    if (active === id) {
      active = "";
      try { sessionStorage.removeItem(marker); } catch {}
    }
    if (notify) channel?.postMessage({ type: "logout", id });
  }
  if (channel) channel.onmessage = ({ data }) => {
    if (!data?.id) return;
    if (data.type === "probe" && inspect(data.id))
      channel.postMessage({ type: "draft", id: data.id, nonce: data.nonce });
    if (data.type === "logout") {
      const current = active === data.id;
      clear(data.id, false);
      if (current) onEnd?.();
    }
  };
  return {
    calendar, clear,
    async expired() {
      try {
        const res = await fetch("/owner/sessions", {cache: "no-store", redirect: "error"});
        return res.status === 401;
      } catch { return false; }
    },
    expire(id) {
      const current = active === id;
      clear(id);
      if (current) onEnd?.();
    },
    current: () => active,
    track(id, callback) {
      active = id;
      onEnd = callback;
      try { sessionStorage.setItem(marker, id); } catch {}
    },
    async hasDraft(id) {
      if (inspect(id)) return true;
      if (!channel) return false;
      const nonce = crypto.randomUUID();
      return new Promise(resolve => {
        const finish = value => {
          channel.removeEventListener("message", receive);
          clearTimeout(timer);
          resolve(value);
        };
        const receive = ({ data }) => {
          if (data?.type === "draft" && data.id === id && data.nonce === nonce) finish(true);
        };
        const timer = setTimeout(() => finish(inspect(id)), 250);
        channel.addEventListener("message", receive);
        channel.postMessage({ type: "probe", id, nonce });
      });
    }
  };
})();

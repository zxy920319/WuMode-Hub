// Hub supplies an authenticated JSON request function. Never persist bearer tokens here.
export function mountCentre(root, request, onCount = () => {}) {
  const panel = document.createElement("section");
  panel.className = "wumode-centre";
  panel.innerHTML = `
    <header><h2>Notifications</h2><output aria-live="polite"></output></header>
    <nav aria-label="Notification views">
      <button aria-pressed="true">Active</button>
      <button aria-pressed="false">History</button>
    </nav>
    <p role="status"></p><div class="items"></div>
    <details><summary>Delivery settings</summary><form>
      <fieldset><legend>Channels</legend></fieldset>
      <button>Save settings</button>
    </form></details>`;
  root.replaceChildren(panel);
  const el = selector => panel.querySelector(selector);
  const tabs = [...panel.querySelectorAll("nav button")];
  const channels = {mirror:"Mirror",phone:"Phone",ha:"Home Assistant",wake:"Wake display",desktop:"Desktop"};
  const inputs = {};
  for (const [channel, label] of Object.entries(channels)) {
    const field = document.createElement("label");
    const box = document.createElement("input");
    box.type = "checkbox";
    inputs[channel] = box;
    field.append(box, " " + label);
    el("fieldset").append(field);
  }
  let history = false, generation = 0, dirty = false, disposed = false;
  const shown = new Map();
  function desktop(items) {
    const live = new Set(items.map(n => n.id));
    for (const [id, entry] of shown) {
      if (!live.has(id)) {
        entry.popup.close();
        shown.delete(id);
      }
    }
    if (globalThis.Notification?.permission !== "granted") return;
    for (const n of items) {
      if (shown.get(n.id)?.revision === n.revision || Date.parse(n.expires_at) <= Date.now()) continue;
      const popup = new Notification(n.title, {body:n.message,tag:"wumode_"+n.id});
      shown.set(n.id, {revision:n.revision,popup});
    }
  }
  function card(n) {
    const article = document.createElement("article");
    const title = document.createElement("h3");
    title.textContent = n.title;
    const message = document.createElement("p");
    message.textContent = n.message;
    const detail = document.createElement("small");
    detail.textContent = [n.source,n.outcome || (n.dismissed ? "Dismissed" : n.acknowledged ? "Acknowledged" : n.state)].join(" · ");
    article.append(title,message,detail);
    function button(label, action, choice) {
      const b = document.createElement("button");
      b.textContent = label;
      b.onclick = async () => {
        b.disabled = true;
        try {
          await request("state",{id:n.id,revision:n.revision,action,choice});
          await refresh();
        } catch {
          await refresh();
          el("[role=status]").textContent = "Could not confirm the change. Check the latest status.";
          b.disabled = false;
        }
      };
      article.append(b);
    }
    if (!history) {
      if (!n.read) button("Mark read","read");
      if (!n.acknowledged) button("Acknowledge","acknowledged");
      button("Dismiss","dismissed");
      for (const option of n.actions) button(option.label,"respond",option.id);
    }
    return article;
  }
  async function refresh() {
    const seq = ++generation;
    try {
      const [active,prefs,alerts,archive] = await Promise.all([
        request("active"),request("preferences"),request("desktop"),history ? request("history") : null
      ]);
      if (disposed || generation !== seq) return;
      const unread = active.filter(n => !n.read).length;
      el("output").textContent = unread + " unread";
      onCount(unread);
      if (!dirty) for (const [key, box] of Object.entries(inputs)) {
        box.checked = prefs.channels ? prefs.channels.includes(key) : key !== "desktop";
      }
      const notices = archive || active;
      el(".items").replaceChildren(...notices.map(card));
      el("[role=status]").textContent = notices.length ? "" : history ? "No history yet." : "No active notifications.";
      desktop(alerts);
    } catch {
      if (disposed || generation !== seq) return;
      el(".items").replaceChildren();
      el("output").textContent = "";
      desktop([]);
      el("[role=status]").textContent = "Notifications unavailable. Retrying…";
    }
  }
  tabs.forEach((tab,i) => tab.onclick = () => {
    history = i === 1;
    tabs.forEach(t => t.setAttribute("aria-pressed",String(t === tab)));
    refresh();
  });
  el("form").onchange = () => { dirty = true; };
  el("form").onsubmit = async e => {
    e.preventDefault();
    try {
      if (inputs.desktop.checked && globalThis.Notification?.permission !== "granted") {
        if (await globalThis.Notification?.requestPermission() !== "granted") {
          inputs.desktop.checked = false;
          el("[role=status]").textContent = "Desktop permission unavailable. Save again to apply other changes.";
          return;
        }
      }
      const prefs = await request("preferences");
      await request("preferences",{...prefs,channels:Object.keys(inputs).filter(k => inputs[k].checked)});
      dirty = false;
      await refresh();
      el("details").open = false;
    } catch { el("[role=status]").textContent = "Settings could not be saved."; }
  };
  const timer = setInterval(refresh,30000);
  window.addEventListener("online",refresh);
  refresh();
  return { refresh, destroy() {
    disposed = true;
    clearInterval(timer);
    window.removeEventListener("online",refresh);
    desktop([]);
    panel.remove();
  }};
}

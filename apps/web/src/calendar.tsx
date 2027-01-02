import { useEffect, useLayoutEffect, useState } from "react";
import { createRoot } from "react-dom/client";
import "../../../cmd/core/session-drafts.js";
import "../../../cmd/core/dialog-dismiss.js";
import "./dialog-lock";
import "../../../cmd/core/hub.css";
import "./calendar.css";
import "./schedule.css";
import "./workspace.css";
import { AutomationCenter } from "./automation-center";
import { Draft, Session, localToday } from "./calendar-entry";
import { CalendarWorkspace } from "./calendar-workspace";
import { Home } from "./home";
import { Ideas } from "./ideas";
import { OwnerBoard } from "./owner-board.js";
import { PersonalAccess } from "./personal-access";
import { Projects } from "./projects";
import { zh, t } from "./pwa-language";
import { Waza } from "./waza";
import { readSetup } from "./workspace-setup";

declare global {
  interface Window {
    wumodeDrafts: {
      current(): string;
      expire(id: string): void;
      expired(): Promise<boolean>;
      track(id: string, callback: () => void): void;
      clear(id?: string): void;
      calendar(id: string): string;
    };
  }
}

const installed = location.pathname === "/app/";
if (installed) document.documentElement.classList.add("hub-next", "app-installed");

document.documentElement.lang = zh ? "zh-CN" : "en";
document.title = location.pathname.startsWith("/app/")
  ? "WuMode Hub"
  : t("Calendar", "日历") + " · WuMode Hub";

async function clearShell() {
  try {
    await caches.delete("wumode-shell-v2");
  } catch {
    /* The browser may not expose cache storage. */
  }
}

function AppShell() {
  const [today, setToday] = useState(localToday);
  useEffect(() => {
    let timer: number;
    function update() {
      clearTimeout(timer);
      setToday(localToday());
      const now = new Date();
      const next = new Date(now.getFullYear(), now.getMonth(), now.getDate() + 1);
      timer = window.setTimeout(update, next.getTime() - now.getTime() + 50);
    }
    update();
    document.addEventListener("visibilitychange", update);
    window.addEventListener("focus", update);
    return () => {
      clearTimeout(timer);
      document.removeEventListener("visibilitychange", update);
      window.removeEventListener("focus", update);
    };
  }, []);
  const [route, setRoute] = useState(location.hash);
  const pending = installed && route.split("?")[0] === "#pending";
  const home =
    installed &&
    (pending || !route || route === "#home" || route === "#notifications");
  const automation = installed && route.split("?")[0] === "#automation";
  const waza = installed && (route === "#waza" || automation);
  const ideas =
    installed && (route === "#ideas" || route.startsWith("#ideas?"));
  const catalog =
    installed &&
    (route === "#projects" || route === "#projects?settings=services");
  const onBoard =
    installed &&
    (route === "#board" ||
      route.startsWith("#board?") ||
      home ||
      catalog ||
      ideas ||
      waza);

  useLayoutEffect(() => {
    const page =
      home || ideas || waza
        ? "home-page"
        : onBoard
          ? "board-page"
          : "calendar-page";
    document.documentElement.classList.add(page);
    return () => document.documentElement.classList.remove(page);
  }, [home, ideas, waza, onBoard]);

  useEffect(() => {
    const change = (event: HashChangeEvent) => {
      if (
        location.hash === "#board?reviews=1" &&
        event.oldURL &&
        !new URL(event.oldURL).hash.startsWith("#board")
      )
        history.replaceState(
          { ...history.state, reviewReturn: true },
          "",
          location.href,
        );
      setRoute(location.hash);
    };
    window.addEventListener("hashchange", change);
    return () => window.removeEventListener("hashchange", change);
  }, []);

  const [token, login] = useState("");
  const [session, identify] = useState<Session | null>(null);
  const [offline, disconnect] = useState(false);
  const [denied, deny] = useState(false);
  const [defaultZone, setZone] = useState("");
  const [draft, keep] = useState<Draft | null>(null);
  const [error, warn] = useState("");

  useEffect(() => {
    if (!session || offline || catalog) return;
    const ctrl = new AbortController();
    const initial = location.hash;
    readSetup(ctrl.signal)
      .then(({ preferences, has_projects }) => {
        if (ctrl.signal.aborted) return;
        setZone(preferences.zone);
        if (
          !has_projects &&
          ["", "#home", "#board", "#calendar"].includes(initial) &&
          location.hash === initial &&
          !sessionStorage.getItem("wu-setup-seen:" + session.current)
        ) {
          sessionStorage.setItem("wu-setup-seen:" + session.current, "1");
          location.replace("#projects");
        }
        if (preferences.language && !localStorage.getItem("wumode-language"))
          localStorage.setItem("wumode-language", preferences.language);
      })
      .catch(() => {
        /* Keep the browser defaults if optional settings are unavailable. */
      });
    return () => ctrl.abort();
  }, [session, offline, catalog]);

  const drafts = window.wumodeDrafts;
  const draftKey = drafts.calendar(session?.current || "");

  async function endSession(confirmed = false, report = () => true) {
    if (!confirmed && !(await drafts.expired())) {
      if (report())
        warn(t("Access denied. Drafts kept.", "访问受限，草稿已保留。"));
      return;
    }
    drafts.clear(session?.current || drafts.current());
    await clearShell();
    // Keep the intended Hub route in the fragment, never in the login request.
    location.replace(
      "/owner/#return=" + encodeURIComponent(location.hash || "#home"),
    );
  }

  useEffect(() => {
    if (!installed) return;
    if ("serviceWorker" in navigator)
      navigator.serviceWorker
        .register("/app/sw.js")
        .then(() => navigator.serviceWorker.ready)
        .then((reg) =>
          reg.active?.postMessage({
            kind: "language",
            language: zh ? "zh" : "en",
          }),
        )
        .catch(() =>
          warn(t("Offline mode unavailable", "离线模式不可用")),
        );
    let retry: number | undefined;
    let delay = 800;
    let generation = 0;
    let request: AbortController | undefined;
    const down = () => {
      generation++;
      request?.abort();
      clearTimeout(retry);
      delay = 800;
      disconnect(true);
      retry = window.setTimeout(connect, delay);
    };
    let lastSession = "";
    async function connect() {
      const current = ++generation;
      clearTimeout(retry);
      request?.abort();
      request = new AbortController();
      try {
        const res = await fetch("/owner/sessions", {
          cache: "no-store",
          redirect: "error",
          signal: AbortSignal.any([
            request.signal,
            AbortSignal.timeout(10000),
          ]),
        });
        if (current !== generation) return;
        if (res.status === 401) return void endSession(true);
        if (res.status === 403) {
          disconnect(true);
          deny(true);
          return;
        }
        if (!res.ok) throw Error();
        const active: Session = await res.json();
        if (current !== generation) return;
        if (lastSession && lastSession !== active.current)
          return location.reload();
        lastSession = active.current;
        drafts.track(active.current, () => {
          void clearShell();
          location.replace("/owner/");
        });
        identify(active);
        try {
          const key = drafts.calendar(active.current);
          const saved = localStorage.getItem(key);
          if (saved) {
            const pendingDraft: Draft = JSON.parse(saved);
            if (pendingDraft.session === active.current) keep(pendingDraft);
          }
        } catch {
          warn(t("Draft storage unavailable", "草稿存储不可用"));
        }
        delay = 800;
        deny(false);
        disconnect(false);
      } catch {
        if (current !== generation) return;
        disconnect(true);
        retry = window.setTimeout(connect, delay);
        delay = Math.min(30000, delay * 2);
      }
    }
    const online = () => void connect();
    window.addEventListener("offline", down);
    window.addEventListener("online", online);
    // A loopback or LAN Hub can be reachable without internet access.
    void connect();
    return () => {
      generation++;
      request?.abort();
      clearTimeout(retry);
      window.removeEventListener("offline", down);
      window.removeEventListener("online", online);
    };
  }, []);

  if (installed && denied)
    return (
      <p role="alert">
        {t("Access denied. Check workspace permissions.", "访问受限，请核对工作区权限。")}{" "}
        <button onClick={() => location.reload()}>
          {t("Check access", "重新核对")}
        </button>
      </p>
    );
  if (installed && !session)
    return (
      <p role="status">
        {offline && (
          <button onClick={() => location.reload()}>
            {t("Retry", "重试")}
          </button>
        )}{" "}
        {offline
          ? t(
              "Hub unavailable. Reconnecting to recover drafts.",
              "暂时连不上 Hub，正在自动重连并恢复草稿。",
            )
          : t("Checking session…", "正在确认会话…")}
      </p>
    );

  return (
    <PersonalAccess
      zone={defaultZone}
      session={session?.current || ""}
      notebook={session?.notebook}
      key={session?.current}
      csrf={session?.csrf}
      offline={offline}
      logout={endSession}
    >
      {renderPage()}
    </PersonalAccess>
  );

  function renderPage() {
    if (session && automation)
      return (
        <AutomationCenter
          key={route + session.current}
          csrf={session.csrf}
          offline={offline}
          project={new URLSearchParams(route.split("?")[1]).get("project") || ""}
        />
      );
    if (session && waza)
      return (
        <Waza
          session={session.current}
          key={session.current}
          csrf={session.csrf}
          offline={offline}
        />
      );
    if (session && ideas)
      return (
        <Ideas
          key={session.current + route}
          session={session.current}
          csrf={session.csrf}
          offline={offline}
          initial={new URLSearchParams(route.split("?")[1]).get("project") || ""}
        />
      );
    if (session && catalog)
      return (
        <Projects
          key={session.current}
          session={session.current}
          csrf={session.csrf}
          offline={offline}
        />
      );
    if (session && home)
      return (
        <Home
          pendingPage={pending}
          key={session.current}
          session={session.current}
          csrf={session.csrf}
          offline={offline}
          logout={endSession}
          today={today}
        />
      );
    if (session && onBoard)
      return (
        <OwnerBoard
          sessionID={session.current}
          key={session.current}
          csrf={session.csrf}
          offline={offline}
          logout={endSession}
        />
      );
    if (!installed && !token)
      return (
        <form
          className="access"
          onSubmit={(e) => {
            e.preventDefault();
            warn("");
            login(String(new FormData(e.currentTarget).get("token")));
            e.currentTarget.reset();
          }}
        >
          <strong>WuMode Hub</strong>
          <h1>{t("Calendar", "日历")}</h1>
          <label>
            {t("Owner preview token", "预览访问令牌")}
            <input name="token" autoComplete="off" type="password" required />
          </label>
          {error && <p role="alert">{error}</p>}
          <button className="primary">{t("Open calendar", "打开日历")}</button>
        </form>
      );
    return (
      <CalendarWorkspace
        today={today}
        installed={installed}
        route={route}
        setRoute={setRoute}
        token={token}
        resetToken={() => login("")}
        session={session}
        offline={offline}
        defaultZone={defaultZone}
        endSession={endSession}
        draft={draft}
        keep={keep}
        draftKey={draftKey}
        error={error}
        warn={warn}
      />
    );
  }
}

createRoot(document.getElementById("calendar")!).render(<AppShell />);

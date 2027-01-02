import { useEffect, useLayoutEffect, useRef, useState } from "react";
import { boardRoute } from "./board-route";
import { Adopt, CalendarEditor } from "./calendar-editor";
import {
  Draft,
  Entry,
  Session,
  date,
  fresh,
  iso,
  keyOf,
  kinds,
  label,
  monday,
  occurrenceTime,
  shift,
  views,
} from "./calendar-entry";
import { HubIcon } from "./hub-icon";
import { HubRail } from "./hub-rail";
import { useLive } from "./live";
import { Install } from "./owner-board.js";
import { t } from "./pwa-language";

export function CalendarWorkspace({
  today,
  installed,
  route,
  setRoute,
  token,
  resetToken,
  session,
  offline,
  defaultZone,
  endSession,
  draft: appDraft,
  keep: keepAppDraft,
  draftKey: appDraftKey,
  error,
  warn,
}: {
  today: string;
  installed: boolean;
  route: string;
  setRoute: (next: string) => void;
  token: string;
  resetToken: () => void;
  session: Session | null;
  offline: boolean;
  defaultZone: string;
  endSession: (confirmed?: boolean, report?: () => boolean) => Promise<void>;
  draft: Draft | null;
  keep: (next: Draft | null) => void;
  draftKey: string;
  error: string;
  warn: (message: string) => void;
}) {
  function newEntry(day: string) {
    const row = fresh(day);
    return defaultZone ? { ...row, Zone: defaultZone } : row;
  }
  const [preview, inspectEntry] = useState<Entry>();
  // Resolve the complete window before fetching. On Back, never ask the new
  // project for the previous view's dates while waiting on a route effect.
  const params = new URLSearchParams(route.split("?")[1]);
  const targetDay = params.get("day") || "";
  const validDay =
    /^\d{4}-\d{2}-\d{2}$/.test(targetDay) &&
    Number.isFinite(date(targetDay).getTime()) &&
    iso(date(targetDay)) === targetDay;
  const day = validDay ? targetDay : today;
  const view = /^[0-3]$/.test(params.get("view") || "")
    ? Number(params.get("view"))
    : params.has("entry")
      ? 0
      : 1;
  const requestedFilter = params.get("filter");
  const filter =
    requestedFilter === "personal" || requestedFilter === "project"
      ? requestedFilter
      : "all";
  const [resolvedProject, resolveProject] = useState("");
  const source = useRef<HTMLElement | null>(null);
  const [entries, show] = useState<Entry[]>([]);
  const [edit, setEdit] = useState<Entry | null>(null);
  const editorRound = useRef(0);
  const revision = useRef(0);
  function open(row: Entry | null) {
    if (row && !preview) source.current = document.activeElement as HTMLElement | null;
    editorRound.current++;
    setEdit(row);
  }
  const [busy, wait] = useState(false);
  const [reload, refresh] = useState(0);
  const [loaded, setLoaded] = useState("");
  const [ticketQuery, searchTickets] = useState("");
  const unscheduled = useRef<HTMLDetailsElement>(null);
  const first =
    view === 3 ? monday(day.slice(0, 8) + "01") : view === 2 ? monday(day) : day;
  const days = Array.from({ length: [1, 14, 7, 42][view] }, (_, i) =>
    shift(first, i),
  );

  const jump = useRef<URLSearchParams | null>(null);
  useEffect(() => {
    jump.current = null;
    inspectEntry(undefined);
    if (!route.startsWith("#calendar")) return;
    open(null);
    if (params.has("entry") && validDay) jump.current = params;
  }, [route]);
  const requestedKey = params.get("project") || "";
  useEffect(() => {
    searchTickets("");
  }, [filter, requestedKey]);
  const projectKey = installed && /^[a-f0-9-]{36}$/i.test(requestedKey) ? requestedKey : "";
  const [updates, background] = useState(0);
  const [catalogUpdates, catalogRefresh] = useState(0);
  const watching = !!(installed && session && !offline);
  useLive("projects", () => catalogRefresh((v) => v + 1), !!edit || busy, watching);
  useLive(
    "calendar board projects",
    () => background((v) => v + 1),
    !!edit || busy,
    watching,
  );
  const [choices, projects] = useState<{ ID: string; Name: string }[]>([]);
  useEffect(() => {
    if (!installed || !session || offline) return;
    const c = new AbortController();
    fetch("/app/board", {
      cache: "no-store",
      redirect: "error",
      signal: c.signal,
    })
      .then((r) => {
        if (!r.ok) throw Error();
        return r.json();
      })
      .then((rows) => {
        if (!c.signal.aborted) projects(rows);
      })
      .catch(() => {});
    return () => c.abort();
  }, [session, offline, catalogUpdates]);
  useEffect(() => {
    open(null);
  }, [projectKey]);
  const ticketProject = projectKey || resolvedProject;
  // Preview has no Hub session. Restore only after authenticated project
  // resolution, within this tab. Never use the bearer token as a storage key.
  const [previewDraft, keepPreview] = useState<Draft | null>(null);
  const actor = installed ? session?.current : resolvedProject;
  const draftKey = installed ? appDraftKey : "wumode-calendar:preview:" + resolvedProject;
  const storage = () => installed ? localStorage : sessionStorage;
  const draft = installed ? appDraft : previewDraft;
  const keep = installed ? keepAppDraft : keepPreview;
  function persistDraft(pending: Draft) {
    const raw = JSON.stringify(pending);
    storage().setItem(draftKey, raw);
    if (storage().getItem(draftKey) !== raw) throw Error();
    keep(pending);
  }
  useEffect(() => {
    if (installed || !resolvedProject) return;
    try {
      const saved: Draft | null = JSON.parse(sessionStorage.getItem(draftKey) || "null");
      keepPreview(saved?.project === resolvedProject && saved.session === resolvedProject ? saved : null);
    } catch {
      warn(t("Draft storage unavailable", "草稿存储不可用"));
    }
  }, [installed, resolvedProject, draftKey]);
  const scope =
    choices.find((c) => c.ID === ticketProject)?.Name ||
    projectKey ||
    t("Server default", "服务端默认项目");
  const range = JSON.stringify([session?.current, first, projectKey]);
  const [received, mark] = useState(""),
    [readFail, failed] = useState(""),
    [receipt, reportSaved] = useState("");
  const requestKey = JSON.stringify([range, reload, updates, route]);
  const loading = loaded !== requestKey;
  useEffect(() => {
    reportSaved("");
    warn("");
  }, [range]);
  useLayoutEffect(() => {
    if (loading || received !== range || location.hash !== route) return;
    const saved = history.state?.calendarPosition;
    if (!saved) return;
    if (unscheduled.current) unscheduled.current.open = saved.open;
    const trigger = document.querySelector<HTMLElement>(
      '[data-cal-ticket="' + CSS.escape(saved.ticket) + '"]',
    );
    (
      trigger ||
      document.querySelector<HTMLElement>(".calendar-content .period button")
    )?.focus({ preventScroll: true });
    window.scrollTo(0, saved.y);
    history.replaceState({ ...history.state, calendarPosition: undefined }, "");
  }, [route, range, received, loading]);
  useLayoutEffect(() => {
    if (edit || preview || !source.current || params.has("entry")) return;
    const trigger = source.current;
    source.current = null;
    if (trigger.isConnected) trigger.focus({ preventScroll: true });
    else
      document
        .querySelector<HTMLElement>(".calendar-content .top .primary")
        ?.focus({ preventScroll: true });
  }, [edit, preview, route]);
  const auth: Record<string, string> = installed
    ? {}
    : { Authorization: "Bearer " + token };
  const unsynced = t("Unsynced draft", "未同步草稿");
  function discard() {
    try {
      storage().removeItem(draftKey);
    } catch {}
    keep(null);
  }
  const fail = t(
    "Could not load the calendar. Try again.",
    "日历加载失败，请重试。",
  );
  useEffect(() => {
    if (installed ? !session || offline : !token) return;
    const ctrl = new AbortController();
    if (received !== range) show([]);
    failed("");
    fetch((installed ? "/app/data/" : "/calendar/data?from=") + first, {
      headers: {
        ...auth,
        ...(projectKey && installed ? { "X-WuMode-Project": projectKey } : {}),
      },
      signal: ctrl.signal,
    })
      .then(async (res) => {
        if (res.status === 401) {
          if (installed) return endSession();
          resetToken();
          warn(t("Invalid access token", "访问令牌无效"));
          return;
        }
        if (ctrl.signal.aborted) return;
        if (!res.ok) {
          if ([403, 404].includes(res.status)) {
            show([]);
            mark("");
          }
          throw Error();
        }
        const data: Entry[] = await res.json();
        if (ctrl.signal.aborted) return;
        const resolved = res.headers.get("X-WuMode-Project") || "";
        resolveProject(/^[a-f0-9-]{36}$/i.test(resolved) ? resolved : "");
        mark(range);
        show(data.sort((a, b) => a.Start.localeCompare(b.Start)));
        const target = jump.current;
        if (target && target.get("day") === day) {
          jump.current = null;
          const row = data.find(
            (e) =>
              e.ID === target.get("entry") &&
              (e.Occurrence || "") === (target.get("occurrence") || ""),
          );
          if (row) inspectEntry(row);
          else warn(t("Entry no longer available.", "这条日程已不可用。"));
        }
      })
      .catch(() => {
        if (!ctrl.signal.aborted) failed(requestKey);
      })
      .finally(() => {
        if (!ctrl.signal.aborted) setLoaded(requestKey);
      });
    return () => ctrl.abort();
  }, [first, token, reload, updates, session, offline, projectKey, route]);
  const [unconfirmed, trackReminder] = useState<Set<string>>(new Set());
  const reminderKey = (row: Entry) =>
    [
      session?.current,
      projectKey,
      row.ID,
      row.Version,
      row.Occurrence,
      row.SlotVersion,
    ].join("/");
  async function save(Action: string, Row: Entry, adopt?: Adopt) {
    reportSaved("");
    const round = editorRound.current;
    const submitted = revision.current;
    const current = () => editorRound.current === round;
    if (busy) return;
    if (!actor || (Action === "create" && (!ticketProject || (installed && !session?.csrf)))) {
      warn(t("Check your session and project before saving. Nothing sent.", "请核对会话和项目，尚未发送。"));
      return;
    }
    if (draft && edit === draft.row && (draft.project || "") !== ticketProject) {
      warn(t("Reopen in the original project", "请在原项目中重新打开"));
      return;
    }
    if (
      draft?.request &&
      Action === "create" &&
      (edit !== draft.row || JSON.stringify(Row) !== JSON.stringify(draft.row))
    ) {
      warn(
        t(
          "Review or discard the unconfirmed entry first.",
          "请先核对或丢弃尚未确认的新增日程。",
        ),
      );
      return;
    }
    if ((installed || Action === "create") && (offline || !navigator.onLine)) {
      if (
        !["edit", "create"].includes(Action) ||
        Row.Kind === "recurring_task"
      ) {
        warn(t("Reconnect to perform this action.", "该操作需联网。"));
        return;
      }
      try {
        if (JSON.parse(storage().getItem(draftKey) || "null")?.request) {
          warn(
            t(
              "Reconnect to resolve the pending entry.",
              "请联网确认待保存的日程。",
            ),
          );
          return;
        }
        if (
          storage().getItem(draftKey) &&
          !confirm(t("Replace the unsynced draft?", "替换未同步草稿？"))
        )
          return;
        const pending = {
          project: ticketProject,
          session: actor,
          action: Action,
          row: Row,
        };
        persistDraft(pending);
        finishEditing();
        warn("");
      } catch {
        warn(
          t(
            "No space for draft. Keep this window open.",
            "草稿未保存，请勿关闭窗口。",
          ),
        );
      }
      return;
    }
    let RequestID: string | undefined;
    if (Action === "create") {
      try {
        const saved = storage().getItem(draftKey);
        if (
          saved !== (draft ? JSON.stringify(draft) : null) ||
          (draft && edit !== draft.row)
        ) {
          warn(
            t(
              "Reload and review the existing draft first.",
              "请刷新并先处理现有草稿。",
            ),
          );
          return;
        }
        RequestID = draft?.request || crypto.randomUUID();
        const pending = {
          project: ticketProject,
          session: actor,
          action: Action,
          row: Row,
          request: RequestID,
        };
        persistDraft(pending);
        setEdit(Row);
      } catch {
        warn(
          t("Unable to store the draft. Nothing sent.", "无法保存草稿，尚未发送。"),
        );
        return;
      }
    }
    function clearPending() {
      if (!RequestID) return;
      try {
        if (
          JSON.parse(storage().getItem(draftKey) || "null")?.request ===
          RequestID
        )
          discard();
      } catch {
        // A confirmed creation still needs its returned identity if storage becomes unavailable.
      }
    }
    wait(true);
    warn("");
    const reminder = Action === "notify" || Action === "checkReminder";
    const unresolved = () => {
      trackReminder((old) => new Set(old).add(reminderKey(Row)));
      warn(
        t(
          "Event saved. Reminder unconfirmed. Check the original entry before taking further action.",
          "日程已保存。暂时无法确认提醒是否设置成功，请核对原日程。",
        ),
      );
    };
    try {
      if (Action === "checkReminder") {
        const check = await fetch("/app/data/" + first, {
          cache: "no-store",
          redirect: "error",
          headers: projectKey ? { "X-WuMode-Project": projectKey } : {},
        });
        if (!check.ok) throw Error();
        const rows: Entry[] = await check.json();
        if (!current()) return;
        const match = rows.find(
          (item) => reminderKey(item) === reminderKey(Row),
        );
        if (!match?.Delivery || match.DeliveryDetail?.channel !== "messenger")
          return unresolved();
        trackReminder((old) => {
          const next = new Set(old);
          next.delete(reminderKey(Row));
          return next;
        });
        setEdit({
          ...Row,
          Delivery: match.Delivery,
          DeliveryDetail: match.DeliveryDetail,
        });
        refresh((n) => n + 1);
        return;
      }
      const res = await fetch(installed ? "/app/data" : "/calendar/data", {
        method: "POST",
        headers: {
          ...auth,
          ...(RequestID || (installed && projectKey)
            ? { "X-WuMode-Project": ticketProject }
            : {}),
          ...(session ? { "X-CSRF-Token": session.csrf } : {}),
          "Content-Type": "application/json",
        },
        body: JSON.stringify({ Action, Row, RequestID }),
      });
      if (installed && res.status === 401) return endSession(false, current);
      if (RequestID && res.ok && (res.status !== 204 ||
          !/^[a-f0-9-]{36}:[1-9]\d*$/i.test(res.headers.get("X-WuMode-Entry") || ""))) {
        throw Error();
      }
      if (!current()) {
        if (RequestID && (res.ok || res.status === 422)) clearPending();
        if (res.ok || res.status === 409) refresh((n) => n + 1);
        return;
      }
      if (reminder && !res.ok) {
        if (res.headers.get("X-WuMode-Reminder") === "disabled")
          return warn(
            t(
              "Event saved. Notifications are disabled in this workspace. No reminder was set.",
              "日程已保存。此工作区未启用通知，未设置提醒。",
            ),
          );
        if (res.status === 422)
          return warn(
            t(
              "Event saved. Check that the reminder time is still in the future.",
              "日程已保存。请检查提醒时间是否已过。",
            ),
          );
        if (res.status === 403)
          return warn(
            t(
              "Event saved. Check your notification permissions.",
              "日程已保存，请核对通知权限。",
            ),
          );
        if (res.status === 409)
          return warn(
            t(
              "The event changed. Reopen it to check the reminder.",
              "日程已变化，请重新打开核对提醒。",
            ),
          );
        return unresolved();
      }
      if (res.status === 409) {
        warn(
          t(
            "Changed on another device. Close and reopen to review the latest version.",
            "其他设备已修改。请关闭并重新打开，查看最新版本。",
          ),
        );
        refresh((n) => n + 1);
        return;
      }
      if (res.status === 422) {
        clearPending();
        warn(
          t(
            "Check the dates, time zone and repeat rule.",
            "请检查日期、时区和重复规则。",
          ),
        );
        return;
      }
      if (!res.ok) throw Error();
      mark("");
      if (RequestID) clearPending();
      else if (draft && edit === draft.row && Action === draft.action)
        discard();
      if (revision.current === submitted) {
        finishEditing();
        reportSaved(
          reminder
            ? t("Event saved. Reminder queued.", "日程已保存，提醒已加入队列。")
            : Action === "due"
              ? Row.Start
                ? t("Due date saved · ", "已设置截止日期 · ") + Row.Start
                : t("Due date removed", "已移除截止日期")
              : Action === "complete"
                ? t(
                    "Completed. Personal tasks can be reopened in this list.",
                    "已完成。个人任务可在列表中重新打开。",
                  )
                : Action === "reopen"
                  ? t("Reopened", "已重新打开")
                  : t("Saved", "已保存"),
        );
      } else {
        const [ID, version] = (res.headers.get("X-WuMode-Entry") || "").split(
          ":",
        );
        const Version = Number(version);
        if (adopt && (Action === "create" || Action === "edit")) {
          if (!ID || !Number.isSafeInteger(Version) || Version <= 0) {
            adopt(null);
            warn(
              t(
                "Saved. Copy new changes and reopen before editing.",
                "已保存。请复制后续修改，重新打开日程后再编辑。",
              ),
            );
            refresh((n) => n + 1);
            return;
          }
          const saved = { ...Row, ID, Version };
          setEdit(saved);
          adopt(saved);
        }
        warn(
          t(
            "Earlier changes saved. New changes are unsaved.",
            "上一版已保存，后续修改尚未保存。",
          ),
        );
      }
      refresh((n) => n + 1);
    } catch {
      if (!current()) return;
      if (reminder) return unresolved();
      warn(
        t("Save not confirmed. Reload before retrying.", "未确认保存，请刷新后再试。"),
      );
    } finally {
      wait(false);
    }
  }

  function calendarHash(d = day, v = view, f = filter, p = projectKey) {
    return (
      "#calendar?" +
      new URLSearchParams({
        day: d,
        view: String(v),
        filter: f,
        ...(p ? { project: p } : {}),
      })
    );
  }
  function visit(d: string, v = view, f = filter, p = projectKey) {
    if (installed) location.hash = calendarHash(d, v, f, p);
    else setRoute(calendarHash(d, v, f, p));
  }
  function navigate(n: number) {
    if (view === 3) {
      const d = date(day);
      d.setUTCMonth(d.getUTCMonth() + n, 1);
      visit(iso(d));
    } else visit(shift(day, n * days.length));
  }
  function finishEditing() {
    open(null);
    inspectEntry(undefined);
    // A completed edit must not reopen the preview above an offline draft.
    if (
      installed &&
      location.hash === route &&
      route.startsWith("#calendar?") &&
      new URLSearchParams(route.split("?")[1]).has("entry")
    ) {
      if (history.state?.calendarPreview) {
        history.back();
        return;
      }
      history.replaceState(history.state, "", calendarHash());
      setRoute(location.hash);
    }
  }
  function editor(r: Entry) {
    warn("");
    open(r);
  }

  const hasData = received === range,
    readError = readFail === requestKey;
  const filtered = (hasData ? entries : []).filter(
    (r) => filter === "all" || (r.Project ? "project" : "personal") === filter,
  );
  const undated = filtered.filter((r) => !r.Start);
  const term = ticketQuery.trim().toLowerCase();
  const matches = term
    ? undated.filter((ticket) => ticket.Title.toLowerCase().includes(term))
    : undated;
  const byDay = days.map((d) =>
    filtered.filter(
      (r) =>
        r.Start &&
        (r.Start.slice(0, 10) === d ||
          (r.Start.slice(0, 10) < d && r.End > d + "T00:00:00")),
    ),
  );
  const multiDay = view === 1 || view === 2;
  const end = days[days.length - 1];
  function deliveryInfo(r: Entry) {
    return (
      <>
        {t("Reminder", "提醒")}
        {" / "}
        {r.DeliveryDetail?.channel === "local-preview"
          ? t("Test only · no sender", "仅测试 · 不发送")
          : r.DeliveryDetail?.channel}
        {" · "}
        {r.Delivery === "delivered"
          ? t("Service accepted", "服务已受理")
          : r.Delivery}
        {r.DeliveryDetail?.consumer === "not_running_here" &&
          t(" · No local consumer", " · 本服务未启动消费程序")}
        {r.DeliveryDetail?.last_attempt && (
          <>
            {" · "}
            {new Date(
              r.DeliveryDetail.last_attempt.started_at,
            ).toLocaleString()}
            {" · "}
            {r.DeliveryDetail.last_attempt.outcome}
            {r.DeliveryDetail.last_attempt.receipt && (
              <>
                {" "}
                · {t("Receipt", "收据")} {r.DeliveryDetail.last_attempt.receipt}
              </>
            )}
          </>
        )}
        {t(" · Phone display unconfirmed", " · 手机是否显示未知")}
      </>
    );
  }
  function openPreview(r: Entry) {
    if (!installed || !r.Start || offline) {
      editor(r);
      return;
    }
    source.current = document.activeElement as HTMLElement | null;
    const target =
      calendarHash() +
      "&entry=" +
      encodeURIComponent(r.ID) +
      (r.Occurrence ? "&occurrence=" + encodeURIComponent(r.Occurrence) : "");
    history.pushState({ calendarPreview: true }, "", target);
    setRoute(location.hash);
  }

  function card(r: Entry, d: string) {
    const done = r.Status === "completed" || r.Status === "skipped";
    const hasActions = r.Kind === "personal_task" || (!!r.Occurrence && !done);
    const scheduledTicket =
      installed && !!ticketProject && r.Kind === "ticket" && r.Start;
    const overdue =
      !done && r.Kind !== "event" && !!r.Start && r.Start.slice(0, 10) < today;
    const timeLabel = r.Start && occurrenceTime(r, d);
    const description = (
      <>
        <strong>{r.Title}</strong>
        <small>
          {kinds[r.Kind]}
          {view === 2 && timeLabel && " · " + timeLabel}
          {!r.AllDay && r.Zone && " · " + r.Zone}
          {r.Project && r.Kind !== "ticket" && " · " + t("Project", "项目")}
          {overdue && (
            <span className="calendar-overdue"> · {t("Overdue", "已过期")}</span>
          )}
          {done &&
            " · " +
              (r.Status === "completed"
                ? t("Done", "已完成")
                : t("Skipped", "已跳过"))}
          {!installed && r.Delivery && <span> · {deliveryInfo(r)}</span>}
        </small>
      </>
    );
    return (
      <article
        key={keyOf(r)}
        data-actions={hasActions || undefined}
        className={r.Kind + (done ? " done" : "")}
      >
        {timeLabel && view !== 2 && (
          <span className="entry-time">{timeLabel}</span>
        )}
        {scheduledTicket ? (
          <>
            <a
              className="summary"
              data-cal-ticket={r.ID}
              href={boardRoute(ticketProject, { ticket: r.ID })}
              onClick={(e) => {
                if (
                  e.metaKey ||
                  e.ctrlKey ||
                  e.shiftKey ||
                  e.altKey ||
                  e.button !== 0
                )
                  return;
                e.preventDefault();
                const calendarPosition = {
                  ticket: r.ID,
                  open: !!unscheduled.current?.open,
                  y: window.scrollY,
                };
                history.replaceState(
                  { ...history.state, calendarPosition },
                  "",
                  calendarHash(),
                );
                history.pushState(
                  { boardDetail: true, taskDepth: 1 },
                  "",
                  e.currentTarget.href,
                );
                setRoute(location.hash);
              }}
            >
              {description}
            </a>
            <button
              className="change-due"
              aria-label={t("Edit due date · ", "编辑截止日期 · ") + r.Title}
              title={t("Edit due date", "编辑截止日期")}
              onClick={() => editor(r)}
            >
              <HubIcon name="CalendarDays" />
            </button>
          </>
        ) : (
          <button className="summary" onClick={() => openPreview(r)}>
            {description}
          </button>
        )}
        {installed && r.Delivery && (
          <details className="entry-reminder">
            <summary>
              {r.DeliveryDetail?.channel === "local-preview"
                ? t("Test only", "仅测试")
                : t("Reminder", "提醒")}{" "}
              ·{" "}
              {r.Delivery === "pending"
                ? t("Pending", "等待处理")
                : r.Delivery === "delivered"
                  ? t("Service accepted", "服务已受理")
                  : r.Delivery === "failed"
                    ? t("Failed", "发送失败")
                    : r.Delivery}
            </summary>
            <small>{deliveryInfo(r)}</small>
          </details>
        )}
        {hasActions && (
          <div className="calendar-actions">
            <button
              disabled={busy}
              onClick={() => save(done ? "reopen" : "complete", r)}
            >
              {done ? t("Reopen", "重新打开") : t("Done", "完成")}
            </button>
            {r.Occurrence && !done && (
              <button disabled={busy} onClick={() => save("skip", r)}>
                {t("Skip", "跳过")}
              </button>
            )}
          </div>
        )}
      </article>
    );
  }
  return (
    <div className={installed ? "hub-shell" : undefined}>
      {installed && (
        <HubRail
          page="calendar"
          csrf={offline ? undefined : session?.csrf}
          project={projectKey}
        />
      )}
      <div className="calendar-content">
        <header className="top">
          <div>
            {!installed && <strong className="brand">WuMode Hub</strong>}
            <h1>{t("Calendar", "日历")}</h1>
          </div>
          <button className="primary" onClick={() => editor(newEntry(day))}>
            <HubIcon name="Plus" /> {t("New entry", "新建日程")}
          </button>
        </header>
        {(installed || draft) && (
          <aside className="connection">
            {choices.length > 0 && (
              <select
                aria-label={t("Calendar project", "日历项目")}
                value={projectKey}
                disabled={busy || !!edit || offline}
                onChange={(e) => visit(day, view, filter, e.target.value)}
              >
                <option value="">
                  {t("Default project", "默认项目")}
                  {!projectKey && resolvedProject ? " · " + scope : ""}
                </option>
                {projectKey && !choices.some((p) => p.ID === projectKey) && (
                  <option value={projectKey} disabled>
                    {projectKey}
                  </option>
                )}
                {choices.map((p) => (
                  <option key={p.ID} value={p.ID}>
                    {p.Name}
                  </option>
                ))}
              </select>
            )}
            {installed && <Install key={route} />}

            {offline && (
              <strong role="status">
                {t("Offline · calendar may be outdated", "离线 · 日历可能已过期")}
              </strong>
            )}
            {draft && draft.project !== ticketProject && installed && (
              <button onClick={() => {location.hash = "#calendar?project=" + draft.project;}}>
                {t("Review draft in original project", "回原项目查看草稿")}
              </button>
            )}
            {draft && draft.project === ticketProject && (
              <>
                <strong>
                  {unsynced} · {draft.row.Title}
                </strong>
                <button
                  onClick={() => editor(draft.row)}
                >
                  {t("Review draft", "查看草稿")}
                </button>
                <button onClick={discard}>{t("Discard draft", "丢弃草稿")}</button>
              </>
            )}
          </aside>
        )}
        <div className="schedule-tools">
          <nav>
            {views.map((v, i) => (
              <button
                key={v}
                aria-pressed={i === view && (i !== 0 || day === today)}
                onClick={() => {
                  visit(i === 0 ? today : day, i);
                }}
              >
                {v}
              </button>
            ))}
            <select
              aria-label={t("Filter", "筛选")}
              value={filter}
              onChange={(e) => visit(day, view, e.target.value)}
            >
              <option value="all">{t("All calendars", "所有日历")}</option>
              <option value="personal">{t("Personal", "个人")}</option>
              <option value="project">{t("Project", "项目")}</option>
            </select>
          </nav>
          <header className="period">
            <button
              aria-label={t("Previous", "上一页")}
              onClick={() => navigate(-1)}
            >
              <HubIcon name="ChevronLeft" />
            </button>
            <h2>
              <span>
                {label(multiDay ? first : day, {
                  year: "numeric",
                  month: multiDay ? "short" : "long",
                  day: view === 3 ? undefined : "numeric",
                })}
              </span>
              {multiDay && (
                <>
                  {" "}
                  –{" "}
                  <span>
                    {label(end, {
                      year:
                        end.slice(0, 4) === first.slice(0, 4)
                          ? undefined
                          : "numeric",
                      month: "short",
                      day: "numeric",
                    })}
                  </span>
                </>
              )}
            </h2>
            <button
              aria-label={t("Next", "下一页")}
              onClick={() => navigate(1)}
            >
              <HubIcon name="ChevronRight" />
            </button>
            <button
              aria-label={t("Refresh", "刷新")}
              onClick={() => {
                warn("");
                refresh((n) => n + 1);
              }}
            >
              <HubIcon name="RefreshCw" />
            </button>
          </header>
        </div>
        {!edit && error && <p role="alert">{error}</p>}
        {receipt && !edit && !readError && <p role="status">{receipt}</p>}
        {readError && !offline && (
          <div role="alert">
            {fail} {hasData && t("Showing last results.", "当前为上次结果。")}{" "}
            <button onClick={() => refresh((n) => n + 1)}>
              {t("Retry", "重试")}
            </button>
          </div>
        )}
        {loading && !offline && (
          <p role="status">{t("Loading…", "正在加载…")}</p>
        )}
        {hasData && (
          <>
            {view === 3 && (
              <div className="month">
                {days.map((d, i) => (
                  <button
                    key={d}
                    className={
                      (d === today ? "today " : "") +
                      (d.slice(0, 7) !== day.slice(0, 7) ? "outside" : "")
                    }
                    aria-current={d === today ? "date" : undefined}
                    data-selected={d === day || undefined}
                    aria-description={
                      d === day ? t("Selected date", "所选日期") : undefined
                    }
                    data-entries={byDay[i].length || undefined}
                    title={byDay[i]
                      .map(
                        (r) =>
                          (r.AllDay ? t("All day", "全天") : r.Start.slice(11, 16)) +
                          " " +
                          r.Title,
                      )
                      .join("\n")}
                    aria-label={
                      d +
                      " · " +
                      byDay[i].length +
                      (byDay[i].length
                        ? t(" entries", " 条日程")
                        : t(" entries · open to add", " 条日程 · 打开后新建"))
                    }
                    onClick={() => {
                      visit(d, 0);
                    }}
                  >
                    {i < 7 && <small>{label(d, { weekday: "short" })}</small>}
                    <b>{Number(d.slice(8))}</b>
                    {byDay[i].slice(0, 2).map((r) => (
                      <span className={r.Kind} key={keyOf(r)}>
                        {!r.AllDay && occurrenceTime(r, d) + " "}
                        {r.Title}
                      </span>
                    ))}
                    {byDay[i].length > 0 && <em>{byDay[i].length}</em>}
                  </button>
                ))}
              </div>
            )}
            {view !== 3 && (
              <section className={view === 2 ? "week" : "agenda"}>
                {days.map((d, i) =>
                  view === 1 && !byDay[i].length ? null : (
                    <section key={d}>
                      <h3 className={d === today ? "today" : ""}>
                        <button
                          aria-label={t("Add entry on ", "新建日程 · ") + d}
                          aria-current={d === today ? "date" : undefined}
                          data-selected={d === day || undefined}
                          aria-description={
                            d === day ? t("Selected date", "所选日期") : undefined
                          }
                          onClick={() => editor(newEntry(d))}
                        >
                          {label(d, {
                            weekday: "short",
                            day: "numeric",
                            month: "short",
                          })}{" "}
                          <HubIcon name="Plus" />
                        </button>
                      </h3>
                      {byDay[i].map((r) => card(r, d))}
                    </section>
                  ),
                )}
                {!loading &&
                  !offline &&
                  !readError &&
                  !byDay.some((a) => a.length) && (
                    <p>{t("Nothing scheduled", "暂无日程")}</p>
                  )}
              </section>
            )}
            {!!undated.length && (
              <details
                ref={unscheduled}
                className="undated"
                key={projectKey + filter}
              >
                <summary>
                  {t("Tickets without a date", "未排期任务")} ·{" "}
                  {undated.length}
                </summary>
                {installed && (
                  <input
                    type="search"
                    aria-label={t("Search unscheduled tickets", "搜索未排期任务")}
                    placeholder={t("Search by ticket title", "按任务标题搜索")}
                    value={ticketQuery}
                    onChange={(event) => searchTickets(event.target.value)}
                  />
                )}
                {installed && !matches.length && (
                  <p role="status">{t("No matching tickets", "没有匹配的任务")}</p>
                )}
                {matches.map((r) => card(r, ""))}
              </details>
            )}
          </>
        )}
        {preview && !edit && (
          <dialog
            className="calendar-preview"
            ref={(el) => {
              if (el && !el.open) el.showModal();
            }}
            aria-labelledby="entry-name"
            closedby="any"
            onClose={finishEditing}
          >
            <h2 id="entry-name">{preview.Title}</h2>
            <p>
              {kinds[preview.Kind]} ·{" "}
              {preview.Project ? scope : t("Personal", "个人")}
            </p>
            <p>
              {preview.AllDay
                ? preview.Start.slice(0, 10) + " · " + t("All day", "全天")
                : preview.Start.replace("T", " ")}
              {preview.End &&
                " – " +
                  (preview.AllDay
                    ? shift(preview.End.slice(0, 10), -1)
                    : preview.End.replace("T", " "))}
              {!preview.AllDay && " " + preview.Zone}
            </p>
            <footer>
              <button onClick={(e) => e.currentTarget.closest("dialog")?.close()}>
                {t("Close", "关闭")}
              </button>
              <button
                className="primary"
                disabled={offline}
                onClick={() => {
                  inspectEntry(undefined);
                  editor(preview);
                }}
              >
                {t("Edit", "编辑")}
              </button>
            </footer>
          </dialog>
        )}
        {edit && (
          <CalendarEditor
            installed={installed}
            scope={scope}
            ticketProject={ticketProject}
            defaultZone={defaultZone}
            pendingReminder={installed && unconfirmed.has(reminderKey(edit))}
            key={editorRound.current}
            changed={() => {
              revision.current++;
            }}
            entry={edit}
            save={save}
            close={() => {
              finishEditing();
              warn("");
            }}
            error={error}
            busy={busy}
          />
        )}
      </div>
    </div>
  );
}

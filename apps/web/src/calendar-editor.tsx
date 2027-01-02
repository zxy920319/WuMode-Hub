import { useEffect, useRef, useState } from "react";
import { boardRoute } from "./board-route";
import { simpleDates, summarizeRule } from "./calendar-rule";
import { Entry, kinds } from "./calendar-entry";
import { HubIcon } from "./hub-icon";
import { t } from "./pwa-language";
import { useDraftGuard } from "./use-draft-guard";

export type Adopt = (saved: Entry | null) => void;

export function CalendarEditor({
  installed,
  pendingReminder,
  defaultZone,
  scope,
  ticketProject,
  changed,
  entry,
  save,
  close,
  error,
  busy,
}: {
  installed: boolean;
  scope: string;
  defaultZone: string;
  pendingReminder: boolean;
  ticketProject: string;
  entry: Entry;
  changed: () => void;
  save: (action: string, row: Entry, adopt?: Adopt) => void;
  close: () => void;
  error: string;
  busy: boolean;
}) {
  const [r, set] = useState(entry);
  // Keep the inactive inputs local to this editor. Only the active mode is submitted.
  const times = useRef(new Map<string, Pick<Entry, "Start" | "End">>());
  const end = useRef<HTMLInputElement>(null);
  const zone = useRef<HTMLInputElement>(null);
  const rules = ["FREQ=DAILY", "FREQ=WEEKLY", "FREQ=MONTHLY"];
  const [custom, advanced] = useState(!rules.includes(entry.Rule) && !!entry.Rule);
  const raw = useRef<string | null>(null);
  const lastRule = useRef(entry.Rule || rules[0]);
  const ruleText = custom ? summarizeRule(r.Rule || "", r.Start, !!r.AllDay) : "";
  const ruleInput = useRef<HTMLInputElement>(null);
  const zones = ["UTC", ...Intl.supportedValuesOf("timeZone")];
  const reversed =
    r.Kind === "event" &&
    !!r.End &&
    !!r.Start &&
    Date.parse(r.End + (r.AllDay ? "T00:00" : "") + "Z") <=
      Date.parse(r.Start + (r.AllDay ? "T00:00" : "") + "Z");
  const invalidZone = !r.Occurrence && r.Kind !== "ticket" && !validZone(r.Zone);
  function validZone(value: string) {
    try {
      new Intl.DateTimeFormat("en", { timeZone: value });
      return true;
    } catch {
      return false;
    }
  }
  const [unresolved, blockSave] = useState(false);
  const modified = useRef(false);
  const patch = (data: Partial<Entry>) => {
    modified.current = true;
    changed();
    set({ ...r, ...data });
  };
  function switchMode(kind: Entry["Kind"], allDay: boolean) {
    const key = (k: Entry["Kind"], day: boolean) =>
      (k === "event" ? "event" : "task") + (day ? "-day" : "-time");
    times.current.set(key(r.Kind, r.AllDay), { Start: r.Start, End: r.End });
    const saved = times.current.get(key(kind, allDay));
    const datePart = r.Start.slice(0, 10);
    const start =
      allDay === r.AllDay
        ? r.Start
        : datePart + (allDay || !datePart ? "" : "T09:00");
    patch({
      Kind: kind,
      AllDay: allDay,
      Start: saved?.Start ?? start,
      End: kind === "event" ? (saved?.End ?? "") : "",
      Rule:
        kind === r.Kind
          ? r.Rule
          : kind === "recurring_task"
            ? lastRule.current
            : "",
    });
  }
  const dialog = useRef<HTMLDialogElement>(null);
  useEffect(() => {
    dialog.current?.showModal();
  }, []);
  useEffect(() => {
    const viewport = window.visualViewport;
    const resize = () =>
      dialog.current?.style.setProperty(
        "--editor-height",
        (viewport?.height || innerHeight) + "px",
      );
    resize();
    viewport?.addEventListener("resize", resize);
    return () => viewport?.removeEventListener("resize", resize);
  }, []);
  useEffect(() => {
    if (error)
      dialog.current
        ?.querySelector<HTMLElement>('[role="alert"]')
        ?.scrollIntoView({ block: "nearest" });
  }, [error]);
  const [future, setFuture] = useState(false);
  const ticket = r.Kind === "ticket",
    slot = !!r.Occurrence;
  const action = ticket
    ? "due"
    : slot
      ? future
        ? "future"
        : "move"
      : r.Version
        ? "edit"
        : "create";
  const inputType = r.AllDay ? "date" : "datetime-local";
  const fmt = (s: string) => (r.AllDay ? s.slice(0, 10) : s);
  useDraftGuard(
    modified.current || busy,
    () => !busy && confirm(t("Discard unsaved changes?", "放弃未保存的修改？")),
  );
  const dismiss = () => {
    if (
      busy
        ? confirm(
            t(
              "Save is pending. Close and check the result later?",
              "正在保存，关闭后需核对结果。仍要关闭？",
            ),
          )
        : !modified.current ||
          confirm(t("Discard unsaved changes?", "放弃未保存的修改？"))
    )
      close();
  };
  const canChange = !slot || entry.Status === "pending";
  return (
    <dialog
      className="calendar-editor"
      aria-busy={busy}
      closedby={busy ? "closerequest" : "any"}
      ref={dialog}
      onCancel={(event) => {
        event.preventDefault();
        dismiss();
      }}
      aria-labelledby="editor-title"
    >
      <form
        onSubmit={(e) => {
          e.preventDefault();
          if (unresolved || busy) return;
          if (reversed || invalidZone) {
            (reversed ? end : zone).current?.focus();
            return;
          }
          if (
            r.Kind === "recurring_task" &&
            (!slot || future) &&
            custom &&
            !ruleText
          ) {
            ruleInput.current?.focus();
            return;
          }
          save(action, r, (saved) => {
            if (!saved) blockSave(true);
            else
              set((latest) => ({
                ...latest,
                ID: saved.ID,
                Version: saved.Version,
              }));
          });
        }}
      >
        <header>
          <h2 id="editor-title">
            {ticket
              ? t("Set due date", "设置截止日期")
              : r.Version
                ? t("Edit entry", "编辑日程")
                : t("New entry", "新建日程")}
          </h2>
          <button
            type="button"
            onClick={dismiss}
            aria-label={t("Close", "关闭")}
          >
            <HubIcon name="X" />
          </button>
        </header>
        {installed && (ticket || slot) && (
          <p>
            {t("Calendar scope", "日历范围")} ·{" "}
            {ticket || r.Project ? scope : t("Personal", "个人")}
          </p>
        )}
        {!r.Version && (
          <label>
            {t("Type", "类型")}
            <select
              disabled={busy}
              value={r.Kind}
              onChange={(e) =>
                switchMode(e.target.value as Entry["Kind"], r.AllDay)
              }
            >
              {(["event", "personal_task", "recurring_task"] as const).map(
                (k) => (
                  <option key={k} value={k}>
                    {kinds[k]}
                  </option>
                ),
              )}
            </select>
          </label>
        )}
        {!ticket && !slot && (
          <small>
            {t(
              "Calendar entries stay in the calendar, even when assigned to a project. No board task will be created.",
              "日程和日历任务只保存在日历中，选择项目也不会新建看板任务。",
            )}
          </small>
        )}
        {ticket ? (
          installed && ticketProject ? (
            <a
              className="calendar-link"
              href={boardRoute(ticketProject, { ticket: entry.ID })}
            >
              {entry.Title}
            </a>
          ) : (
            <strong>{entry.Title}</strong>
          )
        ) : slot ? (
          <details>
            <summary>{entry.Title}</summary>
            <label>
              {t("Series title", "系列标题")}
              <input
                value={r.Title}
                maxLength={200}
                onChange={(e) => patch({ Title: e.target.value })}
              />
            </label>
            <button
              type="button"
              disabled={busy || !r.Title.trim()}
              onClick={() => save("rename", r)}
            >
              {t("Rename series", "重命名系列")}
            </button>
          </details>
        ) : (
          <label>
            {t("Title", "标题")}
            <input
              required
              maxLength={200}
              value={r.Title}
              onChange={(e) => patch({ Title: e.target.value })}
            />
          </label>
        )}
        {!ticket && !slot && (
          <>
            <fieldset className="calendar-target">
              <legend>{t("Save to", "保存到")}</legend>
              <label>
                <input
                  type="radio"
                  name="destination"
                  checked={!r.Project}
                  onChange={() => patch({ Project: false })}
                />
                {t("Personal", "个人")}
              </label>
              <label>
                <input
                  type="radio"
                  name="destination"
                  checked={r.Project}
                  onChange={() => patch({ Project: true })}
                />
                {t("Project", "项目")} · {scope}
              </label>
            </fieldset>
            <div className="pair">
              <label>
                <input
                  type="checkbox"
                  checked={r.AllDay}
                  onChange={(e) => switchMode(r.Kind, e.target.checked)}
                />
                {t("All day", "全天")}
              </label>
            </div>
          </>
        )}
        {slot && canChange && (
          <label>
            {t("Apply to", "修改范围")}
            <select
              value={future ? "future" : "move"}
              onChange={(e) => {
                const all = e.target.value === "future";
                changed();
                setFuture(all);
                patch({
                  Start: all ? r.Original + r.Start.slice(10) : entry.Start,
                });
              }}
            >
              <option value="move">{t("Only this occurrence", "仅本次")}</option>
              <option value="future">
                {t("This and future occurrences", "本次及以后")}
              </option>
            </select>
          </label>
        )}
        {canChange && (
          <label>
            {ticket ? t("Due date", "截止日期") : t("Start", "开始")}
            <input
              required={!ticket}
              type={inputType}
              step="any"
              min={future ? r.Original + (r.AllDay ? "" : "T00:00") : undefined}
              max={
                future
                  ? r.Original + (r.AllDay ? "" : "T23:59:59.999")
                  : undefined
              }
              value={fmt(r.Start)}
              onChange={(e) => patch({ Start: e.target.value })}
            />
          </label>
        )}
        {r.Kind === "event" && (
          <label>
            {r.AllDay
              ? t("End date (exclusive)", "结束日期（不含当天）")
              : t("End", "结束")}
            <input
              type={inputType}
              step="any"
              ref={end}
              aria-invalid={reversed}
              aria-describedby={reversed ? "end-error" : undefined}
              value={fmt(r.End)}
              onChange={(e) => patch({ End: e.target.value })}
            />
            {reversed && (
              <span id="end-error" role="alert">
                {t("End must be after start", "结束时间必须晚于开始时间")}
              </span>
            )}
          </label>
        )}
        {!ticket && !slot && (
          <label>
            {t("Time zone", "时区")}
            <input
              aria-label={t("Time zone", "时区")}
              required
              list="calendar-zones"
              ref={zone}
              aria-invalid={invalidZone}
              aria-describedby={invalidZone ? "zone-error" : undefined}
              value={r.Zone}
              onChange={(e) => patch({ Zone: e.target.value })}
            />
            <datalist id="calendar-zones">
              {zones.map((z) => (
                <option key={z} value={z} />
              ))}
            </datalist>
            <small>
              {defaultZone
                ? t("Workspace default", "工作区默认时区")
                : t("Browser default", "浏览器默认时区")}{" "}
              ·{" "}
              {defaultZone ||
                Intl.DateTimeFormat().resolvedOptions().timeZone ||
                "UTC"}
            </small>
            {invalidZone && (
              <span id="zone-error" role="alert">
                {t("Choose a valid time zone", "请选择有效时区")}
              </span>
            )}
          </label>
        )}
        {r.Kind === "recurring_task" && (!slot || future) && (
          <>
            <label>
              {t("Frequency", "重复频率")}
              <select
                value={custom || !rules.includes(r.Rule) ? "custom" : r.Rule}
                onChange={(e) => {
                  const next = e.target.value;
                  if (custom) {
                    if (
                      !rules.includes(r.Rule) &&
                      !confirm(
                        t(
                          "Use a simple frequency instead? The advanced draft stays available until you close.",
                          "改用普通频率保存？关闭前可切回高级规则恢复原文。",
                        ),
                      )
                    )
                      return;
                    raw.current = r.Rule;
                  }
                  advanced(next === "custom");
                  lastRule.current =
                    next === "custom" ? (raw.current ?? r.Rule) : next;
                  patch({ Rule: lastRule.current });
                }}
              >
                <option value={rules[0]}>{t("Daily", "每天")}</option>
                <option value={rules[1]}>{t("Weekly", "每周")}</option>
                <option value={rules[2]}>{t("Monthly", "每月")}</option>
                <option value="custom">{t("Advanced", "高级规则")}</option>
              </select>
            </label>
            {custom ? (
              <>
                <label>
                  {t("Repeat rule", "重复规则")}
                  <input
                    required
                    ref={ruleInput}
                    aria-invalid={!ruleText}
                    aria-describedby="rule-summary"
                    list="rules"
                    value={r.Rule}
                    onChange={(e) => {
                      lastRule.current = e.target.value;
                      patch({ Rule: e.target.value });
                    }}
                  />
                </label>
                <datalist id="rules">
                  {["DAILY", "WEEKLY", "MONTHLY"].map((f) => (
                    <option key={f} value={"FREQ=" + f} />
                  ))}
                </datalist>
                <p id="rule-summary" role={ruleText ? "status" : "alert"}>
                  {ruleText ||
                    t(
                      "Check the rule and start date. Example: FREQ=WEEKLY;COUNT=4",
                      "请核对规则与开始日期。例如 FREQ=WEEKLY;COUNT=4",
                    )}
                </p>
              </>
            ) : (
              r.Start && (
                <p role="status">
                  {t("Next three dates after start", "开始日期之后的三次日期")} ·{" "}
                  {simpleDates(r.Start, r.Rule).join("、")}
                </p>
              )
            )}
            {future && (
              <small>
                {t(
                  "Keep the original date. Change the time or rule.",
                  "保留原日期，可修改时间或规则。",
                )}
              </small>
            )}
          </>
        )}
        {entry.Version > 0 &&
          !ticket &&
          !entry.AllDay &&
          entry.Status === "pending" &&
          !entry.Delivery && (
            <button
              type="button"
              disabled={busy}
              onClick={() =>
                save(
                  pendingReminder
                    ? "checkReminder"
                    : installed
                      ? "notify"
                      : "remind",
                  entry,
                )
              }
            >
              {pendingReminder
                ? t("Check reminder", "核对提醒")
                : installed
                  ? t("Notify me privately at saved start", "按已保存时间发送私人通知")
                  : t(
                      "Queue test reminder at saved start",
                      "按已保存时间加入测试提醒队列",
                    )}
            </button>
          )}
        {entry.Delivery && entry.DeliveryDetail?.channel === "messenger" && (
          <p role="status">
            {t(
              "Event saved. Reminder record found. See the calendar for delivery status.",
              "日程已保存，已查到提醒记录。可在日历查看投递状态。",
            )}
          </p>
        )}
        {busy && <p role="status">{t("Saving…", "正在保存…")}</p>}
        {error && <p role="alert">{error}</p>}
        <footer>
          <button type="button" disabled={busy} onClick={dismiss}>
            {t("Cancel", "取消")}
          </button>
          {!!r.Version && !ticket && (
            <button
              type="button"
              className="danger"
              disabled={busy}
              onClick={() => {
                if (
                  confirm(
                    slot
                      ? t(
                          "Delete every occurrence of “" + entry.Title + "”?",
                          "删除“" + entry.Title + "”的全部日程？",
                        )
                      : t(
                          "Delete “" + entry.Title + "”?",
                          "删除日程“" + entry.Title + "”？",
                        ),
                  )
                )
                  save("delete", entry);
              }}
            >
              {slot ? t("Delete series", "删除系列") : t("Delete", "删除")}
            </button>
          )}
          {canChange && (
            <button className="primary" disabled={busy || unresolved}>
              {t("Save", "保存")}
            </button>
          )}
        </footer>
      </form>
    </dialog>
  );
}

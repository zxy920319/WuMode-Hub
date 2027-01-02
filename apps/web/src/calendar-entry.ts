import { zh, t } from "./pwa-language";

export type Session = { notebook?: string; current: string; csrf: string };
export type Draft = {
  request?: string;
  project?: string;
  session: string;
  action: string;
  row: Entry;
};
export type Entry = {
  ID: string;
  Occurrence: string | null;
  Version: number;
  SlotVersion: number;
  Kind: "event" | "personal_task" | "recurring_task" | "ticket";
  Title: string;
  Start: string;
  End: string;
  Zone: string;
  Rule: string;
  Original: string;
  Status: string;
  Delivery?: string;
  DeliveryDetail?: {
    channel: string;
    consumer: string;
    last_attempt?: {
      outcome: string;
      receipt?: string;
      started_at: string;
    } | null;
  };
  AllDay: boolean;
  Project: boolean;
};

export const kinds = {
  event: t("Event", "事件"),
  personal_task: t("Calendar task", "日历任务"),
  recurring_task: t("Recurring", "重复任务"),
  ticket: t("Board task", "看板任务"),
};

export const views = [
  t("Today", "今天"),
  t("Agenda", "日程"),
  t("Week", "周"),
  t("Month", "月"),
];

export const date = (key: string) => new Date(key + "T12:00:00Z");
export const iso = (d: Date) => d.toISOString().slice(0, 10);

export function localToday() {
  const now = new Date();
  return iso(new Date(now.getTime() - now.getTimezoneOffset() * 60000));
}

export function shift(key: string, n: number) {
  const d = date(key);
  d.setUTCDate(d.getUTCDate() + n);
  return iso(d);
}

export function monday(key: string) {
  return shift(key, -((date(key).getUTCDay() + 6) % 7));
}

export function label(key: string, options: Intl.DateTimeFormatOptions) {
  return date(key).toLocaleDateString(zh ? "zh-CN" : "en-GB", {
    ...options,
    timeZone: "UTC",
  });
}

export function fresh(day: string): Entry {
  return {
    ID: "00000000-0000-0000-0000-000000000000",
    Occurrence: null,
    Version: 0,
    SlotVersion: 0,
    Kind: "event",
    Title: "",
    Start: day + "T09:00",
    End: "",
    Zone: Intl.DateTimeFormat().resolvedOptions().timeZone || "UTC",
    Rule: "",
    Original: "",
    Status: "pending",
    AllDay: false,
    Project: false,
  };
}

export const keyOf = (r: Entry) => r.Occurrence || r.ID;

export function occurrenceTime(r: Entry, d: string) {
  if (r.Start.slice(0, 10) < d)
    return !r.AllDay && r.End?.startsWith(d)
      ? t("Until ", "至 ") + r.End.slice(11, 16)
      : t("Continues", "延续");
  if (r.AllDay) return t("All day", "全天");
  return (
    r.Start.slice(11, 16) +
    (r.End
      ? r.End.startsWith(d)
        ? "–" + r.End.slice(11, 16)
        : t(" onwards", " 起")
      : "")
  );
}

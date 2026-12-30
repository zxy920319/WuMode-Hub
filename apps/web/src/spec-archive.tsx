import { useEffect, useRef, useState } from "react";
import { postJSON } from "./post-json";
import { t } from "./pwa-language";

type Usage = {
  adoptions: string[];
  blocking: string[];
  relations: { active: { action: string; clause?: string }[] | null };
};

export function SpecArchive({ project, csrf, doc, disabled, save }: {
  project: string;
  csrf: string;
  doc: { id: string; archived: boolean; row_version: number };
  disabled: boolean;
  save: () => void;
}) {
  const request = useRef<AbortController | null>(null);
  const [usage, setUsage] = useState<Usage>();
  const [state, setState] = useState<"idle" | "loading" | "error">("idle");
  useEffect(() => () => request.current?.abort(), []);
  async function preview() {
    request.current?.abort();
    const controller = new AbortController();
    request.current = controller;
    setState("loading");
    try {
      const res = await postJSON("/app/board/document-sources", csrf,
        { project_id: project, task: { document: doc.id } }, controller.signal);
      if (!res.ok) throw Error();
      const data = await res.json();
      const entry = data.entries?.[0];
      if (data.project !== project || entry?.id !== doc.id || entry.draft !== doc.row_version ||
        !data.usage || !Array.isArray(data.usage.blocking) || !Array.isArray(data.usage.adoptions)) throw Error();
      if (controller.signal.aborted) return;
      setUsage(data.usage);
      setState("idle");
    } catch {
      if (!controller.signal.aborted) setState("error");
    }
  }
  if (doc.archived) return <button disabled={disabled} onClick={save}>{t("Restore spec", "恢复规格")}</button>;
  if (!usage) return <>
    <button disabled={disabled || state === "loading"} onClick={preview}>
      {state === "loading" ? t("Checking usage…", "正在检查引用…") : t("Archive spec", "归档规格")}
    </button>
    {state === "error" && <p role="alert">{t("Usage could not be verified. Reload the spec and retry.", "无法核对引用，请重新打开规格后重试。")}</p>}
  </>;
  return <section aria-live="polite">
    <p>{t("Tickets using this spec", "采用这份规格的工单")} · {usage.adoptions.length}
      {t(" · Local links and replacements", " · 本项目引用与替代")} · {usage.relations.active?.length ?? 0}</p>
    <p>{t("Archiving keeps published versions and execution evidence. Other projects and external links are unknown.",
      "归档会保留发布版本和执行证据。其他项目和外部引用的影响未知。")}</p>
    {usage.blocking.length > 0 && <p role="alert">{t("Active executions prevent archiving", "以下工单正在执行，暂不能归档")} · {usage.blocking.join(", ")}</p>}
    <button onClick={() => setUsage(undefined)}>{t("Cancel", "取消")}</button>
    <button disabled={disabled || usage.blocking.length > 0} onClick={() => {setUsage(undefined); save();}}>
      {t("Confirm archive", "确认归档")}
    </button>
  </section>;
}

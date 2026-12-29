import { postJSON } from "./post-json";
import { useState } from "react";
import { t } from "./pwa-language";

export function PromptFromReview({
  csrf,
  title,
  body,
}: {
  csrf: string;
  title: string;
  body: string;
}) {
  const [draft, set] = useState<{ title: string; body: string }>();
  const [busy, wait] = useState(false);
  const [message, say] = useState("");
  const [pending, keep] = useState<string>();
  async function save() {
    if (!draft || busy) return;
    const payload =
      pending ||
      JSON.stringify({
        ...draft,
        id: crypto.randomUUID(),
        version: 0,
        combo: false,
        kind: "save",
        request_id: crypto.randomUUID(),
      });
    wait(true);
    keep(payload);
    try {
      const response = await postJSON("/app/board/waza", csrf, payload, AbortSignal.timeout(8000));
      if (!response.ok) {
        if ([400, 401, 403, 422].includes(response.status)) keep(undefined);
        throw Error();
      }
      keep(undefined);
      set(undefined);
      say(t("Saved to Waza", "已保存至招式"));
    } catch {
      say(
        t(
          "Save not confirmed. Check Waza or retry the same request.",
          "保存未确认，请核对招式或重试原请求。",
        ),
      );
    } finally {
      wait(false);
    }
  }
  return (
    <div>
      {!draft ? (
        <button
          type="button"
          onClick={() => {
            say("");
            set({ title, body });
          }}
        >
          {t("Make a prompt", "提炼为招式")}
        </button>
      ) : (
        <div className="next-prompt">
          <p>
            {t(
              "Edit the reusable instructions. Remove private project details before saving to this workspace.",
              "请整理可复用的指令，保存到工作区前移除项目私密信息。",
            )}
          </p>
          <label>
            {t("Waza name", "招式名称")}
            <input
              value={draft.title}
              maxLength={160}
              disabled={!!pending}
              onChange={(e) => set({ ...draft, title: e.target.value })}
            />
          </label>
          <label>
            {t("Prompt", "提示词")}
            <textarea
              value={draft.body}
              maxLength={32000}
              disabled={!!pending}
              onChange={(e) => set({ ...draft, body: e.target.value })}
            />
          </label>
          <button
            type="button"
            onClick={save}
            disabled={
              busy ||
              !draft.title.trim() ||
              draft.title.length > 160 ||
              !draft.body.trim() ||
              draft.body.length > 32000
            }
          >
            {pending ? t("Retry", "重试") : t("Save prompt", "保存招式")}
          </button>
          <button
            type="button"
            disabled={busy}
            onClick={() => {
              set(undefined);
              keep(undefined);
              say("");
            }}
          >
            {t("Cancel", "取消")}
          </button>
        </div>
      )}
      <span role="status">{message}</span>
    </div>
  );
}

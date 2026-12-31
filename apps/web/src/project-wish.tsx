import { useState } from "react";
import { getJSON } from "./get-json";
import { postJSON } from "./post-json";
import { t } from "./pwa-language";
import { wishList, wishPath, type WishEvent } from "./wishes";

export type WishSetup = {
  ID: string;
  Expected: number;
  Revision?: number;
  Summary: string;
  Contribution: string;
  Verification: string;
};
export function incompleteWish(w?: WishSetup) {
  return (
    !!w &&
    (!w.Summary.trim() || !w.Contribution.trim() || !w.Verification.trim())
  );
}
const labels = {
  Summary: t("Shared goal", "分享的目标"),
  Contribution: t("Expected contribution", "预期贡献"),
  Verification: t("How to verify", "如何验证"),
};
const fields = Object.keys(labels) as (keyof typeof labels)[];
export function WishPicker({
  selected,
  choose,
}: {
  selected?: WishSetup;
  choose: (w?: WishSetup) => void;
}) {
  const [rows, set] = useState<WishEvent[][]>(),
    [error, fail] = useState(false),
    [busy, wait] = useState(false);
  async function load() {
    fail(false);
    wait(true);
    try {
      set(wishList(await getJSON<WishEvent[]>(wishPath)));
    } catch {
      set(undefined);
      fail(true);
    } finally {
      wait(false);
    }
  }
  return (
    <details className="full-field">
      <summary>
        {t("Start from a Wish", "从愿望建项")} ·{" "}
        {selected
          ? t("Review after creation", "建项后确认")
          : t("Optional", "可选")}
      </summary>
      <p>
        {t(
          "A Wish explains the intended result. Space rules are separate. The original stays private.",
          "愿望说明预期成果。空间另行提供规则。原话保持私密。",
        )}
      </p>
      <button type="button" disabled={busy} onClick={load}>
        {t("View my wishes", "查看我的愿望")}
      </button>
      {error && (
        <p role="alert">
          {t(
            "Unavailable. Retry or continue without a Wish.",
            "暂时无法读取。可以重试或直接建项。",
          )}
        </p>
      )}
      {rows?.length === 0 && (
        <p role="status">{t("No wishes yet", "暂无愿望")}</p>
      )}
      {!!rows?.length && (
        <label>
          Wish
          <select
            value={selected?.ID || ""}
            onChange={(e) => {
              const last = rows.find(([w]) => w.ID === e.target.value)?.at(-1);
              if (
                selected &&
                !confirm(
                  t(
                    "Clear these contribution fields?",
                    "清空当前填写的贡献信息？",
                  ),
                )
              )
                return;
              choose(
                last
                  ? {
                      ID: last.ID,
                      Expected: last.Seq,
                      Summary: "",
                      Contribution: "",
                      Verification: "",
                    }
                  : undefined,
              );
            }}
          >
            <option value="">{t("No wish", "不关联")}</option>
            {rows.map((g) => (
              <option key={g[0].ID} value={g[0].ID}>
                v{g.at(-1)!.Revision} · {g[0].Original.slice(0, 55)}
              </option>
            ))}
          </select>
        </label>
      )}
      {selected && (
        <>
          {fields.map((k) => (
            <label key={k}>
              {labels[k]}
              <input
                name={"wish" + k}
                autoComplete="off"
                maxLength={1000}
                value={selected[k]}
                onChange={(e) => choose({ ...selected, [k]: e.target.value })}
              />
            </label>
          ))}
          {incompleteWish(selected) && (
            <p role="status">
              {t(
                "Complete all three fields or remove the wish.",
                "请补齐三项或取消关联。",
              )}
            </p>
          )}
          {rows &&
            rows.find((g) => g[0].ID === selected.ID)?.at(-1)?.Seq !==
              selected.Expected && (
              <p role="alert">
                {t(
                  "Goal changed. Review, then reselect.",
                  "愿望已更新，请核对后重新选择。",
                )}
              </p>
            )}
          <button type="button" onClick={() => choose()}>
            {t("Remove from setup", "取消本次关联")}
          </button>
        </>
      )}
    </details>
  );
}

export function WishSetupReview({
  intent,
  project,
  name,
  csrf,
}: {
  intent: WishSetup;
  project: string;
  name: string;
  csrf: string;
}) {
  const [busy, wait] = useState(false),
    [message, report] = useState(""),
    [error, warn] = useState("");
  const [pending, hold] = useState<object>(),
    [fresh, update] = useState(intent.Expected),
    [changed, review] = useState(false);
  async function submit(action?: string) {
    wait(true);
    warn("");
    const { ID, Summary, Contribution, Verification } = intent;
    try {
      const cmd = action
        ? {
            ID,
            Expected: fresh,
            Action: action,
            Project: project,
            Request: crypto.randomUUID(),
            ...(action === "share"
              ? { Summary, Contribution, Verification }
              : {}),
          }
        : pending;
      if (!cmd) return;
      hold(cmd);
      const r = await postJSON(wishPath, csrf, cmd);
      if ([401, 403].includes(r.status)) {
        hold(undefined);
        warn(
          t(
            "Project access is required. Existing grants are unchanged.",
            "请核对项目权限。已有授权不变。",
          ),
        );
        return;
      }
      if (!r.ok && r.status !== 409) throw Error();
      const data = await getJSON<WishEvent[]>(wishPath);
      const grant = data
        .filter(
          (e) =>
            e.ID === ID &&
            e.Project === project &&
            ["share", "revoke"].includes(e.Action),
        )
        .at(-1);
      hold(undefined);
      if (!grant) {
        const latest = data.filter((e) => e.ID === ID).at(-1);
        if (latest) {
          update(latest.Seq);
          review(latest.Revision !== intent.Revision);
          if (latest.Revision === intent.Revision) {
            warn(
              t(
                "History changed. Review and confirm again.",
                "记录已更新，请核对后再次确认。",
              ),
            );
            return;
          }
        }
        warn(
          t(
            "Project saved. The wish changed. Review and link in My wishes.",
            "项目已保存。愿望已变化，请从「我的愿望」核对最新版本再关联。",
          ),
        );
        return;
      }
      report(
        grant.Action === "share"
          ? t("Linked to Wish", "已关联愿望") +
              " · v" +
              grant.Revision +
              " · " +
              grant.Summary
          : t("Project retained without sharing", "已保留项目，未分享"),
      );
    } catch {
      warn(
        t(
          "Project saved. Retry just the link with the same request.",
          "项目已保存。请按原请求核对关联，无需重新建项。",
        ),
      );
    } finally {
      wait(false);
    }
  }
  if (message) return <p role="status">{message}</p>;
  return (
    <section className="full-field">
      <strong>
        Wish · v{intent.Revision} · {t("Awaiting approval", "待确认分享")}
      </strong>
      <p>
        {t(
          "Sharing gives all readers and devices in this project access to these three fields until revoked.",
          "分享后，以下三项对该项目所有读取者及设备持续可见，直到你撤销。",
        )}{" "}
        · {name}
      </p>
      {fields.map((k) => (
        <p key={k}>
          {labels[k]} · {intent[k]}
        </p>
      ))}
      {error && <p role="alert">{error}</p>}
      {pending ? (
        <button type="button" disabled={busy} onClick={() => submit()}>
          {t("Check link", "核对关联")}
        </button>
      ) : (
        <>
          <button
            type="button"
            disabled={busy || changed}
            onClick={() => submit("share")}
          >
            {t("Share and link", "分享并关联")}
          </button>
          <button
            type="button"
            disabled={busy}
            onClick={() => submit("revoke")}
          >
            {t("Keep unlinked", "不关联")}
          </button>
        </>
      )}
    </section>
  );
}

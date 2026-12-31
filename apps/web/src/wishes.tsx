import { useEffect, useRef, useState } from "react";
import { Modal } from "./modal";
import { getResponse } from "./get-json";
import { postJSON } from "./post-json";
import { useDraftGuard } from "./use-draft-guard";
import { t } from "./pwa-language";
import {
  Outcomes,
  OutcomeRecord,
  SignSummary,
  SignEditor,
  readSigns,
  type Evidence,
  type Sign,
  type Decision,
} from "./wish-outcomes";
import "./wishes.css";

export const wishPath = "/app/board/workspace/wishes";
type Project = { id: string; name: string; archived?: boolean };
const fields = {
  Beneficiary: t("Who benefits", "受益人"),
  Pain: t("Original difficulty", "最初的痛点"),
  Vision: t("Current goal", "当前愿景"),
  Boundaries: t("Principles and limits", "原则与非目标"),
  AI: t("AI notes (separate from your words)", "AI 整理（与原话分开）"),
  Idea: t("Related Idea ID (reference only)", "关联 Idea 编号（仅引用）"),
};
type Goal = Partial<Record<keyof typeof fields, string | null>>;
const keys = Object.keys(fields) as (keyof Goal)[];
export type WishEvent = {
  ID: string;
  Seq: number;
  Request: string;
  Revision: number;
  At: string;
  Action: string;
  Goal?: Goal & { Signs?: Sign[] };
  Evidence?: Evidence;
  Decision?: Decision;
  Original: string;
  Source: string;
  Reason: string;
  Affected: string;
  Effective: string;
  Project: string;
  Summary: string;
  Contribution: string;
  Verification: string;
};
export function wishList(events: WishEvent[]) {
  const grouped = new Map<string, WishEvent[]>();
  for (const e of events) {
    if (!grouped.has(e.ID)) grouped.set(e.ID, []);
    grouped.get(e.ID)!.push(e);
  }
  return [...grouped.values()].sort((a, b) =>
    b.at(-1)!.At.localeCompare(a.at(-1)!.At),
  );
}
type Command = {
  ID: string;
  Action: string;
  Expected: number;
  Request: string;
  [k: string]: unknown;
};
function goalVersion(e: WishEvent) {
  return e.Action === "create" || e.Action === "revise";
}
function changes(e: WishEvent, prior?: WishEvent) {
  return keys
    .filter(
      (k) =>
        e.Goal?.[k] !== prior?.Goal?.[k] && (e.Goal?.[k] || prior?.Goal?.[k]),
    )
    .map((k) => (
      <p key={k}>
        {fields[k]} · {prior?.Goal?.[k] && prior.Goal[k] + " → "}
        {e.Goal?.[k] || "—"}
      </p>
    ));
}

export function Wishes({
  projects,
  csrf,
  offline = false,
}: {
  projects: Project[];
  offline?: boolean;
  csrf: string;
}) {
  const ref = useRef<HTMLDialogElement>(null);
  const [events, set] = useState<WishEvent[]>(),
    [id, pick] = useState(""),
    [busy, wait] = useState(false);
  const [error, warn] = useState(""),
    [note, report] = useState(""),
    [pending, hold] = useState<Command>();
  const [draftSeq, base] = useState<number>(),
    [shareDirty, sharing] = useState(false);
  const [evaluating, evaluate] = useState(false);
  const [dirty, edit] = useState(false),
    [epoch, reset] = useState(0);
  const groups = wishList(events || []),
    history = groups.find((g) => g[0].ID === id) || [];
  const latest = history.at(-1),
    versions = history.filter(goalVersion),
    current = versions.at(-1);
  const shares = new Map<string, WishEvent>();
  for (const e of history) {
    if (e.Action === "share") shares.set(e.Project, e);
    if (e.Action === "revoke") shares.delete(e.Project);
  }
  const stale = draftSeq !== undefined && draftSeq !== (latest?.Seq || 0);
  const leave = () =>
    (!dirty && !shareDirty && !evaluating && !pending) ||
    confirm(t("Leave and discard unsaved input?", "离开并放弃未保存输入？"));
  useDraftGuard(evaluating || dirty || shareDirty || !!pending, leave);
  function clear() {
    evaluate(false);
    edit(false);
    sharing(false);
    base(undefined);
    reset((x) => x + 1);
    warn("");
    report("");
  }
  function deny() {
    set(undefined);
    hold(undefined);
    pick("");
    clear();
    warn(
      t(
        "Cannot verify this session. Check access.",
        "无法核实当前会话，请检查访问权限。",
      ),
    );
  }
  async function refresh(command?: Command) {
    wait(true);
    warn("");
    try {
      const res = await getResponse(wishPath);
      if ([401, 403].includes(res.status)) {
        deny();
        return;
      }
      if (!res.ok) throw Error();
      const data: WishEvent[] = await res.json();
      set(data);
      if (!dirty && !shareDirty && !evaluating && !pending) reset((x) => x + 1);
      if (command && data.some((e) => e.Request === command.Request)) {
        hold(undefined);
        pick(command.ID);
        clear();
        report(t("Saved and checked", "已保存并核对"));
      }
    } catch {
      warn(
        t(
          "Cannot refresh. Check your connection and retry.",
          "暂时无法刷新，请联网后重试。",
        ),
      );
    } finally {
      wait(false);
    }
  }
  async function send(cmd: Command) {
    wait(true);
    warn("");
    report("");
    hold(cmd);
    try {
      const r = await postJSON(wishPath, csrf, cmd);
      if ([401, 403].includes(r.status)) {
        deny();
        return;
      }
      if (r.status === 409 || r.status === 400) {
        hold(undefined);
        warn(
          r.status === 409
            ? t(
                "Not saved. Refresh and compare history before editing again.",
                "未保存，版本已变。刷新对比历史后再编辑。",
              )
            : t(
                "Not saved. Check fields, Idea and project.",
                "未保存，请核对输入、Idea 和项目。",
              ),
        );
        return;
      }
      if (!r.ok) throw Error();
      await refresh(cmd);
    } catch {
      warn(
        t(
          "Receipt missing. Check before retrying.",
          "暂时无法确认是否已保存。请核对回执。",
        ),
      );
    } finally {
      wait(false);
    }
  }
  function save(Action: string, values: object) {
    if (stale) return;
    void send({
      ID: id || crypto.randomUUID(),
      Action,
      Expected: latest?.Seq || 0,
      Request: crypto.randomUUID(),
      ...values,
    });
  }
  function name(p: string) {
    return projects.find((x) => x.id === p)?.name || p;
  }
  const disconnected = useRef(offline);
  useEffect(() => {
    if (offline) {
      disconnected.current = true;
      return;
    }
    if (disconnected.current && !busy) {
      disconnected.current = false;
      if (ref.current?.open || pending) void refresh(pending);
    }
  }, [offline, busy]);
  const title = t("My wishes", "我的愿望");
  return (
    <>
      <button
        type="button"
        disabled={offline}
        onClick={() => {
          ref.current?.showModal();
          void refresh(pending);
        }}
      >
        Wish
      </button>
      <Modal
        dialog={ref}
        label={title}
        heading={<strong>{title}</strong>}
        busy={busy}
        className="wishes"
        onDismiss={() => ref.current?.close()}
      >
        {offline && (
          <p role="status">
            {t(
              "Offline. Keeping this draft here until reconnection.",
              "暂时离线，草稿保留在此页面，恢复连接后自动核对。",
            )}
          </p>
        )}
        <fieldset disabled={offline}>
          <div className="wish-actions">
            <button disabled={busy} onClick={() => refresh(pending)}>
              {pending ? t("Check receipt", "核对回执") : t("Refresh", "刷新")}
            </button>
            {pending && (
              <button disabled={busy} onClick={() => send(pending)}>
                {t("Retry same request", "按原请求重试")}
              </button>
            )}
            {note && <span role="status">{note}</span>}
          </div>
          {error && <p role="alert">{error}</p>}
          {(dirty || shareDirty || evaluating) && !pending && (
            <small>
              {t(
                "Unsaved. Save or clear this draft before switching actions.",
                "尚未保存。请先保存或清除当前草稿再进行其他操作。",
              )}
            </small>
          )}
          {dirty && (
            <button
              disabled={busy || !!pending}
              onClick={() => {
                if (leave()) clear();
              }}
            >
              {t("Discard goal edits", "放弃愿景修改")}
            </button>
          )}
          {events && (
            <fieldset disabled={busy || !!pending}>
              <label>
                {t("Private to you", "仅自己可见")}
                <select
                  value={id}
                  onChange={(e) => {
                    if (leave()) {
                      pick(e.target.value);
                      clear();
                    }
                  }}
                >
                  <option value="">{t("New wish", "新愿望")} </option>
                  {groups.map(([e]) => (
                    <option key={e.ID} value={e.ID}>
                      {e.Original.slice(0, 70)}
                    </option>
                  ))}
                </select>
              </label>
              {latest && (
                <>
                  <blockquote>{history[0].Original}</blockquote>
                  <small>
                    {history[0].Source || t("Your words", "本人原话")} ·{" "}
                    {new Date(history[0].At).toLocaleString()} · v
                    {latest.Revision}
                  </small>
                </>
              )}
              {stale && (
                <div role="alert">
                  {t(
                    "Changed elsewhere. Compare history below. Your draft is still here.",
                    "已在别处修改。草稿已保留，请对照下方历史。",
                  )}
                  <button
                    onClick={() => {
                      if (leave()) clear();
                    }}
                  >
                    {t("Discard draft and reload", "放弃草稿并载入新版")}
                  </button>
                </div>
              )}
              <fieldset disabled={evaluating}>
                <form
                  key={epoch}
                  autoComplete="off"
                  onChange={() => {
                    edit(true);
                    base((x) => x ?? latest?.Seq ?? 0);
                  }}
                  onSubmit={(e) => {
                    e.preventDefault();
                    const data = new FormData(e.currentTarget),
                      value = (k: string) => String(data.get(k) || "");
                    const Goal = Object.fromEntries(
                      keys.map((k) => [
                        k,
                        value(k) || (k === "Idea" ? null : ""),
                      ]),
                    );
                    save(id ? "revise" : "create", {
                      Goal: { ...Goal, Signs: readSigns(data) },
                      ...(id
                        ? {
                            Reason: value("Reason"),
                            Affected: value("Affected"),
                            Effective: value("Effective"),
                          }
                        : {
                            Original: value("Original"),
                            Source: value("OriginalSource"),
                          }),
                    });
                  }}
                >
                  {!id && (
                    <label>
                      {t("What do you wish for?", "你想实现什么？")}
                      <textarea name="Original" required maxLength={2000} />
                    </label>
                  )}
                  <details open={!!latest}>
                    <summary>{t("Goal and boundaries", "愿景与边界")}</summary>
                    <div className="wish-fields">
                      {!id && (
                        <label>
                          {t("Source", "来源")}
                          <input name="OriginalSource" />
                        </label>
                      )}
                      {keys.map((k) => (
                        <label key={k}>
                          {fields[k]}
                          <input
                            name={k}
                            defaultValue={current?.Goal?.[k] || ""}
                          />
                        </label>
                      ))}
                      <SignEditor
                        initial={current?.Goal?.Signs}
                        changed={() => {
                          edit(true);
                          base((x) => x ?? latest?.Seq ?? 0);
                        }}
                      />
                      {id && (
                        <>
                          <label>
                            {t("Why change?", "调整原因")}
                            <input required name="Reason" />
                          </label>
                          <label>
                            {t(
                              "Affected conditions and contributions",
                              "受影响的条件和项目贡献",
                            )}
                            <input required name="Affected" />
                          </label>
                          <label>
                            {t(
                              "Applies from (default today)",
                              "适用日期（默认今天）",
                            )}
                            <input type="date" name="Effective" />
                          </label>
                        </>
                      )}
                    </div>
                  </details>
                  <button
                    disabled={stale || shareDirty}
                    className="new-project"
                  >
                    {id
                      ? t("Save new version", "保存新版本")
                      : t("Save privately", "私密保存")}
                  </button>
                </form>
              </fieldset>
              {latest && (
                <>
                  <fieldset disabled={dirty || shareDirty}>
                    <Outcomes
                      key={epoch}
                      history={history}
                      signs={current?.Goal?.Signs || []}
                      changed={() => {
                        evaluate(true);
                        base((x) => x ?? latest.Seq);
                      }}
                      save={save}
                      disabled={stale}
                    />
                    {evaluating && (
                      <button
                        type="button"
                        onClick={() => {
                          if (leave()) clear();
                        }}
                      >
                        {t("Discard review draft", "放弃本次复核草稿")}
                      </button>
                    )}
                  </fieldset>
                  <fieldset disabled={evaluating}>
                    <details>
                      <summary>
                        {t("Project access", "项目分享")} · {shares.size}
                      </summary>
                      {[...shares.values()].map((e) => (
                        <p key={e.Seq}>
                          {name(e.Project)} · v{e.Revision} · {e.Summary} ·{" "}
                          {e.Contribution} · {e.Verification}{" "}
                          <button
                            disabled={dirty || shareDirty || stale}
                            onClick={() => {
                              if (
                                confirm(
                                  t(
                                    "Stop future reads by ",
                                    "停止以下项目后续读取，保留历史 · ",
                                  ) +
                                    name(e.Project) +
                                    "?",
                                )
                              )
                                save("revoke", { Project: e.Project });
                            }}
                          >
                            {t("Revoke", "撤销分享")}
                          </button>
                        </p>
                      ))}
                      <form
                        key={epoch}
                        autoComplete="off"
                        onChange={() => {
                          sharing(true);
                          base((x) => x ?? latest?.Seq ?? 0);
                        }}
                        onSubmit={(e) => {
                          e.preventDefault();
                          const d = new FormData(e.currentTarget),
                            Project = String(d.get("Project")),
                            Summary = String(d.get("Summary")),
                            Contribution = String(d.get("Contribution")),
                            Verification = String(d.get("Verification"));
                          if (
                            confirm(
                              t(
                                "Replace the visible goal for everyone with read access to ",
                                "向所有有读取权的成员和设备分享以下目标，替换原授权 · ",
                              ) +
                                name(Project) +
                                "\n" +
                                [Summary, Contribution, Verification].join(
                                  "\n",
                                ),
                            )
                          )
                            save("share", {
                              Project,
                              Summary,
                              Contribution,
                              Verification,
                            });
                        }}
                      >
                        <label>
                          {t("Project", "项目")}
                          <select name="Project" required>
                            <option value="">—</option>
                            {projects
                              .filter((p) => !p.archived)
                              .map((p) => (
                                <option key={p.id} value={p.id}>
                                  {p.name}
                                </option>
                              ))}
                          </select>
                        </label>
                        <label>
                          {t("Shared goal", "分享的目标")}
                          <textarea required name="Summary" />
                        </label>
                        <label>
                          {t("Expected contribution", "预期贡献")}
                          <input required name="Contribution" />
                        </label>
                        <label>
                          {t("How to verify", "如何验证")}
                          <input required name="Verification" />
                        </label>
                        {dirty && (
                          <small>
                            {t("Save the goal first", "请先保存愿景修改")}
                          </small>
                        )}
                        {shareDirty && (
                          <button
                            type="reset"
                            onClick={() => {
                              sharing(false);
                              if (!dirty) base(undefined);
                            }}
                          >
                            {t("Clear sharing draft", "清除分享草稿")}
                          </button>
                        )}
                        <button disabled={dirty || stale}>
                          {t("Review sharing", "核对分享范围")}
                        </button>
                      </form>
                    </details>
                  </fieldset>
                  <details>
                    <summary>
                      {t("History", "历史记录")} · {history.length}
                    </summary>
                    {[...history].reverse().map((e) => (
                      <div key={e.Seq} className="wish-history">
                        <strong>
                          v{e.Revision} · {new Date(e.At).toLocaleString()}
                        </strong>
                        {e.Action === "observe" || e.Action === "decide" ? (
                          <OutcomeRecord
                            event={e}
                            original={history[0].Original}
                          />
                        ) : goalVersion(e) ? (
                          <>
                            {changes(e, versions[versions.indexOf(e) - 1])}
                            {e.Goal?.Signs?.map((s) => (
                              <SignSummary sign={s} key={s.Change} />
                            ))}
                            <p>
                              {e.Effective} {e.Reason} {e.Affected}
                            </p>
                          </>
                        ) : (
                          <p>
                            {name(e.Project)} ·{" "}
                            {e.Action === "prepare"
                              ? t("Private plan", "私有建项意向")
                              : e.Summary || t("Revoked", "已撤销")}{" "}
                            {e.Contribution} {e.Verification}
                          </p>
                        )}
                      </div>
                    ))}
                  </details>
                </>
              )}
            </fieldset>
          )}
        </fieldset>
      </Modal>
    </>
  );
}

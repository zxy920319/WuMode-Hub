import { useState } from "react";
import { t } from "./pwa-language";
import type { WishEvent } from "./wishes";

const unknown = t("Unknown", "未知");
const signFields = {
  Change: t("Observable change", "可观察的变化"),
  Baseline: t("Baseline (blank if unknown)", "基线（未知可留空）"),
  Target: t("Target", "目标"),
  Window: t("Time window", "观察窗口"),
  Source: t("Evidence source", "证据来源"),
  Guard: t("Must preserve", "不可牺牲的条件"),
};
const factFields = {
  Reference: t("Evidence reference", "证据出处"),
  Version: t("Result version", "成果版本"),
  Observation: t("Observed result", "实际结果"),
  Sample: t("Sample and size", "样本和数量"),
  Gaps: t("Untested areas", "未测部分"),
};
const handoffFields = {
  Purpose: t("Original purpose", "原目的"),
  Decision: t("Key decision", "关键决定"),
  Verified: t("Verified result", "已验证结果"),
  Next: t("Next step", "下一步"),
};
const driftFields = {
  Change: t("What changed", "偏离了什么"),
  Cost: t("Cost", "代价"),
  Simpler: t("Simpler option", "更简单的选择"),
};
const levels = {
  task: t("Task", "任务"),
  delivery: t("Delivery", "系统交付"),
  experience: t("User experience", "用户体验"),
};
const assessments = {
  unknown,
  partial: t("Partially met", "部分满足"),
  met: t("Met", "满足"),
  unmet: t("Unmet", "未满足"),
};
const decisions = {
  continue: t("Continue", "继续"),
  adjust: t("Adjust", "调整"),
  realized: t("Realized", "已实现"),
  release: t("Let go", "放下"),
};

type Values<T> = Record<keyof T, string>;
export type Sign = Values<typeof signFields>;
export type Decision = keyof typeof decisions;
export type Evidence = Values<typeof factFields> & {
  Sign: Sign;
  Kind: keyof typeof levels;
  Assessment: keyof typeof assessments;
  AIReference: string;
  Handoff?:
    | (Values<typeof handoffFields> & {
        Repeats: number | null;
        Repeated: string;
      })
    | null;
  Drift?: Values<typeof driftFields> | null;
};
const signKeys = Object.keys(signFields) as (keyof Sign)[];
const same = (a: Sign, b: Sign) => signKeys.every((k) => a[k] === b[k]);
export function readSigns(d: FormData) {
  return d
    .getAll("Change")
    .map((_, i) =>
      Object.fromEntries(signKeys.map((k) => [k, d.getAll(k)[i]])),
    );
}
export function SignEditor({
  initial,
  changed,
}: {
  initial?: Sign[];
  changed: () => void;
}) {
  const [rows, set] = useState(() =>
    (initial || []).map(
      (value, i) => ({ id: String(i), value }) as { id: string; value?: Sign },
    ),
  );
  return (
    <>
      {rows.map(({ id, value }, i) => (
        <fieldset key={id}>
          <legend>
            {t("Success sign", "成功标志")} {i + 1}
          </legend>
          {signKeys.map((k) => (
            <label key={k}>
              {signFields[k]}
              <input
                name={k}
                required={k !== "Baseline" && k !== "Guard"}
                defaultValue={value?.[k] || ""}
              />
            </label>
          ))}
          <button
            type="button"
            onClick={() => {
              if (
                !confirm(
                  t(
                    "Remove from this draft only?",
                    "仅从本次草稿移除？保留历史。",
                  ),
                )
              )
                return;
              set(rows.filter((r) => r.id !== id));
              changed();
            }}
          >
            {t("Remove sign", "移除标志")}
          </button>
        </fieldset>
      ))}
      <button
        type="button"
        onClick={() => {
          set([...rows, { id: crypto.randomUUID() }]);
          changed();
        }}
      >
        {t("Add success sign", "添加成功标志")}
      </button>
    </>
  );
}
export function SignSummary({ sign }: { sign: Sign }) {
  return (
    <p>
      <strong>{sign.Change}</strong> · {sign.Baseline || unknown} →{" "}
      {sign.Target} · {sign.Window} · {sign.Source}{" "}
      {sign.Guard && " · " + sign.Guard}
    </p>
  );
}
function lines(labels: Record<string, string>, data: Record<string, unknown>) {
  return Object.entries(labels).map(([k, label]) => (
    <p key={k}>
      {label} · {String(data[k])}
    </p>
  ));
}
export function OutcomeRecord({
  event,
  original,
}: {
  event: WishEvent;
  original: string;
}) {
  const e = event.Evidence;
  if (event.Decision)
    return (
      <p>
        {t("My decision", "本人决定")} · {decisions[event.Decision]} ·{" "}
        {event.Reason}
      </p>
    );
  if (!e) return null;
  return (
    <div>
      <strong>
        {levels[e.Kind]} · {e.Sign.Change}
      </strong>
      {lines(factFields, e)}
      {e.Kind === "experience" && (
        <p>
          {t("AI assessment (imported)", "AI 判断（转录）")} ·{" "}
          {assessments[e.Assessment]} {e.AIReference}
        </p>
      )}
      {e.Handoff && (
        <>
          {lines(handoffFields, e.Handoff)}
          <p>
            {t("Repeated explanations", "重复解释次数")} ·{" "}
            {e.Handoff.Repeats ?? unknown} {e.Handoff.Repeated}
          </p>
        </>
      )}
      {e.Drift && (
        <>
          <blockquote>{original}</blockquote>
          {lines(driftFields, e.Drift)}
        </>
      )}
    </div>
  );
}
function inputs(labels: Record<string, string>) {
  return Object.entries(labels).map(([k, label]) => (
    <label key={k}>
      {label}
      <input required name={k} />
    </label>
  ));
}
function values(d: FormData, labels: Record<string, string>) {
  return Object.fromEntries(Object.keys(labels).map((k) => [k, d.get(k)]));
}
function options(labels: Record<string, string>) {
  return Object.entries(labels).map(([k, label]) => (
    <option key={k} value={k}>
      {label}
    </option>
  ));
}
export function Outcomes({
  history,
  signs,
  save,
  changed,
  disabled,
}: {
  history: WishEvent[];
  signs: Sign[];
  save: (action: string, fields: object) => void;
  changed: () => void;
  disabled: boolean;
}) {
  const [kind, select] = useState("experience"),
    [handoff, take] = useState(false),
    [drift, show] = useState(false),
    [assessment, assess] = useState("unknown");
  const [mode, choose] = useState("observe");
  const [issue, explain] = useState("");
  const revision = history.at(-1)!.Revision;
  const decision = history
    .filter((e) => e.Revision === revision && e.Action === "decide")
    .at(-1);
  return (
    <section>
      <h3>{t("Have things improved?", "真的有帮助吗？")}</h3>
      <p>
        {t("My decision", "本人决定")} ·{" "}
        {decision?.Decision
          ? decisions[decision.Decision] + " · " + decision.Reason
          : t("Undecided", "尚未决定")}
      </p>
      {!signs.length && (
        <p>
          {t(
            "Unknown. Add a success sign to track evidence.",
            "未知。添加成功标志后可以记录证据。",
          )}
        </p>
      )}
      {signs.map((sign) => {
        const matching = history.filter(
          (e) => e.Evidence && same(e.Evidence.Sign, sign),
        );
        const benefit = matching
          .filter((e) => e.Evidence?.Kind === "experience")
          .at(-1);
        return (
          <div key={sign.Change} className="wish-history">
            <SignSummary sign={sign} />
            <p>
              {t("AI assessment", "AI 判断")} ·{" "}
              {benefit?.Evidence
                ? assessments[benefit.Evidence.Assessment] +
                  " · v" +
                  benefit.Revision +
                  " " +
                  benefit.Evidence.AIReference
                : unknown}
            </p>
            {!benefit && (
              <p>{t("User experience unverified", "缺少受益证据")}</p>
            )}
            {[...matching].reverse().map((e) => (
              <details key={e.Seq}>
                <summary>
                  v{e.Revision} · {levels[e.Evidence!.Kind]} ·{" "}
                  {e.Evidence!.Observation}
                </summary>
                <OutcomeRecord event={e} original={history[0].Original} />
              </details>
            ))}
          </div>
        );
      })}
      <details>
        <summary>{t("Review results or decide", "记录证据或作出决定")}</summary>
        <p>
          {t(
            "Private. No project will be closed.",
            "仅本人可见。不会自动关闭任何项目。",
          )}
        </p>
        {issue && <p role="alert">{issue}</p>}
        <form
          onChange={() => {
            explain("");
            changed();
          }}
          autoComplete="off"
          onSubmit={(event) => {
            event.preventDefault();
            const d = new FormData(event.currentTarget);
            if (mode === "decide") {
              save("decide", {
                Decision: d.get("Decision"),
                Reason: d.get("Reason"),
              });
              return;
            }
            if (kind === "experience" && handoff) {
              const count = d.get("Repeats"),
                what = String(d.get("Repeated") || "").trim();
              if (Number(count) > 0 !== !!what) {
                explain(
                  t(
                    "Describe repeated items only when the count is positive.",
                    "次数大于零时请填写重复内容，零次或未测时留空。",
                  ),
                );
                return;
              }
              if (assessment === "met" && (!count || Number(count) > 0)) {
                explain(
                  t(
                    "Unmeasured or repeated explanations cannot establish a seamless handoff.",
                    "次数未测或仍需重复解释，无法判定无重复接手已满足。",
                  ),
                );
                return;
              }
            }
            save("observe", {
              Evidence: {
                Sign: signs[Number(d.get("Sign"))],
                Kind: kind,
                ...values(d, factFields),
                Assessment: kind === "experience" ? assessment : "unknown",
                AIReference: String(d.get("AIReference") || ""),
                Handoff:
                  kind === "experience" && handoff
                    ? {
                        ...values(d, handoffFields),
                        Repeats: d.get("Repeats")
                          ? Number(d.get("Repeats"))
                          : null,
                        Repeated: d.get("Repeated"),
                      }
                    : null,
                Drift: drift ? values(d, driftFields) : null,
              },
            });
          }}
        >
          <label>
            {t("Record", "记录")}
            <select
              name="Mode"
              value={mode}
              onChange={(e) => choose(e.target.value)}
            >
              <option value="observe">{t("Evidence", "证据")}</option>
              <option value="decide">{t("My decision", "本人决定")}</option>
            </select>
          </label>
          {mode === "decide" ? (
            <>
              <label>
                {t("Decision", "决定")}
                <select name="Decision" required defaultValue="">
                  <option value="">—</option>
                  {options(decisions)}
                </select>
              </label>
              <label>
                {t("Reason", "原因")}
                <input name="Reason" required />
              </label>
            </>
          ) : (
            !!signs.length && (
              <>
                <label>
                  {t("Success sign", "成功标志")}
                  <select name="Sign">
                    {signs.map((s, i) => (
                      <option key={s.Change} value={i}>
                        {s.Change}
                      </option>
                    ))}
                  </select>
                </label>
                <label>
                  {t("Evidence type", "证据类型")}
                  <select
                    name="Kind"
                    value={kind}
                    onChange={(e) => select(e.target.value)}
                  >
                    {options(levels)}
                  </select>
                </label>
                {inputs(factFields)}
                {kind === "experience" && (
                  <>
                    <label>
                      {t("Imported AI assessment", "转录 AI 判断")}
                      <select
                        name="Assessment"
                        value={assessment}
                        onChange={(e) => assess(e.target.value)}
                      >
                        {options(assessments)}
                      </select>
                    </label>
                    {assessment !== "unknown" && (
                      <label>
                        {t("AI reference and reasoning", "AI 判断出处和依据")}
                        <input required name="AIReference" />
                      </label>
                    )}
                    <label className="wish-toggle">
                      <input
                        type="checkbox"
                        name="Handoff"
                        checked={handoff}
                        onChange={(e) => take(e.target.checked)}
                      />
                      {t("New session handoff", "新会话接手")}
                    </label>
                    {handoff && (
                      <>
                        {inputs(handoffFields)}
                        <label>
                          {t(
                            "Repeat count (blank if unmeasured)",
                            "重复解释次数（未测留空）",
                          )}
                          <input type="number" min="0" name="Repeats" />
                        </label>
                        <label>
                          {t("What needed explaining?", "重复解释了什么？")}
                          <input name="Repeated" />
                        </label>
                      </>
                    )}
                  </>
                )}
                <label className="wish-toggle">
                  <input
                    type="checkbox"
                    name="Drift"
                    checked={drift}
                    onChange={(e) => show(e.target.checked)}
                  />
                  {t("Found a deviation", "发现实际偏离")}
                </label>
                {drift && inputs(driftFields)}
              </>
            )
          )}
          <button disabled={disabled || (mode === "observe" && !signs.length)}>
            {mode === "observe"
              ? t("Save evidence", "记录证据")
              : t("Record my decision", "确认本人决定")}
          </button>
        </form>
      </details>
    </section>
  );
}

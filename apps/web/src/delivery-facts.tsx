import { HubIcon } from "./hub-icon";
import { useEffect, useState } from "react";
import { t } from "./pwa-language";

type Fact = {
  Kind: string;
  Ticket: string;
  Criterion: string;
  Version: number;
  Subject: string;
  Summary: string;
  Evidence: string;
  Coverage: string;
  SHA: string;
  Environment: string;
  Reverts: string;
};
export type Revision = { ID: string; Actor: string; At: string; Fact: Fact };
type Row = {
  Data?: { Sections?: Record<string, string> };
  Facts: Revision[];
  ID: string;
  URL: string;
  SHA: string;
  Number: number;
  Merged: string | null;
};
const labels: Record<string, string> = {
  link: t("Contribution", "票据贡献"),
  unlink: t("Unlinked", "已撤链"),
  check: t("Check", "检查"),
  release: t("Release", "发布"),
  deployment: t("Deployment", "部署"),
  runtime: t("Runtime", "运行"),
  review: t("Review", "评审"),
  rollback: t("Rollback", "回滚"),
};
function latest(rows: Revision[], ticket: string, criterion: string) {
  return [...rows]
    .reverse()
    .find(
      (x) =>
        ["link", "unlink"].includes(x.Fact.Kind) &&
        x.Fact.Ticket === ticket &&
        x.Fact.Criterion === criterion,
    );
}
export function TicketContributions({
  project,
  ticket,
}: {
  project: string;
  ticket: string;
}) {
  const [rows, show] = useState<Row[]>([]);
  const [failed, fail] = useState(false);
  useEffect(() => {
    const ctrl = new AbortController();
    fetch("/app/board/workspace/changes/" + project, {
      cache: "no-store",
      redirect: "error",
      signal: ctrl.signal,
    })
      .then(async (res) => {
        if (!res.ok) throw Error();
        const data: Row[] = await res.json();
        if (!ctrl.signal.aborted) show(data);
      })
      .catch(() => {
        if (!ctrl.signal.aborted) fail(true);
      });
    return () => ctrl.abort();
  }, [project, ticket]);
  if (failed)
    return <p>{t("Contribution history unavailable", "贡献记录暂不可用")}</p>;
  return (
    <>
      {rows.flatMap((row) =>
        row.Facts.filter(
          (r) =>
            r.Fact.Ticket === ticket &&
            r.Fact.Kind === "link" &&
            r === latest(row.Facts, ticket, r.Fact.Criterion),
        ).map(({ ID, Fact: f }) => (
          <p key={ID}>
            <a href={row.URL} target="_blank" rel="noreferrer">
              PR #{row.Number}
            </a>{" "}
            · {f.Criterion} v{f.Version} · {f.Coverage} · {f.Summary}{" "}
            <a href={f.Evidence} target="_blank" rel="noreferrer">
              {t("Source", "来源")}
            </a>
          </p>
        )),
      )}
    </>
  );
}

export function DeliveryFacts({
  row,
  rows,
  project,
  save,
  disabled,
  archived,
}: {
  row: Row;
  rows: Row[];
  project: string;
  save: (a: string, b: string, n: string) => Promise<boolean | undefined>;
  disabled: boolean;
  archived: boolean;
}) {
  const [kind, select] = useState("link");
  const [saving,setSaving]=useState(false);
  const [notice,report]=useState("");
  const [tickets, list] = useState<
    { ID: string; Title: string; Key: string }[]
  >([]);
  const [failed, fail] = useState(false);
  const [ticket, choose] = useState("");
  const [criterion, setAC] = useState("");
  const link = kind === "link" || kind === "unlink";
  const prior=link && ticket ? latest(row.Facts,ticket,criterion.trim()) : undefined;
  const evidence = kind !== "rollback" && !link;
  async function load() {
    try {
      const res = await fetch("/app/board/" + project, {
        cache: "no-store",
        redirect: "error",
      });
      if (!res.ok) throw Error();
      list(await res.json());
      fail(false);
    } catch {
      fail(true);
    }
  }
  return (
    <section>
      {row.Facts.map(({ Fact: f, ID, At, Actor }) => (
        <details key={ID}>
          <summary>
            {labels[f.Kind]} · {f.Subject} {f.Criterion} {f.Coverage} ·{" "}
            {f.Summary}
          </summary>
          <small>
            {At} · {Actor}
          </small>
          {f.Kind === "link" && (
            <p>
              v{f.Version} · {tickets.find((x) => x.ID === f.Ticket)?.Key || f.Subject || f.Ticket}
            </p>
          )}
          {f.Kind === "rollback" && (
            <p><HubIcon name="Undo2" /> {rows.find((x) => x.ID === f.Reverts)?.URL}</p>
          )}
          {f.SHA && (
            <p>
              {f.Environment} · {f.SHA}{" "}
              {f.SHA !== row.SHA && t("Different revision", "与合并版本不同")}
            </p>
          )}
          {f.Kind !== "unlink" && (
            <a href={f.Evidence} target="_blank" rel="noreferrer">
              {t("Source", "来源")}
            </a>
          )}
        </details>
      ))}
      {!archived && (
        <details
          onToggle={(e) => {
            if (e.currentTarget.open && !tickets.length) void load();
          }}
        >
          <summary>
            {t("Record evidence or link a ticket", "补充证据或关联票据")}
          </summary>
          <form
            onSubmit={async (e) => {
              e.preventDefault();
              if(disabled || saving)return;
              const form=e.currentTarget;
              const fields=Object.fromEntries(new FormData(form));
              if(link) fields.Criterion=criterion.trim();
              setSaving(true);report("");
              try {
                if(await save("fact",row.ID,JSON.stringify({...fields,Kind:kind,Previous:prior?.ID}))){
                  form.reset();choose("");setAC("");select("link");
                  report(t("Recorded","已记录")+" · "+labels[kind]+" "+(tickets.find(x=>x.ID===ticket)?.Key || "")+" "+criterion);
                }
              } finally {setSaving(false)}
            }}
          >
            <p role="status">{notice}</p>
            <fieldset disabled={disabled || saving}>
            <label>
              {t("Type", "类型")}
              <select value={kind} onChange={(e) => {select(e.target.value);choose("");setAC("");report("")}}>
                {Object.entries(labels).map(([k, v]) => (
                  <option key={k} value={k}>
                    {v}
                  </option>
                ))}
              </select>
            </label>
            {link && (
              <>
                {failed && (
                  <span role="alert">
                    {t("Cannot read tickets", "票据读取失败")}
                  </span>
                )}
                <label>
                  {t("Ticket", "票据")}
                  {tickets
                    .filter((x) =>
                      row.Data?.Sections?.Work?.split(
                        /[^A-Za-z0-9_-]+/,
                      ).includes(x.Key),
                    )
                    .map((x) => (
                      <button
                        type="button"
                        key={x.ID}
                        onClick={() => {choose(x.ID);setAC("")}}
                      >
                        {t("Suggested from PR", "PR 中提到")} · {x.Key}
                      </button>
                    ))}
                  <select
                    name="Ticket"
                    required
                    value={ticket}
                    onChange={(e) => {choose(e.target.value);setAC("")}}
                  >
                    <option value="">—</option>
                    {tickets.map((x) => (
                      <option key={x.ID} value={x.ID}>
                        {x.Key} · {x.Title}
                      </option>
                    ))}
                  </select>
                </label>
                <label>
                  AC
                  <input
                    name="Criterion"
                    placeholder="AC-1"
                    value={criterion}
                    onChange={(e) => setAC(e.target.value)}
                  />
                </label>
                {ticket && <small>{t("Previous record","上一条记录")} · {prior ? labels[prior.Fact.Kind]+" · "+prior.ID : t("None","无")}</small>}
                {kind === "link" && (
                  <label>
                    {t("Coverage", "覆盖")}
                    <select name="Coverage">
                      <option value="partial">{t("Partial", "部分")}</option>
                      <option value="full">{t("Full", "完整")}</option>
                      <option value="none">{t("None", "未覆盖")}</option>
                    </select>
                  </label>
                )}
              </>
            )}
            {kind === "rollback" && (
              <label>
                {t("Original PR", "原交付")}
                <select name="Reverts" required defaultValue="">
                  <option value="">{t("Select original PR","选择原交付")}</option>
                  {rows
                    .filter((x) => x.ID !== row.ID && x.Merged)
                    .map((x) => (
                      <option key={x.ID} value={x.ID}>
                        {x.URL}
                      </option>
                    ))}
                </select>
              </label>
            )}
            {evidence && (
              <>
                <label>
                  SHA
                  <input
                    required
                    name="SHA"
                    pattern="[0-9a-f]{40}"
                    placeholder={row.SHA}
                  />
                </label>
                <label>
                  {t("Environment", "环境")}
                  <input
                    name="Environment"
                    required={["deployment", "runtime"].includes(kind)}
                  />
                </label>
                <label>
                  {t("Result", "结果")}
                  <select name="Coverage">
                    <option value="unknown">{t("Unknown", "未核实")}</option>
                    <option value="pass">{t("Pass", "通过")}</option>
                    <option value="fail">{t("Fail", "失败")}</option>
                  </select>
                </label>
              </>
            )}
            <label>
              {t("Contribution or reason", "贡献说明或理由")}
              <textarea name="Summary" required />
            </label>
            {kind !== "unlink" && (
              <label>
                {t("Evidence URL", "证据链接")}
                <input
                  name="Evidence"
                  type="url"
                  required
                  placeholder="https://…"
                />
              </label>
            )}
            <button disabled={disabled || saving}>{t("Record", "记录")}</button>
            </fieldset>
          </form>
        </details>
      )}
    </section>
  );
}

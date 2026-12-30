import { getJSON } from "./get-json";
import { postJSON } from "./post-json";
import { useEffect, useState } from "react";
import { FileLibrary } from "./file-library";
import { useLive } from "./live";
import { publicationDiff } from "./document-model.js";
import { t } from "./pwa-language";
type Charter = {
  slot: string;
  space_id?: string;
  change_note?: string;
  version: number;
  document_id: string;
  source_project: string;
  title: string;
  body: string;
  reason: string;
  revision: number;
};
type Doc = {
  id: string;
  title: string;
  published: number;
  revisions: { revision: number; body: string }[];
};
type Overview = {
  wish_goals?: {revision:number;summary:string;contribution:string;verification:string}[];
  Principles: Charter[];
  Spaces?: { id: string; version: number }[];
  Repository: {
    name?: string;
    branch?: string;
    success?: string;
    retry?: number;
    deferred?: number;
  };
};
const base = "/app/board/workspace";
export function ProjectCharter({
  project,
  projects,
  csrf,
}: {
  project: string;
  projects: { id: string; name: string; archived: boolean }[];
  csrf: string;
}) {
  const [overview, set] = useState<Overview>();
  const [source, pick] = useState(project);
  const [docs, list] = useState<Doc[]>([]);
  const [candidate, select] = useState<Doc>();
  const [failed, fail] = useState(false);
  const [busy, wait] = useState(false);
  const [receipt,report]=useState("");
  const [reason, write] = useState("");
  const [space, chooseSpace] = useState("");
  const [revision, refresh] = useState(0);
  useLive("projects", () => refresh((v) => v + 1), busy);
  const target = overview?.Spaces?.find((s) => s.id === space);
  const slot = space
    ? "space:" + space
    : source === project
      ? "local"
      : "inherited";
  const current = overview?.Principles.find((x) => x.slot === slot);
  const body =
    candidate?.revisions.find((v) => v.revision === candidate.published)
      ?.body || "";
  const diff = publicationDiff(current?.body || "", body);
  useEffect(() => {
    let alive = true;
    set(undefined);
    getJSON<Overview>(base + "/overview/" + project)
      .then((v) => {
        if (alive) set(v);
      })
      .catch(() => fail(true));
    return () => {
      alive = false;
    };
  }, [project, revision]);
  useEffect(() => {
    let alive = true;

    getJSON<Doc[]>(base + "/specs/" + source)
      .then((rows) => {
        if (alive) {
          list(rows);
          select((old) =>
            old &&
            rows.some((d) => d.id === old.id && d.published === old.published)
              ? old
              : undefined,
          );
        }
      })
      .catch(() => fail(true));
    return () => {
      alive = false;
    };
  }, [source, revision]);
  const impact = [
    (current?.title||"—")+" v"+(current?.revision??0)+" → "+(candidate?.title||"—")+" v"+(candidate?.published??0),
    t("Source project","来源项目")+" · "+source,
    space ? "Space · "+space+t(" · all current and future members follow new publications"," · 当前及新成员将跟随最新发布版") :
      project+t(" · project readers will use this fixed revision"," · 本项目读者将使用该固定版本")
  ].join("\n");
  const changeScope = ()=> !(candidate || reason.trim()) ||
    confirm(t("Changing scope clears the selection and reason. Continue?","更换范围会清除当前选择和理由，确定继续？"));
  async function adopt() {
    if (!candidate || !body || busy || !overview || !reason.trim() || !confirm(impact+"\n"+reason+"\n"+t("Confirm adoption?","确认采用？"))) return;
    report("");
    wait(true);
    fail(false);
    try {
      const res = await postJSON(base, csrf, {
        Action: "charter",
        Project: project,
        ID: crypto.randomUUID(),
        Version: target?.version ?? current?.version ?? 0,
        Body: JSON.stringify({
          Space: space,
          Project: source,
          Doc: candidate.id,
          Revision: candidate.published,
        }),
        Note: reason,
      });
      if (!res.ok) throw Error();
      const latest=await getJSON<Overview>(base + "/overview/" + project);
      set(latest);
      const effective=latest.Principles.find(item=>item.slot===slot);
      if(effective?.document_id!==candidate.id || effective.revision!==candidate.published) throw Error();
      report(t("Verified effective revision","已核对生效版本")+" · "+effective.title+" v"+effective.revision);
      select(undefined);
      write("");
    } catch {
      fail(true);
    } finally {
      wait(false);
    }
  }
  return (
    <details>
      <summary>
        {t("Charter & sync", "项目宪章与同步")} ·{" "}
        {overview?.Principles.length ?? "…"}
      </summary>
      {failed && (
        <p role="alert">{t("Refresh before retrying", "请刷新核对后重试")}</p>
      )}
      {overview?.wish_goals?.map((goal,i)=><p key={i}><strong>Wish · v{goal.revision}</strong> {goal.summary}<br/>{t("Contribution","预期贡献")} · {goal.contribution}<br/>{t("Verify","验证方式")} · {goal.verification}</p>)}
      {overview?.Repository.name && (
        <p>
          {overview.Repository.name} · {overview.Repository.branch} ·{" "}
          {overview.Repository.success || t("Not reconciled", "尚未对账")} ·{" "}
          {t("Pending", "待处理")} {overview.Repository.retry} ·{" "}
          {t("Deferred", "暂缓重试")} {overview.Repository.deferred ?? 0}
        </p>
      )}
      {overview?.Principles.map((x) => (
        <details key={x.slot}>
          <summary>
            {x.space_id
              ? "Memory Space · " + x.space_id
              : x.slot === "local"
                ? t("Local", "本项目")
                : t("Inherited", "继承")}{" "}
            · {projects.find((y) => y.id === x.source_project)?.name} ·{" "}
            {x.title} v{x.revision}
          </summary>
          <small>
            {x.reason} · {x.document_id}{" "}
            {x.change_note && " · " + x.change_note}
          </small>
          <pre>{x.body}</pre>
          {x.space_id && <FileLibrary project={project} csrf={csrf} target={x.document_id} kind="memory" />}
        </details>
      ))}
      {!!overview?.Spaces?.length && (
        <label>
          {t("Sharing scope", "共享范围")}
          <select
            value={space}
            disabled={busy}
            onChange={(e) => {
              if(!changeScope()) return;
              report('');chooseSpace(e.target.value);
              pick(project);
              select(undefined);
              write("");
            }}
          >
            <option value="">
              {t("Project only · fixed revision", "仅本项目 · 固定版本")}
            </option>
            {overview.Spaces.map((s) => (
              <option key={s.id} value={s.id}>
                Memory Space · {s.id}
              </option>
            ))}
          </select>
        </label>
      )}
      {space && (
        <p>
          {t(
            "All current and future members follow the latest published revision. Drafts stay private.",
            "当前和新加入的成员项目都会跟随最新发布版。草稿不共享。",
          )}
        </p>
      )}
      <label>
        {t("Source project", "宪章来源项目")}
        <select
          disabled={busy || !!space}
          value={source}
          onChange={(e) => {
            if(!changeScope()) return;
            select(undefined);write("");report("");list([]);pick(e.target.value);
          }}
        >
          {projects
            .filter((x) => !x.archived)
            .map((x) => (
              <option key={x.id} value={x.id}>
                {x.name}
              </option>
            ))}
        </select>
      </label>
      <label>
        {t("Published spec", "已发布规格")}
        <select
          disabled={busy}
          value={candidate?.id || ""}
          onChange={async (e) => {
            const id = e.target.value;
            report('');
            select(undefined);
            if (!id) return;
            wait(true);
            try {
              const [d] = await getJSON<Doc[]>(base + "/" + source + "/" + id);
              select(d);
            } catch {
              fail(true);
            } finally {
              wait(false);
            }
          }}
        >
          <option value="">—</option>
          {docs.map((x) => (
            <option key={x.id} value={x.id}>
              {x.title} v{x.published}
            </option>
          ))}
        </select>
      </label>
      {receipt && <p role="status">{receipt}</p>}
      {body && <pre>{impact}</pre>}
      {body && (
        <>
          <pre>
            <del>{diff.removed.join("\n")}</del>
            {"\n"}
            <ins>{diff.added.join("\n")}</ins>
          </pre>
          <label>
            {space
              ? t(
                  "Reason for sharing with the space",
                  "向整个 Space 共享的理由",
                )
              : t(
                  "Reason for sharing this revision with project readers",
                  "向本项目读者共享此版本的理由",
                )}
            <input disabled={busy} value={reason} onChange={(e) => write(e.target.value)} />
          </label>
          <button
            disabled={
              busy ||
              !reason.trim() ||
              !overview ||
              (!!space && (!target || current?.document_id === candidate?.id))
            }
            onClick={adopt}
          >
            {space
              ? t("Share latest with space", "向 Space 共享最新发布版")
              : t("Adopt this revision", "采用此版本")}
          </button>
        </>
      )}
    </details>
  );
}

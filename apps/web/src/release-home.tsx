import { useEffect, useState } from "react";
import { readBoard, type Project } from "./board-client";
import {
  destination,
  shortVersion,
  when,
  releaseLabel,
  targetKey,
  pendingCount,
  type ReleaseTarget,
} from "./release-inventory";
import { t } from "./pwa-language";
type Summary = Record<string, ReleaseTarget[]>;
type Group = { project: Project; rows: ReleaseTarget[]; attention: string[] };
export const releaseNeeds = (rows?: ReleaseTarget[] | null) =>
  [...new Set((rows || []).flatMap((r) => r.Attention || []))].map(
    releaseLabel,
  );
export function useReleases(
  projects: Project[],
  revision: number,
  enabled: boolean,
  logout: () => void,
) {
  const [data, set] = useState<Summary>({}),
    [error, fail] = useState(false);
  useEffect(() => {
    if (!enabled) {
      set({});
      return;
    }
    const ctrl = new AbortController();
    readBoard("/release-summary", ctrl.signal, logout)
      .then((v) => {
        if (!ctrl.signal.aborted) {
          set(v || {});
          fail(false);
        }
      })
      .catch(() => {
        if (!ctrl.signal.aborted) {
          set({});
          fail(true);
        }
      });
    return () => ctrl.abort();
  }, [revision, enabled]);
  const groups = projects.flatMap((project) => {
    const rows = data[project.ID];
    return enabled && Array.isArray(rows) && rows.length
      ? [{ project, rows, attention: releaseNeeds(rows) }]
      : [];
  });
  return { groups, error, needed: groups.filter((g) => g.attention.length) };
}
export function ReleaseGroups({ groups }: { groups: Group[] }) {
  if (!groups.length) return null;
  return (
    <section className="release-groups">
      <h2>{t("Project releases", "项目发布")}</h2>
      {groups.map(({ project, rows, attention }) => (
        <details key={project.ID}>
          <summary>
            {project.Name} · {t("Differences", "差异")} {pendingCount(rows)}{" "}
            {attention.join(" · ")}
          </summary>
          {rows.map((r) => (
            <a
              className="wh-row"
              key={targetKey(r)}
              href={
                "#board?project=" +
                encodeURIComponent(project.ID) +
                "&release=" +
                encodeURIComponent(targetKey(r))
              }
            >
              <span>
                {destination(r)} · {t("Unreleased", "未发布")} {r.Pending}
                <small>
                  {t("Running", "运行")} {shortVersion(r.Running)} ·{" "}
                  {t("Last verified", "上次验证")} {when(r.VerifiedAt)}{" "}
                  {r.Release} {r.Unknown} {releaseNeeds([r]).join(" · ")}
                </small>
              </span>
              <b>{t("Review", "查看")}</b>
            </a>
          ))}
        </details>
      ))}
    </section>
  );
}
export type ReleaseGroup = Group;

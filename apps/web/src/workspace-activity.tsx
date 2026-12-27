import { useState } from "react";
import { SessionObservations } from "./activity-panel";
import { language, t } from "./pwa-language";
import type { Activity } from "./workspace-panel";
import "./workspace-activity.css";

function timestamp(value: string) {
  return <time dateTime={value}>{new Date(value).toLocaleString(language())}</time>;
}

export function AgentCheckouts({ project, rows }: { project: string; rows: Activity["sessions"] }) {
  const [query, search] = useState("");
  const [binding, select] = useState("all");
  if (!rows.length) return <p>{t("No sessions in this project.", "此项目还没有会话。")}</p>;
  const term = query.trim().toLowerCase();
  const matches = rows.filter(row =>
    (binding === "all" || row.bound === (binding === "bound")) &&
    [row.provider, row.profile, row.session, row.branch, row.path, ...row.tickets,
      ...Object.values(row.ticket_keys ?? {})].some(value => value?.toLowerCase().includes(term))
  );
  return <div className="workspace-list">
    <div className="workspace-filters">
      <label>{t("Find a session", "查找会话")}
        <input type="search" value={query} onChange={event => search(event.target.value)}
          placeholder={t("Agent, branch, path or ticket", "Agent、分支、路径或工单")} />
      </label>
      <label>{t("Binding", "绑定状态")}
        <select value={binding} onChange={event => select(event.target.value)}>
          <option value="all">{t("All sessions", "全部会话")}</option>
          <option value="bound">{t("Bound", "已绑定")}</option>
          <option value="unbound">{t("Unbound", "未绑定")}</option>
        </select>
      </label>
    </div>
    <p role="status">{matches.length ? matches.length + " / " + rows.length :
      t("No matching sessions.", "没有匹配的会话。")}</p>
    {(query || binding !== "all") && <button type="button" onClick={() => {search(""); select("all")}}>
      {t("Clear filters", "清除筛选")}
    </button>}
    <SessionObservations project={project}>{label => matches.map(row => (
      <article key={row.session}>
        <strong>{[row.provider, row.profile].filter(Boolean).join(" · ") || "Agent"}</strong>
        <p>{row.bound ? t("Bound", "已绑定") : t("Unbound", "未绑定")} · {label(row.session, !!row.ended)}</p>
        <dl>
          <dt>{t("Branch", "分支")}</dt><dd><code>{row.branch || "—"}</code></dd>
          <dt>{t("Checkout", "工作区路径")}</dt><dd><code>{row.path || "—"}</code></dd>
          <dt>{t("Started", "开始")}</dt><dd>{timestamp(row.started)}</dd>
          {row.ended && <><dt>{t("Ended", "结束")}</dt><dd>{timestamp(row.ended)}</dd></>}
          <dt>{t("Session", "会话")}</dt><dd><code>{row.session}</code></dd>
          <dt>{t("Open tickets", "未关闭工单")}</dt>
          <dd>{row.tickets.length ? row.tickets.map(id =>
            <a key={id} href={"/app/#board?" + new URLSearchParams({project, ticket:id})}
              target="_blank" rel="noopener">{row.ticket_keys?.[id] || id}</a>
          ) : t("None", "无")}</dd>
        </dl>
      </article>
    ))}</SessionObservations>
  </div>;
}

function toolName(value: unknown, index: number) {
  if (typeof value === "string" && value.trim()) return value;
  if (value && typeof value === "object") {
    const item = value as Record<string, unknown>;
    for (const key of ["name", "Name", "tool", "title", "id", "command"]) {
      const field = item[key];
      if (typeof field === "string" && field.trim()) return field;
    }
  }
  return t("Tool ", "工具 ") + (index + 1);
}

export function RepositoryTools({repos, tools}: Pick<Activity, "repos" | "tools">) {
  const entries = tools.flatMap(row => Array.isArray(row) ? row : [row])
    .filter(row => row != null && row !== "");
  return <div className="workspace-list">
    <h3>{t("Repository bindings", "仓库绑定")} · {repos.length}</h3>
    {!repos.length && <p>{t("No repository binding", "尚无仓库绑定")}</p>}
    {repos.map(repo => <article key={repo.revision}>
      <strong>{repo.name}</strong>
      <dl>
        <dt>{t("Version", "版本")}</dt><dd>v{repo.revision}</dd>
        <dt>{t("Branch", "分支")}</dt><dd><code>{repo.branch}</code></dd>
        <dt>{t("Merge method", "合并方式")}</dt><dd>{repo.method || "—"}</dd>
        {repo.success && <><dt>{t("Last sync", "上次同步")}</dt><dd>{timestamp(repo.success)}</dd></>}
      </dl>
    </article>)}
    <h3>{t("Tools", "工具")} · {entries.length}</h3>
    {!entries.length && <p>{t("No tool requirements recorded.", "尚未记录工具要求。")}</p>}
    {entries.map((tool, i) => <details key={i}>
      <summary>{toolName(tool, i)}</summary>
      <small>{t("Original details", "原始详情")}</small>
      <pre>{JSON.stringify(tool, null, 2)}</pre>
    </details>)}
  </div>;
}

function fileSize(bytes: number) {
  const units = ["B", "KiB", "MiB", "GiB", "TiB"];
  let index = 0;
  let amount = bytes;
  while (amount >= 1024 && index < units.length - 1) {
    amount /= 1024;
    index++;
  }
  return amount.toLocaleString(language(), { maximumFractionDigits: 2 }) + " " + units[index];
}

export function ImportedFiles({files, project}: Pick<Activity, "files"> & {project: string}) {
  const [query, search] = useState("");
  if (!files.length) return <p>{t("No imported files in this project.", "此项目还没有历史附件。")}</p>;
  const term = query.trim().toLowerCase();
  const matches = files.filter(file => [file.type, file.sha].some(v => v.toLowerCase().includes(term)));
  return <div className="workspace-list">
    <label>{t("File type or checksum", "文件类型或校验值")}
      <input type="search" value={query} onChange={event => search(event.target.value)}
        placeholder="image/png · SHA-256" />
    </label>
    <p role="status">{matches.length ? matches.length + " / " + files.length :
      t("No matching files.", "没有匹配的附件。")}</p>
    {query && <button type="button" onClick={() => search("")}>{t("Clear search", "清除搜索")}</button>}
    {matches.map(file => <article key={file.id}>
      <strong>{file.type}</strong> · <span title={file.size + " B"}>{fileSize(file.size)}</span>
      <p>SHA-256 <code>{file.sha}</code></p>
      <a href={"/app/board/workspace/file/" + encodeURIComponent(project) + "/" + encodeURIComponent(file.id)}
        download aria-label={t("Download", "下载") + " " + file.type + " · " + file.sha.slice(0, 12)}>
        {t("Download", "下载")}
      </a>
    </article>)}
  </div>;
}

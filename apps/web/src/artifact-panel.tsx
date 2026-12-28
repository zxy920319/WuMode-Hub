import { useEffect, useState } from "react";
import { files, fetchBlob, type FileKey } from "./file-library";
import { t } from "./pwa-language";

type Props = { csrf: string; project: string; idea?: string; ticket?: string };
type Artifact = {
  artifact_id: string;
  revision: number;
  idea_id: string;
  content_version: number;
  description: string;
  type: string;
  trace_id?: string;
  source?: FileKey;
  preview?: FileKey;
  config?: FileKey;
  missing?: string;
};
// Retain edits across detail unmounts only for this authenticated page.
const buffers=new Map<string,string>();
let owner="";
export function Artifacts(p: Props) {
  const [open, toggle] = useState(false);
  if(owner!==p.csrf){buffers.clear();owner=p.csrf}
  return (
    <details
      className="file-library"
      onToggle={(e) => {if(e.currentTarget.open)toggle(true)}}
    >
      <summary>{t("Editable artifacts", "可编辑成果")}</summary>
      {open &&
        (p.project ? (
          <Results key={p.project + p.idea + p.ticket} {...p} />
        ) : (
          <p>
            {t(
              "Choose the reference project to view files.",
              "请在关联中选择引用项目以查看文件。",
            )}
          </p>
        ))}
    </details>
  );
}
function Results(p: Props) {
  const [items, set] = useState<Artifact[]>([]),
    [query, search] = useState(""),
    [offset, page] = useState(0),
    [history, include] = useState(false),
    [revision, reload] = useState(0),
    [failed, fail] = useState(false),[loading,reading]=useState(true);
  useEffect(() => {
    let live = true;
    reading(true);
    fail(false);
    files<Artifact[]>(
      p,
      "artifacts",
      undefined,
      { idea_id: p.idea, ticket_id: p.ticket, query, history },
      offset,
    )
      .then((rows) => {
        if(live){set(rows);reading(false)}
      })
      .catch(() => {
        if(live){set([]);fail(true);reading(false)}
      });
    return () => {
      live = false;
    };
  }, [revision, p.project, p.csrf, p.idea, p.ticket, query, offset, history]);
  return (
    <>
      <div className="file-actions">
        <input
          type="search"
          placeholder={t("Search artifacts", "搜索成果")}
          value={query}
          onChange={(e) => {
            search(e.target.value);
            page(0);
          }}
        />
        <label>
          <input
            type="checkbox"
            checked={history}
            onChange={(e) => {
              include(e.target.checked);
              page(0);
            }}
          />
          {t("Include previous versions", "包括历史版本")}
        </label>
        <button type="button" onClick={() => reload((v) => v + 1)}>
          {t("Refresh artifacts", "刷新成果")}
        </button>
      </div>
      {failed && (
        <p role="alert">{t("Check project access.", "请检查项目权限。")}</p>
      )}
      {loading && <p role="status">{t("Loading artifacts…","正在读取成果…")}</p>}
      {!loading && !failed && !items.length && (
        <p>{t("No visible artifacts", "暂无可见成果")}</p>
      )}
      {items.map((a) => (
        <Editor
          key={a.artifact_id + a.revision}
          p={p}
          a={a}
          reload={() => reload((v) => v + 1)}
        />
      ))}
      {offset > 0 && (
        <button type="button" onClick={() => page(offset - 25)}>
          {t("Previous", "上一页")}
        </button>
      )}
      {items.length === 25 && (
        <button type="button" onClick={() => page(offset + 25)}>
          {t("Next", "下一页")}
        </button>
      )}
    </>
  );
}
function Editor({
  p,
  a,
  reload,
}: {
  p: Props;
  a: Artifact;
  reload: () => void;
}) {
  const [part, select] = useState<"source" | "preview" | "config">(),
    [text, edit] = useState<string>(),
    [url, setUrl] = useState(""),
    [image, picture] = useState(false),
    [error, warn] = useState(false),
    [busy, wait] = useState(false);
  const file = part && a[part];
  const key=[p.project,p.ticket,p.idea,a.artifact_id,a.revision].join("/");
  const [attempt,again]=useState(0);
  const dirty=buffers.has(key);
  useEffect(()=>{
    if(!dirty&&!busy)return;
    const guard=(e:BeforeUnloadEvent)=>{e.preventDefault();e.returnValue=true};
    window.addEventListener("beforeunload",guard);
    return ()=>window.removeEventListener("beforeunload",guard);
  },[dirty,busy]);
  function choose(next?:typeof part){
    if(busy)return;
    if(dirty && part==="source" && !confirm(t("Keep the unsaved draft in this page and switch?","未保存内容将暂存至本页面关闭，确定切换？")))return;
    select(next);
  }
  useEffect(() => {
    let live = true,
      link = "";
    edit(undefined);
    setUrl("");
    warn(false);
    picture(false);
    async function read() {
      if (!file) return;
      const blob = await fetchBlob(p, file);
      if (!live) return;
      link = URL.createObjectURL(blob);
      setUrl(link);
      if (blob.type.startsWith("image/")) {
        picture(true);
        return;
      }
      // Render untrusted Markdown, SVG, prototypes and scripts as literal text only.
      if (part !== "preview" && a.type !== "image" && blob.size <= 1048576) {
        const value = new TextDecoder("utf-8", { fatal: true }).decode(
          await blob.arrayBuffer(),
        );
        if (live) edit(part==="source"?buffers.get(key)??value:value);
      }
    }
    read().catch(() => {
      if (live) warn(true);
    });
    return () => {
      live = false;
      if (link) URL.revokeObjectURL(link);
    };
  }, [file, p.csrf, p.project, part, a.type,attempt]);
  async function save() {
    if (text === undefined) return;
    wait(true);
    warn(false);
    try {
      const bytes = new TextEncoder().encode(text);
      let binary = "";
      for (let i = 0; i < bytes.length; i += 32768)
        binary += String.fromCharCode(...bytes.subarray(i, i + 32768));
      await files(
        p,
        "derive",
        a.artifact_id,
        { data: btoa(binary), version_id: crypto.randomUUID() },
        0,
        crypto.randomUUID(),
        a.revision,
      );
      buffers.delete(key);reload();
    } catch {
      warn(true);
    } finally {
      wait(false);
    }
  }
  return (
    <section>
      {dirty && <p role="status">{t("Source draft held on this page. Reopen source to resume.","源码草稿暂存于当前页面，重开源码可恢复。")}</p>}
      {part && <button type="button" disabled={busy} onClick={()=>choose()}>{t("Close artifact","关闭成果")}</button>}
      {error && <button type="button" onClick={()=>again(v=>v+1)}>{t("Retry reading","重新读取")}</button>}
      <strong>{a.description}</strong> · {a.type} · r{a.revision} · Idea v
      {a.content_version}
      <p>
        {t("Source trace", "来源")} · {a.trace_id || t("Unknown", "未知")}
      </p>
      {a.missing && <p>{a.missing}</p>}
      <div className="file-actions">
        {(["source", "preview", "config"] as const).map(
          (k) =>
            a[k] && (
              <button type="button" key={k} disabled={busy} onClick={() => choose(k)}>
                {t(k, { source: "源文件", preview: "预览", config: "配置" }[k])}{" "}
                · {a[k].version_id.slice(0, 8)}
              </button>
            ),
        )}
      </div>
      {error && (
        <p role="alert">
          {t(
            "Check access and version before retrying.",
            "请核对权限、版本和文件格式。",
          )}
        </p>
      )}
      {file && url && (
        <>
          <code>
            {file.file_id} / {file.version_id}
          </code>
          {image && (
            <img
              style={{ maxWidth: "100%" }}
              src={url}
              alt={a.description}
              onError={() => warn(true)}
            />
          )}
          {text !== undefined && (
            <>
              <textarea
                aria-label={t("Artifact source", "成果源码")}
                rows={8}
                style={{ width: "100%", fontFamily: "monospace" }}
                readOnly={part !== "source" || busy}
                value={text}
                onChange={(e) => {buffers.set(key,e.target.value);edit(e.target.value)}}
              />
              {part === "source" && (
                <button
                  type="button"
                  disabled={busy}
                  onClick={() => void save()}
                >
                  {t("Save new version", "保存新版本")}
                </button>
              )}
            </>
          )}
          <a download={a.type + "-" + part} href={url}>
            {t("Download artifact", "下载成果")}
          </a>
        </>
      )}
    </section>
  );
}

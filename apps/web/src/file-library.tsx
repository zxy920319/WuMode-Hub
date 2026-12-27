import { useEffect, useState, useRef } from "react";
import { t } from "./pwa-language";
import "./file-library.css";
export type FileKey = { file_id: string; version_id: string };
type Entry = FileKey & {
  name: string;
  mime: string;
  bytes: number;
  current_version: string;
  sha256: string;
  refs: { kind: string; target: string; cover: boolean }[];
};
type Props = {
  csrf: string;
  project: string;
  target?: string;
  kind?: string;
  changed?: () => void;
};
export async function files<T>(
  p: Props,
  kind: string,
  object_id?: string,
  task: object = {},
  offset = 0,
  request_id = crypto.randomUUID(),
  row_version = 0,
): Promise<T> {
  const res = await fetch("/app/board/files", {
    method: "POST",
    headers: { "X-CSRF-Token": p.csrf, "Content-Type": "application/json" },
    body: JSON.stringify({
      kind,
      project_id: p.project,
      object_id,
      task,
      offset,
      request_id,
      row_version,
    }),
    cache: "no-store",
    redirect: "error",
  });
  const body = await res.json().catch(() => ({}));
  if (!res.ok) throw Error(body.code || String(res.status));
  return body.context;
}
export async function fetchBlob(p: Props, k: FileKey) {
  const body = await files<{ data: string; mime: string; sha256: string }>(
    p,
    "get",
    k.file_id,
    { version_id: k.version_id },
  );
  const bytes = Uint8Array.from(atob(body.data), (c) => c.charCodeAt(0));
  const hex = Array.from(
    new Uint8Array(await crypto.subtle.digest("SHA-256", bytes)),
    (n) => n.toString(16).padStart(2, "0"),
  ).join("");
  if (hex !== body.sha256) throw Error("digest_mismatch");
  const type =
    /^(image\/(png|jpeg|gif|webp)|video\/(mp4|webm)|application\/pdf)$/.test(
      body.mime,
    )
      ? body.mime
      : "application/octet-stream";
  return new Blob([bytes], { type });
}
function usePreview(p: Props, k?: FileKey, revision=0) {
  const [url, set] = useState("");
  useEffect(() => {
    let active = true,
      src = "";
    set("");
    if (k)
      fetchBlob(p, k)
        .then((blob) => {
          if (active) {
            src = URL.createObjectURL(blob);
            set(src);
          }
        })
        .catch(() => {
          if (active) set("error");
        });
    return () => {
      active = false;
      if (src) URL.revokeObjectURL(src);
    };
  }, [p.csrf, p.project, k?.file_id, k?.version_id,revision]);
  return url;
}
export function FileCover(p: Props & { cover: FileKey }) {
  const url = usePreview(p, p.cover);
  return url && url !== "error" ? (
    <img className="file-cover" src={url} alt="" />
  ) : null;
}
export function FileLibrary(p: Props) {
  const [open, toggle] = useState(false),[visited,visit]=useState(false);
  return (
    <details
      className="file-library"
      onToggle={(e)=>{visit(true);toggle(e.currentTarget.open)}}
    >
      <summary>
        {p.target ? t("Attachments", "附件") : t("Project files", "项目文件库")}
      </summary>
      {visited && <Shelf active={open} key={[p.project,p.kind,p.target].join("/")} {...p} />}
    </details>
  );
}
function Shelf(p: Props & {active:boolean}) {
  const [rows, set] = useState<Entry[]>([]),
    [query, search] = useState(""),
    [trash, bin] = useState(false),
    [library, browse] = useState(!p.target),
    [offset, page] = useState(0),
    [filter, choose] = useState(""),
    [revision, reload] = useState(0),
    [problem, warn] = useState(""),
    [busy, wait] = useState(false),
    [preview, show] = useState<Entry>(),
    [zoom, scale] = useState(100);
  const retry = useRef<null | (() => Promise<unknown>)>(null);
  const [loading,reading]=useState(true), [attempt,again]=useState(0);
  const url = usePreview(p, p.active?preview:undefined,attempt);
  const target = p.target,
    kind = p.kind || "ticket";
  useEffect(() => {
    if(!p.active)return;
    let live = true;
    reading(true);if(!retry.current)warn("");
    files<Entry[]>(
      p,
      "list",
      undefined,
      {
        name: query,
        deleted: trash,
        target: library ? undefined : target,
        kind: library || kind === "ticket" ? "" : kind,
      },
      offset,
    )
      .then((x) => {
        if (live){reading(false);set(x);show(old=>x.find(v=>old && v.file_id===old.file_id && v.version_id===old.version_id))}
      })
      .catch((e) => {
        if (live){reading(false);show(undefined);set([]);warn(e.message)}
      });
    return () => {
      live = false;
    };
  }, [
    p.active,
    p.project,
    p.csrf,
    target,
    kind,
    revision,
    query,
    library,
    trash,
    offset,
  ]);
  async function change(run: () => Promise<unknown>) {
    wait(true);
    warn("");
    retry.current = run;
    show(undefined);
    try {
      await run();
      retry.current = null;
      reload((n) => n + 1);
      p.changed?.();
    } catch (e) {
      warn((e as Error).message);
    } finally {
      wait(false);
    }
  }
  async function upload(file?: File, base?: Entry) {
    if (!file || busy || trash) return;
    if (file.size > 8388608) {
      warn(t("Maximum 8 MiB", "最大 8 MiB"));
      return;
    }
    const id = base?.file_id || crypto.randomUUID(),
      version_id = crypto.randomUUID(),
      key = crypto.randomUUID();
    await change(async () => {
      const bytes = new Uint8Array(await file.arrayBuffer());
      let str = "";
      for (let i = 0; i < bytes.length; i += 32768)
        str += String.fromCharCode(...bytes.subarray(i, i + 32768));
      return files(
        p,
        "put",
        id,
        {
          name: file.name,
          version_id,
          base_version: base?.current_version,
          data: btoa(str),
          target,
          kind: target ? kind : "",
        },
        0,
        key,
      );
    });
  }
  function act(op: string, row: Entry, refKind = kind) {
    const key = crypto.randomUUID();
    void change(() =>
      files(
        p,
        op,
        row.file_id,
        { version_id: row.version_id, target, kind: refKind },
        0,
        key,
      ),
    );
  }
  if(!p.active)return null;
  return (
    <div
      onDragOver={(e) => e.preventDefault()}
      onDrop={(e) => {
        e.preventDefault();
        void upload(e.dataTransfer.files[0]);
      }}
      onPaste={(e) => {
        if (e.clipboardData.files.length) {
          e.preventDefault();
          void upload(e.clipboardData.files[0]);
        }
      }}
    >
      <fieldset disabled={busy}>
        {!trash && (
          <label className="file-drop" tabIndex={0} role="button" onKeyDown={e=>{
            if(e.target===e.currentTarget && (e.key==="Enter" || e.key===" ")){
              e.preventDefault();e.currentTarget.querySelector("input")?.click()
            }
          }}>
            {t(
              "Choose, drop or paste a file · 8 MiB",
              "选择、拖入文件或粘贴截图 · 8 MiB",
            )}
            <input
              type="file"
              onChange={(e) => {
                void upload(e.target.files?.[0]);
                e.target.value = "";
              }}
            />
          </label>
        )}
        <div className="file-actions">
          <input
            type="search"
            aria-label={t("Search files", "搜索文件")}
            placeholder={t("Search files", "搜索文件")}
            value={query}
            onChange={(e) => {
              search(e.target.value);
              page(0);
            }}
          />
          <select
            aria-label={t("File type on this page", "本页文件类型")}
            value={filter}
            onChange={(e) => choose(e.target.value)}
          >
            <option value="">{t("All types on this page", "本页所有类型")}</option>
            <option value="image/">{t("Images", "图片")}</option>
            <option value="video/">{t("Videos", "视频")}</option>
            <option value="application/pdf">PDF</option>
            <option value="text/">{t("Text", "文本")}</option>
          </select>
          {target && (
            <button
              type="button"
              onClick={() => {
                browse(!library);
                page(0);
                bin(false);
              }}
            >
              {library
                ? t("Linked", "已关联")
                : t("Project files", "项目文件库")}
            </button>
          )}
          {library && (
            <button
              type="button"
              onClick={() => {
                bin(!trash);
                page(0);
              }}
            >
              {trash
                ? t("Active files", "正常文件")
                : t("Recycle bin", "回收站")}
            </button>
          )}
        </div>
        {loading && <p role="status">{t("Loading files…","正在读取文件…")}</p>}
        {!loading && !problem && !rows.some(x=>x.mime.startsWith(filter)) && <p>{t("No matching files","没有匹配的文件")}</p>}
        {problem && !retry.current && <button type="button" onClick={()=>reload(v=>v+1)}>{t("Retry","重试")}</button>}
        {problem && (
          <p role="alert">
            {problem}{" "}
            {retry.current && (
              <button type="button" onClick={() => void change(retry.current!)}>
                {t("Retry", "重试")}
              </button>
            )}
          </p>
        )}
        {rows
          .filter((x) => x.mime.startsWith(filter))
          .map((x) => {
            const linked = x.refs.find(
              (r) =>
                r.target === target &&
                (r.kind === kind ||
                  (kind === "ticket" && r.kind === "delivery")),
            );
            return (
              <section key={x.file_id + x.version_id}>
                <strong>{x.name}</strong> · {Math.ceil(x.bytes / 1024)} KiB ·{" "}
                {x.version_id === x.current_version
                  ? t("Current", "当前版")
                  : t("History", "历史版")}{" "}
                <code>{x.version_id.slice(0, 8)}</code>
                <details>
                  <summary>
                    {t("References", "引用")} · {x.refs.length}
                  </summary>
                  <code>
                    {x.file_id} / {x.version_id}
                  </code>
                  {x.refs.map((r) => (
                    <p key={r.kind + r.target}>
                      {r.kind} · {r.target}
                    </p>
                  ))}
                </details>
                <div className="file-actions">
                  {trash ? (
                    <button type="button" onClick={() => act("restore", x)}>
                      {t("Restore", "恢复")}
                    </button>
                  ) : (
                    <>
                      <button
                        type="button"
                        onClick={() => {
                          if(preview?.file_id!==x.file_id)scale(100);
                          show(x);
                        }}
                      >
                        {t("Preview / download", "预览与下载")}
                      </button>
                      {target && (
                        <button
                          type="button"
                          onClick={() =>
                            act(linked ? "unlink" : "link", x, linked?.kind)
                          }
                        >
                          {linked ? t("Unlink", "移除引用") : t("Link", "关联")}
                        </button>
                      )}
                      {target &&
                        kind === "ticket" &&
                        x.mime.startsWith("image/") && (
                          <button type="button" onClick={() => act("cover", x)}>
                            {t("Set cover", "设为封面")}
                          </button>
                        )}
                      {x.current_version === x.version_id && (
                        <>
                          <label>
                            {t("New version", "上传新版")}
                            <input
                              type="file"
                              onChange={(e) => {
                                void upload(e.target.files?.[0], x);
                                e.target.value = "";
                              }}
                            />
                          </label>
                          {library && (
                            <button
                              type="button"
                              onClick={() => {
                                if (
                                  confirm(
                                    t(
                                      "Move all versions to the recycle bin? Check references first.",
                                      "将所有版本移入回收站？请先检查各版本引用。",
                                    ),
                                  )
                                )
                                  act("delete", x);
                              }}
                            >
                              {t("Recycle", "移入回收站")}
                            </button>
                          )}
                        </>
                      )}
                    </>
                  )}
                </div>
                {preview === x && <button type="button" onClick={()=>show(undefined)}>{t("Close preview","关闭预览")}</button>}
              {preview === x && url==="error" && <button type="button" onClick={()=>again(v=>v+1)}>{t("Retry","重试")}</button>}
              {preview === x &&
                  url &&
                  (url === "error" ? (
                    <p>
                      {t(
                        "Unavailable. Refresh access.",
                        "文件不可用，请刷新权限。",
                      )}
                    </p>
                  ) : (
                    <div className="file-preview">
                      {x.mime.startsWith("image/") && (
                        <>
                          <input
                            aria-label={t("Zoom", "缩放")}
                            type="range"
                            min={25}
                            max={300}
                            value={zoom}
                            onChange={(e) => scale(+e.target.value)}
                          />
                          <img
                            style={{ width: zoom + "%", maxWidth: "none" }}
                            alt={x.name}
                            src={url}
                          />
                        </>
                      )}
                      {x.mime.startsWith("video/") && (
                        <video controls src={url} />
                      )}
                      {x.mime === "application/pdf" && (
                        <iframe title={x.name} src={url} />
                      )}
                      <a download={x.name} href={url}>
                        {t("Download original", "下载原件")}
                      </a>
                    </div>
                  ))}
              </section>
            );
          })}
        {offset > 0 && (
          <button type="button" onClick={() => page(offset - 50)}>
            {t("Previous", "上一页")}
          </button>
        )}
        {rows.length === 50 && (
          <button type="button" onClick={() => page(offset + 50)}>
            {t("Next", "下一页")}
          </button>
        )}
      </fieldset>
    </div>
  );
}

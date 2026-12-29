import { useEffect, useRef, useState } from "react";
import { t } from "./pwa-language";

type Version = { file_id: string; current_version: string };
export type Upload = {
  file: File;
  id: string;
  version: string;
  request: ReturnType<typeof crypto.randomUUID>;
  base?: string;
};
type State = "queued" | "sending" | "saved" | "failed" | "unknown" | "checking" | "oversize";
type Item = { upload: Upload; state: State; code?: string };
const maxBytes = 8 * 1024 * 1024;
const storageHelp = new Map([
  ["storage_busy", t("Storage is switching. Check the file list and retry after the switch.", "正在切换存储，请在切换结束后核对文件列表并重试。")],
  ["volume_unavailable", t("Check the server file directory or NAS connection.", "请管理员检查服务器文件目录或 NAS 连接。")],
  ["volume_not_writable", t("Check the Hub service's write permission.", "请管理员检查 Hub 对存储目录的写入权限。")],
  ["volume_full", t("Check available disk space.", "请管理员检查存储空间是否已满。")],
  ["digest_mismatch", t("Ask the administrator to check file integrity before retrying.", "文件校验失败，请管理员检查文件完整性后再试。")],
]);
function errorCode(error: unknown) {
  const code = error instanceof Error ? error.message : "";
  return storageHelp.has(code) || /^[45]\d\d$/.test(code) ? code : "unconfirmed";
}

export function useFileUploads(options: {
  disabled: boolean;
  lock: (busy: boolean) => void;
  put: (upload: Upload) => Promise<void>;
  exists: (upload: Upload) => Promise<boolean>;
  refresh: () => void;
}) {
  const [items, setItems] = useState<Item[]>([]);
  const [dragging, drag] = useState(false);
  const [blocked, block] = useState(false);
  const running = useRef(false);
  const mounted = useRef(true);
  useEffect(() => {
    mounted.current = true;
    return () => { mounted.current = false; };
  }, []);

  function update(upload: Upload, state: State, code?: string) {
    setItems(rows => rows.map(row => row.upload === upload
      ? {upload, state, code: state === "saved" ? undefined : code ?? row.code}
      : row));
  }
  async function run(batch: Upload[], checkOnly = false) {
    if (running.current || options.disabled || !batch.length) return;
    running.current = true;
    block(false);
    options.lock(true);
    let changed = false;
    try {
      for (const upload of batch) {
        if (!mounted.current) break;
        if (upload.file.size > maxBytes) {
          update(upload, "oversize");
          continue;
        }
        try {
          if (checkOnly) {
            update(upload, "checking");
            if (!await options.exists(upload)) {
              update(upload, "failed");
              continue;
            }
          } else {
            update(upload, "sending");
            await options.put(upload);
          }
          changed = true;
          update(upload, "saved");
        } catch (error) {
          // Losing a response does not imply the server rejected the write.
          update(upload, "unknown", errorCode(error));
        }
      }
    } finally {
      running.current = false;
      if (mounted.current) {
        options.lock(false);
        if (changed) options.refresh();
      }
    }
  }
  function enqueue(files: FileList | null, base?: Version) {
    if (!files?.length) return;
    if (running.current || options.disabled) {
      block(true);
      return;
    }
    const batch = Array.from(files, file => ({
      file, id: base?.file_id ?? crypto.randomUUID(), version: crypto.randomUUID(),
      base: base?.current_version, request: crypto.randomUUID(),
    }));
    setItems(rows => [
      ...rows.filter(row => row.state === "unknown" || row.state === "failed"),
      ...batch.map(upload => ({upload, state: "queued" as const})),
    ]);
    void run(batch);
  }
  return { items, enqueue, run, dragging, drag, blocked };
}

export function FileUpload({queue}: {queue: ReturnType<typeof useFileUploads>}) {
  const {items, enqueue, dragging, blocked, run} = queue;
  const labels = {
    queued:t("Queued","等待上传"), sending:t("Uploading","上传中"),
    saved:t("Uploaded","已上传"), failed:t("Not found","未查到该版本"),
    unknown:t("Unconfirmed","待核对"), checking:t("Checking","核对中"),
    oversize:t("Over 8 MiB","超过 8 MiB 上限"),
  };
  const count = (state: State) => items.filter(row => row.state === state).length;
  const saved = count("saved"), failed = count("failed") + count("oversize"), unknown = count("unknown");
  const pending = items.filter(row=>row.state==="unknown");
  const hints = [...new Set(items.flatMap(({code})=>code && storageHelp.has(code) ? [storageHelp.get(code)] : []))];
  return <>
    <label className="file-drop" data-dragging={dragging} tabIndex={0} role="button" onKeyDown={e=>{
      if(e.target === e.currentTarget && (e.key === "Enter" || e.key === " ")) {
        e.preventDefault();
        e.currentTarget.querySelector("input")?.click();
      }
    }}>
      {dragging ? t("Drop files here", "松开以上传文件") :
        t("Choose, drop or paste files · 8 MiB each", "选择、拖入或粘贴多个文件 · 每份最多 8 MiB")}
      <input type="file" multiple onChange={e=>{
        enqueue(e.target.files);
        e.target.value = "";
      }} />
    </label>
    {blocked && <p role="alert">{t("Wait for the current operation, then add those files again.", "当前操作尚未结束，请稍后重新添加刚才的文件。")}</p>}
    {!!items.length && <div className="upload-results">
      <p role="status">{t(
        `${items.length} files · ${saved} uploaded · ${failed} failed · ${unknown} unconfirmed`,
        `共 ${items.length} 份 · 成功 ${saved} · 失败 ${failed} · 待核对 ${unknown}`,
      )}</p>
      {!!hints.length && <details>
        <summary>{t("Check storage", "检查存储")}</summary>
        {hints.map(hint=><p key={hint}>{hint}</p>)}
        <p>{t("Checking results reads file records only. It cannot confirm write access.", "核对结果只读取文件记录，无法确认存储是否可写。")}</p>
      </details>}
      {!!unknown && <p role="alert">
        {hints.length ? t("File storage unavailable. Upload unconfirmed.", "文件存储暂不可用，上传未确认。") :
          t("Upload unconfirmed. Check your connection and access.", "上传未确认，请检查网络和访问权限。")}
        {t("Keep this page open. Check results before retrying missing files. Uploaded files will not be resent.",
          "请保持页面打开，恢复后先核对结果，再重试未查到的文件。已上传的文件不会重传。")}
      </p>}
      {unknown>1 && <button type="button" onClick={()=>void run(pending.map(row=>row.upload),true)}>
        {t("Check all unconfirmed files","核对全部待确认文件")}
      </button>}
      <ul>{items.map(({upload,state,code}) => <li key={upload.request}>
        <span>{upload.file.name} · {labels[state]}</span>
        {code && <details><summary>{t("Technical details","技术详情")}</summary><code>{code}</code></details>}
        {state === "unknown" && <button type="button" onClick={()=>void run([upload], true)}>{t("Check result","核对结果")}</button>}
        {state === "failed" && <button type="button" onClick={()=>void run([upload])}>{t("Retry","重试")}</button>}
      </li>)}</ul>
    </div>}
  </>;
}

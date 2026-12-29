import { postJSON } from "./post-json";
import { useEffect, useRef, useState } from "react";
import { Modal } from "./modal";
import { t } from "./pwa-language";
import { boardRoute } from "./board-route";
import type { Project } from "./board-client";
import "./memory.css";
import { MemoryTools } from "./memory-tools";
import MapView from "./memory-graph";
export type Item = {
  ID: string;
  Title: string;
  Kind: string;
  Origin: string;
  Path: string;
  Updated: string;
  Revision: string;
};
export type Link = { From: string; To: string; Kind: string; Evidence: string };
export type Library = { Nodes: Item[]; Edges: Link[] };
type Data = {
  library: Library;
  local?: boolean;
  source_url?: string;
  commit: string;
  snapshot: string;
  markdown: string;
  hits: string[];
};
type Props = {
  project: string;
  csrf: string;
  projects?: Project[];
  projectName?: string;
  task?: { ID: string; Title: string; Description?: string };
  compact?: boolean;
};
async function request(
  project: string,
  csrf: string,
  Action: string,
  fields = {},
  signal?: AbortSignal,
): Promise<Data> {
  const res = await postJSON("/app/board/memory", csrf, { Project: project, Action, ...fields }, signal);
  if (!res.ok) {
    const code=res.headers.get("WuMode-Memory-State") || (await res.json().catch(()=>null))?.code;
    if(res.status===403 && code==="browser_disabled") throw Error(code);
    if(res.status===503 && code==="index_lag") throw Error(code);
    if(res.status===409 && code==="snapshot_changed") throw Error(code);
    throw Error(String(res.status));
  }
  if (res.status === 204) return {} as Data;
  const result = await res.json();
  if (
    !result.snapshot ||
    (Action === "library" &&
      (!Array.isArray(result.library?.Nodes) ||
        !Array.isArray(result.library?.Edges)))
  )
    throw Error("503");
  return result;
}
export function MemoryDialog(props: Props & { close: () => void }) {
  const ref = useRef<HTMLDialogElement>(null);
  useEffect(() => {
    ref.current?.showModal();
  }, []);
  return (
    <Modal
      dialog={ref}
      className="memory-dialog"
      heading={<strong>Memory · {t("Knowledge library", "项目知识库")}</strong>}
      onDismiss={props.close}
      onClose={props.close}
    >
      <Memory {...props} />
    </Modal>
  );
}
export function TaskMemory({standalone, ...props}: Props & {standalone?: boolean}) {
  const [open, toggle] = useState(false);
  if (standalone) return <Memory {...props} />;
  return (
    <details onToggle={(e) => toggle(e.currentTarget.open)}>
      <summary>{t("Related memory", "相关记忆")}</summary>
      {open && <Memory {...props} />}
    </details>
  );
}
export function Memory(props: Props) {
  const { project, csrf, task, compact } = props;
  const [version, refresh] = useState(0),
    [data, set] = useState<Data>(),
    [error, fail] = useState("");
  const [other, compare] = useState(""),
    [extra, load] = useState<Data>();
  const [locked, lock] = useState("");
  const [changing, changeBusy] = useState(false);
  const generation = useRef(0);
  useEffect(() => {
    const controller = new AbortController(),
      signal = controller.signal;
    set(undefined);
    load(undefined);
    fail("");
    lock("");
    let busy = false;
    async function read() {
      if (busy || signal.aborted || document.hidden) return;
      if (!navigator.onLine) {set(undefined);load(undefined);fail("offline");return;}
      const requestVersion = ++generation.current;
      busy = true;
      let target = project;
      try {
        const main = await request(project, csrf, "library", {}, signal);
        target = other;
        const second = other
          ? await request(other, csrf, "library", {}, signal)
          : undefined;
        if (requestVersion === generation.current && !signal.aborted && !document.hidden) {
          set(main);
          load(second);
          fail("");
          lock("");
        }
      } catch (e) {
        if (requestVersion === generation.current && !signal.aborted) {
          set(undefined);
          load(undefined);
          lock(target);
          fail((e as Error).message);
        }
      } finally {
        busy = false;
      }
    }
    void read();
    const timer = setInterval(read, 60000);
    const channel = new BroadcastChannel("witchup-memory-scope");
    function clear() {
      generation.current++;
      set(undefined);
      load(undefined);
    }
    function reload() {
      clear();
      refresh(x => x + 1);
    }
    channel.onmessage = event => {
      if ([project, other].includes(event.data)) reload();
    };
    function visibility() {
      if (document.hidden) clear();
      else reload();
    }
    function offline() { clear(); fail("offline"); }
    window.addEventListener("offline",offline);
    window.addEventListener("online",reload);
    window.addEventListener("pagehide",clear);
    window.addEventListener("pageshow",reload);
    document.addEventListener("visibilitychange", visibility);
    return () => {
      channel.close();
      controller.abort();
      clearInterval(timer);
      document.removeEventListener("visibilitychange", visibility);
      window.removeEventListener("offline",offline);
      window.removeEventListener("online",reload);
      window.removeEventListener("pagehide",clear);
      window.removeEventListener("pageshow",reload);
    };
  }, [version, project, csrf, other]);
  async function change(id: string, action: string) {
    if (changing) return;
    generation.current++;
    changeBusy(true);
    set(undefined);
    load(undefined);
    fail("");
    try {
      await request(id, csrf, action);
      refresh(x => x + 1);
    } catch (e) {
      fail((e as Error).message === "403" ? "denied" : "503");
    } finally {
      changeBusy(false);
      // Re-read in sibling views even when the response was lost.
      const notify = new BroadcastChannel("witchup-memory-scope");
      notify.postMessage(id);
      notify.close();
    }
  }
  const disabled = error === "browser_disabled";
  return (
    <div className="mem">
      {data && !task && !compact && <MemoryTools key={project + data.snapshot + (extra?.snapshot || "")} project={project} csrf={csrf}
        reload={()=>refresh(x=>x+1)} invalidate={()=>{set(undefined);load(undefined);refresh(x=>x+1)}}/>}
      {other && (
        <button type="button" onClick={() => compare("")}>
          {t("Current project only", "仅当前项目")}
        </button>
      )}
      {(disabled || (data && !task && !compact)) && <p>{t(
        "Browser reading is private to this session and project. Agent access is managed separately in Devices and works across chats.",
        "浏览器读取仅限本次登录和所选项目。Agent 授权在设备管理中单独设置，跨对话生效。")}</p>}
      {error && <p role="alert">{
        !navigator.onLine || error==="offline" ? t("Offline. Reconnect to check the library.","已离线，恢复连接后重新核对资料库。")
        : disabled ? t("Reading is off in this browser session.","当前浏览器会话未开启读取。")
        : ["401","403","denied"].includes(error) ? t("Access denied. Check your browser session and project.","读取被拒绝，请核对浏览器登录和项目。")
        : error==="index_lag" ? t("The index is catching up. Refresh later.","索引尚未追上当前版本，请稍后刷新。")
        : error==="snapshot_changed" || error==="409" ? t("The snapshot changed. Reload and verify the version before continuing.","记忆快照已变化，请重新加载并核对版本后再继续。")
        : t("Project memory unavailable. You can still edit tasks. My memories is separate. No project content was copied there.","项目记忆服务暂不可用。仍可编辑任务。首页的「我的记忆」单独读取，项目内容不会自动转存。")
      }</p>}
      {["503","unavailable"].includes(error) && <details>
        <summary>{t("Check project storage and index","检查项目记忆存储与索引")}</summary>
        <p>{t("Ask a maintainer to run the read-only status check in the Hub Core container.","维护者可在 Hub Core 容器内运行只读检查。")}</p>
        <code>/core memory-status</code>
        <p>{t("For local Git, check the original storage mount and compare Local.GitHead, Local.Head and Index.Active before attempting recovery.","使用本地 Git 时，先检查原存储卷是否挂载，再核对 Local.GitHead、Local.Head 和 Index.Active 是否一致。")}</p>
      </details>}
      {disabled && navigator.onLine ? (
        <button type="button" disabled={changing} onClick={() => change(locked, "enable")}>
          {t("Allow reading in this browser session","允许本次浏览器会话读取")}
          · {props.projects?.find((p) => p.ID === locked)?.Name || props.projectName || t("Current project","当前项目")}
        </button>
      ) : error ? (
        <button type="button" onClick={() => refresh((x) => x + 1)}>
          {error==="index_lag"?t("Refresh index status","刷新索引状态"):
            error==="409"||error==="snapshot_changed"?t("Reload memory","重新加载记忆"):
            t("Memory unavailable · retry", "记忆暂不可用 · 重试")}
        </button>
      ) : !data ? (
        <p>{t("Loading…", "加载中…")}</p>
      ) : (
        <Browser
          key={[project,other].join()}
          {...props}
          data={data}
          extra={extra}
          other={other}
          compare={(id) => {
            set(undefined);
            compare(id);
          }}
          invalidate={reason => {
            generation.current++;
            set(undefined);load(undefined);
            if(reason) fail(reason);
            else refresh(x=>x+1);
          }}
        />
      )}
      {data && !compact && !task && (
        <footer>
          {[project, other].filter(Boolean).map((id) => (
            <button
              type="button"
              key={id}
              onClick={() => change(id, "disable")}
            >
              {t("Stop reading in this browser session", "关闭本次浏览器会话读取")} ·{" "}
              {props.projects?.find((p) => p.ID === id)?.Name}
            </button>
          ))}
        </footer>
      )}
    </div>
  );
}
function Browser({
  data,
  extra,
  other,
  compare,
  project,
  csrf,
  task,
  compact,
  projects,
  invalidate,
}: Props & {
  data: Data;
  extra?: Data;
  other: string;
  compare: (id: string) => void;
  invalidate: (reason?:string) => void;
}) {
  const ticket = task ? "hub:ticket:" + task.ID : "";
  const [unverified, mark] = useState(false);
  const [tab, go] = useState(task ? "related" : "overview"),
    [query, search] = useState(""),
    [kind, filter] = useState("");
  const [selected, select] = useState(""),
    [body, read] = useState({ id: "", text: "", url: "", snapshot: "" }),
    [hits, show] = useState<string[]>([]),
    [busy, wait] = useState(false);
  const nodes = new Map(
    [...(extra?.library.Nodes || []), ...data.library.Nodes].map((n) => [
      n.ID,
      n,
    ]),
  );
  const edges = [
    ...new Map(
      [...data.library.Edges, ...(extra?.library.Edges || [])].map((e) => [
        JSON.stringify(e),
        e,
      ]),
    ).values(),
  ];
  // Shared documents can bridge two independently authorised project views.
  if (extra) {
    const fromOther = new Set(
      extra.library.Nodes.filter((n) => n.Path).map((n) => n.ID),
    );
    for (const n of data.library.Nodes) {
      if (n.Path && fromOther.has(n.ID)) {
        for (const id of [project, other])
          edges.push({
            From: "origin:" + id,
            To: n.ID,
            Kind: "共享",
            Evidence: "Memory · " + id,
          });
      }
    }
  }
  const docs = [...nodes.values()]
    .filter((n) => n.Path)
    .sort((a, b) => b.Updated.localeCompare(a.Updated));
  const types = [...new Set(docs.map((n) => n.Kind))];
  const [problem,report]=useState(""), [attempt,retry]=useState(0);
  const item = nodes.get(selected);
  useEffect(()=>{
    if(selected && !item){select("");report(t("This source is no longer available.","原文已不可用，请重新选择。"))}
    if(kind && !types.includes(kind)){filter("");report(t("Filter no longer available.","原筛选已失效。"))}
  },[data.snapshot,extra?.snapshot]);
  function failed(e:Error) {
    if(["409","snapshot_changed","index_lag"].includes(e.message)){invalidate(e.message);return;}
    if(["401","403","browser_disabled"].includes(e.message)){invalidate();return;}
    report(t("Could not load memory. Check the connection and retry.","记忆读取失败，请核对连接后重试。"));
  }
  const source = data.library.Nodes.some((n) => n.ID === selected)
    ? data
    : extra;
  const related = (id: string) =>
    edges.filter(
      (e) =>
        (e.From === id || e.To === id) && nodes.has(e.From) && nodes.has(e.To),
    );
  const links = related(ticket);
  const q =
    query.trim() ||
    (tab === "recommend"
      ? (task?.Title + " " + (task?.Description || "")).slice(0, 180) || ""
      : "");
  useEffect(() => {
    const ctrl = new AbortController();
    show([]);report("");
    wait(!!q);
    if (!q) return;
    const timer = setTimeout(() => {
      Promise.all([
        request(
          project,
          csrf,
          "search",
          { Query: q, Snapshot: data.snapshot },
          ctrl.signal,
        ),
        ...(extra
          ? [
              request(
                other,
                csrf,
                "search",
                { Query: q, Snapshot: extra.snapshot },
                ctrl.signal,
              ),
            ]
          : []),
      ])
        .then((rs) => {
          if(ctrl.signal.aborted)return;
          report("");show(rs.flatMap((r) => r.hits));
          wait(false);
        })
        .catch((e) => {
          if (!ctrl.signal.aborted){wait(false);failed(e)}
        });
    }, 250);
    return () => {
      clearTimeout(timer);
      ctrl.abort();
    };
  }, [q, data.snapshot, extra?.snapshot,attempt]);
  useEffect(() => {
    mark(false);
    read({ id: "", text: "", url: "", snapshot: "" });
    if (!item?.Path || !source) return;
    const ctrl = new AbortController();
    request(
      source === data ? project : other,
      csrf,
      "document",
      { Snapshot: source.snapshot, Document: selected },
      ctrl.signal,
    )
      .then((result) => {
        if (ctrl.signal.aborted) return;
        const url = !source.local && !result.local && result.commit === source.commit &&
          result.snapshot === source.snapshot && result.source_url?.startsWith("https://github.com/")
          ? result.source_url : "";
        read({ id: selected, text: result.markdown, url, snapshot: result.snapshot });
      })
      .catch((e) => {
        if (!ctrl.signal.aborted) {
          if (
            (selected === "reference:wumode-collaboration" || selected === "reference:witchup-collaboration") &&
            e.message==="503"
          )
            mark(true);
          else failed(e);
        }
      });
    return () => ctrl.abort();
  }, [selected, source?.snapshot,attempt]);
  const list = (items: Item[]) =>
    items.length ? (
      <div className="mem-list">
        {items.map((n) => (
          <button
            type="button"
            key={n.ID}
            aria-pressed={selected === n.ID}
            onClick={() => select(n.ID)}
          >
            <small>
              {n.Kind} · {n.Updated.slice(0, 10)}{" "}
              {n.Revision && "· v" + n.Revision}
            </small>
            <strong>{n.Title}</strong>
          </button>
        ))}
      </div>
    ) : (
      <p>{t("No matching records", "暂无匹配记录")}</p>
    );
  const overview = (
    <>
      <h3>{t("Recently updated", "近期更新")}</h3>
      {list(docs.filter((n) => n.Updated).slice(0, 4))}
      <h3>{t("Key decisions", "关键决策")}</h3>
      {list(docs.filter((n) => n.Kind === "decision").slice(0, 4))}
    </>
  );
  const detail = item && (
    <aside key={selected}>
      <button type="button" onClick={() => select("")}>
        {t("Close", "关闭")}
      </button>
      <h3>{item.Title}</h3>
      <small>
        {item.Kind} · {item.Origin} {item.Revision && "· v" + item.Revision}
      </small>
      {item.Kind === "Ticket" && (
        <a
          href={boardRoute(item.Origin, { ticket: item.Title.split(" · ")[0] })}
          target="_blank"
          rel="noopener"
        >
          {t("Open ticket", "打开任务")}
        </a>
      )}
      {unverified && (
        <p>{t("Cannot verify current charter", "无法核实当前宪章版本")}</p>
      )}
      {item.Path && source && !unverified && body.id === selected && body.snapshot === source.snapshot && (
        <>
          {source.local || !body.url ? <small>Git · {source.commit.slice(0, 10)}</small> : <a
            href={body.url}
            target="_blank"
            rel="noreferrer"
          >
            {t("Open in Memory", "在 Memory 打开原文")} ↗{" "}
            {source.commit.slice(0, 10)}
          </a>}
          <pre>{body.text}</pre>
        </>
      )}
      {related(selected).map((e, i) => (
        <button
          type="button"
          key={i}
          title={e.Evidence}
          onClick={() => select(e.From === selected ? e.To : e.From)}
        >
          {e.From === selected ? "→" : "←"} {e.Kind} ·{" "}
          {nodes.get(e.From === selected ? e.To : e.From)?.Title}
          <small>{e.Evidence}</small>
        </button>
      ))}
    </aside>
  );
  if (compact)
    return (
      <>
        {overview}
        {detail}
      </>
    );
  const tabs = task
    ? [
        ["related", t("Related", "已有关系")],
        ["recommend", t("Suggested", "推荐")],
        ["produced", t("Outcomes", "经验与决策")],
        ["cited", t("AI citations", "AI 实际引用")],
      ]
    : [
        ["overview", t("Overview", "概览")],
        ["decision", t("Decisions", "历史决策")],
        ["lesson", t("Lessons", "经验总结")],
        ["reference", t("References", "关联资料")],
        ["recent", t("Recent", "最近更新")],
        ["stats", t("Statistics", "统计")],
      ];
  tabs.push(["all", t("All", "全部知识")], ["graph", t("Graph", "知识图谱")]);
  const visible = docs
    .filter((n) => !kind || kind === n.Kind)
    .filter((n) =>
      q
        ? hits.includes(n.ID) || n.Title.toLowerCase().includes(q.toLowerCase())
        : tab === "related" || tab === "produced" || tab === "cited"
          ? links.some(
              (e) =>
                (e.From === n.ID || e.To === n.ID) &&
                (tab === "related" ||
                  e.Kind === (tab === "cited" ? "AI 引用" : "产生")),
            )
          : tab === "recent"
            ? !!n.Updated
            : tab === "all" || tab === n.Kind,
    );
  if (q)
    visible.sort(
      (a, b) =>
        (hits.indexOf(a.ID) + 1 || 999) - (hits.indexOf(b.ID) + 1 || 999),
    );
  return (
    <>
      <div className="mem-tools">
        {tabs.map(([id, label]) => (
          <button
            type="button"
            key={id}
            aria-pressed={tab === id}
            onClick={() => {
              go(id);
              filter("");
              search("");
              select("");
            }}
          >
            {label}
          </button>
        ))}
      </div>
      {tab !== "graph" && (
        <div className="mem-tools">
          <input
            type="search"
            aria-label={t("Search knowledge", "搜索知识与原文")}
            placeholder={t("Search knowledge", "搜索知识与原文")}
            value={query}
            onChange={(e) => search(e.target.value)}
          />
          <select
            aria-label={t("Knowledge category", "知识分类")}
            value={kind}
            onChange={(e) => {
              filter(e.target.value);
              go("all");
            }}
          >
            <option value="">
              {t("All categories", "全部分类")} · {docs.length}
            </option>
            {types.map((k) => (
              <option key={k} value={k}>
                {k} · {docs.filter((n) => n.Kind === k).length}
              </option>
            ))}
          </select>
        </div>
      )}
      {tab === "graph" && projects && (
        <select aria-label={t("Compare with project", "对比项目")} value={other} onChange={(e) => compare(e.target.value)}>
          <option value="">{t("Current project", "当前项目")}</option>
          {projects
            .filter((p) => p.ID !== project)
            .map((p) => (
              <option value={p.ID} key={p.ID}>
                + {p.Name}
              </option>
            ))}
        </select>
      )}
      <div className="mem-body">
        <div>
          {problem && <p role="alert">{problem} <button type="button" onClick={()=>{report("");retry(x=>x+1)}}>{t("Retry","重试")}</button></p>}
        {tab === "graph" ? (
            <MapView
              projects={projects || []}
              nodes={[...nodes.values()]}
              edges={edges}
              initial={ticket}
              select={select}
              selected={selected}
            />
          ) : problem && q ? null : busy ? (
            <p>…</p>
          ) : !q && tab === "overview" ? (
            overview
          ) : !q && tab === "stats" && !types.length ? (
            <p>{t("No records", "暂无记录")}</p>
          ) : !q && tab === "stats" ? (
            types.map((k) => (
              <p key={k}>
                {k} · {docs.filter((n) => n.Kind === k).length}
                <meter
                  min={0}
                  max={docs.length}
                  value={docs.filter((n) => n.Kind === k).length}
                />
              </p>
            ))
          ) : (
            list(visible)
          )}
        </div>
        {detail}
      </div>
    </>
  );
}

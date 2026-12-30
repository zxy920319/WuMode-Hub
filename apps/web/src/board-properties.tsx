import { postJSON } from "./post-json";
import { loadJSON } from "./get-json";
import { useEffect, useMemo, useRef, useState } from "react";
import { labelIndex } from "./board-model";
import { type Card, url, readBoard } from "./board-client";
import { t } from "./pwa-language";

type Label = { Name: string; Color: string; Description: string };
type Field = { Name: string; Kind: string; Options?: string[] | null };
type Values = Record<string, string>;
type Data = {
  Labels: Label[];
  Fields: Field[];
  Values: Record<string, Values>;
};
type Snapshot = { Version: number; Data: Data | null };
type Mode = "labels" | "fields" | "archive";
const kinds: Record<string, string> = {
  text: "文本",
  number: "数字",
  date: "日期",
  select: "单选",
  multi: "多选",
  checkbox: "复选框",
  url: "网址",
};
export async function post(path: string, csrf: string, data: object) {
  const res = await postJSON(url + path, csrf, data);
  if (!res.ok)
    throw Error(
      res.status === 409
        ? t("Changed elsewhere. Refresh first.", "内容已变化，请刷新后重试。")
        : t("Change rejected", "操作未通过，请核对权限、格式和交付条件。"),
    );
  return res;
}
export function useProperties(project: string, csrf: string, updates: number) {
  const [snapshot, set] = useState<Snapshot & { project: string }>();
  const [mode, open] = useState<Mode>();
  const [tags, filterTags] = useState<string[]>([]);
  const [field, sort] = useState("");
  const [match, filter] = useState("");
  const [reload, retry] = useState(0);
  useEffect(() => {
    open(undefined);
    clear();
    set(undefined);
  }, [project]);
  useEffect(() => {
    if (!project || !csrf) return;
    let active = true;
    post("/properties", csrf, { Project: project })
      .then((r) => r.json())
      .then((x) => {
        if (active)
          set((old) =>
            old?.project === project && old.Version > x.Version
              ? old
              : { ...x, project },
          );
      })
      .catch(() => {
        if (active) set(undefined);
      });
    return () => {
      active = false;
    };
  }, [project, csrf, updates, reload]);
  const current = snapshot?.project === project ? snapshot : undefined;
  const data: Data = current?.Data ?? { Labels: [], Fields: [], Values: {} };
  const value = (c: Card) => data.Values[c.ID]?.[field] || "";
  function clear() {
    filterTags([]);
    sort("");
    filter("");
  }
  async function save(next: Data) {
    if (!current) throw Error(t("Refresh first", "请先刷新"));
    await post("/properties", csrf, {
      Project: project,
      Version: current.Version,
      Data: next,
    });
    set({ project, Version: current.Version + 1, Data: next });
  }
  return {
    data,
    mode,
    open,
    save,
    ready: !!current,
    clear,
    retry: () => retry((n) => n + 1),
    tags,
    filterTags,
    field,
    sort,
    match,
    filter,
    accepts: (c: Card) =>
      tags.every((x) => c.Tags?.includes(x)) &&
      (!match || value(c).toLowerCase().includes(match.toLowerCase())),
    compare: (a: Card, b: Card) =>
      data.Fields.find((f) => f.Name === field)?.Kind === "number"
        ? Number(value(a)) - Number(value(b))
        : value(a).localeCompare(value(b)),
  };
}
type Model = ReturnType<typeof useProperties>;
function Input({
  f,
  v,
  change,
}: {
  f: Field;
  v: string;
  change: (v: string) => void;
}) {
  if (f.Kind === "checkbox")
    return (
      <input
        type="checkbox"
        checked={v === "true"}
        onChange={(e) => change(String(e.target.checked))}
      />
    );
  if (f.Kind === "select" || f.Kind === "multi") {
    const multi = f.Kind === "multi";
    return (
      <select
        multiple={multi}
        value={multi ? v.split("\n") : v}
        onChange={(e) =>
          change(
            Array.from(e.target.selectedOptions, (o) => o.value).join("\n"),
          )
        }
      >
        {!multi && <option value="">—</option>}
        {f.Options?.map((x) => (
          <option key={x}>{x}</option>
        ))}
      </select>
    );
  }
  return (
    <input
      type={f.Kind}
      step={f.Kind === "number" ? "any" : undefined}
      value={v}
      onChange={(e) => change(e.target.value)}
    />
  );
}
export function CardFields({ model: m, id }: { model: Model; id: string }) {
  const [draft, set] = useState<Values>();
  const [message, say] = useState("");
  const [busy, lock] = useState(false);
  const values = draft ?? m.data.Values[id] ?? {};
  const base = useRef(m);
  if (!m.data.Fields.length) return null;
  return (
    <details>
      <summary>{t("Custom fields", "自定义字段")}</summary>
      {m.data.Fields.map((f) => (
        <label key={f.Name}>
          {f.Name}
          <Input
            f={f}
            v={values[f.Name] || ""}
            change={(v) => {
              if (!draft) base.current = m;
              set({ ...values, [f.Name]: v });
              say("");
            }}
          />
        </label>
      ))}
      <button
        disabled={!draft || busy}
        onClick={async () => {
          lock(true);
          const b = base.current;
          try {
            await b.save({
              ...b.data,
              Values: { ...b.data.Values, [id]: values },
            });
            set(undefined);
            say(t("Saved", "已保存"));
          } catch (e) {
            say(String(e));
          } finally {
            lock(false);
          }
        }}
      >
        {t("Save fields", "保存字段")}
      </button>
      {draft && (
        <button
          disabled={busy}
          onClick={() => {
            set(undefined);
            say("");
            m.retry();
          }}
        >
          {t("Discard", "放弃更改")}
        </button>
      )}
      <p role="status">{message}</p>
    </details>
  );
}
export function FieldSetup({ m,lock,mark }: { m: Model;lock:(v:boolean)=>void;mark:(v:boolean)=>void }) {
  const [kind, pick] = useState("text");
  const [options, setOptions] = useState("");
  const [message, say] = useState("");
  return (
    <form
      onSubmit={async (e) => {
        e.preventDefault();
        const form = e.currentTarget,
          d = new FormData(form);
        const Name = String(d.get("name")).trim();
        const Options = [
          ...new Set(
            String(d.get("options") || "")
              .split(/[,，]/)
              .map((x) => x.trim())
              .filter(Boolean),
          ),
        ];
        const invalid=!Name || m.data.Fields.some(f=>f.Name.toLowerCase()===Name.toLowerCase())?"name":
          ["select","multi"].includes(kind) && (!Options.length||Options.length!==String(d.get("options")).split(/[,，]/).length)?"options":"";
        form.querySelectorAll("[aria-invalid]").forEach(node=>node.removeAttribute("aria-invalid"));
        if(invalid){
          const field=form.elements.namedItem(invalid) as HTMLInputElement;
          field.setAttribute("aria-invalid","true");field.focus();
          say(invalid==="name"?t("Enter a unique field name","字段名称不能为空或重复"):t("Enter distinct nonempty options","请删除重复或空白选项"));return;
        }
        lock(true);
        try {
          await m.save({
            ...m.data,
            Fields: [...m.data.Fields, { Name, Kind: kind, Options }],
          });
          form.reset();
          setOptions("");
          mark(false);
          say(t("Added", "已添加"));
        } catch (e) {
          say(String(e));
        } finally {lock(false)}
      }}
    >
      {m.data.Fields.map((f) => (
        <p key={f.Name}>
          {f.Name} · {t(f.Kind, kinds[f.Kind])} {f.Options?.join(" / ")}
        </p>
      ))}
      <label>
        {t("Field name", "字段名称")}
        <input name="name" required aria-describedby="field-help" maxLength={60} />
      </label>
      <select aria-label={t("Field type","字段类型")} value={kind} onChange={(e) => pick(e.target.value)}>
        {Object.entries(kinds).map(([v, n]) => (
          <option key={v} value={v}>
            {t(v, n)}
          </option>
        ))}
      </select>
      {["select", "multi"].includes(kind) && (
        <input
          name="options" aria-label={t("Options","选项")} aria-describedby="field-help"
          value={options}
          onChange={e => setOptions(e.target.value)}
          required
          placeholder={t("Comma-separated options", "选项用逗号分隔")}
        />
      )}
      <button>{t("Add field", "添加字段")}</button>
      <p id="field-help" role="status">{message}</p>
    </form>
  );
}
export function FieldFilter({ m }: { m: Model }) {
  return (
    <>
      {!!m.data.Fields.length && (
        <select
          value={m.field}
          aria-label={t("Sort by field", "按字段排序")}
          onChange={(e) => {
            m.filter("");
            m.sort(e.target.value);
          }}
        >
          <option value="">{t("Default order", "默认排序")}</option>
          {m.data.Fields.map((f) => (
            <option key={f.Name}>{f.Name}</option>
          ))}
        </select>
      )}
      {m.field && (
        <input
          aria-label={t("Filter value", "筛选字段值")+" · "+m.field}
          placeholder={t("Filter value", "筛选字段值")}
          value={m.match}
          onChange={(e) => m.filter(e.target.value)}
        />
      )}
      {m.tags.map((x) => (
        <button
          key={x}
          onClick={() => m.filterTags(m.tags.filter((y) => y !== x))}
        >
          {x} ×
        </button>
      ))}
    </>
  );
}
export function useSelection() {
  const [selected, set] = useState(() => new Set<string>());
  function select(id?: string, checked = true) {
    if (id === undefined) return set(new Set());
    set(prev => {
      const next = new Set(prev);
      if (checked) next.add(id);
      else next.delete(id);
      return next;
    });
  }
  return [selected, select] as const;
}

export function PropertiesPanel({
  m,
  cards,
  project,
  csrf,
  refresh,
}: {
  m: Model;
  cards: Card[];
  project: string;
  csrf: string;
  refresh: () => void;
}) {
  const dialog = useRef<HTMLDialogElement>(null);
  const [dirty,mark]=useState(false);
  const canLeave=()=>!busy && (!dirty || confirm(t("Discard unsaved fields?","放弃未保存的字段或标签？")));
  const [query, find] = useState(""),
    [selected, select] = useSelection(),
    [includedIds, setIncludedIds] = useState(""),
    [name, pick] = useState("");
  const [busy, lock] = useState(false),
    [message, say] = useState<React.ReactNode>(""),
    [target, merge] = useState("");
  useEffect(() => {
    dialog.current?.showModal();
  }, []);
  const labels = useMemo(() => labelIndex(m.data.Labels, cards), [m.data.Labels, cards]);
  const names = [...labels.keys()];
  const label = labels.get(name)?.label;
  async function apply(
    list: Card[],
    transform: (tags: string[]) => string[],
    labels?: Label[],
    savedName?: string,
  ) {
    lock(true);
    say("");
    let count = 0;
    let index = 0;
    try {
      for (const c of list) {
        const Tags = [...new Set(transform(c.Tags || []))];
        if (JSON.stringify(Tags) === JSON.stringify(c.Tags || [])) {
          index++;
          continue;
        }
        const [full]: Card[] = await readBoard("/"+project+"/"+c.ID,new AbortController().signal,()=>location.reload());
        if (!full || full.ID !== c.ID || full.Version !== c.Version) throw Error(t("Task changed. Check the latest version.","任务已变化，请核对最新版本。"));
        await post("/edit", csrf, {
          ID: c.ID,
          Project: project,
          Request: crypto.randomUUID(),
          Version: c.Version,
          Title: c.Title,
          Description: full.Description,
          Priority: c.Priority,
          Tags,
        });
        count++;
        index++;
      }
      if (labels) {
        await m.save({ ...m.data, Labels: labels });
        pick("");
        merge("");
      }
      mark(false);
      say(!savedName ? t("Updated tasks", "已更新任务") + " · " + count :
        !name ? t("Created label “"+savedName+"”","已创建标签「"+savedName+"」") :
        name===savedName ? t("Updated label “"+name+"”","已更新标签「"+name+"」") :
        t("Renamed “"+name+"” to “"+savedName+"” · Tasks updated: "+count,
          "已将「"+name+"」重命名为「"+savedName+"」 · 已更新任务 "+count));
    } catch (e) {
      // Only a bulk tag edit owns the selection. Rename and merge use all linked cards.
      if (!labels) {
        for (const c of list.slice(0,index)) select(c.ID,false);
      }
      const reason = e instanceof Error && !(e instanceof TypeError)
        ? e.message : t("Result unknown. Check the current tags.", "结果待核对，请检查当前标签。");
      say(<>
        {index===list.length ? t("Could not save label changes.", "标签设置未保存。") :
          labels ? t("Task update interrupted.", "任务更新中断。") :
          t("Review the remaining selection, then repeat the same action.", "请核对剩余选项，再次执行同一操作。")}
        {" "}{reason}
        {list.map((c,i)=><span key={c.ID} style={{display:"block",overflowWrap:"anywhere"}}>
          {i<index?t("Succeeded","已成功"):i>index?t("Not attempted","未尝试"):
            e instanceof TypeError?t("Unconfirmed","待核对"):t("Failed","失败")} · {c.Key} · {c.Title}
        </span>)}
      </>);
    } finally {
      setIncludedIds("");
      lock(false);
      refresh();
    }
  }
  const linked = labels.get(name)?.cards ?? [];
  const others = m.data.Labels.filter((x) => x.Name !== name);
  const search = query.toLowerCase();
  const visible = name ? cards.filter(c => (c.Key + " " + c.Title).toLowerCase().includes(search)) : [];
  const chosen = cards.filter(c => selected.has(c.ID));
  const visibleIds = new Set(visible.map(c => c.ID));
  const visibleChosen = chosen.filter(c => visibleIds.has(c.ID));
  const hidden = chosen.length - visibleChosen.length;
  const hiddenIds = hidden ? chosen.filter(c => !visibleIds.has(c.ID)).map(c => c.ID).join(",") : "";
  const includeHidden = hidden > 0 && includedIds === hiddenIds;
  const targets = includeHidden ? chosen : visibleChosen;
  return (
    <dialog closedby={busy ? "closerequest" : "any"} aria-busy={busy}
      ref={dialog}
      className="settings-dialog properties-dialog" onChange={e=>{if((e.target as HTMLElement).closest("form"))mark(true)}}
      aria-labelledby="property-title"
      onCancel={(e) => {
        if (!canLeave()) e.preventDefault();
      }}
      onClose={() => m.open(undefined)}
    >
      <header>
        <h2 id="property-title">
          {m.mode === "labels"
            ? t("Labels", "标签管理")
            : m.mode === "fields"
              ? t("Custom fields", "自定义字段")
              : t("Archive", "已归档内容")}
        </h2>
        <button disabled={busy} onClick={() => {if(canLeave())m.open(undefined)}}>
          {t("Close", "关闭")}
        </button>
      </header>
      {!m.ready ? (
        <button onClick={m.retry}>{t("Reload", "重新读取")}</button>
      ) : m.mode === "fields" ? (
        <fieldset disabled={busy}><FieldSetup m={m} lock={lock} mark={mark}/></fieldset>
      ) : m.mode === "archive" ? (
        <Archive
          cards={cards}
          project={project}
          csrf={csrf}
          refresh={refresh}
          lock={lock}
          busy={busy}
        />
      ) : (
        <fieldset disabled={busy}>
          <input
            type="search" aria-label={t("Search labels or tasks","搜索标签或任务")}
            value={query}
            onChange={(e) => {
              find(e.target.value);
              setIncludedIds("");
            }}
            placeholder={t("Search labels or tasks", "搜索标签或任务")}
          />
          <div className="property-list">
            {names
              .filter((x) => x.toLowerCase().includes(search))
              .map((x) => (
                <div key={x}>
                  <input
                    type="checkbox"
                    aria-label={t("Filter", "筛选") + x}
                    checked={m.tags.includes(x)}
                    onChange={(e) =>
                      m.filterTags(
                        e.target.checked
                          ? [...m.tags, x]
                          : m.tags.filter((y) => y !== x),
                      )
                    }
                  />
                  <button
                    aria-pressed={name === x}
                    style={{
                      borderLeft:
                        "6px solid " +
                        (labels.get(x)?.label?.Color ||
                          "#64748b"),
                    }}
                    onClick={() => {
                      if(!canLeave())return;
                      mark(false);
                      say("");pick(x);
                      setIncludedIds("");
                      merge("");
                    }}
                  >
                    {x} · {labels.get(x)!.cards.length}
                  </button>
                </div>
              ))}
          </div>
          <small>
            {t(
              "Check labels to match all on the board",
              "勾选多个标签，看板只显示同时包含它们的任务",
            )}
          </small>
          <button onClick={() => {if(canLeave()){say("");mark(false);pick("")}}}>{t("New label", "新建标签")}</button>
          <form className="label-editor"
            key={name+":"+m.data.Labels.length}
            onInput={e=>{say("");(e.target as HTMLElement).removeAttribute("aria-invalid")}}
            onSubmit={(e) => {
              e.preventDefault();
              const d = new FormData(e.currentTarget),
                Name = String(d.get("name")).trim();
              if (!Name || (Name !== name && names.includes(Name))) {
                const field=e.currentTarget.elements.namedItem("name") as HTMLInputElement;
                field.focus();field.setAttribute("aria-invalid","true");
                say(t("Choose a unique name", "请使用不重复的标签名"));
                return;
              }
              void apply(
                name && Name !== name ? linked : [],
                (xs) => xs.map((x) => (x === name ? Name : x)),
                [
                  ...others,
                  {
                    Name,
                    Color: String(d.get("color")),
                    Description: String(d.get("description")),
                  },
                ],
                Name,
              );
            }}
          >
            <input
              name="name" aria-label={t("Name","名称")} aria-describedby="label-help"
              required
              maxLength={40}
              defaultValue={name}
              placeholder={t("Name", "名称")}
            />
            <input
              type="color"
              name="color"
              aria-label={t("Color", "颜色")}
              defaultValue={label?.Color || "#487663"}
            />
            <input
              name="description" aria-label={t("Description","描述")}
              placeholder={t("Description", "描述")}
              defaultValue={label?.Description}
            />
            <button>{t("Save", "保存")}</button>
          </form>
          {name && (
            <>
              <select aria-label={t("Merge into","合并到")} value={target} onChange={(e) => merge(e.target.value)}>
                <option value="">{t("Merge into…", "合并到…")}</option>
                {names
                  .filter((x) => x !== name)
                  .map((x) => (
                    <option key={x}>{x}</option>
                  ))}
              </select>
              <button
                onClick={() => {
                  if (
                    confirm(
                      name +
                        " → " +
                        (target || t("Delete", "删除")) +
                        " · " +
                        linked.length+" · "+linked.slice(0,5).map(c=>c.Key).join(", "),
                    )
                  )
                    void apply(
                      linked,
                      (xs) =>
                        xs
                          .map((x) => (x === name ? target : x))
                          .filter(Boolean),
                      others,
                    );
                }}
              >
                {target ? t("Merge", "合并") : t("Delete", "删除")}
              </button>
              <h3>{name}</h3>
              <span role="status">
                {t(`${chosen.length} selected, ${hidden} hidden`, `已选 ${chosen.length} 项，其中 ${hidden} 项已隐藏`)}
              </span>
              {!!chosen.length && <>
                <button onClick={() => { select(); setIncludedIds(""); }}>
                  {t("Clear selection", "清空选择")}
                </button>
                <details className="label-selection">
                  <summary>{t("Review selected tasks", "查看已选任务")}</summary>
                  <ul>
                    {chosen.map(c => <li key={c.ID}>
                      {c.Key} · {c.Title}
                      {!visibleIds.has(c.ID) && <strong> · {t("Hidden", "已隐藏")}</strong>}
                    </li>)}
                  </ul>
                </details>
              </>}
              {hidden > 0 && <>
                <label>
                  <input type="checkbox" checked={!includeHidden}
                    onChange={e => setIncludedIds(e.target.checked ? "" : hiddenIds)} />
                  {t("Only apply to visible tasks", "仅操作可见项")}
                </label>
                <small>
                  {includeHidden
                    ? t(`Changes will include ${hidden} hidden tasks.`, `本次操作将包含 ${hidden} 项隐藏任务。`)
                    : t(`Changes apply to ${targets.length} visible selections.`, `本次只修改可见的 ${targets.length} 项已选任务。`)}
                </small>
              </>}
              <button
                disabled={!targets.length}
                onClick={() => apply(targets, (xs) => [...xs, name])}
              >
                {t("Add", "添加标签")}
              </button>
              <button
                disabled={!targets.length}
                onClick={() => apply(targets, (xs) => xs.filter((x) => x !== name))}
              >
                {t("Remove", "移除标签")}
              </button>
              <div className="property-list">
                {visible.map((c) => (
                  <label key={c.ID}>
                    <input
                      type="checkbox"
                      checked={selected.has(c.ID)}
                      onChange={(e) => {
                        select(c.ID, e.target.checked);
                        setIncludedIds("");
                      }}
                    />
                    {c.Key} · {c.Title}
                  </label>
                ))}
              </div>
            </>
          )}
          <p role="status" id="label-help">{message}</p>
        </fieldset>
      )}
    </dialog>
  );
}
type Entry = {
  id: string;
  kind: string;
  title: string;
  archived: boolean;
  at?: string;
  actor?: string;
  version: string;
  location?: string;
};
function Archive({
  cards,
  project,
  csrf,
  refresh,
  busy,
  lock,
}: {
  cards: Card[];
  project: string;
  csrf: string;
  refresh: () => void;
  busy: boolean;
  lock: (v: boolean) => void;
}) {
  const [rows, set] = useState<Entry[]>(),
    [message, say] = useState(""),
    [tick, reload] = useState(0);
  const [archived, view] = useState(true),
    [kind, pick] = useState(""),
    [query, find] = useState(""),
    [alpha, sort] = useState(false);
  const [selected, select] = useSelection();
  useEffect(() => {
    set(undefined);
    return loadJSON<Entry[]>(url + "/workspace/archives/" + project, set, () =>
      say(t("Cannot load archive", "无法读取归档")));
  }, [project, tick]);
  const names: Record<string, string> = {
    task: "任务卡片",
    group: "任务分组",
    file: "附件",
    spec: "规格文档",
  };
  const parents = new Set(cards.map((c) => c.Parent));
  const map = new Map(cards.map((c) => [c.ID, c]));
  const stamps = new Map(
    rows?.filter((x) => x.kind === "task").map((x) => [x.id, x]),
  );
  const entries: Entry[] = [
    ...(rows || []).filter((x) => x.kind !== "task"),
    ...cards.map((c) => ({
      ...(c.Archived ? stamps.get(c.ID) : {}),
      id: c.ID,
      version: String(c.Version),
      kind: parents.has(c.ID) ? "group" : "task",
      title: c.Key + " · " + c.Title,
      archived: c.Archived ?? false,
      location: c.Parent
        ? map.get(c.Parent)?.Title
        : t("Project root", "项目根层"),
    })),
  ];
  const visible = entries
    .filter(
      (x) =>
        x.archived === archived &&
        (!kind || kind === x.kind) &&
        x.title.toLowerCase().includes(query.toLowerCase()),
    )
    .sort((a, b) =>
      alpha
        ? a.title.localeCompare(b.title)
        : (b.at || "").localeCompare(a.at || ""),
    );
  const chosen = visible.filter((x) => selected.has(x.kind + x.id));
  async function apply(list: Entry[]) {
    lock(true);
    let count = 0;
    try {
      for (const x of list) {
        const body = { Project: project, ID: x.id, Archived: !archived };
        if (x.kind === "file")
          await post("/workspace", csrf, {
            ...body,
            Action: "archive_file",
            TargetRef: x.version,
          });
        else if (x.kind === "spec") {
          const r = await fetch(url + "/workspace/" + project + "/" + x.id, {
            cache: "no-store",
            redirect: "error",
          });
          const [d] = await r.json();
          if (d.row_version !== Number(x.version))
            throw Error(t("Refresh first", "请刷新重试"));
          await post("/workspace", csrf, {
            ...body,
            Action: "document",
            Kind: "spec",
            Title: d.title,
            Body: d.body,
            Version: d.row_version,
          });
        } else
          await post("/edit", csrf, {
            ...body,
            Request: crypto.randomUUID(),
            Version: Number(x.version),
          });
        count++;
      }
      say(t("Updated", "已更新") + " · " + count);
    } catch (e) {
      say(
        count +
          " / " +
          list.length +
          " · " +
          list[count].title +
          " · " +
          String(e),
      );
    } finally {
      lock(false);
      select();
      reload((n) => n + 1);
      refresh();
    }
  }
  if(!rows)return message===t("Cannot load archive","无法读取归档")?
    <p role="alert">{message} <button onClick={()=>{say("");reload(n=>n+1)}}>{t("Retry","重试")}</button></p>:
    <p role="status">{t("Loading archive…","正在读取归档…")}</p>;
  return (
    <fieldset className="archive-filter" disabled={busy || !rows}>
      <select
        aria-label={t("Archive status","归档状态")} value={String(archived)}
        onChange={(e) => {
          view(e.target.value === "true");
          select();
        }}
      >
        <option value="true">{t("Archived", "已归档")}</option>
        <option value="false">{t("Active", "未归档")}</option>
      </select>
      <input
        type="search" aria-label={t("Search", "搜索")}
        placeholder={t("Search", "搜索")}
        value={query}
        onChange={(e) => find(e.target.value)}
      />
      <select aria-label={t("Type","类型")} value={kind} onChange={(e) => pick(e.target.value)}>
        <option value="">{t("All types", "所有类型")}</option>
        {Object.entries(names).map(([v, n]) => (
          <option key={v} value={v}>
            {t(v, n)}
          </option>
        ))}
      </select>
      <button onClick={() => sort(!alpha)}>
        {alpha ? t("By title", "按标题") : t("Newest first", "最近归档优先")}
      </button>
      <button disabled={!chosen.length} onClick={() => apply(chosen)}>
        {archived ? t("Restore", "恢复") : t("Archive", "归档")} ·{" "}
        {chosen.length}
      </button>
      <small>
        {t(
          "Only completed or cancelled tasks and groups are eligible here.",
          "此处可归档已完成或已取消的任务和分组。",
        )}
      </small>
      <p role="status">{message}</p>
      {rows && !visible.length && <p>{t("No matches", "没有匹配项")}</p>}
      {visible.map((x) => {
        const key = x.kind + x.id;
        const ineligible = map.has(x.id) && !["done","cancelled"].includes(map.get(x.id)!.State);
        return (
          <label key={key}>
            <input
              type="checkbox"
              disabled={ineligible}
              checked={selected.has(key)}
              onChange={(e) => select(key, e.target.checked)}
            />
            {t(x.kind, names[x.kind])} · {x.title}
            <small>
              {x.location} {x.at && new Date(x.at).toLocaleString()} {x.actor}
              {ineligible && t(" · Complete or cancel this task before archiving.", " · 请先完成或取消此任务，再归档。")}
            </small>
          </label>
        );
      })}
    </fieldset>
  );
}

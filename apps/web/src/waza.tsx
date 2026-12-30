import { useLocalDeck } from "./waza-pairing";
import { Effects } from "./waza-effects";
import { postJSON } from "./post-json";
import { CopyButton } from "./copy-button";
import { useEffect, useLayoutEffect, useRef, useState } from "react";
import { Plus, ArrowLeft, GripVertical, ArrowUp, ArrowDown, Layers, FileText } from "lucide-react";
import { TaskFrom } from "./task-from";
import { HubRail } from "./hub-rail";
import { problem } from "./ideas";
import { t } from "./pwa-language";

type Prompt = {
  steps?: string[];
  id: string;
  title: string;
  body: string;
  version: number;
};
type Change = Prompt & {
  combo?: boolean;
  kind: "save" | "delete";
  request_id: string;
};

async function request<T>(
  csrf: string,
  data: object,
  signal?: AbortSignal,
  scope?: (workspace:string)=>void,
): Promise<T> {
  const response = await postJSON("/app/board/waza", csrf, data, signal);
  if (!response.ok) throw new Error(String(response.status));
  if (!signal?.aborted) scope?.(response.headers.get("X-WuMode-Workspace")??"");
  return response.json();
}

type Workspace={combo:boolean;draft?:Prompt;pending?:Change;query:string;offset:number};
function restore(key:string):Workspace|undefined{
  try{return JSON.parse(sessionStorage.getItem(key)||"null")}catch{return undefined}
}
export function Waza({ csrf, offline,session }: { csrf: string; offline: boolean;session:string }) {
  const key="witchup-draft::"+session+":waza";
  const [saved]=useState(()=>restore(key));
  const [workspace,setWorkspace]=useState("");
  const local=useLocalDeck(workspace,offline);
  const [effects,setEffects]=useState(false);
  const [combo, setCombo] = useState(saved?.combo??false);
  const directory = useRef<HTMLDivElement>(null);
  const titleRef = useRef<HTMLElement>(null);
  const [selected, select] = useState("");
  const [reading, setReading] = useState(false);
  const [choices, setChoices] = useState<Pick<Prompt, "title" | "id">[]>([]);
  const names = new Map(choices.map((p) => [p.id, p.title]));
  const [query, search] = useState(saved?.query??"");
  const [offset, page] = useState(saved?.offset??0);
  const [items, setItems] = useState<Prompt[]>();
  const [draft, edit] = useState<Prompt|undefined>(saved?.draft);
  const [pending, setPending] = useState<Change|undefined>(saved?.pending);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [revision, refresh] = useState(0);
  useEffect(()=>{
    try{
      if(draft||pending)sessionStorage.setItem(key,JSON.stringify({combo,draft,pending,query,offset}));
      else sessionStorage.removeItem(key);
    }catch{if(draft||pending)setError(t("Draft storage unavailable. Keep this page open.","无法暂存，请保留当前页面。"))}
    if(!draft&&!pending)return;
    const guard=(e:BeforeUnloadEvent)=>{e.preventDefault();e.returnValue=true};
    const leave=(e:HashChangeEvent)=>{
      if(location.hash!=="#waza" && !confirm(t("Leave editor? Return to Waza in this session to resume if stored.","离开编辑？已暂存的内容可在本会话返回招式时恢复。"))) {
        history.replaceState(null,"",e.oldURL);
        window.dispatchEvent(new HashChangeEvent("hashchange",{newURL:e.oldURL}));
      }
    };
    window.addEventListener("beforeunload",guard);
    window.addEventListener("hashchange",leave,true);
    return ()=>{window.removeEventListener("beforeunload",guard);window.removeEventListener("hashchange",leave,true)};
  },[draft,pending,query,combo,offset,key]);
  useEffect(() => {
    setItems(undefined);
    if (offline || effects) return;
    const controller = new AbortController();
    const timer = setTimeout(() => {
      Promise.all([
        request<Prompt[]>(
          csrf,
          { kind: "list", combo, query, offset },
          controller.signal, setWorkspace,
        ),
        combo
          ? request<Pick<Prompt, "id" | "title">[]>(
              csrf,
              { kind: "choices" },
              controller.signal,
            )
          : [],
      ])
        .then(([rows, options]) => {
          if (!controller.signal.aborted) {
            if(!rows.length&&offset>0&&!draft){page(Math.max(0,offset-25));return}
            setItems(rows);
            setChoices(options);
          }
        })
        .catch((e) => {
          if (!controller.signal.aborted) {setWorkspace(""); setError(problem(e));}
        });
    }, 150);
    return () => {
      clearTimeout(timer);
      controller.abort();
    };
  }, [csrf, offline, query, offset, revision, combo, effects]);

  async function change(input: Change) {
    setBusy(true);
    setError("");
    setPending(input);
    try {
      await request(csrf, { ...input, combo },AbortSignal.timeout(12000));
      select(input.kind === "save" ? input.id : "");
      setReading(input.kind === "save");
      setPending(undefined);
      edit(undefined);
      refresh((v) => v + 1);
    } catch (e) {
      if (["422", "400", "409", "403", "401"].includes((e as Error).message))
        setPending(undefined);
      setError(
        (e as Error).message === "422"
          ? t(
              "Used in a combo. Remove this prompt from its combos first.",
              "这条招式仍被组合技引用，请先从相关组合中移除。",
            )
          : (e as Error).message === "400"
            ? t("Check title and prompt length.", "请检查标题和正文长度。")
            : problem(e),
      );
    } finally {
      setBusy(false);
    }
  }
  async function bodyFor(item:Prompt) {
    if(!item.steps)return item.body;
    const steps:string[]=[];
    const values=new Map<string,string>();
    for(const id of item.steps){
      if(!values.has(id))values.set(id,await request<string>(csrf,{kind:"get",id},AbortSignal.timeout(6000)));
      steps.push((steps.length+1)+". "+(names.get(id)||id)+"\n"+values.get(id));
    }
    return steps.join("\n\n");
  }
  const current = items?.find(item => item.id === selected) ?? items?.[0];
  const visible = current ? [current] : [];
  const retry = t("Retry", "重试");
  return (
    <div className="hub-shell collection-shell">
      <HubRail page="waza" csrf={offline ? undefined : csrf} />
      <main className="pocket waza-library">
        <header>
          <h1>{t("Prompt library","提示词库")}</h1>
        </header>
        <nav>
          {[false, true].map((value) => (
            <button
              key={String(value)}
              aria-pressed={!effects && value === combo}
              disabled={!!draft || !!pending}
              onClick={() => {
                setEffects(false);setCombo(value);
                setReading(false);
                select("");
                search("");
                page(0);
                setItems(undefined);
                setError("");
                refresh((v) => v + 1);
              }}
            >
              {value ? t("Combo", "组合技") : t("Waza", "招式")}
            </button>
          ))}
          <button aria-pressed={effects} disabled={!!draft || !!pending || offline} onClick={()=>setEffects(true)}>{t("Effects","特效库")}</button>
        </nav>
        {effects && !offline ? <Effects csrf={csrf} /> : <>
        {!offline && !draft && local.control}
        <small className="waza-help">{combo?t("Combine saved prompts in order. A step may repeat.","组合技按顺序使用已保存的招式，同一步可以重复。"):t("Save a reusable prompt, for example “Summarize the meeting decisions”.","一条招式就是一条可复用的提示词。组合技把多条招式按顺序放在一起。")}</small>
        {offline ? (
          <p role="status">
            {t("Reconnect to access prompts.", "恢复连接后可管理提示词。")}
          </p>
        ) : (
          <>
            {error && (
              <p role="alert">
                {error}{" "}
                {!draft && !pending && (
                  <button
                    onClick={() => {
                      setError("");
                      refresh((v) => v + 1);
                    }}
                  >
                    {retry}
                  </button>
                )}
              </p>
            )}
            {pending && !busy && (
              <><button onClick={() => change(pending)}>{retry}</button>
              <button onClick={()=>refresh(v=>v+1)}>{t("Check list","核对列表")}</button>
              {items?.some(item=>item.id===pending.id && item.version>pending.version && item.title===pending.title && item.body===pending.body && JSON.stringify(item.steps||[])===JSON.stringify(pending.steps||[])) && <button onClick={()=>{setPending(undefined);edit(undefined);setError("")}}>{t("Matching revision found · return","已查到相符版本 · 返回列表")}</button>}</>
            )}
            {draft ? (
              <form
                onSubmit={(e) => {
                  e.preventDefault();
                  if (!busy && !pending)
                    change({
                      ...draft,
                      kind: "save",
                      request_id: crypto.randomUUID(),
                    });
                }}
              >
                <label>{t("Title","标题")}
                <input
                  style={{ width: "100%" }}
                  required
                  autoFocus
                  maxLength={160}
                  placeholder={t("Title", "标题")}
                  aria-label={t("Title", "标题")}
                  disabled={!!pending}
                  value={draft.title}
                  onChange={(e) => edit({ ...draft, title: e.target.value })}
                />
                </label>
                {combo ? (
                  <Steps
                    loaded={items !== undefined}
                    choices={choices}
                    steps={draft.steps || []}
                    disabled={!!pending}
                    update={(steps) => edit({ ...draft, steps })}
                  />
                ) : (
                  <label>{t("Prompt","提示词正文")}
                  <textarea
                    required
                    rows={12}
                    maxLength={32000}
                    placeholder={t("Prompt", "提示词正文")}
                    aria-label={t("Prompt", "提示词正文")}
                    disabled={!!pending}
                    value={draft.body}
                    onChange={(e) => edit({ ...draft, body: e.target.value })}
                  /></label>
                )}
                <footer>
                  <button
                    type="button"
                    disabled={busy}
                onClick={() => {
                  if((pending||draft.title||draft.body||draft.steps?.length) && !confirm(pending?t("Discard pending receipt? Check for an existing result before another save.","丢弃待核对回执？再次保存前请检查已有结果。"):t("Discard this draft?","放弃当前草稿？")))return;
                  edit(undefined);
                      setError("");
                      setPending(undefined);
                      refresh((v) => v + 1);
                    }}
                  >
                    {t("Cancel", "取消")}
                  </button>
                  <button
                    className="primary"
                    disabled={
                      !!pending ||
                      !draft.title.trim() ||
                      (combo ? !draft.steps?.length : !draft.body.trim())
                    }
                  >
                    {t("Save", "保存")}
                  </button>
                </footer>
              </form>
            ) : (
              <>
                <div className="filters">
                  <input
                    type="search"
                    value={query}
                    placeholder={
                      combo
                        ? t("Search combos", "搜索组合技")
                        : t("Search titles and prompts", "搜索标题和正文")
                    }
                    aria-label={t("Search", "搜索")}
                    onChange={(e) => {
                      search(e.target.value);
                      setReading(false);
                      select("");
                      page(0);
                      setError("");
                    }}
                    disabled={!!pending}
                  />
                  <button
                    className="primary"
                    disabled={!!pending}
                    onClick={() =>
                      edit({
                        id: crypto.randomUUID(),
                        title: "",
                        body: "",
                        version: 0,
                      })
                    }
                  >
                    <Plus size={16} />
                    {combo
                      ? t("New combo", "新增组合技")
                      : t("New prompt", "新增提示词")}
                  </button>
                </div>
                {!error && !items && (
                  <p role="status">{t("Loading…", "加载中…")}</p>
                )}
                {items?.length === 0 && (
                  <p>
                    {query || offset
                      ? t("No matches. Try a shorter search.", "未找到匹配项，请缩短关键词后再试。")
                      : combo
                        ? t("Create a prompt, then add a combo.","先保存一条招式，再新增组合技。")
                        : t("Choose New prompt to start.","选择“新增提示词”开始记录。")}
                  </p>
                )}
                <div className={items?.length ? "waza-browser" : undefined}
                  data-reading={reading} data-single={items?.length === 1}>
                  {(items?.length || 0) > 1 && (
                    <div ref={directory} className="waza-index" aria-label={combo ? t("Combos","组合技目录") : t("Prompts","招式目录")} role="group">
                      {items?.map(item => (
                        <button key={item.id} aria-current={current === item ? "true" : undefined}
                          onClick={() => {
                            select(item.id);
                            setReading(true);
                            requestAnimationFrame(() => {
                              const title = titleRef.current;
                              if (!title) return;
                              if (matchMedia("(max-width: 760px)").matches) title.focus();
                              // A sticky directory stays in reach even deep into a long prompt.
                              if (title.getBoundingClientRect().top < 80)
                                title.closest("article")?.scrollIntoView({block:"start"});
                            });
                          }}>
                          {combo ? <Layers size={17} aria-hidden/> : <FileText size={17} aria-hidden/>}
                          <span>{item.title}</span>
                          <small>{combo ? item.steps?.map(id => names.get(id) || id).join(" → ") : item.body.slice(0,120)}</small>
                        </button>
                      ))}
                    </div>
                  )}
                  {visible?.map(item => (
                    <article key={item.id}>
                      {(items?.length || 0) > 1 && (
                        <button className="waza-back" onClick={() => {
                          setReading(false);
                          requestAnimationFrame(() => directory.current?.querySelector<HTMLButtonElement>("[aria-current]")?.focus());
                        }}><ArrowLeft size={16} aria-hidden/>{t("Back to list","返回列表")}</button>
                      )}
                      <div className="waza-title">
                        <strong ref={titleRef} tabIndex={-1}>{item.title}</strong>
                      </div>
                      {!combo && <CopyButton manual className="waza-copy" read={() => item.body} onCopied={()=>local.copied({kind:"copy",id:item.id,version:item.version})} />}
                      {combo && <CopyButton manual className="waza-copy" read={()=>bodyFor(item)} onCopied={()=>local.copied({kind:"clear"})} label={t("Copy combo","复制组合技")}/>}
                      <div className="next-waza-actions">
                        <TaskFrom csrf={csrf} disabled={!!pending} label={t("Use for a task","用于任务")} title={item.title} description={()=>bodyFor(item)}/>
                      </div>
                      <button disabled={!!pending} onClick={() => edit(item)}>
                        {t("Edit", "编辑")}
                      </button>
                      <button
                        disabled={!!pending}
                        onClick={() => {
                          if (
                            confirm(
                              (combo
                                ? t("Delete combo", "删除组合技")
                                : t("Delete prompt", "删除提示词")) +
                                " “" +
                                item.title +
                                "”?",
                            )
                          )
                            change({
                              ...item,
                              kind: "delete",
                              request_id: crypto.randomUUID(),
                            });
                        }}
                      >
                        {t("Delete", "删除")}
                      </button>
                      {!combo && <Effects key={item.id+"/"+item.version} csrf={csrf} prompt={item} changed={()=>refresh(v=>v+1)} />}
                      {!combo && <p className="waza-body">{item.body}</p>}
                      {combo && (
                        <ol
                          style={{
                            width: "100%",
                            margin: 0,
                            paddingInlineStart: 28,
                          }}
                        >
                          {item.steps?.map((id, i) => (
                            <li key={i + id}>
                              <Step onCopied={()=>local.copied({kind:"clear"})}
                                id={id}
                                title={names.get(id) || id}
                                csrf={csrf}
                              />
                            </li>
                          ))}
                        </ol>
                      )}
                    </article>
                  ))}
                </div>
                <footer>
                  {offset > 0 && (
                    <button
                      disabled={!!pending}
                      onClick={() => {setReading(false);page(offset - 25)}}
                    >
                      {t("Previous", "上一页")}
                    </button>
                  )}
                  {items?.length === 25 && (
                    <button
                      disabled={!!pending}
                      onClick={() => {setReading(false);page(offset + 25)}}
                    >
                      {t("Next", "下一页")}
                    </button>
                  )}
                </footer>
              </>
            )}
          </>
        )}
        </>}
      </main>
    </div>
  );
}
function Step({
  onCopied,
  csrf,
  id,
  title,
}: {
  onCopied:()=>void;
  csrf: string;
  id: string;
  title: string;
}) {
  const [body, show] = useState("");
  const read = () => request<string>(csrf, { kind: "get", id });
  return (
    <section style={{ display: "flex", alignItems: "start", gap: 8 }}>
      <details
        style={{ flex: 1, minWidth: 0 }}
        onToggle={async (e) => {
          if (!e.currentTarget.open) return;
          show(t("Loading…", "加载中…"));
          try {
            show(await read());
          } catch (e) {
            show(problem(e));
          }
        }}
      >
        <summary style={{ cursor: "pointer", paddingBlock: 10 }}>
          {title}
        </summary>
        <p style={{ whiteSpace: "pre-wrap" }}>{body}</p>
      </details>
      <CopyButton manual className="waza-copy" read={read} onCopied={onCopied} />
    </section>
  );
}

function Steps({
  loaded,
  choices,
  steps,
  disabled,
  update,
}: {
  loaded: boolean;
  choices: Pick<Prompt, "id" | "title">[];
  steps: string[];
  disabled: boolean;
  update: (steps: string[]) => void;
}) {
  const [drag, start] = useState<number>();
  const [target, setTarget] = useState<number>();
  const list = useRef<HTMLFieldSetElement>(null);
  const focus = useRef<{ index: number; direction: string } | null>(null);
  useLayoutEffect(() => {
    if (!focus.current) return;
    const { index, direction } = focus.current;
    focus.current = null;
    const row = list.current?.querySelectorAll("section")[index];
    const button = row?.querySelector<HTMLButtonElement>('[data-move="' + direction + '"]:enabled')
      ?? row?.querySelector<HTMLButtonElement>("[data-move]:enabled");
    button?.focus();
  }, [steps]);

  function finishDrag() {
    start(undefined);
    setTarget(undefined);
  }
  function move(from: number, to: number, direction?: string) {
    if (from === to) return;
    if (direction) focus.current = { index: to, direction };
    const result = steps.slice();
    result.splice(to, 0, ...result.splice(from, 1));
    update(result);
  }
  return (
    <fieldset
      ref={list}
      disabled={disabled}
      style={{ border: 0, padding: 0, minWidth: 0, marginBlock: 16 }}
    >
      <select
        value=""
        aria-label={t("Add step", "添加招式")}
        onChange={(e) => update([...steps, e.target.value])}
      >
        <option disabled value="">
          {choices.length
            ? t("Add step…", "添加招式…")
            : t("Create a Waza first", "请先新增招式")}
        </option>
        {choices.map((p) => (
          <option key={p.id} value={p.id}>
            {p.title}
          </option>
        ))}
      </select>
      {steps.map((id, i) => (
        <section
          key={i + id}
          draggable={!disabled}
          className="combo-step"
          data-drop={drag !== undefined && drag !== i && target === i
            ? drag < i ? "after" : "before"
            : undefined}
          onDragStart={(e) => {
            e.dataTransfer.setData("text/plain", String(i));
            start(i);
          }}
          onDragEnd={finishDrag}
          onDragOver={(e) => {
            if (disabled || drag === undefined) return;
            e.preventDefault();
            setTarget(i);
          }}
          onDragLeave={(e) => {
            if (!e.currentTarget.contains(e.relatedTarget as Node | null)) setTarget(undefined);
          }}
          onDrop={(e) => {
            e.preventDefault();
            if (!disabled && drag !== undefined) move(drag, i);
            finishDrag();
          }}
        >
          <GripVertical size={16} aria-hidden />
          <span>
            {i + 1}. {choices.find((p) => p.id === id)?.title ?? (loaded
              ? t("Prompt unavailable. Remove this step and add another prompt.", "招式已不可用。可移除此步，再添加其他招式。") + " " + id
              : id)}
          </span>
          <button
            type="button"
            disabled={!i}
            aria-label={t("Move up", "上移")}
            data-move="up"
            onClick={() => move(i, i - 1, "up")}
          >
            <ArrowUp size={18} aria-hidden />
          </button>
          <button
            type="button"
            disabled={i === steps.length - 1}
            aria-label={t("Move down", "下移")}
            data-move="down"
            onClick={() => move(i, i + 1, "down")}
          >
            <ArrowDown size={18} aria-hidden />
          </button>
          <button
            type="button"
            onClick={() => update(steps.filter((_, index) => index !== i))}
          >
            {t("Remove", "移除")}
          </button>
        </section>
      ))}
    </fieldset>
  );
}

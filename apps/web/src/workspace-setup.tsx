import { usePersonalMemory } from "./personal-access";
import { enabled } from "./ia-features";
import { getJSON } from "./get-json";
import { postJSON } from "./post-json";
import { useEffect, useState } from "react";
import { t, zh } from "./pwa-language";
import { suggestProject } from "./project-setup";
import "./workspace-setup.css";
import { MobileRecovery } from "./mobile-recovery";
import { ServiceGuide, type Services } from "./service-guide";

type Preferences = { name: string; language: string; zone: string; version: number };
type Setup = { services?:Services; move_candidates?: string[]; preferences: Preferences; authentication: string; has_projects: boolean };
type Draft = { preferences?: Preferences; project?: { id: string; name: string; key: string } };

export function readSetup(signal: AbortSignal) {
  return getJSON<Setup>("/owner/setup", signal);
}

function restore(key: string): Draft {
  try { return JSON.parse(sessionStorage.getItem(key) || "{}") || {}; }
  catch { return {}; }
}

export function WorkspaceSetup({ session, csrf, empty, changed, projects }: {
  projects:{id:string;name:string}[];
  session: string; csrf: string; empty: boolean; changed: () => void;
}) {
  const openMemory = usePersonalMemory();
  const key = "witchup-draft::" + session + ":setup";
  const [draft, setDraft] = useState<Draft>(() => restore(key));
  const [setup, setSetup] = useState<Setup>();
  const linked=location.hash==="#projects?settings=services";
  const [show, toggle] = useState(empty||linked);
  useEffect(()=>{
    if(linked) {
      toggle(true);
      document.querySelector(".workspace-setup")?.scrollIntoView({block:"start"});
    }
  },[linked]);
  const [revision, retry] = useState(0);
  const [busy, wait] = useState(false);
  const [notice, report] = useState("");
  const [storageError, storage] = useState(false);
  const [failed, fail] = useState(false);
  const [created, done] = useState("");
  const [languageChange, switchLanguage] = useState(false);
  const [uncertain, uncertainProject] = useState(false);

  useEffect(() => {
    const controller = new AbortController();
    fail(false);
    setSetup(undefined);
    readSetup(controller.signal).then(result => {
      if (!controller.signal.aborted) setSetup(result);
    }).catch(() => { if (!controller.signal.aborted) fail(true); });
    return () => controller.abort();
  }, [revision]);

  function update(next: Draft) {
    setDraft(next);
    try {
      if (next.preferences || next.project) sessionStorage.setItem(key, JSON.stringify(next));
      else sessionStorage.removeItem(key);
      storage(false);
    } catch { storage(true); }
  }

  const saved = setup?.preferences;
  const prefs = draft.preferences || (saved?.version ? saved : {
    version: 0, name: "WuMode", language: zh ? "zh" : "en",
    zone: Intl.DateTimeFormat().resolvedOptions().timeZone || "UTC",
  });
  const project = draft.project;
  const stale = saved && saved.version !== prefs.version;
  const title = empty ? t("Set up your workspace", "设置你的工作区") : t("Workspace settings", "工作区设置");

  async function submit(create: boolean) {
    if (busy || !setup || (create && !project)) return;
    wait(true);
    report("");
    const payload = create && project ? {
      Action: "project", Project: project.id, Name: project.name.trim(), Key: project.key,
      Version: 0, Kind: "general",
    } : { ...prefs, name: prefs.name.trim() };
    try {
      const res = await postJSON(create ? "/app/board/workspace" : "/owner/setup", csrf, payload);
      if (res.status === 401 || res.status === 403) {
        report(t("Access denied. Check your owner session.", "访问被拒绝，请检查所有者登录状态。"));
        return;
      }
      if (res.status === 409) {
        if (create) {
          uncertainProject(false);
          report(t("Check existing projects and the project key.", "请核对现有项目和项目编号。"));
          changed();
        } else {
          report(t("Settings changed. Review the saved values.", "设置已更新，请核对已保存的内容。"));
          retry(v => v + 1);
        }
        return;
      }
      if (res.status === 400) {
        report(create ? t("Check the project name and key.", "请检查项目名称和编号。") :
          t("Check the name, language and time zone.", "请检查名称、语言和时区。"));
        return;
      }
      if (res.status !== 204) throw Error();
      if (create && project) {
        update({ preferences: draft.preferences });
        uncertainProject(false);
        done(project.id);
        changed();
      } else {
        setSetup({ ...setup, preferences: { ...prefs, name: prefs.name.trim(), version: prefs.version + 1 } });
        update({ project });
        report(t("Settings saved.", "工作区设置已保存。"));
        try {
          localStorage.setItem("witchup-language", prefs.language);
          switchLanguage((prefs.language === "zh") !== zh);
        } catch { report(t("Saved on the server. Browser language storage unavailable.", "服务器已保存，浏览器无法保存语言。")); }
      }
    } catch {
      if (create) uncertainProject(true);
      report(t("Save unconfirmed. Retry or check the current values.", "保存结果未知，请重试或核对当前内容。"));
    } finally { wait(false); }
  }

  return <section className="workspace-setup" aria-label={title}>
    {!show && !!setup?.move_candidates?.length && <button onClick={()=>toggle(true)}>{t("Review new Hub addresses","查看新 Hub 地址")}</button>}
    <div className="setup-bar">
      <strong>{saved?.name || (show ? title : t("Workspace", "工作区"))}</strong>
      <button type="button" aria-expanded={show} disabled={busy || (storageError && show)}
        onClick={() => {
          if(show&&linked)location.hash="#projects";
          toggle(!show);
        }}>{show ? t("Collapse settings", "收起设置") : title}</button>
    </div>
    {show && <>
      <ServiceGuide csrf={csrf} flags={setup?.services} linked={linked} failed={failed}
        refresh={()=>retry(v=>v+1)} busy={busy} revision={revision}/>
      {failed ? <p role="alert">{t("Settings unavailable.", "无法读取设置。")}{" "}
        <button onClick={() => retry(v => v + 1)}>{t("Retry", "重试")}</button></p> :
        !setup ? <p role="status">{t("Loading…", "加载中…")}</p> : <>
        <p>{setup.authentication === "tailnet" ? t("Signed in through Tailscale.", "已通过 Tailscale 登录。") :
          t("Signed in with the owner password.", "已用所有者密码登录。")}{" "}
          <a href="/owner/">{t("Manage access and optional devices", "管理访问权限和可选设备")}</a>
        </p>
        <MobileRecovery csrf={csrf} projects={projects} candidates={setup.move_candidates||[]}/>
        <form onSubmit={e => { e.preventDefault(); void submit(false); }}>
          <fieldset disabled={busy}>
            <legend>{t("Workspace defaults", "工作区默认设置")}</legend>
            <label>{t("Workspace name", "工作区名称")}
              <input required maxLength={100} value={prefs.name} onChange={e => update({ ...draft, preferences: { ...prefs, name: e.target.value } })}/>
            </label>
            <label>{t("Workspace default language", "工作区默认语言")}
              <select value={prefs.language} onChange={e => update({ ...draft, preferences: { ...prefs, language: e.target.value } })}>
                <option value="zh">简体中文</option><option value="en">English</option>
              </select>
            </label>
            <label>{t("Time zone for new events", "新日程默认时区")}
              <input list="setup-zones" required maxLength={100} value={prefs.zone}
                onChange={e => update({ ...draft, preferences: { ...prefs, zone: e.target.value } })}/>
            </label>
            <datalist id="setup-zones">{["UTC", ...Intl.supportedValuesOf("timeZone")].map(z => <option key={z} value={z}/>)}</datalist>
            <button type="submit" disabled={!!stale}>{t("Save settings", "保存设置")}</button>
          </fieldset>
          <p>{t("Saving applies this language to this browser too. Change this browser alone in Access.","保存时也会应用到当前浏览器。仅调整此浏览器请前往访问管理。")}</p>
          {saved && stale && <p>{t("Saved", "当前设置")} · {saved.name} · {saved.language} · {saved.zone}{" "}
            <button type="button" onClick={() => update({ ...draft, preferences: { ...prefs, version: saved.version } })}>
              {t("Keep draft and review", "保留草稿，继续核对")}</button>{" "}
            <button type="button" onClick={() => update({ project })}>{t("Use saved settings", "使用已保存的设置")}</button></p>}
        </form>
        {languageChange && <button disabled={busy || storageError} onClick={() => location.reload()}>{t("Reload in Chinese", "重新加载为英文")}</button>}
        {!created && (empty || project) && <form onSubmit={e => { e.preventDefault(); void submit(true); }}>
          <p>{t("Start with a general project. You can connect AI and GitHub later.", "先建一个通用项目，AI 和 GitHub 都可以以后再接入。")}</p>
          <fieldset disabled={busy}>
            <legend>{t("First project", "首个项目")}</legend>
            <label>{t("Project name", "项目名称")}
              <input required maxLength={200} value={project?.name || ""} readOnly={uncertain} onChange={e => {
                const name = e.target.value;
                const auto = !project?.key || project.key === suggestProject(project.name, []).key;
                update({ ...draft, project: { id: project?.id || crypto.randomUUID(), name, key: auto ? suggestProject(name, []).key : project.key } });
              }}/>
            </label>
            <label>{t("Project key", "项目编号")}
              <input required pattern="[A-Z][A-Z0-9]{1,15}" maxLength={16} disabled={!project} readOnly={uncertain}
                value={project?.key || ""} onChange={e => project && update({ ...draft, project: { ...project, key: e.target.value.toUpperCase() } })}/>
            </label>
            <button type="submit" className="new-project">{uncertain ? t("Retry creation", "重试创建") : t("Create project", "创建项目")}</button>
            {empty && enabled("memory") && <button type="button" disabled={!openMemory}
              onClick={e=>openMemory?.(e.currentTarget,true)}>{t("Write a note first","先写笔记")}</button>}
          </fieldset>
          <small>{t("Use 2–16 uppercase letters or digits, starting with a letter.", "编号用 2–16 位大写字母或数字，以字母开头。")}</small>
        </form>}
        {created && <p role="status">{t("Project created.", "项目已创建。")}{" "}
          <a href={"#board?project=" + created}>{t("Open board", "打开看板")}</a>{" · "}
          <a href={"#calendar?project=" + created}>{t("Open calendar", "打开日历")}</a></p>}
        {notice && <p role="status">{notice}</p>}
        {storageError && <p role="alert">{t("Draft storage unavailable. Keep this page open.", "草稿存储不可用，请保留当前页面。")}</p>}
      </>}
    </>}
  </section>;
}

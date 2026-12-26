const login = document.querySelector('#login');
const password = document.querySelector('#password');
const account = document.querySelector('#account');
const sessions = document.querySelector('#sessions');
const message = document.querySelector('#message');

let locale = navigator.language;
try { locale = localStorage.getItem('witchup-language') || locale; } catch {}
const zh = locale.startsWith('zh');
const t = (en, cn) => zh ? cn : en;
if (zh) {
  document.documentElement.lang = 'zh-CN';
  document.title = 'WuMode Hub · 访问管理';
  if (login) login.querySelector('h1').textContent = '所有者登录';
  if (login) login.querySelector('span').textContent = '所有者口令';
  if (login) login.querySelector('button').textContent = '登录';
  message.textContent = '正在检查会话…';
}
document.documentElement.lang = zh ? 'zh-CN' : 'en';
const language = document.querySelector('#language');
language.value = zh ? 'zh' : 'en';
language.setAttribute('aria-label', t('Language','语言'));
language.onchange = () => {
  try {
    localStorage.setItem('witchup-language', language.value);
    location.reload();
  } catch {
    language.value = zh ? 'zh' : 'en';
    message.textContent = t('Unable to save language.','无法保存语言设置。');
  }
};
const stamp = date => new Date(date).toLocaleString(document.documentElement.lang, {
  year:'numeric', month:'short', day:'numeric', hour:'2-digit', minute:'2-digit', second:'2-digit'
});
const endNote = t('Opening Hub again automatically starts a new session through Tailscale.',
  '再次打开 Hub 时，Tailscale 会自动验证身份并建立新会话。');
document.querySelector('#identity').textContent = login
  ? t('This browser · Owner password','当前浏览器 · 所有者口令验证')
  : t('This browser · Verified by Tailscale','当前浏览器 · Tailscale 自动验证');
document.querySelector('#browser-help').textContent =
  (login ? '' : endNote + ' ') + t('Ending a browser session keeps device permissions in place.',
    '结束浏览器会话不会撤销设备的项目权限。');
const tabs = document.querySelector('.access-tabs');
tabs.setAttribute('aria-label', t('Access management','访问管理'));
let active = 'agents';
let openTrace;
function switchView(id) {
  active = id;
  for (const button of tabs.children) {
    const target = button.getAttribute('aria-controls');
    button.setAttribute('aria-pressed',String(target === id));
    document.getElementById(target).hidden = target !== id;
  }
  if (id === 'evidence') openTrace?.();
}
for (const button of tabs.children)
  button.onclick = () => switchView(button.getAttribute('aria-controls'));

const others = document.getElementById('other-sessions');
const sessionList = document.getElementById('session-list');
function failure(status) {
  if (status === 403) return t('Permission denied. Check your access.','权限不足，操作被拒绝。请核对授权。');
  if (status === 429) return t('Too many requests. Wait and try again.','请求过于频繁，请稍后重试。');
  if (status === 409 || status === 404 || status === 400)
    return t('Request rejected. Refresh and check the latest access.','请求未被接受，请刷新后核对最新权限和输入。');
  return t('Result unconfirmed. Refresh and check before retrying.','结果暂时无法确认，请先刷新核对，再决定是否重试。');
}

const drafts = window.witchupDrafts;
async function expired() {
  drafts.clear();
  signedOut();
  try { await caches.delete('witchup-shell-v1'); } catch {}
}
function signedOut() {
  resetTrace();
  dismiss();
  devices.replaceChildren();
  sessions.replaceChildren();
  sessionList.replaceChildren();
  others.open = false;
  others.querySelector('summary').textContent = '';
  account.parentElement.classList.remove('access-ready','with-rail');
  account.parentElement.append(message);
  switchView('agents');
  account.hidden = true;
  account.parentElement.prepend(document.querySelector('#hub-wordmark'));
  account.querySelector('.hub-rail')?.remove();
  account.querySelector('.account-content > a[href="/app/#install"]')?.remove();
  account.classList.remove('hub-shell');
  if (login) login.hidden = false;
  if (password) password.value = '';
  if (!login) message.textContent = t('Session ended. Reload to reconnect through Tailscale.', '会话已结束，刷新即可通过 Tailscale 重新连接。');
}

async function request(action, body, csrf) {
  const headers = {};
  if (body) headers['Content-Type'] = 'application/json';
  if (csrf) headers['X-CSRF-Token'] = csrf;
  return fetch('/owner/' + action, {
    method: body ? 'POST' : 'GET', headers, body: JSON.stringify(body),
    cache: 'no-store', redirect: 'error', credentials: 'same-origin'
  });
}

async function load() {
  const response = await request('sessions');
  if (response.status === 401) return expired();
  if (!response.ok) throw Object.assign(Error(), {status:response.status});
  const data = await response.json();
  drafts.track(data.current, signedOut);
  window.addEventListener('hashchange', onDecisionLink);
  if (location.hash.startsWith('#decision=')) await reviewBusinessDecision(data.csrf);
  sessions.replaceChildren();
  sessionList.replaceChildren();
  const remaining = data.sessions.filter(s => s.id !== data.current);
  others.hidden = !remaining.length;
  others.querySelector('summary').textContent = t('Other sessions','其他会话') + ' · ' + remaining.length;
  function sessionRow(session) {
    const current = session.id === data.current;
    const row = document.createElement('article');
    const info = document.createElement('div');
    const label = (current ? t('Current session · ','本次会话 · ') : t('Session · ','会话 · ')) + session.id.slice(0,8);
    info.textContent = label;
    const time = document.createElement('small');
    time.textContent = t('Started ', '建立于 ') + stamp(session.created);
    if (session.expires) time.textContent += t(' · Expires ', ' · 到期于 ') + stamp(session.expires);
    const button = document.createElement('button');
    button.textContent = current
      ? login ? t('Sign out','退出登录') : t('End session','结束会话')
      : t('Revoke','撤销');
    button.classList.toggle('danger', !current);
    button.onclick = () => run(async () => {
      const warning = login ? '' : '\n' + endNote;
      if (!current && !confirm(label + '\n' + time.textContent + '\n' +
          t('End this session only? Other sessions stay active.', '仅结束此会话？其他会话不受影响。') + warning)) return;
      if (current) {
        const unsaved = await drafts.hasDraft(session.id);
        const prompt = unsaved
          ? t('Signing out deletes unsaved drafts and pending retries in this session. Sign out?', '结束会话将清除未提交草稿和待重试内容。确定结束？')
          : t('End the current browser session?', '确定结束当前浏览器会话？');
        if ((unsaved || !login) && !confirm(prompt + warning)) return;
      }
      const result = await request('revoke', {id: session.id}, data.csrf);
      if (result.status === 401) return expired();
      if (!result.ok && result.status !== 404) { message.textContent = failure(result.status); return; }
      drafts.clear(session.id);
      if (current) {
        try { await caches.delete('witchup-shell-v1'); } catch {}
      }
      if (current && !login) {
        signedOut();
        return;
      }
      await load();
      if(!current) message.textContent=t("Browser access revoked","已撤销该浏览器会话");
    });
    info.append(time);
    row.append(info, button);
    return row;
  }
  const current = data.sessions.find(s => s.id === data.current);
  if (current) sessions.append(sessionRow(current));
  let shown = 0;
  function more() {
    const batch = remaining.slice(shown, shown + 6);
    sessionList.append(...batch.map(sessionRow));
    shown += batch.length;
    if (shown < remaining.length) {
      const expand = accessButton(t('Show more','显示更多') + ' · ' + (remaining.length - shown), () => {
        const next = shown;
        expand.remove();
        more();
        sessionList.children[next]?.querySelector('button')?.focus();
      });
      sessionList.append(expand);
    }
  }
  more();
  const settings = await request('devices').catch(() => ({ok:false,status:0}));
  if (settings.status === 401) return expired();
  account.parentElement.classList.add('access-ready');
  account.querySelector('.access-head').after(message);
  if (!settings.ok) {
    document.getElementById('add-agent').hidden = true;
    const reason = [403,429].includes(settings.status) ? failure(settings.status) : t('Could not load permissions. Refresh to retry.', '权限读取失败，请刷新重试。');
    devices.replaceChildren(element('p', reason));
    resetTrace();
    document.getElementById('trace-status').textContent = reason;
  } else renderDevices(await settings.json(),data.csrf);
  if (login) login.hidden = true;
  account.hidden = false;
  if (devices.querySelector('[data-consent]')) switchView('agents');
  if (data.calendar && !account.querySelector('a[href="/app/#calendar"]')) {
    const link = document.createElement('a');
    link.href = '/app/#calendar';
    link.textContent = t('Open calendar', '日历');
    const board = document.createElement('a');
    board.href = '/app/#board';
    board.textContent = t('Open board', '看板');
    const install = document.createElement('a');
    install.href = '/app/#install';
    install.textContent = t('Install WuMode Hub', '安装 WuMode Hub');
    const links = document.createElement('nav');
    const home = document.createElement('a');
    home.href = '/app/#home';
    home.textContent = t('Home','首页');
    const brand = document.querySelector('#hub-wordmark');
    const current = document.createElement('a');
    current.className = 'hub-account';
    current.href = '/owner/';
    current.setAttribute('aria-current','page');
    current.textContent = t('Access management','访问管理');
    links.className = 'hub-rail';
    const icons = document.querySelector('#rail-icons').content.children;
    [home, board, link, current].forEach((a, i) => a.prepend(icons[i].cloneNode(true)));
    links.append(brand, home, board, link);
    account.classList.add('hub-shell');
    account.parentElement.classList.add('with-rail');
    if (!matchMedia('(display-mode: standalone)').matches && !navigator.standalone) account.querySelector('.account-content').append(install);
    links.append(current);
    account.prepend(links);
  }
}

let busy = false;
async function run(action) {
  if (busy) return;
  busy = true;
  message.textContent = '';
  const enabled = document.querySelectorAll('button:enabled');
  enabled.forEach(button => button.disabled = true);
  sessions.setAttribute('aria-busy','true');
  try { await action(); }
  catch (error) {
    if (account.hidden) signedOut();
    message.textContent = error.status === 403 || error.status === 429 ? failure(error.status) : t('Could not confirm the session. Reload to try again.','无法确认会话，请刷新重试。');
  } finally {
    busy = false;
    enabled.forEach(button => button.disabled = false);
    sessions.removeAttribute('aria-busy');
  }
}

if (login) login.onsubmit = event => {
  event.preventDefault();
  run(async () => {
    const response = request('login', {password: password.value});
    if (password) password.value = '';
    const result = await response;
    if (result.status === 429) message.textContent = t('Try again in one minute.','请在一分钟后重试。');
    else if (result.status === 401) message.textContent = t('Sign-in failed.','登录失败。');
    else if (!result.ok) throw Error();
    else await load();
  });
};
document.querySelector('#refresh').onclick = () => run(async () => {
  message.textContent = t('Refreshing…','正在刷新…');
  await load();
  if (!account.hidden && message.textContent === t('Refreshing…','正在刷新…'))
    message.textContent = t('Updated', '已刷新');
});
const devices = document.querySelector('#devices');
const modal = document.querySelector('#settings-modal');
const form = document.querySelector('#settings-form');
const submit = document.querySelector('#confirm');
const cancel = document.querySelector('#cancel');
const problem = document.querySelector('#settings-error');
const progress = document.querySelector('#settings-progress');
const title = document.querySelector('#dialog-title');
const detail = document.querySelector('#detail');
if (zh) document.querySelectorAll('[data-zh]').forEach(node => node.textContent = node.dataset.zh);

function element(tag, text, cls) {
  const node = document.createElement(tag);
  if (text) node.textContent = text;
  if (cls) node.className = cls;
  return node;
}
const scopeLabels = {
  read: t('Read project','读取项目'),
  claim: t('Claim tickets','领取任务'),
  'execution:start': t('Start work','启动任务'),
  'execution:report': t('Report progress','汇报进度'),
  'execution:complete': t('Complete work','完成任务'),
  'plan:write': t('Edit plans','编辑计划'),
  'instruction:publish': t('Publish instructions','发布指令'),
  'spec:publish': t('Publish specifications','发布规格'),
  'vault:manage': t('Manage project Vault requests','管理项目 Vault 请求'),
  'calendar:read': t('Read project calendar','读取项目日历'),
  'calendar:write': t('Edit project calendar','编辑项目日历'),
  'project:manage': t('Edit and archive this project','编辑与归档本项目'),
  'review:write': t('Write reviews','提交评审'),
  'project:create': t('Create projects across workspace','在工作区创建项目')
};
function selectAll(boxes, text) {
  const options = boxes.filter(box => !box.disabled);
  const row = element('label', '', 'choice bulk');
  const all = element('input');
  all.type = 'checkbox';
  all.disabled = !options.length;
  const sync = () => {
    const count = options.filter(box => box.checked).length;
    all.checked = count > 0 && count === options.length;
    all.indeterminate = count > 0 && !all.checked;
  };
  all.onchange = () => {
    for (const box of options) {
      box.checked = all.checked;
      box.onchange?.();
    }
    sync();
  };
  for (const box of options) box.addEventListener('change', sync);
  row.append(all, element('span', text));
  sync();
  return row;
}
const allPermissions = t('Select all permissions', '全选权限');
let saving = false;
function dismiss() {
  modal.close();
  form.reset();
}
cancel.onclick = dismiss;
modal.oncancel = event => {
  event.preventDefault();
  if (!saving) dismiss();
};
window.addEventListener('pagehide', dismiss);
window.addEventListener('pageshow', event => { if (event.persisted) run(load); });
document.querySelector('#add-agent').onclick = () =>
  accessPanel(
    t('Add Codex', '添加 Codex'),
    t(
      'For a new device only, run this command from the project directory and verify the fingerprint.',
      '仅在连接新设备时，在项目目录运行以下命令并核对指纹。',
    ),
    t('Close', '关闭'),
    '',
    (parent) => {
      parent.append(element('code', 'wumode connect ' + location.origin + ' main'));
      return () => dismiss();
    },
  );
function accessButton(label, action, danger = false) {
  const button = element('button', label, danger ? 'danger' : 'secondary');
  button.type = 'button';
  button.onclick = action;
  return button;
}
function accessChoice(parent, name, checked = false) {
  const row = element('label', null, 'choice'),
    box = element('input');
  box.type = 'checkbox';
  box.checked = checked;
  row.append(box, element('span', name));
  parent.append(row);
  return box;
}
function accessPanel(name, help, button, csrf, build, danger=false) {
  if (saving || modal.open) return;
  title.textContent = name;
  detail.textContent = help;
  problem.textContent = '';
  progress.textContent = '';
  cancel.hidden = !csrf;
  cancel.textContent = t('Cancel', '取消');
  submit.textContent = button;
  submit.hidden = false;
  submit.classList.toggle('danger',danger);
  const content = element('div', null, 'access-content');
  form.prepend(content);
  modal.classList.add('access-panel');
  modal.addEventListener(
    'close',
    () => {
      content.remove();
      modal.classList.remove('access-panel');
    },
    { once: true },
  );
  const read = build(content);
  form.onsubmit = async (event) => {
    event.preventDefault();
    if (saving || submit.hidden) return;
    const body = read();
    if (!body) return;
    saving = submit.disabled = cancel.disabled = true;
    problem.textContent = '';
    progress.textContent = t('Saving…','正在保存…');
    form.setAttribute('aria-busy','true');
    try {
      const response = await request('agent-access', body, csrf);
      if (response.status === 401) return expired();
      if (!response.ok) {
        problem.textContent = failure(response.status);
        submit.hidden = ![400,429].includes(response.status);
        return;
      }
      if (body.Changes && location.hash.startsWith('#grant=')) history.replaceState(null, '', location.pathname);
      dismiss();
      try {
        await load();
        if (!account.hidden) message.textContent = name + t(" · Saved"," · 已保存");
      } catch {
        message.textContent = t('Saved. Could not reload access. Refresh before making another change.',
          '已保存，但未能重新读取权限。请刷新后再操作。');
      }
    } catch {
      problem.textContent = failure(0);
      submit.hidden = true;
    } finally {
      progress.textContent = '';
      form.removeAttribute('aria-busy');
      saving = submit.disabled = cancel.disabled = false;
      if (problem.textContent) problem.scrollIntoView({block:'nearest'});
    }
  };
  modal.showModal();
  modal.scrollTop = 0;
}
const forever = '9999-12-31T00:00:00Z';
function accessScopes(parent, scopes, memory, unified) {
  const boxes = {};
  for (const [name, ids] of [
    ['Hub', Object.keys(scopeLabels).filter((id) => !['vault:manage', 'project:create'].includes(id))],
    [t('Workspace', '工作区'), ['project:create']],
    [t('Products', '产品'), ['vault:manage', 'memory:read']],
  ]) {
    const group = element('fieldset');
    group.append(element('legend', name));
    for (const id of ids) {
      if (id === 'memory:read' && !unified) continue;
      const box = accessChoice(
        group,
        scopeLabels[id] || t('Read Memory', '读取 Memory'),
        id === 'memory:read' ? memory : scopes.includes(id),
      );
      box.disabled = id === 'read';
      boxes[id] = box;
    }
    parent.append(group);
  }
  return boxes;
}
function manageAgent(data, csrf, root, grants, projects, add) {
  const anchors = grants.filter(
    (g) => g.device === root.id && g.unified_device && g.codex_device && projects.has(g.project),
  );
  accessPanel(
    t('Manage access', '管理权限'),
    root.profile + ' · ' + root.label + t(' · Reducing permissions can interrupt active work.', ' · 收回权限可能中断正在执行的任务。'),
    t('Save changes', '保存更改'),
    csrf,
    (parent) => {
      const anchor = element('select');
      if (anchors.length) {
        const label = element(
          'label',
          t('Receive new projects through this existing credential', '用以下现有项目凭据领取新增项目'),
        );
        anchors.forEach((g) => anchor.add(new Option(projects.get(g.project), g.id)));
        label.append(anchor);
        parent.append(label);
      }
      const rows = [],
        list = element('div');
      const available = new Map(projects);
      for (const g of grants)
        if (!available.has(g.project))
          available.set(g.project, t('Archived project', '已归档项目') + ' · ' + g.project.slice(0, 8));
      for (const [project, name] of available) {
        const existing = grants.filter((g) => g.project === project);
        if (!existing.length && !anchors.length) continue;
        const group = element('section', null, 'access-project');
        const enabled = accessChoice(group, name, existing.length > 0 || project === add);
        const fields = element('div');
        group.append(fields);
        list.append(group);
        const sync = () => (fields.hidden = !enabled.checked);
        enabled.onchange = sync;
        sync();
        const items = [];
        for (const grant of existing.length ? existing : [null]) {
          const pane = element('details'),
            head = element('summary');
          const scopes = grant?.scopes || ['read'];
          const expiry = grant?.expires_at || forever;
          const shared = grant?.codex_device ?? true;
          head.textContent = [
            existing.length > 1 ? grant.label + ' · ' + grant.device.slice(0, 8) : '',
            shared ? t('All chats', '所有对话') : t('Session only', '仅此会话'),
            scopes.length + t(' permissions', ' 项权限'),
            expiry.startsWith('9999')
              ? t('Until revoked', '直到撤销')
              : new Date(expiry).toLocaleDateString(document.documentElement.lang),
          ]
            .filter(Boolean)
            .join(' · ');
          pane.append(head);
          if (!grant) pane.open = project === add;
          const boxes = accessScopes(
            pane,
            scopes,
            grant?.memory_read || false,
            grant?.unified_device ?? true,
          );
          const unlimited = accessChoice(pane, t('Until revoked', '直到撤销'), expiry.startsWith('9999'));
          const date = element('input');
          date.type = 'datetime-local';
          date.setAttribute('aria-label', t('Expiry', '到期时间'));
          const initial = new Date(unlimited.checked ? Date.now() + 30 * 86400000 : expiry);
          date.value = new Date(+initial - initial.getTimezoneOffset() * 60000).toISOString().slice(0, 16);
          const original = date.value;
          unlimited.onchange = () => (date.hidden = unlimited.checked);
          unlimited.onchange();
          pane.append(date);
          const keep =
            existing.length > 1 ? accessChoice(pane, t('Keep this grant', '保留这份授权'), true) : null;
          fields.append(pane);
          items.push({
            boxes,
            read: () => {
              const base = { Device: grant?.device || root.id, Project: project, Grant: grant?.id };
              if (!enabled.checked || (keep && !keep.checked))
                return grant ? { ...base, Remove: true } : null;
              const selected = Object.keys(boxes).filter((k) => k !== 'memory:read' && boxes[k].checked);
              const memory = !!boxes['memory:read']?.checked;
              let expires = expiry;
              if (!unlimited.checked && (!date.value || new Date(date.value) <= new Date()))
                throw Error(name);
              if (unlimited.checked) expires = forever;
              else if (date.value !== original || expiry.startsWith('9999'))
                expires = new Date(date.value).toISOString();
              if (
                grant &&
                +new Date(expires) === +new Date(expiry) &&
                memory === grant.memory_read &&
                selected.length === scopes.length &&
                selected.every((k) => scopes.includes(k))
              )
                return null;
              return {
                ...base,
                Scopes: selected,
                Memory: memory,
                Expires: expires,
                Anchor: grant ? undefined : anchor.value,
              };
            },
          });
        }
        rows.push({ enabled, items });
      }
      parent.append(
        element('h3', t('Projects', '项目')),
        selectAll(
          rows.map((r) => r.enabled),
          t('All current projects', '全部当前项目'),
        ),
      );
      const bulk = element('details');
      bulk.append(
        element('summary', t('Change one permission across checked projects', '批量调整已选项目的单项权限')),
      );
      const permission = element('select');
      permission.setAttribute('aria-label', t('Permission','权限'));
      for (const [key, value] of Object.entries({
        ...scopeLabels,
        'memory:read': t('Read Memory', '读取 Memory'),
      }))
        if (key !== 'read') permission.add(new Option(value, key));
      const apply = (value) => {
        for (const r of rows)
          if (r.enabled.checked)
            for (const item of r.items) {
              const box = item.boxes[permission.value];
              if (box) box.checked = value;
            }
      };
      bulk.append(
        permission,
        accessButton(t('Enable', '开启'), () => apply(true)),
        accessButton(t('Disable', '关闭'), () => apply(false)),
      );
      parent.append(bulk, list);
      return () => {
        let Changes;
        try {
          Changes = rows.flatMap((r) => r.items.map((i) => i.read())).filter(Boolean);
        } catch (e) {
          problem.textContent = e.message + t(' · Select a future expiry.', ' · 请选择未来的到期时间。');
          return;
        }
        if (!Changes.length) {
          dismiss();
          return;
        }
        const removed = Changes.filter((c) => c.Remove).length;
        if (
          !confirm(
            root.label + ' · ' + t('Save changes to ', '将修改 ') +
              Changes.length +
              t(' grants, removing ', ' 份授权，其中撤销 ') +
              removed +
              t(
                '. Reduced access takes effect immediately and can interrupt active work.',
                ' 份。收权立即生效，可能影响在途任务。',
              ),
          )
        )
          return;
        return { Device: root.id, Revision: data.revision, Changes };
      };
    },
  );
}
function renderAgents(data, csrf, projects) {
  const sessions = new Map(data.devices.map((d) => [d.session_id, d]));
  const roots = [...new Map(data.devices.filter((d) => d.manager === d.id).map((d) => [d.id, d])).values()];
  const add = /^#grant=([a-f0-9-]{36})$/.exec(location.hash)?.[1];
  if (projects.has(add))
    devices.append(element('p', t('Choose an agent for ', '请选择要授权的 Agent · ') + projects.get(add)));
  for (const root of roots) {
    const threads = data.devices.filter((d) => d.manager === root.id);
    const members = [...new Set(threads.map((d) => d.id))];
    const grants = data.grants
      .filter((g) => members.includes(sessions.get(g.session_id)?.id))
      .map((g) => {
        const s = sessions.get(g.session_id);
        return { ...g, device: s.id, project: s.project_id, label: s.label };
      });
    const card = element('article', null, 'device'),
      head = element('header');
    const manage = () => manageAgent(data, csrf, root, grants, projects, add);
    head.append(
      element('strong', root.profile + ' · ' + root.label),
      accessButton(t('Manage access', '管理权限'), manage),
    );
    const products = grants.length ? ['Hub'] : [];
    if (grants.some((g) => g.memory_read)) products.push('Memory');
    if (grants.some((g) => g.scopes.includes('vault:manage'))) products.push('Vault');
    const times = new Set(grants.map((g) => g.expires_at));
    const expiry =
      times.size > 1
        ? t('Varies by grant', '按授权分别到期')
        : grants[0]?.expires_at.startsWith('9999')
          ? t('Until revoked', '直到撤销')
          : grants.length
            ? new Date(grants[0].expires_at).toLocaleDateString(document.documentElement.lang)
            : '';
    card.append(
      head,
      element(
        'p',
        [
          grants.length ? t('Active', '有效') : t('No access', '无有效授权'),
          new Set(grants.map((g) => g.project)).size + t(' projects', ' 个项目'),
          products.join(' / '),
          expiry,
        ]
          .filter(Boolean)
          .join(' · '),
      ),
    );
    const activity = element('details');
    activity.append(element('summary', t('Access history', '授权记录')));
    for (const a of data.activity || []) {
      if (!members.includes(a.Device)) continue;
      const c = a.Change;
      const action =
        c.Action ||
        (c.Merge?.length
          ? t('Merged', '合并')
          : c.Label
            ? t('Renamed', '改名')
            : c.Remove || c.RevokeDevice
              ? t('Revoked', '撤销')
              : c.Cancel
                ? t('Cancelled', '取消')
                : t('Edited', '编辑'));
      const line = element('details');
      line.append(
        element(
          'summary',
          [stamp(a.At), action, projects.get(c.Project), scopeLabels[c.Scope], c.Decision]
            .filter(Boolean)
            .join(' · '),
        ),
        element('small', JSON.stringify(c)),
      );
      activity.append(line);
    }
    if (activity.childElementCount === 1)
      activity.append(element('small',t('No activity yet','暂无活动记录')));
    const more = element('details',null,'device-more');
    more.append(element('summary', t('Device details & activity','设备详情与活动')));
    const actions = element('div',null,'device-actions');
    const base = { Device: root.id, Revision: data.revision };
    const confirmChange = (label, help, patch) =>
      accessPanel(label, help, label, csrf, () => () => ({ ...base, ...patch }),true);
    if (grants.length)
      actions.append(
        accessButton(
          t('Revoke agent access', '撤销 Agent 授权'),
          () =>
            confirmChange(
              t('Revoke access', '撤销授权'),
              root.label + t(' · All grants will stop working.', ' · 将立即停用全部项目授权。'),
              {
                Changes: grants.map((g) => ({
                  Grant: g.id,
                  Device: g.device,
                  Project: g.project,
                  Remove: true,
                })),
              },
            ),
          true,
        ),
      );
    for (const pending of data.pending || []) {
      if (!members.includes(pending.Device)) continue;
      const via = grants.find((g) => g.id === pending.Anchor);
      const row = element('section', null, 'access-project');
      row.append(
        element('strong', projects.get(pending.Project)),
        element(
          'small',
          t(
            'Automatic on the next projects --access within 24 hours. To sync now, run',
            '24 小时内下次查询项目授权时自动领取。也可在受信任设备上立即同步',
          ),
        ),
      );
      if (via) row.append(element('code', 'wumode projects --access'));
      row.append(
        accessButton(t('Cancel pickup', '取消领取'), () =>
          confirmChange(t('Cancel pickup', '取消领取'), root.label + ' · ' + projects.get(pending.Project) + t(' · The new grant will no longer be available for pickup.', ' · 设备将无法再领取这份授权。'), {
            Changes: [{ Device: pending.Device, Project: pending.Project, Cancel: true }],
          }),
        ),
      );
      card.append(row);
    }
    devices.append(card);
    const details = element('details');
    details.append(
      element('summary', t('Device and session details', '设备和会话详情') + ' · ' + members.length),
    );
    for (const d of threads)
      details.append(
        element(
          'small',
          [d.label, d.id, projects.get(d.project_id), d.native_id, d.local_path, d.branch].join(' · '),
        ),
      );
    actions.append(
      accessButton(t('Rename', '重命名'), () =>
        accessPanel(t('Rename device', '重命名设备'), root.label, t('Save', '保存'), csrf, (parent) => {
          const input = element('input');
          input.setAttribute('aria-label', t('Device name','设备名称'));
          input.value = root.label;
          input.required = true;
          input.maxLength = 80;
          parent.append(input);
          return () => ({ ...base, Label: input.value.trim() });
        }),
      ),
    );
    const candidates = roots.filter(
      (d) =>
        d.id !== root.id &&
        d.provider === root.provider &&
        !data.devices.some((x) => x.manager === d.id && x.id !== d.id),
    );
    if (root.unified && candidates.length)
      actions.append(
        accessButton(t('Merge devices', '合并重复设备'), () =>
          accessPanel(
            t('Merge into ', '合并到 ') + root.label,
            t(
              'Select registrations of this same computer only. Existing credentials, scopes and running sessions stay separate.',
              '只选择这台电脑的重复登记。保留各自的凭据、权限范围和在途会话，统一管理。',
            ),
            t('Merge', '合并'),
            csrf,
            (parent) => {
              const choices = candidates.map((d) => [
                d.id,
                accessChoice(
                  parent,
                  [
                    d.label,
                    d.unified ? t('Unified', '统一设备') : t('Legacy', '旧版'),
                    d.id.slice(0, 8),
                  ].join(' · '),
                ),
              ]);
              return () => {
                const Merge = choices.filter(([, box]) => box.checked).map(([id]) => id);
                if (Merge.length) return { ...base, Merge };
              };
            },
          ),
        ),
      );
    actions.append(
      accessButton(
        t('Revoke device', '撤销设备'),
        () =>
          confirmChange(
            t('Revoke device', '撤销设备'),
            root.label +
              t(' · Includes all merged registrations.', ' · 包含所有已合并的登记，立即停止访问。'),
            { RevokeDevice: true },
          ),
        true,
      ),
    );
    more.append(details,activity,actions);
    card.append(more);
  }
}

function renderDevices(data,csrf) {
  const projects = new Map(data.projects.map(p => [p.id,p.key + ' · ' + p.name]));
  document.getElementById('add-agent').hidden = data.can_issue === false;
  bindTrace(projects,csrf);
  devices.replaceChildren();
  if (!data.devices.length) devices.append(element('p', data.can_issue === false
    ? t('Device connections are unavailable on this service.', '当前服务未启用设备接入。')
    : t('No devices yet. Add a device to grant access to selected projects.', '尚未连接设备。添加设备后，可以为它选择可访问的项目。'), 'empty-devices'));
  renderAgents(data,csrf,projects);
  const challenge=/^#connect=([a-f0-9]{64})$/.exec(location.hash)?.[1];
  if(challenge || location.hash.startsWith('#grant=')) switchView('agents');
  if(challenge&&data.can_issue) showConsent(challenge,projects,csrf);
  if(challenge&&!data.can_issue) devices.prepend(element('p',t('Device authorization unavailable.','设备授权暂不可用。')));
}
function showConsent(challenge,projects,csrf){
  const panel=element('article','','device');
  panel.dataset.consent='true';
  panel.append(element('h2',t('Connect Codex on this device','在此设备连接 Codex')),
    element('p',t('Only continue if you started this locally and the fingerprint matches. All Codex chats on this device share the selected permissions.','请确认由你在本机发起，且指纹一致。此设备上所有 Codex 对话共享所选权限。')),
    element('strong',challenge.slice(0,12)));
  const label=element('input');label.placeholder=t('Device name','设备名称');label.maxLength=80;
  panel.append(label,element('h3',t('Projects','项目')));
  const choice=(name,checked=false)=>{
    const row=element('label','','choice'),box=element('input');
    box.type='checkbox';box.checked=checked;row.append(box,element('span',name));panel.append(row);return box;
  };
  const projectHeading = panel.lastElementChild;
  const targets=Array.from(projects,([id,name])=>[id,choice(name)]);
  projectHeading.after(selectAll(targets.map(([,box]) => box), t('Select all projects','全选项目')));
  panel.append(element('h3',t('Permissions for every selected project','为每个选中项目授予以下权限')));
  const permissionHeading = panel.lastElementChild;
  const scopes=Object.entries(scopeLabels).filter(([id])=>id!=='project:create').map(([id,name])=>{
    const box=choice(name,id==='read');
    box.disabled=id==='read';return [id,box];
  });
  const memory=choice(t('Memory · read','Memory · 读取'));
  permissionHeading.after(selectAll([...scopes.map(([,box]) => box), memory], allPermissions));
  panel.append(element('h3',t('Workspace permissions','工作区权限')));
  const create=choice(scopeLabels['project:create']);
  panel.append(element('small',t('Each selected grant can create projects. Access to new projects is separate.','每份选中的授权都能创建项目。访问新项目需另有权限。')));
  const duration=element('select');
  duration.add(new Option(t('Until revoked','直到撤销'),'0'));
  duration.add(new Option(t('15 minutes','15 分钟'),'15'));
  const approve=element('button',t('Allow selected access','允许所选权限'));
  const cancel=element('button',t('Cancel','取消'));
  const feedback=element('p');
  feedback.setAttribute('role','status');
  label.setAttribute('aria-label',label.placeholder);
  duration.setAttribute('aria-label',t('Duration','授权期限'));
  const selected=items=>items.filter(([,box])=>box.checked).map(([id])=>id);
  cancel.onclick=()=>{history.replaceState(null,'',location.pathname);panel.remove()};
  approve.onclick=()=>run(async()=>{
    const Projects=selected(targets);
    if(!Projects.length||!label.value.trim()){feedback.textContent=t('Name this device and select projects.','请填写设备名称并选择项目。');return}
    approve.disabled=true;
    feedback.textContent=t('Saving…','正在保存…');
    const result=await request('consent',{Challenge:challenge,Label:label.value.trim(),Projects,Scopes:selected(scopes),CreateProjects:create.checked,MemoryRead:memory.checked,
      Expires:duration.value==='0'?undefined:new Date(Date.now()+900000).toISOString()},csrf);
    if(result.status===401) return expired();
    if(!result.ok){feedback.textContent=result.status===400?t('Approval failed or already recorded.','授权失败或已处理。'):failure(result.status);return}
    history.replaceState(null,'',location.pathname);
    panel.replaceChildren(element('p',t('Approved. Return to the initiating app to verify connection.','已批准，请返回发起应用核对连接。')));
  });
  panel.append(duration,approve,cancel,feedback);devices.prepend(panel);
}
run(load);

let traceVersion = 0;
function resetTrace() {
  traceVersion++;
  openTrace = undefined;
  document.getElementById('trace-status').textContent = '';
  document.getElementById('trace-refresh').onclick = null;
  document.getElementById('trace-project').onchange = null;
  document.getElementById('trace-ticket').onchange = null;
  for (const id of ['trace-project','trace-ticket','trace-rows']) document.getElementById(id).replaceChildren();
}
function bindTrace(projects,csrf) {
  resetTrace();
  const project = document.getElementById('trace-project');
  const ticket = document.getElementById('trace-ticket');
  const rows = document.getElementById('trace-rows');
  project.replaceChildren(...Array.from(projects,([id,label]) => new Option(label,id)));
  const refresh = document.getElementById('trace-refresh');
  const status = document.getElementById('trace-status');
  const [pid,tid]=location.hash.slice(1).split('/');
  let linked=tid && projects.has(pid) ? tid : '';
  if(linked) project.value=pid;
  async function show(list) {
    const version = ++traceVersion;
    if (list) ticket.replaceChildren();
    rows.replaceChildren();
    status.textContent = t('Loading evidence…','正在读取证据…');
    if (!project.value) { status.textContent = t('No project available','暂无项目'); return; }
    const read = async body => {
      const result = await request('evidence',body,csrf);
      if (result.status===401 && version===traceVersion) expired();
      if (!result.ok) throw Object.assign(Error(),{status:result.status});
      return result.json();
    };
    try {
      if (list) {
        const items = await read({Project:project.value});
        if (version!==traceVersion) return;
        ticket.replaceChildren(...items.map(item => new Option(item.Label,item.ID)));
      }
      if(linked) {
        ticket.value=linked; linked='';
        if(!ticket.value){status.textContent=t('Ticket unavailable','任务不可用');return}
      }
      if (!ticket.value) { status.textContent=t('No tickets yet','暂无任务'); return; }
      const data = await read({Project:project.value,Ticket:ticket.value});
      if (version===traceVersion) {
        renderTrace(rows,data);
        status.textContent = t('Evidence loaded · ','已读取证据 · ') +
          (data.Observations?.length || 0) + t(' observations',' 条观察记录');
      }
    } catch (error) {
      if (version===traceVersion) status.textContent = [403,429].includes(error.status)
        ? failure(error.status) : t('Evidence unavailable. Refresh to retry.','证据暂不可用，请刷新重试。');
    }
  }
  openTrace = () => { openTrace = undefined; void show(true); };
  if (tid && !linked) {
    status.textContent = t('Linked project unavailable','链接中的项目不可用');
    openTrace = undefined;
    project.selectedIndex = -1;
  }
  if (tid || active === 'evidence') switchView('evidence');
  project.onchange=()=>{linked=''; return show(true)};
  ticket.onchange=()=>show(false);
  refresh.onclick=()=>show(!ticket.value);
}

function renderTrace(rows,data) {
  const missing=t('Missing','缺少记录');
  rows.replaceChildren(element('small',t('Ticket ','任务 ')+data.Ticket));
  const observations=data.Observations||[];
  const current=new Set(data.CurrentObservationIDs||[]);
  for (const delivery of data.Deliveries||[]) {
    const panel=element('details',null,'trace-panel');
    const git=delivery.Git;
    panel.append(element('summary',delivery.Current?t('Current merge','当前合并'):t('Historical merge','历史合并')),
      element('code',delivery.Completion),element('code',git.Target+' · '+git.Result),
      element('code',git.Snapshot||missing),element('code',delivery.Execution||t('Group decision','分组决议')));
    for (const pr of git.Merges||[]) panel.append(element('small','#'+pr.pr+' · '+pr.result+' · '+(pr.contribution||'')));
    rows.append(panel);
  }
  for (const [key,label] of [['checks','CI'],['deployment',t('Deployment','部署')]]) {
    const matches=observations.filter(e=>current.has(e.ID)&&e.Observation.Dimension===key);
    rows.append(element('small',t('Current ','当前 ')+label+' · '+(matches.map(e=>e.Observation.Outcome).join(', ')||t('Not collected','未采集'))));
  }
  const ledger = element('details',null,'ledger');
  ledger.append(element('summary',t('Observation ledger (all executions)','观察记录（含历史执行）')));
  rows.append(ledger);
  const steps=[...(data.Steps||[])];
  for (const entry of observations) {
    const s=entry.Observation.Subject;
    if (!steps.some(x=>x.Snapshot===s.SnapshotID && x.Execution===s.ExecutionID))
      steps.push({Snapshot:s.SnapshotID,Execution:s.ExecutionID,Digest:s.SnapshotSHA256});
  }
  if (!steps.length) steps.push({});
  for (const step of steps) {
    const panel=element('section',null,'trace-panel');
    panel.append(element('strong',t('Snapshot','快照')),element('code',step.Snapshot||missing));
    if (step.Digest) panel.append(element('small','SHA256 · '+step.Digest));
    panel.append(element('strong',t('Execution','执行记录')),element('code',step.Execution||missing));
    const entries=observations.filter(({Observation:{Subject:s}})=>s.SnapshotID===step.Snapshot && s.ExecutionID===step.Execution);
    const commits=new Set(entries.map(e=>e.Observation.Subject.Commit));
    if (!commits.size) commits.add('');
    for (const sha of commits) {
      const group=entries.filter(e=>e.Observation.Subject.Commit===sha);
      if (sha) panel.append(element('code',group[0].Observation.Subject.Ref+' · '+sha,'trace-sha'));
      for (const [dimension,name] of [['integration',t('Pull request','合并请求')],['checks','CI'],['acceptance',t('Acceptance','验收')],['deployment',t('Deployment','部署')],['runtime',t('Runtime','运行')]]) {
        const line=element('div',null,'trace-line');
        line.append(element('b',name));
        const values=element('div');
        const records=group.filter(e=>e.Observation.Dimension===dimension).reverse();
        if (!records.length) values.append(element('span',missing,'trace-missing'));
        for (const entry of records) {
          const o=entry.Observation;
          const detail=element('details');
          const labels={unknown:t('Unknown','未知'),pass:t('Passed','通过'),fail:t('Failed','失败')};
          detail.append(element('summary',(current.has(entry.ID)?t('Current','当前'):t('Historical or unmatched','历史或未匹配'))+' · '+(labels[o.Outcome]||labels.unknown)+' · '+entry.Source,'trace-'+o.Outcome));
          detail.append(element('small',entry.ActorID+' · '+stamp(o.ObservedAt)),
            element('code',entry.ID+' · '+o.Digest));
          if (o.PolicyRevision) detail.append(element('small',t('Policy revision ','规则版本 ')+o.PolicyRevision));
          if (entry.Source==='provider_verified' && /^https:\/\/github\.com\/[\w.-]+\/[\w.-]+\/(pull|commit)\//.test(entry.ExternalID)) {
            const link=element('a',entry.ExternalID.split('#')[0]);
            link.href=link.textContent;
            link.target='_blank';
            link.rel='noopener noreferrer';
            detail.append(link);
          }
          values.append(detail);
        }
        line.append(values);
        panel.append(line);
      }
    }
    ledger.append(panel);
  }
  for(const old of data.Legacy||[]) {
    const item = element('details',null,'trace-old');
    item.append(element('summary', t('Legacy · Unverified','历史记录 · 未验证')+' · '+old.Collection+' #'+old.Ordinal),
      element('code',old.Digest));
    rows.append(item);
  }
}

// Decision links contain a reference, never an authorization. Render only
// the server's pending input, and only after the owner has signed in.
function onDecisionLink() {
  document.getElementById('business-decision')?.close();
  if (location.hash.startsWith('#decision=')) load().catch(() => {
    message.textContent = t('Unable to load request. Reload to retry.', '请求加载失败，请刷新重试。');
  });
}

async function reviewBusinessDecision(csrf) {
  const match = /^#decision=([a-f0-9-]{36})$/.exec(location.hash);
  if (!match || document.getElementById('business-decision')) return;
  const id = match[1];
  const response = await request('business-decision', {id}, csrf);
  if (location.hash !== match[0] || document.getElementById('business-decision')) return;
  const dialog = document.createElement('dialog');
  dialog.id = 'business-decision';
  dialog.setAttribute('aria-labelledby', 'decision-title');
  const title = document.createElement('h2');
  title.id = 'decision-title';
  title.textContent = t('Review one Agent request', '核对本次 Agent 请求');
  const details = document.createElement('pre');
  details.style.cssText = 'white-space:pre-wrap;overflow-wrap:anywhere;max-height:52vh;overflow:auto;max-width:min(70vw,42rem)';
  const status = document.createElement('p');
  status.setAttribute('role','status');
  const close = document.createElement('button');
  close.textContent = t('Close','关闭');
  close.onclick = () => dialog.close();
  dialog.append(title,details,status,close);
  dialog.onclose = () => dialog.remove();
  if (!response.ok) {
    status.textContent = t('Request unavailable. Check the link or sign in again.', '请求不可用，请核对链接或重新登录。');
  } else {
    const data = await response.json();
    const effects = {
      'workspace.record': t('Record the review decision', '记录这条建议的处理决定'),
      'workspace.bind': t('Bind a GitHub repository', '绑定 GitHub 仓库'),
      'assistant.review': t('Send this ticket to the Assistant for review', '将这张工单发给助手评审'),
      'assistant.develop': data.target.delivery ? t('Start development and delivery', '派发开发和交付') : t('Start development', '派发开发'),
      'calendar.personal.notify': t('Send a reminder via Messenger', '通过 Messenger 发送提醒'),
    };
    const effect = document.createElement('p');
    effect.textContent = [data.project, effects[data.operation], data.target.title ?? data.target.repository,
      data.target.scheduled_at && stamp(data.target.scheduled_at)].filter(Boolean).join(' · ');
    const identity = document.createElement('p');
    identity.textContent = [data.name, 'v' + data.target.version, t('Expires ', '有效期至 ') + stamp(data.expires)].join(' · ');
    details.before(effect, identity);
    details.textContent = JSON.stringify({target:data.target, input:data.input, device:data.device, agent:data.agent, project:data.project_id}, null, 2);
    if (data.expired || data.approved !== null) {
      status.textContent = t('Expired or already decided. See details above.', '已过期或已处理，请核对上方详情。');
    } else {
      status.textContent = t('Approval lets this Agent submit exactly this action before expiry.', '允许后，该 Agent 可在到期前提交上方这一次操作。');
      const buttons = [];
      for (const approve of [false,true]) {
        const button = document.createElement('button');
        button.textContent = approve ? t('Allow once','允许本次操作') : t('Decline','拒绝');
        button.onclick = async () => {
          buttons.forEach(b => b.disabled = true);
          try {
            const saved = await request('business-decision', {id,approve}, csrf);
            if (!saved.ok) throw Error();
            status.textContent = approve ? t('Approved. Return to the conversation.', '已允许，可返回对话继续。') : t('Declined.','已拒绝。');
          } catch {
            status.textContent = t('Result unknown. Reload to check.', '结果待核实，请刷新查看。');
          }
          close.focus();
        };
        buttons.push(button);
        dialog.append(button);
      }
    }
  }
  document.body.append(dialog);
  dialog.showModal();
}

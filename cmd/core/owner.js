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
  (login ? '' : endNote + ' ') + t('Ending a browser session does not revoke agent access.',
    '结束浏览器会话不会撤销 Agent 授权。');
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
  document.getElementById('move-review')?.remove();
  clearDecision();
  resetTrace();
  document.getElementById('workspace-status').textContent = '';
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
  account.querySelector('.account-content > a[href="/app/#projects"]')?.remove();
  account.classList.remove('hub-shell');
  if (login) login.hidden = false;
  if (password) password.value = '';
  if (login) message.textContent = (location.hash.startsWith('#move=') || location.hash==='#move-start') ?
    t('Check the new address before signing in. Your previous login stays on the old site.','请先核对新地址，再重新登录。原站登录状态不会迁移。') :
    t('Sign in to check access.', '请重新登录后核对授权。');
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
  if (location.hash === '#move-start') return location.replace('/app/#projects');
  if (location.hash.startsWith('#move=')) return showMobileMove(data.csrf);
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
  let currentAccess;
  if (!settings.ok) {
    document.getElementById('workspace-status').textContent = '';
    document.getElementById('add-agent').hidden = true;
    const reason = [403,429].includes(settings.status) ? failure(settings.status) : t('Could not load permissions. Refresh to retry.', '权限读取失败，请刷新重试。');
    devices.replaceChildren(element('p', reason));
    resetTrace();
    document.getElementById('trace-status').textContent = reason;
  } else {
    currentAccess = await settings.json();
    renderDevices(currentAccess,data.csrf);
  }
  if (login) login.hidden = true;
  account.hidden = false;
  const consent = devices.querySelector('[data-consent]');
  if (consent) {
    switchView('agents');
    consent.showModal();
  }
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
    const setup = document.createElement('a');
    setup.href = '/app/#projects';
    setup.textContent = t('Workspace settings', '工作区设置');
    account.querySelector('.account-content').append(setup);
    links.append(current);
    account.prepend(links);
  }
  return currentAccess;
}

async function showMobileMove(csrf) {
  document.getElementById('move-review')?.remove();
  const hash=location.hash;
  const code=hash.slice(6);
  const panel=document.createElement('dialog');
  panel.id='move-review';
  const title=element('h2',t('Verify this Hub','核对新 Hub'));
  const detail=element('p',t('Checking link…','正在检查链接…'));
  const back=element('a',t('Create a new link','重新生成链接'));
  back.href='/app/#projects';
  const cancel=element('button',t('Cancel','取消'));
  cancel.onclick=()=>panel.close();
  panel.append(title,detail,back,cancel);
  panel.onclose = () => {
    if (location.hash === hash) {
      history.replaceState(null, '', location.pathname);
      onDecisionLink();
    }
  };
  document.body.append(panel);
  panel.showModal();
  const expired=()=>{detail.textContent=t('Invalid, expired or used link. Generate another on the new Hub.','链接无效、已过期或已使用。请在新 Hub 重新生成。')};
  if(!/^[A-Za-z0-9_-]{43}$/.test(code))return expired();
  const read=async Action=>{
    const response=await request('mobile-recovery',{Action,Code:code},csrf);
    if(!response.ok)throw Error();
    const data=await response.json();
    if(data.origin!==location.origin || hash!==location.hash || !panel.open)throw Error();
    return data;
  };
  try {
    const target=await read('inspect');
    detail.textContent=target.origin+' · '+target.name;
    panel.append(element('p',t('Workspace','工作区')+' · '+target.workspace),
      element('p',t('Instance fingerprint','实例指纹')+' · '+(target.fingerprint||t('Unavailable. Verify the site with the owner.','不可用，请与本人核对站点。'))),
      element('p',t('Authorized devices','已授权设备')+' · '+(target.devices.join(', ')||t('None','无'))),
      element('p',t('Check the address and workspace. Update your bookmark or reinstall the PWA from this site. Device access is unchanged.','核对地址和工作区。请更新书签，或从本站重新安装 PWA。不会更改设备授权。')));
    const open=element('button',t('Confirm and open project','确认并打开项目'));
    panel.append(open);
    open.onclick=async()=>{
      open.disabled=true;
      try{
        const result=await read('consume');
        if(result.project!==target.project || result.workspace!==target.workspace)throw Error();
        location.replace('/app/#board?project='+encodeURIComponent(result.project));
      }catch{expired()}
    };
  }catch{expired()}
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
      'In Deck, choose Connect Hub and paste this Hub address. Your browser will open automatically. Compare the fingerprints before approving.',
      '在目标电脑的 Deck 中选择「连接 Hub」，粘贴下方地址。浏览器会自动打开授权页，请核对两边的指纹。',
    ),
    t('Close', '关闭'),
    '',
    (parent) => {
      const advanced = element('details');
      advanced.append(element('summary', t('Use the command line', '使用命令行')), element('code', 'wumode connect ' + location.origin));
      parent.append(element('code', location.origin), advanced);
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
  if (saving || busy || modal.open) return;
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
    if (!csrf) return dismiss();
    const body = read();
    if (!body) return;
    saving = submit.disabled = cancel.disabled = true;
    problem.textContent = '';
    progress.textContent = t('Saving…','正在保存…');
    form.setAttribute('aria-busy','true');
    try {
      const response = await request('agent-access', body, csrf).catch(() => null);
      if (response?.status === 401) return expired();
      const toggle = typeof body.Business === 'boolean';
      if (response && !response.ok && response.status < 500 && (!toggle || [403,429].includes(response.status))) {
        problem.textContent = failure(response.status);
        submit.hidden = ![400,429].includes(response.status);
        return;
      }
      // A transport error may follow a commit. Never replay the decision.
      const current = await load();
      if (account.hidden) return;
      dismiss();
      if (!current) {
        message.textContent = failure(0);
        return;
      }
      if (toggle) {
        const row = current.devices.find(d => d.id === body.Device && d.session_id === body.Session);
        const confirmed = row && (body.Business ? row.business_access : row.business_revoked);
        message.textContent = confirmed
          ? body.Business ? t('Access confirmed.', '已核实授权开启。') : t('Revocation confirmed.', '已核实授权撤销。')
          : t('Access changed or could not be confirmed. Review the refreshed device list.', '授权状态有变化或未能确认，请核对已刷新的设备列表。');
        const next = [...devices.querySelectorAll('[role=switch]')].find(el => el.dataset.session === body.Session);
        (next && !next.disabled ? next : document.getElementById('refresh')).focus();
      } else {
        message.textContent = response?.ok ? name + t(" · Saved"," · 已保存") : failure(0);
      }
    } catch {
      dismiss();
      devices.replaceChildren(element('p', failure(0)));
      document.getElementById('add-agent').hidden = true;
      message.textContent = failure(0);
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
const businessScope = t(
  'This agent can create projects, work in all current and future projects that are active, and read and change shared resources including Waza, Combos, Memory and Vault. Access continues across chats until revoked. Disconnected products stay disconnected. Owner decisions and local permissions still apply.',
  '允许该 Agent 创建项目、处理现有和未来的活跃项目，读写共享资源（招式、组合技、Memory 和 Vault）。授权跨对话有效，直到你撤销。已断开的产品保持断开。本人确认和本机许可仍然有效。',
);
const pairAgain = t('Choose Connect Hub in Deck and verify the new fingerprint.', '重新连接时，请在 Deck 中选择「连接 Hub」并核对新指纹。');
function workspaceLabel(data) {
  return t('Workspace ', '工作区 ') + (data.workspace_id?.slice(0,8) || location.host);
}
function renderAgents(data, csrf, projects) {
  const groups = new Map();
  for (const d of data.devices) {
    // Merged display labels, session counts and scopes are not identities.
    const key = d.id + '/' + (d.actor_id || d.session_id);
    if (!groups.has(key)) groups.set(key, []);
    groups.get(key).push(d);
  }
  const roots = [...new Map(data.devices.filter(d => d.id === d.manager).map(d => [d.id,d])).values()];
  const merged = new Set(data.devices.filter(d => d.manager !== d.id).map(d => d.manager));
  const linked = /^#grant=([a-f0-9-]{36})$/.exec(location.hash)?.[1];
  if (projects.has(linked))
    devices.append(element('p', projects.get(linked) + t(' · Check the agent below. Authorized agents already cover this project.', ' · 在下方核对 Agent。已开启授权的 Agent 自动覆盖该项目。')));
  for (const threads of groups.values()) {
    const root = threads[0];
    const bySession = new Map(threads.map(d => [d.session_id,d]));
    const grants = (data.grants || []).filter(g => bySession.has(g.session_id))
      .map(g => ({...g, device:root.id, project:bySession.get(g.session_id).project_id}));
    const revoked = root.business_revoked === true;
    const enabled = root.business_access === true && !revoked;
    const anchor = grants.find(g => g.unified_device && g.codex_device && (enabled || projects.has(g.project)));
    const capable = data.business_supported === true && root.actor_id && typeof root.business_access === 'boolean';
    const agent = [root.label, root.profile, root.provider !== root.profile?.toLowerCase() && root.provider].filter(Boolean).join(' · ');
    // A registration ID is not a fingerprint. Extend the prefix on collision.
    const registration = root.id.slice(0,8);
    const duplicate = data.devices.some(d => d.id !== root.id && d.id.startsWith(registration));
    const shared = data.devices.some(d => d.id === root.id && d.actor_id !== root.actor_id);
    const identifier = [t('Registration ', '登记号 ') + (duplicate ? root.id : registration),
      shared && root.actor_id].filter(Boolean).join(' · ');
    const identity = [workspaceLabel(data), agent, identifier].join(' · ');
    const card = element('article', null, 'device');
    const head = element('header');
    const who = element('div');
    const old = !enabled && !revoked && grants.length > 0;
    const retired = revoked || (!enabled && !old && threads.some(d => d.previous_access === 'revoked'));
    const inactive = retired
      ? t('Revoked','已撤销') : threads.some(d => d.previous_access === 'expired') ? t('Expired','已过期') : t('Off','未授权');
    const state = enabled ? t('Authorized','已授权') : old ? t('Legacy access','旧版授权') : inactive;
    const name = element('div', null, 'device-name');
    const tone = enabled ? 'active' : old ? 'legacy' : retired ? 'revoked' : '';
    name.append(element('strong', agent),element('span',state,'access-state ' + tone));
    who.append(name,element('small', identifier));
    const toggle = accessButton(t('Workspace access','工作区授权'), () => {
      const action = enabled ? t('Revoke access','撤销授权') : t('Enable workspace access','开启工作区授权');
      const detail = enabled
        ? t('This agent will lose access across all projects and chats. Linked credentials stop working. Previous access will not be restored. Completed work remains and your browser stays signed in. Check local processes and external actions separately. ',
          '此 Agent 将失去所有项目和对话的访问权，关联凭据失效，旧授权不会恢复。已完成的操作保留，浏览器仍保持登录。本机进程和外部操作的运行状态需单独核实。') + pairAgain
        : (old ? t('This replaces the previous project limits and expiry. ', '将替换之前的项目范围和有效期。') : '') + businessScope;
      accessPanel(action, identity, action, csrf, content => {
        content.append(element('p', detail));
        return () => ({Device:root.id, Session:anchor.session_id, Revision:data.revision, Business:!enabled});
      }, enabled);
    });
    toggle.setAttribute('role','switch');
    toggle.setAttribute('aria-checked', String(enabled));
    toggle.setAttribute('aria-label', t('Workspace access for ', '工作区授权 · ') + identity);
    toggle.dataset.session = anchor?.session_id || root.session_id;
    toggle.disabled = !capable || revoked || !anchor || (!enabled && !data.can_issue);
    head.append(who);
    if (!retired) head.append(toggle);
    card.append(head);
    if (enabled) card.append(element('p',t('Can create projects, work in current and future active projects and edit shared resources across chats until revoked.', '可创建项目、处理现有及未来的活跃项目，读写共享内容。跨对话有效，直到撤销。'),'access-summary'));
    if (old) card.append(element('p',t('Only the original project limits and expiry apply. Enabling workspace access replaces them.', '仅原有项目范围和期限有效。开启工作区授权将替换旧版授权。'),'access-summary'));
    if (!capable) card.append(element('p',t('Update Hub and refresh to manage workspace access.', '请更新 Hub 后刷新，再管理工作区授权。')));
    else if (retired) card.append(element('p',t('This registration cannot be reactivated. ', '此登记已失效，无法重新开启。') + pairAgain,'access-summary'));
    else if (toggle.disabled) card.append(element('p',!data.can_issue || enabled
      ? t('Connection unavailable. Refresh or contact the Hub owner.', '暂时无法连接，请刷新或联系 Hub 所有者。') : pairAgain));
    const more = element('details',null,'device-more');
    more.append(element('summary', t('Device details & activity','设备详情与活动')));
    const base = { Device: root.id, Revision: data.revision };
    const confirmChange = (label, help, patch) =>
      accessPanel(label, help, label, csrf, () => () => ({ ...base, Device:root.manager || root.id, ...patch }),true);
    const revokeButton = (label, warning, patch) =>
      accessButton(label, () => confirmChange(label, identity + ' · ' + warning, patch), true);
    if (old && !threads.some(d => d.business_revoked))
      card.append(revokeButton(t('Revoke legacy access', '撤销旧版授权'),
        t('All project grants will stop working.', '将立即停用全部项目授权。'), {
          Changes: grants.map(g => ({ Grant: g.id, Device: g.device, Project: g.project, Remove: true })),
        }));
    card.append(more);
    devices.append(card);
    // Session and audit rows can dwarf the device list. Build them once, on demand.
    more.ontoggle = () => {
      if (!more.open) return;
      more.ontoggle = null;
      renderDetails();
    };
    function renderDetails() {
      const activity = element('details');
      activity.append(element('summary', t('Access history', '授权记录')));
      for (const a of data.activity || []) {
        if (a.Device !== root.id) continue;
        const c = a.Change;
        if (c.Actor && c.Actor !== root.actor_id) continue;
        if (c.Session && !bySession.has(c.Session)) continue;
        const action = c.Action === 'business' ? (c.Enabled ? t('Authorized','已授权') : t('Revoked','已撤销')) :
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
      for (const pending of data.pending || []) {
        if (pending.Device !== root.id) continue;
        const via = grants.find((g) => g.id === pending.Anchor);
        if (!via) continue;
        const row = element('section');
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
        row.append(element('code', 'wumode projects --access'));
        row.append(
          accessButton(t('Cancel pickup', '取消领取'), () =>
            confirmChange(t('Cancel pickup', '取消领取'), root.label + ' · ' + projects.get(pending.Project) + t(' · The new grant will no longer be available for pickup.', ' · 设备将无法再领取这份授权。'), {
              Changes: [{ Device: pending.Device, Project: pending.Project, Cancel: true }],
            }),
          ),
        );
        more.append(row);
      }
      const details = element('details');
      details.append(
        element('summary', t('Device and session details', '设备和会话详情')),
      );
      details.append(element('small', [data.workspace_id, root.id, root.actor_id, root.provider].filter(Boolean).join(' · ')));
      for (const d of threads)
        details.append(
          element(
            'small',
            [d.label, d.id, projects.get(d.project_id), d.native_id, d.local_path, d.branch].join(' · '),
          ),
        );
      if (old) {
        const legacy = element('details');
        legacy.append(element('summary',t('Previous permissions','旧版授权详情')));
        for (const grant of grants) legacy.append(element('small', [
          projects.get(grant.project) || grant.project,
          ...grant.scopes.map(scope => scopeLabels[scope] || scope),
          grant.memory_read && 'Memory',
          grant.expires_at.startsWith('9999') ? t('Until revoked','直到撤销') : stamp(grant.expires_at),
        ].filter(Boolean).join(' · ')));
        more.append(legacy);
      }
      const actions = element('div',null,'device-actions');
      if (root.id === root.manager) {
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
            !merged.has(d.id),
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
        actions.append(revokeButton(t('Revoke device', '撤销设备'),
          t('Includes all merged registrations.', '包含所有已合并的登记，立即停止访问。'), { RevokeDevice: true }));
      }
      more.append(details,activity);
      if (actions.childElementCount) more.append(actions);
    }
  }
}

function renderDevices(data,csrf) {
  document.getElementById('workspace-status').textContent = workspaceLabel(data) +
    t(' · Checked ', ' · 上次核对 ') + stamp(Date.now());
  const projects = new Map(data.projects.map(p => [p.id,p.key + ' · ' + p.name]));
  document.getElementById('add-agent').hidden = data.can_issue === false;
  bindTrace(projects,csrf);
  devices.replaceChildren();
  if (!data.devices.length) devices.append(element('p', data.can_issue === false
    ? t('Device connections are unavailable on this service.', '当前服务未启用设备接入。')
    : t('Add a device to authorize an agent.', '添加设备后即可授权 Agent。'), 'empty-devices'));
  renderAgents(data,csrf,projects);
  const challenge=/^#connect=([a-f0-9]{64})$/.exec(location.hash)?.[1];
  if(challenge || location.hash.startsWith('#grant=')) switchView('agents');
  if(challenge&&data.can_issue&&data.business_supported) showConsent(challenge,csrf,data);
  else if(challenge) devices.prepend(element('p',t('Device authorization unavailable.','设备授权暂不可用。')));
}
function showConsent(challenge,csrf,data){
  const panel = element('dialog');
  panel.dataset.consent = 'true';
  const heading = element('h2',t('Connect Codex on this device','在此设备连接 Codex'));
  heading.id = 'consent-heading';
  panel.setAttribute('aria-labelledby',heading.id);
  const fingerprint = element('p',t('Hub fingerprint','Hub 指纹'),'fingerprint');
  fingerprint.append(element('strong',challenge.slice(0,12)));
  panel.append(heading,element('p',workspaceLabel(data) + ' · ' + location.host),fingerprint,
    element('p',t('Continue only if you started this connection and the fingerprint matches Deck or your terminal. Otherwise, cancel.', '请确认连接由你在本机发起，且指纹与 Deck 或终端一致。指纹不一致时请取消。')));
  const field = element('label',t('Device name','设备名称'));
  const label = element('input');
  label.placeholder = field.textContent;
  label.maxLength = 80;
  const names = new Set(data.devices.map(d => d.label));
  let number = 1;
  while (names.has('Codex ' + number)) number++;
  label.value = 'Codex ' + number;
  field.append(label);
  const feedback = element('p');
  feedback.setAttribute('role','status');
  function closeConsent() {
    history.replaceState(null,'',location.pathname);
    panel.close();
    panel.remove();
    document.getElementById('add-agent').focus();
  }
  const cancel = accessButton(t('Cancel','取消'),closeConsent);
  panel.oncancel = event => {
    event.preventDefault();
    if (!busy) closeConsent();
  };
  const approve = accessButton(t('Fingerprints match, authorize','一致，添加并授权'),() => run(async () => {
    if (location.hash !== '#connect=' + challenge) {
      feedback.textContent = t('Connection changed. Cancel and start again from Deck or the CLI.', '连接已变化，请取消并从 Deck 或命令行重新发起。');
      approve.hidden = true;
      return;
    }
    const Label = label.value.trim() || 'Codex ' + number;
    label.disabled = true;
    feedback.textContent = t('Saving…','正在保存…');
    const decision = {Challenge:challenge,Label};
    const result = await request('consent',{...decision,Business:true},csrf).catch(() => null);
    if (result?.status === 401) return expired();
    if (result && !result.ok && result.status < 500) {
      feedback.textContent = result.status === 400
        ? t('This link may already be used. Check the initiating app before reconnecting.', '此链接可能已使用。请先返回发起应用核对连接，再决定是否重新连接。')
        : failure(result.status);
      label.disabled = false;
      if (result.status === 400) approve.hidden = true;
      return;
    }
    let recorded = result?.ok;
    if (!recorded) {
      const receipt = await request('consent/status',decision,csrf).catch(() => null);
      if (receipt?.status === 401) return expired();
      if (receipt?.ok) recorded = (await receipt.json().catch(() => null))?.recorded === true;
    }
    closeConsent();
    // run() re-enables Add device after this asynchronous action settles.
    requestAnimationFrame(() => document.getElementById('add-agent').focus());
    message.textContent = recorded
      ? t('Approval recorded. Return to the initiating app to verify connection.', '已记录授权决定，请返回发起应用核对连接。')
      : t('Result unknown. Check the initiating app and refresh the device list before reconnecting.', '结果未知。请返回发起应用并刷新设备列表核对，再决定是否重新连接。');
  }));
  approve.className = 'approve';
  const actions = element('footer');
  actions.append(cancel,approve);
  panel.append(field,element('p',businessScope),feedback,actions);
  devices.prepend(panel);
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

// The link identifies a request. Only an authenticated owner can inspect it.
let decisionGeneration = 0;
function clearDecision() {
  decisionGeneration++;
  const dialog = document.getElementById('business-decision');
  dialog?.close();
  dialog?.remove();
}

function onDecisionLink() {
  const move = document.getElementById('move-review');
  move?.remove();
  clearDecision();
  if (move || location.hash.startsWith('#move=')) {void load().catch(()=>signedOut());return}
  if (location.hash.startsWith('#decision=')) load().catch(() => {
    message.textContent = t('Unable to load request. Reload to retry.', '请求加载失败，请刷新重试。');
  });
}

function decisionSummary(data) {
  const {target, input} = data;
  const effects = {
    'workspace.record': t('Record the review decision', '记录这条建议的处理决定'),
    'workspace.bind': t('Bind a GitHub repository', '绑定 GitHub 仓库'),
    'assistant.review': t('Send this ticket to the Assistant for review', '将这张工单发给助手评审'),
    'assistant.develop': target.delivery ? t('Start development and delivery', '派发开发和交付') : t('Start development', '派发开发'),
    'calendar.personal.notify': t('Send a reminder via Messenger', '通过 Messenger 发送提醒'),
  };
  const summary = element('div', '', 'decision-summary');
  summary.append(element('strong', target.title || target.repository || data.operation));
  const changes = {
    approved: t('Proposed outcome: accept', '拟记录为采纳'),
    rejected: t('Proposed outcome: reject', '拟记录为拒绝'),
    deferred: t('Proposed outcome: defer', '拟记录为暂缓'),
  };
  const fields = [target.channel, target.scheduled_at && stamp(target.scheduled_at),
    target.model, target.agent, changes[target.change] || target.change];
  if (fields.some(Boolean)) summary.append(element('p', fields.filter(Boolean).join(' · ')));
  if (data.operation === 'workspace.record') {
    const body = Object.entries(input).find(([key]) => key.toLowerCase() === 'body')?.[1];
    if (body) summary.append(element('p', body));
  }
  const details = element('details');
  details.append(element('summary', t('Request details', '请求详情')), element('pre', JSON.stringify({
    target, input, device:data.device, agent:data.agent, project:data.project_id,
  }, null, 2)));
  const content = document.createDocumentFragment();
  content.append(
    element('p', [data.name, data.profile, data.project].filter(Boolean).join(' · ')),
    element('p', effects[data.operation] || data.operation),
    summary,
    element('small', 'v' + target.version + ' · ' + t('Expires ', '有效期至 ') + stamp(data.expires)),
    element('small', t('Request ', '请求号 ') + data.request_id),
    details,
    element('p', t('This decision applies only to this request. Workspace access stays unchanged.',
      '本次决定只对这条请求有效，工作区授权保持不变。'))
  );
  return content;
}

async function reviewBusinessDecision(csrf) {
  const match = /^#decision=([a-f0-9-]{36})$/.exec(location.hash);
  if (!match || document.getElementById('business-decision')) return;
  const generation = ++decisionGeneration;
  const id = match[1];
  const response = await request('business-decision', {id}, csrf);
  const data = response.ok ? await response.json() : null;
  if (generation !== decisionGeneration || location.hash !== match[0]) return;
  if (response.status === 401) return expired();

  const dialog = element('dialog');
  dialog.id = 'business-decision';
  dialog.setAttribute('aria-labelledby', 'decision-title');
  const title = element('h2', t('Review one Agent request', '这次操作需你确认'));
  title.id = 'decision-title';
  const status = element('p');
  status.setAttribute('role','status');
  const actions = element('footer');
  const close = element('button', t('Close','关闭'));
  close.autofocus = true;
  close.onclick = () => dialog.close();
  actions.append(close);
  dialog.append(title,status,actions);
  let timer;
  dialog.onclose = () => {
    clearTimeout(timer);
    dialog.remove();
  };
  const approved = t('Approved. Return to the original conversation to continue.', '已批准，尚未执行。请回原对话继续。');
  const declined = t('Declined.', '已拒绝。');
  const timedOut = t('Expired.', '已过期。');
  if (!data) {
    status.textContent = t('Request unavailable. Check the link or sign in again.', '请求不可用，请核对链接或重新登录。');
  } else {
    status.before(decisionSummary(data));
    const remaining = Date.parse(data.expires) - Date.parse(data.server_time);
    const deadline = performance.now() + remaining;
    if (data.applied) status.textContent = t('Applied.', '已执行。');
    else if (data.approved === false) status.textContent = declined;
    else if (data.expired || remaining <= 0) status.textContent = timedOut;
    else if (!data.active || !Number.isFinite(remaining)) {
      status.textContent = t('Access unavailable. Check device access.', '当前授权不可用，请核对设备授权。');
    } else {
      // The server owns the deadline. After approval, execution could have
      // happened elsewhere, so don't infer the final result from the clock.
      const recheck = t('Reload to check the latest result.', '请刷新查看最新执行结果。');
      function deadlineReached() {
        if (!dialog.open) return;
        const pending = actions.childElementCount > 1;
        actions.replaceChildren(close);
        status.textContent = pending ? timedOut : recheck;
        close.focus();
      }
      timer = setTimeout(deadlineReached, remaining);
      if (data.approved === true) {
        status.textContent = approved;
      } else {
        status.textContent = t('Approval lets this Agent submit exactly this action before expiry.', '允许后，该 Agent 可在到期前提交上方这一次操作。');
        for (const approve of [false,true]) {
          const button = element('button', approve ? t('Allow once','仅批准这次') : t('Decline','拒绝'));
          if (approve) button.className = 'decision-approve';
          button.onclick = async () => {
            if (!dialog.open || generation !== decisionGeneration || location.hash !== match[0]) return;
            if (performance.now() >= deadline) return deadlineReached();
            for (const action of actions.children) if (action !== close) action.disabled = true;
            clearTimeout(timer);
            try {
              const saved = await request('business-decision', {id,approve}, csrf);
              if (generation !== decisionGeneration) return;
              if (saved.status === 401) return expired();
              if (!saved.ok) throw Error();
              actions.replaceChildren(close);
              status.textContent = approve ? approved : declined;
              if (approve) timer = setTimeout(deadlineReached, Math.max(0, deadline - performance.now()));
            } catch {
              status.textContent = t('Result unknown. Reload to check.', '结果待核实，请刷新查看。');
            }
            if (dialog.open) close.focus();
          };
          actions.append(button);
        }
      }
    }
  }
  document.body.append(dialog);
  dialog.showModal();
}

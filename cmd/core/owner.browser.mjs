import { createHash, randomBytes, randomUUID } from 'node:crypto';
import { chromium, request } from 'playwright-core';
import { readFileSync } from 'node:fs';
import assert from 'node:assert/strict';
import { testBusinessDecision } from './business_decision.browser.mjs';

const {password,access,ticket}=JSON.parse(readFileSync(0,'utf8'));
const url = process.env.OWNER_TEST_ORIGIN + '/owner/';
const browsers = [];
const shots = (process.env.WUMODE_TEST_SETTINGS_SHOTS || process.env.WITCHUP_TEST_SETTINGS_SHOTS);
try {
  for (const width of [1440,390]) {
    const browser = await chromium.launch({channel:process.platform==='win32'?'msedge':'chrome',headless:true,args:['--ignore-certificate-errors-spki-list='+process.env.OWNER_TEST_SPKI]});
    browsers.push(browser);
    const page = await browser.newPage({locale:width===390?"zh-CN":"en-GB",ignoreHTTPSErrors:true,viewport:{width,height:820},hasTouch:width<600});
    page.setDefaultTimeout(6000);
    await page.goto(url);
    await page.locator('#password').waitFor();
    if (shots) await page.screenshot({path:shots+'/login-'+width+'.png'});
    await page.route(url+'login',route=>route.fulfill({status:401}),{times:1});
    await page.locator('#password').fill('rejected-fixture');
    await page.locator('#password').press('Enter');
    await page.locator('#login-error:not(:empty)').waitFor();
    assert.equal(await page.locator('#password').getAttribute('aria-invalid'),'true');
    assert.equal(await page.locator('#password').evaluate(node=>node===document.activeElement),true);
    await page.getByLabel(width===390?'所有者口令':'Owner password').fill(password);
    await page.getByRole('button',{name:width===390?'登录':'Sign in'}).click();
    await page.getByText(width===390?'当前浏览器':'This browser',{exact:false}).waitFor();
    assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),true);
  }
  const [a,b]=browsers.map(browser=>browser.contexts()[0].pages()[0]);
  for (const page of [a,b]) await testBusinessDecision(page,url,shots);
  const nonce=randomBytes(32);
  const cancelled=createHash('sha256').update(randomBytes(32)).digest('hex');
  await b.goto(url+'#connect='+cancelled);
  await b.reload();
  const check=b.locator('[data-consent]');
  await check.waitFor();
  assert.equal(await check.locator('strong').innerText(),cancelled.slice(0,12));
  assert.equal(await check.evaluate(d=>d.scrollWidth<=d.clientWidth),true);
  if (shots) await b.screenshot({path:shots+'/fingerprint-mobile.png'});
  const consentPosts=[];
  b.on('request',req=>{if(req.url()===url+'consent')consentPosts.push(req.method())});
  await check.locator('input').fill('Different request');
  await b.goto(url+'#connect='+createHash('sha256').update(nonce).digest('hex'));
  await check.getByRole('button',{name:'一致，添加并授权'}).press('Enter');
  await check.getByText(/连接已变化/).waitFor();
  await b.keyboard.press('Escape');
  await check.waitFor({state:'detached'});
  assert.deepEqual(consentPosts,[]);
  assert.equal(await b.locator('#add-agent').evaluate(el=>el===document.activeElement),true);
  await b.locator('#add-agent').press('Enter');
  const hub = new URL(url).origin;
  assert.equal(await b.locator('#settings-form code').first().innerText(),hub);
  await b.locator('#settings-form summary').click();
  assert.equal(await b.locator('#settings-form details code').innerText(),'wumode connect '+hub);
  await b.keyboard.press('Escape');
  await a.goto(url+'#connect='+createHash('sha256').update(nonce).digest('hex'));
  await a.reload();
  const defaultName = await a.getByPlaceholder('Device name',{exact:true}).inputValue();
  assert.match(defaultName, /^Codex [1-9]\d*$/);
  const consent = a.locator('[data-consent]');
  assert.equal(await consent.locator('input[type=checkbox],select').count(),0);
  assert.match(await consent.innerText(), /all current and future projects/);
  assert.equal(await consent.locator('strong').innerText(),createHash('sha256').update(nonce).digest('hex').slice(0,12));
  // Lose the first response after a real commit. Reconciliation must never resubmit.
  let approvals=0;
  await a.route('**/owner/consent',async route=>{
    approvals++;
    assert.equal((await route.fetch()).status(),204);
    await route.abort();
  });
  await consent.getByRole('button',{name:'Fingerprints match, authorize'}).press('Enter');
  await a.getByText('Approval recorded. Return to the initiating app to verify connection.').waitFor();
  assert.equal(approvals,1);
  let paired;
  const client=await request.newContext({ignoreHTTPSErrors:true});
  try {
    const origin=process.env.OWNER_TEST_ORIGIN;
    const result=await client.post(origin+'/remote/v1/connect',{
      headers:{'WuMode-Version':'1',Origin:origin,Authorization:'Bearer '+nonce.toString('hex')},
      data:{Native:randomUUID()}
    });
    assert.equal(result.status(),200);
    paired=await result.json();
  } finally { await client.dispose(); }
  await a.reload();
  await a.getByText('This browser',{exact:false}).waitFor();
  for(const page of [a,b]) {
    await page.locator('[aria-controls="evidence"]').click();
    await page.locator('#trace-project').selectOption({label:'HOME · Home'});
    await page.locator('#trace-ticket').selectOption({label:'HOME-001 · Trace fixture'});
    await page.locator('.ledger > summary').click();
    await page.locator('.trace-panel').waitFor();
    assert.equal(await page.locator('#trace-ticket option:checked').textContent(),'HOME-001 · Trace fixture');
    assert.equal(await page.locator('.trace-missing').count(),5);
    assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),true);
  }
  // Exercise mixed outcomes and untrusted labels independently of the
  // empty ledger loaded through the real authenticated endpoint above.
  for(const page of [a,b]) {
    const Subject={SnapshotID:'snapshot-01',ExecutionID:'execution-01',Commit:'c'.repeat(40),Ref:'refs/heads/main'};
    const entries=['integration','checks','acceptance'].map((Dimension,i)=>({
      ID:'entry-'+i,ActorID:i===2?'owner':'github',Source:i===2?'owner_confirmation':'provider_verified',
      ExternalID:i===0?'https://github.com/example/project/pull/42':'',
      Observation:{Dimension,Subject,ObservedAt:'2026-01-01T10:00:00Z',Outcome:i===1?'unknown':'pass',Digest:'a'.repeat(64)}
    }));
    await page.route('**/owner/evidence',route=>route.fulfill({json:{
      Ticket:'ticket-01',Steps:[{Snapshot:Subject.SnapshotID,Execution:Subject.ExecutionID}],
      Observations:entries,Legacy:[{Collection:'results',Ordinal:7,Digest:'b'.repeat(64)}]
    }}));
    await page.locator('#trace-refresh').click();
    await page.locator('.trace-old').waitFor();
    assert.equal(await page.locator('.trace-missing').count(),2);
    assert.equal(await page.locator('.trace-unknown').count(),1);
    assert.match(await page.locator('.trace-old').innerText(),/Unverified|未验证/);
    await page.locator('.ledger > summary').click();
    await page.locator('.trace-pass').first().click();
    assert.equal(await page.locator('#trace-rows a').getAttribute('href'),'https://github.com/example/project/pull/42');
    assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),true);
    await page.unroute('**/owner/evidence');
    await page.locator('[aria-controls="agents"]').click();
  }
  const device = page => page.locator('#devices > .device').filter({hasText:defaultName + ' ·'});
  const toggle = page => device(page).getByRole('switch');
  await toggle(a).waitFor();
  assert.equal(await toggle(a).innerText(), 'Workspace access');
  assert.equal(await device(a).locator('.device-more details').count(),0);
  // The disposable grants include multiple registrations with the same label.
  const repeated = a.locator('.device-name strong').filter({hasText:/^PC · default/});
  const identifiers = await repeated.evaluateAll(names=>names.map(name=>name.parentElement.nextElementSibling.textContent));
  assert.ok(identifiers.length>1);
  assert.equal(new Set(identifiers).size, identifiers.length);
  assert.equal(await toggle(a).getAttribute('aria-checked'),'true');
  const originalCount = await a.locator('#devices > .device').count();
  assert.equal(await a.locator('.access-project,#permissions').count(),0);
  await b.locator('#refresh').click();
  await toggle(b).tap();
  const panel=b.locator('#settings-modal');
  assert.match(await panel.innerText(),/浏览器仍保持登录/);
  assert.match(await panel.innerText(),/本机进程和外部操作/);
  assert.match(await panel.innerText(),/新指纹/);
  await panel.getByRole('button',{name:'取消'}).tap();
  assert.equal(await toggle(b).getAttribute('aria-checked'),'true');
  assert.equal(await b.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),true);
  const [project,token]=Object.entries(paired.Hub)[0];
  const native=randomUUID();
  const remoteStatus = async (expected,credential=token) => {
    const remote=await request.newContext({ignoreHTTPSErrors:true});
    try {
      const origin=process.env.OWNER_TEST_ORIGIN;
      const response=await remote.post(origin+'/remote/v1/status',{
        headers:{'WuMode-Version':'1',Origin:origin,Authorization:'Bearer '+credential},
        data:{project_id:project,native_id:native}
      });
      assert.equal(response.status(),expected);
    } finally {await remote.dispose()}
  };
  await remoteStatus(200);
  if (shots) {
    await a.screenshot({path:shots+'/desktop.png',fullPage:true});
    await b.screenshot({path:shots+'/mobile.png',fullPage:true});
  }
  await toggle(b).tap();
  await b.locator('#confirm').tap();
  await device(b).getByText('已撤销',{exact:true}).waitFor();
  await remoteStatus(401);
  await a.reload();
  await device(a).getByText('Revoked',{exact:true}).waitFor();
  assert.equal(await toggle(a).count(),0);
  assert.match(await device(a).innerText(),/new fingerprint/);
  await device(b).locator('.device-more > summary').click();
  await device(b).getByRole('button',{name:'撤销设备'}).click();
  await b.locator('#confirm').click();
  await device(b).waitFor({state:'hidden'});
  await a.locator('#refresh').click();
  await device(a).waitFor({state:'hidden'});
  assert.equal(await a.locator('#devices > .device').count(),originalCount-1);
  // The documented owner HTTP interface can inspect the registration, but
  // a remote agent bearer cannot stand in for the owner's decision.
  const ownerOrigin=process.env.OWNER_TEST_ORIGIN;
  const ownerSessions=await a.request.get(url+'sessions');
  const headers={Origin:ownerOrigin,'X-CSRF-Token':(await ownerSessions.json()).csrf};
  const oldNonce=randomBytes(32);
  const oldChallenge=createHash('sha256').update(oldNonce).digest('hex');
  const approval=await a.request.post(url+'consent',{headers,data:{
    Challenge:oldChallenge,Label:'Legacy test registration',Projects:[project],Scopes:['read'],
  }});
  assert.equal(approval.status(),204);
  const cli=await request.newContext({ignoreHTTPSErrors:true});
  try {
    const credential=await cli.post(ownerOrigin+'/remote/v1/connect',{
      headers:{'WuMode-Version':'1',Origin:ownerOrigin,Authorization:'Bearer '+oldNonce.toString('hex')},
      data:{Native:randomUUID(),Path:'/fixture',Branch:'main'}
    });
    assert.equal(credential.status(),200);
    const old=await credential.json();
    const settings=await (await a.request.get(url+'devices')).json();
    const session=settings.devices.find(d=>d.id===old.Device);
    assert.equal(session.business_access,false);
    const decision={Device:old.Device,Session:session.session_id,Revision:settings.revision,Business:true};
    const denied=await cli.post(url+'agent-access',{
      headers:{Origin:ownerOrigin,Authorization:'Bearer '+old.Hub[project]},data:decision,
    });
    assert.equal(denied.status(),401);
    const legacy = page => page.locator('#devices > .device').filter({hasText:'Legacy test registration'});
    await a.reload();
    const remove = legacy(a).getByRole('button',{name:'Revoke legacy access'});
    await remove.click();
    assert.match(await a.locator('#settings-modal').innerText(),/Legacy test registration.*Registration/);
    await a.keyboard.press('Escape');
    await legacy(a).locator('.device-more > summary').click();
    await legacy(a).getByText('Previous permissions',{exact:true}).click();
    assert.match(await legacy(a).innerText(),/Read project/);
    await legacy(a).getByRole('switch').press('Space');
    assert.match(await a.locator('#settings-modal').innerText(),/previous project limits and expiry/);
    await a.keyboard.press('Escape');
    assert.equal(await legacy(a).getByRole('switch').evaluate(el=>document.activeElement===el),true);
    assert.equal(await legacy(a).getByRole('switch').getAttribute('aria-checked'),'false');
    await legacy(a).getByRole('switch').press('Space');
    await a.locator('#confirm').press('Enter');
    await legacy(a).getByText('Authorized',{exact:true}).waitFor();
    assert.equal((await a.request.post(url+'agent-access',{headers,data:decision})).status(),400);
    await remoteStatus(200,old.Hub[project]);
    await b.reload();
    await legacy(b).getByText('已授权',{exact:true}).waitFor();
    await legacy(b).getByRole('switch').tap();
    await b.locator('#confirm').tap();
    await legacy(b).getByText('已撤销',{exact:true}).waitFor();
    await remoteStatus(401,old.Hub[project]);
    await legacy(b).locator('.device-more > summary').tap();
    await legacy(b).getByRole('button',{name:'撤销设备'}).tap();
    await b.locator('#confirm').tap();
    await legacy(b).waitFor({state:'hidden'});
  } finally {await cli.dispose()}
  await b.locator('[aria-controls="browsers"]').click();
  assert.ok(await b.locator('#other-sessions').evaluate(el => el.open));
  await b.locator('#session-list').getByRole('button',{name:'撤销'}).click();
  const end = b.locator('#session-confirm');
  await end.waitFor();
  assert.match(await end.innerText(),/其他浏览器会话与 Agent 授权不受影响/);
  await end.locator('[data-cancel]').click();
  await b.locator('#session-list').getByRole('button',{name:'撤销'}).click();
  await end.locator('[data-revoke]').click();
  await b.locator('#session-list').getByRole('button',{name:'撤销'}).waitFor({state:'hidden'});
  await a.reload();
  await a.getByLabel('Owner password').waitFor();
  await b.reload();
  await b.locator('[aria-controls="browsers"]').click();
  await b.getByRole('button',{name:'退出登录'}).click();
  await b.getByLabel('所有者口令').waitFor();
  if ((process.env.WUMODE_TEST_CALENDAR_BROWSER || process.env.WITCHUP_TEST_CALENDAR_BROWSER) === '1') {
    const {testApp} = await import('./pwa.browser.mjs');
    await testApp(browsers[0], process.env.OWNER_TEST_ORIGIN, password,access,ticket);
  }
} finally {
  await Promise.all(browsers.map(browser=>browser.close()));
}

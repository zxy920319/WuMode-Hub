import { createHash, randomBytes, randomUUID } from 'node:crypto';
import { chromium, request } from 'playwright-core';
import { readFileSync } from 'node:fs';
import assert from 'node:assert/strict';

const {password,access,ticket}=JSON.parse(readFileSync(0,'utf8'));
const url = process.env.OWNER_TEST_ORIGIN + '/owner/';
const browsers = [];
try {
  for (const width of [1440,390]) {
    const browser = await chromium.launch({channel:process.platform==='win32'?'msedge':'chrome',headless:true,args:['--ignore-certificate-errors-spki-list='+process.env.OWNER_TEST_SPKI]});
    browsers.push(browser);
    const page = await browser.newPage({locale:width===390?"zh-CN":"en-GB",ignoreHTTPSErrors:true,viewport:{width,height:820},hasTouch:width<600});
    page.setDefaultTimeout(6000);
    await page.goto(url);
    await page.getByLabel(width===390?'所有者口令':'Owner password').fill(password);
    await page.getByRole('button',{name:width===390?'登录':'Sign in'}).click();
    await page.getByText(width===390?'当前浏览器':'This browser',{exact:false}).waitFor();
    assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),true);
  }
  const [a,b]=browsers.map(browser=>browser.contexts()[0].pages()[0]);
  const nonce=randomBytes(32);
  await a.goto(url+'#connect='+createHash('sha256').update(nonce).digest('hex'));
  await a.reload();
  await a.getByPlaceholder('Device name',{exact:true}).fill('P13 test device');
  const consent = a.locator('[data-consent]');
  const projects = consent.getByLabel('Select all projects');
  const permissions = consent.getByLabel('Select all permissions');
  await projects.check();
  await permissions.check();
  const create=consent.getByLabel('Create projects across workspace');
  assert.equal(await create.isChecked(),false);
  assert.equal(await consent.locator('input[type=checkbox]:not(:checked)').count(),1);
  await create.check();
  await create.uncheck();
  await consent.getByLabel('Memory · read').uncheck();
  assert.ok(await permissions.evaluate(box => box.indeterminate));
  await permissions.check();
  await permissions.uncheck();
  await projects.uncheck();
  assert.equal(await consent.locator('input:checked').count(),1);
  await a.locator('#devices label').filter({hasText:'HOME · Home'}).locator('input').check();
  await consent.getByLabel('Claim tickets').check();
  await a.getByRole('button',{name:'Allow selected access'}).click();
  await a.getByText('Approved. Return to the initiating app to verify connection.').waitFor();
  const client=await request.newContext({ignoreHTTPSErrors:true});
  try {
    const origin=process.env.OWNER_TEST_ORIGIN;
    const result=await client.post(origin+'/remote/v1/connect',{
      headers:{'WuMode-Version':'1',Origin:origin,Authorization:'Bearer '+nonce.toString('hex')},
      data:{Native:randomUUID(),Path:'C:/Work Space/Project',Branch:'main'}
    });
    assert.equal(result.status(),200);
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
  const device = page => page.locator('#devices > .device').filter({hasText:'P13 test device'});
  await device(a).getByRole('button',{name:'Manage access'}).waitFor();
  const originalCount = await a.locator('#devices > .device').count();
  assert.equal(await a.locator('#add,#manual-device,#issued,#enroll,#permissions').count(),0);
  assert.equal(await a.getByRole('button',{name:'Grant access'}).count(),0);
  await b.locator('#refresh').click();
  await device(b).getByRole('button',{name:'管理权限'}).click();
  const panel=b.locator('#settings-modal');
  const home=panel.locator('.access-project').filter({hasText:'HOME · Home'});
  assert.equal(await home.getByLabel('HOME · Home').isChecked(),true);
  await home.getByText(/所有对话.*直到撤销/).click();
  assert.equal(await home.getByLabel('领取任务').isChecked(),true);
  await home.getByLabel('领取任务').uncheck();
  await panel.getByRole('button',{name:'取消'}).click();
  await device(b).getByRole('button',{name:'管理权限'}).click();
  assert.equal(await home.getByLabel('领取任务').isChecked(),true);
  await panel.getByRole('button',{name:'取消'}).click();
  assert.equal(await b.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),true);
  const shots = (process.env.WUMODE_TEST_SETTINGS_SHOTS || process.env.WITCHUP_TEST_SETTINGS_SHOTS);
  if (shots) {
    await a.screenshot({path:shots+'/desktop.png',fullPage:true});
    await b.screenshot({path:shots+'/mobile.png',fullPage:true});
  }
  await device(b).locator('.device-more > summary').click();
  await device(b).getByRole('button',{name:'撤销 Agent 授权'}).click();
  await b.locator('#confirm').click();
  await device(b).getByText(/无有效授权/).waitFor();
  await device(b).locator('.device-more > summary').click();
  await device(b).getByRole('button',{name:'撤销设备'}).click();
  await b.locator('#confirm').click();
  await device(b).waitFor({state:'hidden'});
  await a.locator('#refresh').click();
  await device(a).waitFor({state:'hidden'});
  assert.equal(await a.locator('#devices > .device').count(),originalCount-1);
  await b.locator('[aria-controls="browsers"]').click();
  await b.locator('#other-sessions > summary').click();
  b.once("dialog", d=>d.dismiss());
  await b.locator('#session-list').getByRole('button',{name:'撤销'}).click();
  b.once("dialog", d=>d.accept());
  await b.locator('#session-list').getByRole('button',{name:'撤销'}).click();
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

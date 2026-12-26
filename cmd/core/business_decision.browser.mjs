import assert from 'node:assert/strict';
import { randomUUID } from 'node:crypto';

// Keep the signed-in test browser, real page and CSRF flow. Only this
// synthetic decision is intercepted. No write can reach an owner resource.
export async function testBusinessDecision(page, url, shots) {
  const mobile = page.viewportSize().width === 390;
  const text = (en, zh) => mobile ? zh : en;
  const dialog = page.getByRole('dialog', {name:text('Review one Agent request','这次操作需你确认')});
  const button = name => dialog.getByRole('button', {name, exact:true});
  const close = button(text('Close','关闭'));
  const decline = button(text('Decline','拒绝'));
  const allow = button(text('Allow once','仅批准这次'));
  const status = async (en, zh) => {
    await dialog.getByText(text(en,zh), {exact:true}).waitFor();
    assert.equal(await dialog.getByRole('status').innerText(),text(en,zh));
  };
  const focused = locator => locator.evaluate(node => node === document.activeElement);
  const title = text('Review checklist','检查清单');
  const target = {title,id:randomUUID(),version:7,change:'approved'};
  const fixture = {
    project:'Demo',project_id:randomUUID(),name:'Test device',profile:'Codex',device:randomUUID(),agent:randomUUID(),
    operation:'workspace.record',target,input:{ID:target.id,Version:target.version,Title:title,Kind:'approved',Body:text('Keep the checklist.', '保留这份检查清单。')},
    active:true,request_id:randomUUID(),server_time:'2090-02-01T09:50:00Z',expires:'2090-02-01T10:00:00Z',approved:null,expired:false,applied:false,
  };
  const writes = [];
  let id, state, unavailable, loseReceipt, release;
  const held = new Promise(resolve => { release = resolve; });
  const match = url+'business-decision';
  const intercept = async route => {
    const req = route.request();
    assert.equal(req.method(),'POST');
    assert.ok(req.headers()['x-csrf-token']);
    const body = req.postDataJSON();
    assert.equal(body.id,id);
    if (!Object.hasOwn(body,'approve')) {
      assert.deepEqual(body,{id});
      return unavailable ? route.fulfill({status:404}) : route.fulfill({json:state});
    }
    assert.equal(state.approved,null);
    writes.push(body);
    state.approved = body.approve;
    if (loseReceipt) {
      // Hold the response while the test checks that both actions are locked.
      await held;
      return route.abort();
    }
    return route.fulfill({status:204});
  };
  await page.route(match,intercept);
  const open = async (overrides = {}) => {
    id = randomUUID();
    state = {...fixture,...overrides};
    await page.goto(url+'#decision='+id);
    await dialog.waitFor();
    assert.ok(await dialog.evaluate(el => el.contains(document.activeElement)));
  };
  const dismiss = async () => {
    await page.keyboard.press('Escape');
    // A closed native dialog leaves the accessibility tree before its close event removes the node.
    await page.locator('#business-decision').waitFor({state:'detached'});
  };
  const readOnly = async (en,zh) => {
    await status(en,zh);
    assert.equal(await dialog.getByRole('button').count(),1);
    assert.ok(await close.isEnabled());
    await dismiss();
  };
  try {
    await open();
    await status('Approval lets this Agent submit exactly this action before expiry.','允许后，该 Agent 可在到期前提交上方这一次操作。');
    const info = await dialog.innerText();
    for (const value of ['Demo','Test device',fixture.profile,fixture.input.Body,fixture.request_id,title,'v7',
      text('Proposed outcome: accept','拟记录为采纳'),text('Expires','有效期至'),text('Record the review decision','记录这条建议的处理决定')]) {
      assert.ok(info.includes(value),value);
    }
    assert.deepEqual(JSON.parse(await dialog.locator('pre').textContent()),{
      target,input:fixture.input,device:fixture.device,agent:fixture.agent,project:fixture.project_id,
    });
    assert.ok(await dialog.evaluate(el => {
      const box = el.getBoundingClientRect();
      return el.scrollWidth <= el.clientWidth && box.left >= 0 && box.right <= innerWidth &&
        document.documentElement.scrollWidth <= innerWidth;
    }));
    if (shots) await dialog.screenshot({path:shots+'/decision-'+(mobile?'mobile':'desktop')+'.png'});
    await dismiss();
    assert.deepEqual(writes,[]);

    await open();
    const declined = id;
    if (mobile) await decline.tap();
    else {
      await close.focus();
      await page.keyboard.press('Tab');
      assert.ok(await focused(decline));
      await page.keyboard.press('Enter');
    }
    await status('Declined.','已拒绝。');
    assert.ok(await focused(close));
    assert.deepEqual(writes,[{id:declined,approve:false}]);
    await page.reload();
    await readOnly('Declined.','已拒绝。');

    unavailable = true;
    await open();
    await status('Request unavailable. Check the link or sign in again.','请求不可用，请核对链接或重新登录。');
    assert.equal(await dialog.getByRole('button').count(),1);
    unavailable = false;
    await page.reload();
    await allow.waitFor();
    loseReceipt = true;
    if (mobile) await allow.tap();
    else {
      await decline.focus();
      await page.keyboard.press('Tab');
      assert.ok(await focused(allow));
      await page.keyboard.press('Space');
    }
    await dialog.locator('button:disabled').nth(1).waitFor();
    assert.ok(await allow.isDisabled() && await decline.isDisabled());
    release();
    await status('Result unknown. Reload to check.','结果待核实，请刷新查看。');
    assert.ok(await focused(close));
    assert.ok(await allow.isDisabled() && await decline.isDisabled());
    await page.reload();
    await readOnly('Approved. Return to the original conversation to continue.','已批准，尚未执行。请回原对话继续。');
    assert.deepEqual(writes,[{id:declined,approve:false},{id,approve:true}]);

    await open({approved:true,expired:true});
    await readOnly('Expired.','已过期。');
    await open({approved:true,expired:true,applied:true});
    await readOnly('Applied.','已执行。');
    await open({active:false});
    await readOnly('Access unavailable. Check device access.', '当前授权不可用，请核对设备授权。');
    await open({operation:'calendar.personal.notify',
      target:{title:'<external reminder>',channel:'Messenger',version:12,scheduled_at:fixture.expires,zone:'UTC'},
      expires:'2090-02-01T09:50:01Z'});
    assert.ok((await dialog.innerText()).includes('<external reminder>'));
    assert.ok((await dialog.innerText()).includes('Messenger'));
    assert.equal(await dialog.locator('pre').isVisible(),false);
    await readOnly('Expired.', '已过期。');
    assert.equal(writes.length,2);
  } finally {
    release();
    await page.unroute(match,intercept);
    await page.goto(url);
    await page.getByText(text('This browser','当前浏览器'),{exact:false}).waitFor();
  }
}

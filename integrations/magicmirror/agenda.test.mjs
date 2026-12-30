import test from 'node:test';
import assert from 'node:assert/strict';
import vm from 'node:vm';
import fs from 'node:fs';

const code = fs.readFileSync(new URL('./MMM-WuModeAgenda/node_helper.js',import.meta.url),'utf8');

test('only read the configured HTTPS feed and send display fields to the mirror',async()=>{
  const token='cal_'+'a'.repeat(43);
  const module={};
  let calls=0,display;
  const env={WUMODE_AGENDA_URL:'https://core.test/feeds/agenda',WUMODE_AGENDA_TOKEN_FILE:'fixture'};
  vm.runInNewContext(code,{module,process:{env},URL,AbortSignal,
    require: name=>name==='node_helper'?{create:x=>x}:{readFile:async()=>token},
    fetch:async(url,options)=>{
      calls++;
      assert.equal(options.headers.Authorization,'Bearer '+token);
      assert.equal(options.redirect,'error');
      assert.equal(url.href,env.WUMODE_AGENDA_URL);
      const event={Title:'Calendar fixture',Zone:'Europe/London',Start:'2099-01-03',AllDay:true,Status:'pending',UID:'private'};
      return {ok:true,json:async()=>({events:[event,{...event,Status:'skipped'},{...event,Status:'completed'}]})};
    }});
  const helper=module.exports;
  helper.sendSocketNotification=(_,payload)=>{display=payload;};
  await helper.socketNotificationReceived('WRITE');
  assert.equal(calls,0);
  await helper.socketNotificationReceived('WUMODE_READ');
  assert.deepEqual(JSON.parse(JSON.stringify(display)),{events:[{title:'Calendar fixture',when:'2099-01-03'}]});
  env.WUMODE_AGENDA_URL='http://core.test/feeds/agenda';
  await helper.socketNotificationReceived('WUMODE_READ');
  assert.equal(display.failed,true);
  assert.equal(calls,1);
});

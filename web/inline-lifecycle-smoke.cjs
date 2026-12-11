// Real loopback processes and a disposable config. No router, credentials or subscription are used.
// MIRU_TEST_BINARY=/absolute/path/to/miru MIRU_TEST_MIHOMO=/absolute/path/to/mihomo node web/inline-lifecycle-smoke.cjs
const { chromium }=require('playwright');
const assert=require('node:assert/strict');
const fs=require('node:fs/promises'), net=require('node:net'), os=require('node:os'), path=require('node:path');
const {spawn}=require('node:child_process');
const {setTimeout:sleep}=require('node:timers/promises');
const trace=(...args)=>{if(process.env.MIRU_TEST_TRACE)console.log(...args);};
const miru=process.env.MIRU_TEST_BINARY, core=process.env.MIRU_TEST_MIHOMO;
if(!miru||!core) throw new Error('Provide MIRU_TEST_BINARY and MIRU_TEST_MIHOMO (v1.19.1 or later)');
async function port(){const s=net.createServer();await new Promise(r=>s.listen(0,'127.0.0.1',r));const n=s.address().port;await new Promise(r=>s.close(r));return n;}
async function ready(base){for(let i=0;i<80;i++){try{if((await fetch(base,{signal:AbortSignal.timeout(600)})).ok)return;}catch{}await sleep(50);}throw new Error('Fixture process did not start');}
async function stop(p){if(!p||p.exitCode!==null||p.signalCode)return;const done=new Promise(r=>p.once('exit',r));p.kill();const timer=setTimeout(()=>p.kill('SIGKILL'),3000);try{await done;}finally{clearTimeout(timer);}}
(async()=>{
 const dir=await fs.mkdtemp(path.join(os.tmpdir(),'miru-inline-'));let browser,server,controller;
 try {
  const cport=await port(), cbase='http://127.0.0.1:'+cport, config=path.join(dir,'config.yaml');
  await fs.writeFile(config,`mode: rule\ngeo-auto-update: false\nlog-level: silent\nexternal-controller: 127.0.0.1:${cport}\nrules:\n  - DOMAIN,anchor.example,DIRECT\n  - MATCH,DIRECT\n`);
  controller=spawn(core,['-d',dir,'-f',config],{stdio:process.env.MIRU_TEST_TRACE?'inherit':'ignore'});await ready(cbase+'/version');
  const mport=await port(),base='http://127.0.0.1:'+mport;
  server=spawn(miru,['-bind','127.0.0.1','-port',String(mport),'-config',config,'-rules-dir',path.join(dir,'rules'),'-mihomo-api',cbase,'-github-proxy','http://127.0.0.1:9'],{env:{...process.env,MIRU_PASSWORD:'fixture-only',MIRU_NO_AUTH:'false'},stdio:process.env.MIRU_TEST_TRACE?'inherit':'ignore'});await ready(base+'/healthz');
  browser=await chromium.launch({headless:true,args:['--no-sandbox']});const page=await browser.newPage({httpCredentials:{username:'miru',password:'fixture-only'}});page.setDefaultTimeout(7500);if(process.env.MIRU_TEST_TRACE){page.on('request',r=>trace('REQ',r.method(),r.url()));page.on('response',r=>trace('RES',r.status(),r.url()));page.on('pageerror',console.error);}
  await page.addInitScript(()=>{window.tailwind={config:{}};});await page.route('**/*',r=>r.request().url().startsWith(base+'/')?r.continue():r.abort());await page.goto(base);await page.addStyleTag({content:'.hidden{display:none!important}'});
  const row=page.locator('tr').filter({has:page.getByText('personal',{exact:true})});
  const write=async(method,expected,action)=>{const wait=page.waitForResponse(r=>r.url().includes('/api/inline-rulesets')&&r.request().method()===method);await action();const rr=await wait;trace('WRITE',method,rr.status());if(rr.status()!==expected)throw new Error(`${method}: HTTP ${rr.status()}, expected ${expected}: ${await rr.text()}`);assert.ok(rr.request().headers()['if-match']);trace('WRITE verified',method);};
  const save=(method,expected=200)=>write(method,expected,()=>page.locator('#inline-save').click());
  const readRules=async()=>page.evaluate(async()=>await(await fetch('/api/local',{signal:AbortSignal.timeout(6000)})).json());
  const edit=async()=>{await row.getByRole('button',{name:'Manage inline'}).click();await page.locator('#inline-save:enabled').waitFor();};
  await page.getByRole('button',{name:/^Rulesets/}).click();await page.getByRole('button',{name:'New inline ruleset'}).click();
  await page.locator('#inline-name').fill('personal');await page.locator('#inline-payload').fill('DOMAIN,one.example\nDOMAIN,bad.example,DIRECT');await save('POST',400);await page.locator('#inline-issue').getByText(/line 2/).waitFor();
  await page.locator('#inline-payload').fill('DOMAIN,one.example\nDOMAIN,two.example');await page.locator('#inline-enabled').check();await page.locator('#inline-target').selectOption('REJECT');await page.locator('#inline-position').selectOption('0');await page.locator('#inline-quic').check();await save('POST');await row.getByText('REJECT',{exact:true}).waitFor();
  const block='AND,((RULE-SET,personal),(NETWORK,udp),(DST-PORT,443)),REJECT';let local=await readRules();assert.deepEqual(local.rules.slice(0,3),[block,'RULE-SET,personal,REJECT','DOMAIN,anchor.example,DIRECT']);
  await row.getByRole('button',{name:'View',exact:true}).click();await page.getByText('DOMAIN,one.example\nDOMAIN,two.example',{exact:true}).waitFor();await page.getByRole('button',{name:'Close preview'}).click();
  await edit();await page.locator('#inline-enabled').uncheck();await save('PUT');await row.getByText('Not routed').waitFor();assert.deepEqual((await readRules()).rules,['DOMAIN,anchor.example,DIRECT','MATCH,DIRECT']);
  await edit();assert.equal(await page.locator('#inline-payload').inputValue(),'DOMAIN,one.example\nDOMAIN,two.example');await page.locator('#inline-payload').fill('DOMAIN,three.example');await fs.appendFile(config,'\n# external fixture edit\n');await save('PUT',409);await page.getByText(/Configuration changed.*repeat your edit/i).first().waitFor();
  await edit();assert.equal(await page.locator('#inline-payload').inputValue(),'DOMAIN,one.example\nDOMAIN,two.example');await page.locator('#inline-payload').fill('DOMAIN,three.example');await page.locator('#inline-enabled').check();await page.locator('#inline-target').selectOption('DIRECT');await page.locator('#inline-position').selectOption('1');await save('PUT');await row.getByText('DIRECT',{exact:true}).waitFor();assert.deepEqual((await readRules()).rules,['DOMAIN,anchor.example,DIRECT','RULE-SET,personal,DIRECT','MATCH,DIRECT']);
  const rp=(await(await fetch(cbase+'/providers/rules')).json()).providers.personal;assert.equal(rp.ruleCount,1);assert.deepEqual(rp.payload,['DOMAIN,three.example']);
  // The generic Routes row editor must also recognize an inline source: it
  // changes just the selected scalar and offers no path/URL/format editor.
  await page.getByRole('button',{name:/^Routes/}).click();await page.locator('[data-edit-route="1"]').click();
  assert.equal(await page.locator('#modal-edit-url, #modal-edit-format').count(),0);await page.locator('#modal-edit-group').selectOption('REJECT');
  const exactSave=page.waitForResponse(r=>r.url().endsWith('/api/rules')&&r.request().method()==='PUT');await page.locator('#modal-edit-save').click();assert.equal((await exactSave).status(),200);
  assert.equal((await readRules()).rules[1],'RULE-SET,personal,REJECT');await page.getByRole('button',{name:/^Rulesets/}).click();
  await edit();await page.locator('#inline-delete').click();await write('DELETE',200,()=>page.locator('#inline-delete-confirm').click());await row.waitFor({state:'detached'});assert.deepEqual((await readRules()).rules,['DOMAIN,anchor.example,DIRECT','MATCH,DIRECT']);assert.equal((await(await fetch(cbase+'/providers/rules')).json()).providers.personal,undefined);
  console.log('Real browser + Miru + Mihomo: create, invalid line, preview, route/QUIC, disable, conflict, retarget/move and deletion passed');
 } catch(err){trace(err);throw err;} finally { if(browser)await browser.close();await stop(server);await stop(controller);await fs.rm(dir,{recursive:true,force:true}); }
})().catch(err=>{console.error(err);process.exitCode=1;});

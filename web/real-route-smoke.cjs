// Optional host integration: build Miru with scripts/build.sh native (bundled UI),
// then MIRU_BIN=./miru MIHOMO_BIN=/path/to/mihomo node web/real-route-smoke.cjs.
// Only loopback listeners and a disposable
// config are used. No subscription, catalog, geodata or router is needed.
const {chromium} = require('playwright');
const assert = require('node:assert/strict');
const fs = require('node:fs/promises');
const net = require('node:net');
const path = require('node:path');
const os = require('node:os');
const {spawn} = require('node:child_process');
const {once} = require('node:events');
const {setTimeout: delay} = require('node:timers/promises');

async function ports() {
  const sockets = [net.createServer(), net.createServer()];
  try {
    await Promise.all(sockets.map(server => new Promise((ok,fail) => server.once('error',fail).listen(0,'127.0.0.1',ok))));
    return sockets.map(s => s.address().port);
  } finally { await Promise.all(sockets.filter(s=>s.listening).map(s=>new Promise(r=>s.close(r)))); }
}

async function main() {
  if (!process.env.MIRU_BIN || !process.env.MIHOMO_BIN) throw Error('Set MIRU_BIN and MIHOMO_BIN to your test executables');
  const dir = await fs.mkdtemp(path.join(os.tmpdir(),'miru-exact-route-'));
  const children = [];
  let browser, log = '';
  const run = (binary,args) => {
    const child = spawn(path.resolve(binary),args,{cwd:dir,stdio:['ignore','pipe','pipe']});
    const add = chunk=>{ log = (log+chunk.toString()).slice(-8192); };
    child.stdout.on('data',add); child.stderr.on('data',add);
    child.on('error',e=>add(String(e)));
    children.push(child);
  };
  const ready = async url => {
    for(let i=0;i<80;i++) {
      if(children.some(c=>c.exitCode!==null)) break;
      try { if((await fetch(url,{signal:AbortSignal.timeout(650)})).ok) return; } catch {}
      await delay(80);
    }
    throw Error('Fixture was not ready at '+url+': '+log);
  };
  try {
    const [mi,ui] = await ports();
    const ctl = 'http://127.0.0.1:'+mi, base = 'http://127.0.0.1:'+ui;
    const cfg = path.join(dir,'config.yaml'), rulesDir = path.join(dir,'rules');
    await fs.mkdir(rulesDir);
    await fs.writeFile(path.join(rulesDir,'sample.txt'),'IP-CIDR,192.0.2.0/24\n');
    await fs.writeFile(path.join(rulesDir,'sample.yaml'), "payload: ['+.example.test']\n");
    await fs.copyFile(path.join(__dirname,'..','internal','mrs','testdata','domain.mrs'),path.join(rulesDir,'sample.mrs'));
    const before = ['RULE-SET,Shared,Office,src','DOMAIN,local.example,DIRECT','RULE-SET,Shared,DIRECT,no-resolve,src','MATCH,DIRECT'];
    await fs.writeFile(cfg,[
      'external-controller: "127.0.0.1:'+mi+'"','allow-lan: false','mode: rule','log-level: info','ipv6: false','dns: {enable: false}',
      'proxy-groups: [{name: Office, type: select, proxies: [DIRECT]}]',
      'rule-providers:',
      '  Shared: {type: file, behavior: classical, format: text, path: ./rules/sample.txt}',
      '  DomainYaml: {type: file, behavior: domain, format: yaml, path: ./rules/sample.yaml}',
      '  DomainMrs: {type: file, behavior: domain, format: mrs, path: ./rules/sample.mrs}',
      'rules:',...before.map(r=>'  - '+r),''
    ].join('\n'));
    run(process.env.MIHOMO_BIN,['-d',dir,'-f',cfg]);
    await ready(ctl+'/version');
    const reports = (await (await fetch(ctl+'/providers/rules')).json()).providers;
    for (const [name,format] of [['DomainYaml','yaml'],['DomainMrs','mrs'],['Shared','text']]) {
      assert.ok([format,format+'rule'].includes(String(reports[name]?.format).toLowerCase()), 'unexpected controller wire format for '+name);
    }
    run(process.env.MIRU_BIN,['-bind','127.0.0.1','-port',String(ui),'-no-auth','-config',cfg,'-rules-dir',rulesDir,'-mihomo-api',ctl,'-github-proxy','none']);
    await ready(base+'/healthz');
    browser=await chromium.launch({headless:true,args:['--no-sandbox']});
    const page=await browser.newPage();
    page.setDefaultTimeout(7500);
    const errors=[];
    page.on('pageerror',e=>errors.push(String(e)));
    await page.route('**/*', route => {
      const url = new URL(route.request().url());
      if(url.origin!==base) return route.abort();
      if(url.pathname==='/api/catalog') return route.fulfill({json:{items:[],count:0,catalog_id:'fixture'}});
      return route.continue();
    });
    await page.goto(base);
    await page.locator('[data-edit-route="2"]').click();
    assert.equal(await page.locator('#modal-edit-group').inputValue(),'DIRECT');
    assert.equal(await page.locator('#modal-edit-no-resolve').isChecked(),true);
    await page.locator('#modal-edit-group').selectOption('REJECT');
    await page.locator('#modal-edit-no-resolve').uncheck();
    await page.locator('#modal-edit-position').selectOption('0');
    const reply=page.waitForResponse(r=>r.url()===base+'/api/rules'&&r.request().method()==='PUT');
    await page.locator('#modal-edit-save').click();
    const response=await reply;
    if(!response.ok()) throw Error((await response.text())+'\nfixture provider: '+JSON.stringify(await (await fetch(ctl+'/providers/rules')).json())+'\n'+log);
    await page.locator('#modal-container').waitFor({state:'hidden'});
    const saved=(await (await fetch(base+'/api/local')).json()).rules;
    assert.deepEqual(saved,['RULE-SET,Shared,REJECT,src',before[0],before[1],before[3]]);
    const active=(await (await fetch(ctl+'/rules')).json()).rules;
    assert.deepEqual(active.filter(r=>r.payload==='Shared').map(r=>r.proxy),['REJECT','Office']);
    assert.deepEqual(errors,[]);
    const version=(await (await fetch(ctl+'/version')).json()).version;
    console.log('Real standalone '+version+': browser moved only row #3, toggled classical no-resolve, retained src; controller confirmed both destinations.');
  } finally {
    if(browser) await browser.close();
    await Promise.all(children.reverse().map(async child=>{
      if(!child.pid || child.exitCode!==null || child.signalCode!==null) return;
      const end=once(child,'exit'); child.kill(); await end;
    }));
    await fs.rm(dir,{recursive:true,force:true});
  }
}
main().catch(e=>{ console.error(e); process.exitCode=1; });

const assert = require('node:assert/strict');
const fs = require('node:fs/promises');
const http = require('node:http');
const path = require('node:path');
const os = require('node:os');
const {spawn} = require('node:child_process');
const { chromium, firefox } = require('playwright');

(async () => {
  const fixtures = path.resolve('internal/mrs/testdata');
  const source = process.env.MIRU_MRS_FIXTURE || path.join(fixtures,'memory/domains-73000.mrs');
  const total = Number(process.env.MIRU_MRS_COUNT || '73000');
  const search = process.env.MIRU_MRS_QUERY || 'definitely-no-such-entry';
  const matches = Number(process.env.MIRU_MRS_MATCHED || '0');
  // Caller may use the checked-in Web UI as-is; external fonts/Tailwind are blocked.
  const html = await fs.readFile('web/index.html');
  let rawRequests = 0, legacyRequests = 0;
  let abortOnLoad = false, begun, closed;
  const server = http.createServer(async (req,res) => {
    try {
      if (req.url === '/') { res.setHeader('content-type','text/html'); return res.end(html); }
      if (req.url.startsWith('/assets/mrs/')) {
        const name = path.basename(req.url);
        if (!['worker.js','wasm_exec.js','decoder.wasm'].includes(name)) { res.writeHead(404); return res.end(); }
        if (name.endsWith('.wasm')) {
          res.setHeader('content-type','application/wasm');
          res.setHeader('content-encoding','gzip');
          return res.end(await fs.readFile('web/mrs-assets/decoder.wasm.gz'));
        }
        res.setHeader('content-type','text/javascript');
        return res.end(await fs.readFile('web/mrs-assets/'+name));
      }
      if(req.url === '/api/rules/preview/mrs') {
        rawRequests++;
        assert.equal(req.method,'POST');
        assert.equal(req.headers.origin,'http://127.0.0.1:'+server.address().port);
        let b=''; for await (const chunk of req) b+=chunk;
        assert.equal(JSON.parse(b).provider,'fixture');
        res.setHeader('X-Miru-MRS-Source','local');
        res.setHeader('content-type','application/octet-stream');
        if (abortOnLoad) { begun();res.on('close',closed);res.write(Buffer.from('MRS\x01'));return; }
        return res.end(await fs.readFile(source));
      }
      if(req.url.startsWith('/api/rules/preview')) { legacyRequests++;res.writeHead(500);return res.end('unexpected legacy server decode'); }
      res.setHeader('content-type','application/json');return res.end('{}');
    }catch(error){res.writeHead(500);res.end(String(error));}
  });
  await new Promise(resolve=>server.listen(0,'127.0.0.1',resolve));
  let base='http://127.0.0.1:'+server.address().port;
  const real=process.env.MIRU_BIN;
  let realProc, work;
  const credentials={username:'miru',password:'mrs-smoke-local-test-password'};
  if(real) {
    work=await fs.mkdtemp(path.join(os.tmpdir(),'miru-browser-smoke-'));
    const ruleDir=path.join(work,'rules');
    await fs.mkdir(ruleDir);
    await fs.copyFile(source,path.join(ruleDir,'fixture.mrs'));
    await fs.writeFile(path.join(work,'config.yaml'),[
      'rule-providers:','  fixture:','    type: file',
      '    behavior: '+(process.env.MIRU_MRS_BEHAVIOR||'domain'),'    format: mrs',
      '    path: ./rules/fixture.mrs','rules:','  - MATCH,DIRECT',''
    ].join('\n'));
    const port=new URL(base).port;
    await new Promise(resolve=>server.close(resolve));
    realProc=spawn(path.resolve(real),['-mode','standalone','-config',path.join(work,'config.yaml'),'-rules-dir',ruleDir,
      '-bind','127.0.0.1','-port',port,'-github-proxy','none','-mihomo-api','http://127.0.0.1:1'],
      {env:{PATH:process.env.PATH,HOME:work,MIRU_PASSWORD:credentials.password},stdio:'ignore'});
    realProc.on('error',error=>console.error(error));
  }
  const engine=process.env.MIRU_BROWSER==='firefox'?firefox:chromium;
  let browser;
  try {
    browser=await engine.launch({headless:true});
    if(real) {
      let ready=false;
      for(let i=0;i<80;i++) {
        if(await fetch(base+'/healthz').then(r=>r.ok,()=>false)) {ready=true;break;}
        await new Promise(resolve=>setTimeout(resolve,100));
      }
      assert.ok(ready,'test binary did not become ready');
    }
    const page=await browser.newPage({acceptDownloads:true,...(real?{httpCredentials:credentials}:{})});
    if(real) page.on('request',req=>{
      const url=new URL(req.url());
      if(url.pathname==='/api/rules/preview/mrs') rawRequests++;
      else if(url.pathname.startsWith('/api/rules/preview'))legacyRequests++;
    });
    if(process.env.MIRU_MRS_DEBUG) {
      page.on('console',m=>console.log('browser',m.type(),m.text()));
      page.on('pageerror',e=>console.log('browser page error',e.message));
      page.on('worker',()=>console.log('browser created worker'));
      page.on('response',r=>{if(/preview|assets\/mrs/.test(r.url()))console.log('resp',r.status(),r.url());});
      page.on('requestfailed',r=>console.log('request failed',r.failure()?.errorText,r.url()));
    }
    await page.route('**/*',r=>r.request().url().startsWith(base) ? r.continue() : r.abort());
    await page.goto(base);
    // Browser-level entry point used by installed and catalog buttons.
    await page.evaluate(()=>{openPreviewModal({provider:'fixture'},'Fixture');});
    await page.waitForFunction(t=>{
      const summary=document.querySelector('#preview-summary')?.textContent;
      const status=document.querySelector('#preview-status')?.textContent;
      return summary?.includes(t.toLocaleString())||status?.includes('Failed to load')||status?.includes('Selection is stale');
    },total);
    assert.ok((await page.locator('#preview-summary').textContent()).includes(total.toLocaleString()),await page.locator('#preview-status').textContent());
    assert.match(await page.locator('#preview-summary').textContent(),/file on router/i);
    assert.equal(rawRequests,1);
    const first = await page.locator('#preview-rules-pre').textContent();
    assert.ok(first.length>1);
    await page.locator('#preview-next').click();
    await page.waitForFunction(old=>{const current=document.querySelector('#preview-rules-pre')?.textContent;return current&&current!==old;},first);
    await page.locator('#preview-search').fill(search);
    await page.waitForFunction(n=>n?document.querySelector('#preview-status')?.textContent?.includes(n.toLocaleString()+' matches'):document.querySelector('#preview-status')?.textContent==='No matching rules',matches);
    const mrsEvent=page.waitForEvent('download');
    await page.locator('#preview-mrs-download').click();
    const mrs=await mrsEvent;
    assert.deepEqual(await fs.readFile(await mrs.path()),await fs.readFile(source));
    await page.evaluate(()=>{window.showSaveFilePicker=undefined;});
    const txtEvent=page.waitForEvent('download');
    await page.locator('#preview-download-btn').click();
    const txt=await txtEvent;
    const utf8 = await fs.readFile(await txt.path(),'utf8');
    assert.equal(utf8.split('\n').length-1,total);
    if(process.env.MIRU_MRS_GOLDEN)assert.equal(utf8,await fs.readFile(process.env.MIRU_MRS_GOLDEN,'utf8'));
    assert.equal(rawRequests,1);
    assert.equal(legacyRequests,0);
    await page.locator('#modal-preview-close').click();
    if(!real) {
      abortOnLoad=true;
      const started=new Promise(resolve=>{begun=resolve;});
      const connectionClosed=new Promise(resolve=>{closed=resolve;});
      await page.evaluate(()=>{openPreviewModal({provider:'fixture'},'Fixture');});
      const withTimeout = label => new Promise((_,reject)=>{setTimeout(()=>reject(new Error(label)),8000).unref();});
      await Promise.race([started,withTimeout('MRS stream was not requested')]);
      await page.locator('#modal-preview-close').click();
      await Promise.race([connectionClosed,withTimeout('MRS stream was not cancelled')]);
      assert.equal(legacyRequests,0);

      abortOnLoad=false;
      await page.evaluate(()=>{
        window.testRealWorker=window.Worker;
        window.Worker=undefined;
        openPreviewModal({provider:'fixture'},'Fixture');
      });
      await page.waitForFunction(()=>document.querySelector('#preview-status')?.textContent?.includes('This browser cannot open the MRS'));
      assert.ok(await page.locator('#preview-mrs-download').isVisible());
      assert.equal(legacyRequests,0);
      await page.evaluate(()=>{window.Worker=window.testRealWorker;});
      const beforeLocal=rawRequests;
      await page.locator('#preview-mrs-file').setInputFiles(source);
      await page.waitForFunction(()=>document.querySelector('#preview-summary')?.textContent?.includes('File on this device'));
      assert.equal(rawRequests,beforeLocal);
      assert.equal(legacyRequests,0);
    }
    console.log(`MRS browser fixture passed: ${engine.name()} / ${path.basename(source)} / ${total} rules`);
  } finally {
    await browser?.close();
    if(realProc && realProc.exitCode===null && realProc.signalCode===null) {
      await new Promise(resolve=>{realProc.once('exit',resolve);realProc.kill('SIGTERM');});
    }
    if(work) await fs.rm(work,{recursive:true,force:true});
    server.closeAllConnections();server.close();
  }
})().catch(err=>{console.error(err);process.exitCode=1;});

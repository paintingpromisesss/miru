const {chromium}=require('playwright');
const http=require('node:http');
const fs=require('node:fs');
const assert=require('node:assert/strict');
const html=fs.readFileSync('web/index.html','utf8')
  .replace(/<script src="https:\/\/cdn\.tailwindcss\.com"><\/script>\s*<script>[\s\S]*?<\/script>/,()=>'<script>window.tailwind={config:{}}</script>')
  .replace(/<link[^>]+(?:fonts\.googleapis\.com|fonts\.gstatic\.com)[^>]*>\s*/g,'');
const secretRuleUrl='https://example.org/rule?token=fixture-rule-secret';
const secretProxyUrl='https://example.org/proxy?token=fixture-proxy-secret';
const secretHealthUrl='https://example.org/health?token=fixture-health-secret';
const provider={name:'spotify-domain',type:'http',url_configured:true,url:secretRuleUrl,behavior:'domain',format:'mrs',cache_exists:true,cache_size:123,path:'./ruleset/spotify-domain.mrs'};
const weirdName='sub<span data-miru-fixture>&"\'';
const weirdProvider={name:weirdName,type:'http',url_configured:true,url:secretProxyUrl,path:'./proxy_providers/weird.yaml',interval:3600,filter:'HK|SG',health_check:{enable:true,url_configured:true,url:secretHealthUrl,interval:300,timeout:5000,lazy:true,expected_status:'200/204'}};
let installed=true, routed=true, lastProviderBody=null, lastRuleBody=null, lastAddBody=null, lastDomainBody=null, globalQuic=false;
let lastPreviewBody=null, lastPreviewOrigin='', previewStale=false, previewRequests=0, previewGets=0, probeCount=0;
const previewRows=['+.fixture.example', ...Array.from({length:500},(_,i)=>'page-row-'+i), 'beyond-first-page.example'];
let lastExportBody=null, releaseHeldPreview;
let previewWasHeld; const heldPreviewStarted = new Promise(resolve => { previewWasHeld=resolve; });
let catalogGets=0, catalogRefreshes=0, catalogLegacyFlags=0, lastRefreshOrigin='';
let configRevision='"fixture-1"', conflictDelete=false, conflictingDeletes=0, rejectedRuleRequest=null;
let reloadFailure=false, reloads=0;
const fallback={name:'Ordered fallback',type:'fallback',proxies:['VPN','DIRECT'],use:['subscription','offline'],lazy:true};
const relay={name:'Old chain',type:'relay',proxies:['VPN','unlisted','DIRECT']};
let lastGroupBody=null;
const extraRules=[
 '  AND,((RULE-SET,spotify-domain),\r\n (OR,((NETWORK,udp),(DST-PORT,443)))),DIRECT,src  ',
 'IP-CIDR,192.0.2.0/24,DIRECT,no-resolve,src',
 'DOMAIN,example.org,unknown-target',
 'FUTURE-RULE,one,(two,three),DIRECT',
 'DOMAIN,exact.example.org,DIRECT',
 'DOMAIN-SUFFIX,example.org,DIRECT',
];
const local=()=>({revision:configRevision,rules_positional:true,mode:'nikki',config_path:'/etc/nikki/mixin.yaml',rules_dir:'/etc/nikki/run/ruleset',rules:[...(routed?['RULE-SET,spotify-domain,VPN-NON-RU']:[]),...extraRules,'MATCH,DIRECT'],rule_providers:installed?[provider]:[],proxy_group_entries:[{name:'VPN-NON-RU',type:'url-test',include_all_proxies:true},fallback,relay],proxy_groups:['VPN-NON-RU','DIRECT','REJECT'],routing_targets:['VPN-NON-RU','DIRECT','REJECT'],discovered_proxies:['DIRECT','REJECT','VPN'],proxy_providers:[weirdProvider,{name:'subscription',type:'http',url_configured:true}],disk_files:[{name:'spotify-domain.mrs',size:123}],global_quic_blocked:globalQuic,mihomo_status:{alive:true,version:'v1.19.32'}});
const catalog=()=>({items:[{id:'g1.item',name:provider.name,category:'tachyon',path:'spotify-domain.mrs',behavior:'domain',format:'mrs',registered:installed,provider_name:installed?provider.name:'',applied:routed,applied_name:routed?provider.name:'',downloaded:installed,disk_size:123,comparison:"unknown",rule_count:25}],count:1,catalog_id:'default',loaded_at:'2026-12-03 12:00:00',warning:''});
const auth='Basic '+Buffer.from('miru:test').toString('base64');
const server=http.createServer((req,res)=>{
 const url=new URL(req.url,'http://localhost');
 const p=url.pathname;
 if(req.headers.authorization!==auth){res.statusCode=401;res.setHeader('WWW-Authenticate','Basic realm="miru"');return res.end('{"error":"unauthorized"}');}
 if(p==='/'){res.setHeader('Content-Type','text/html');return res.end(html);}
 res.setHeader('Content-Type','application/json');
 if(p==='/api/local')return res.end(JSON.stringify(local()));
 if(p==='/api/catalog'){
   if(req.method!=='GET'&&req.method!=='HEAD'){res.statusCode=405;return res.end('{"error":"GET only"}');}
   catalogGets++;
   if(url.searchParams.has('action')||url.searchParams.has('refresh'))catalogLegacyFlags++;
   return res.end(JSON.stringify(catalog()));
 }
 if(p==='/api/catalog/refresh'){
   if(req.method!=='POST'){res.statusCode=405;return res.end('{"error":"POST only"}');}
   catalogRefreshes++;lastRefreshOrigin=req.headers.origin||'';
   return res.end(JSON.stringify(catalog()));
 }
 if(p==='/api/mihomo/status')return res.end(JSON.stringify(local().mihomo_status));
 if(p==='/api/operations/fixture-operation') return res.end(JSON.stringify({operation:{id:'fixture-operation',method:'nikki_restart',reason:'manual_request',stage:'complete',status:'failed',elapsed_ms:24,providers:'unconfirmed',fallback:'not_needed',rollback:'not_needed',first_failure:{stage:'providers',code:'provider_unready'},events:[{event:'stage_end',stage:'controller',duration_ms:3},{event:'failure',stage:'providers',value:'provider_unready'}]}}));
 if(p==='/api/reload'&&req.method==='POST'){
   reloads++;
   res.setHeader('X-Miru-Operation','fixture-operation');
   res.setHeader('X-Miru-Saved','yes');res.setHeader('X-Miru-Core','confirmed');res.setHeader('X-Miru-Providers',reloadFailure?'unconfirmed':'ready');
   if(reloadFailure){res.statusCode=502;return res.end(JSON.stringify({error:'Mihomo reload failed: apply unconfirmed: Mihomo could not confirm provider state for rules/"spotify-domain"'}));}
   return res.end('{"status":"ok","message":"Mihomo configuration reloaded successfully"}');
 }
 if(p==='/api/raw-rules'&&req.method==='DELETE'){
   if(conflictDelete){
     conflictingDeletes++;
     rejectedRuleRequest={revision:req.headers['if-match'],rule:req.headers['x-miru-expected-rule']};
     res.statusCode=409;
     res.setHeader('X-Miru-Conflict','revision');
     return res.end('{"error":"stale rule"}');
   }
   routed=false;return res.end('{"status":"ok"}');}
 if(p==='/api/domains'&&req.method==='POST'){
   let body='';req.on('data',c=>body+=c);req.on('end',()=>{lastDomainBody=JSON.parse(body);res.end('{"status":"ok"}');});return;
 }
 if(p==='/api/rules/preview/mrs'){probeCount++;res.statusCode=probeCount===1?502:415;return res.end(probeCount===1?'{"code":"raw_framing_unsupported"}':'{"error":"not MRS"}');}
 if(p==='/api/rules/preview/export'){
   assert.equal(req.method,'POST');
   assert.equal(req.headers['x-miru-preview-client'],'no-mrs');
   let body='';req.on('data',c=>body+=c);req.on('end',()=>{
     lastExportBody=JSON.parse(body);
     res.setHeader('Content-Type','text/plain; charset=utf-8');
     res.setHeader('Content-Disposition','attachment; filename="miru-rules.txt"');
     res.end(previewRows.join('\n')+'\n');
   });return;
 }
 if(p==='/api/rules/preview'){
   if(req.method!=='POST'){previewGets++;res.statusCode=405;return res.end('{"error":"POST only"}');}
   assert.equal(req.headers['x-miru-preview-client'],'no-mrs');
   let body='';req.on('data',c=>body+=c);req.on('end',()=>{
     lastPreviewBody=JSON.parse(body);lastPreviewOrigin=req.headers.origin||'';previewRequests++;
     if(lastPreviewBody.search==='hold-request') {
       releaseHeldPreview=()=>res.end(JSON.stringify({name:'old',rules:['late rule'],count:1,matched:1,offset:0,limit:500,version:'v'.repeat(64)}));
       previewWasHeld();return;
     }
     if(previewStale){previewStale=false;res.statusCode=409;return res.end('{"error":"Catalog selection is stale; reload the catalog"}');}
     const rows=previewRows.filter(line=>line.toLowerCase().includes((lastPreviewBody.search||'').toLowerCase()));
     const offset=lastPreviewBody.offset||0,limit=500;
     res.end(JSON.stringify({name:lastPreviewBody.provider||'spotify-domain',source:lastPreviewBody.provider?'local':'remote',type:'domain',count:previewRows.length,matched:rows.length,version:'v'.repeat(64),offset,limit,rules:rows.slice(offset,offset+limit)}));
   });return;
 }
 if(p==='/api/rules'&&req.method==='POST'){
   let body='';req.on('data',c=>body+=c);req.on('end',()=>{lastAddBody=JSON.parse(body);installed=true;routed=true;res.end('{"status":"ok"}');});return;
 }
 if(p==='/api/rules'&&req.method==='PUT'){
   let body='';req.on('data',c=>body+=c);req.on('end',()=>{lastRuleBody=JSON.parse(body);installed=true;routed=true;res.end('{"status":"ok"}');});return;
 }
 if(p==='/api/rules'&&req.method==='DELETE'){installed=false;routed=false;return res.end('{"status":"ok"}');}
 if(p==='/api/quic/global'&&req.method==='POST'){
   let body='';req.on('data',c=>body+=c);req.on('end',()=>{globalQuic=!!JSON.parse(body).enabled;res.end(JSON.stringify({status:'ok',global_quic_blocked:globalQuic}));});return;
 }
 if(p==='/api/proxy-groups'&&req.method==='PUT'){let body='';req.on('data',c=>body+=c);req.on('end',()=>{lastGroupBody=JSON.parse(body);const {old_name,...patch}=lastGroupBody;const group=[fallback,relay].find(g=>g.name===old_name);if(!group){res.statusCode=400;return res.end('{"error":"unknown test group"}');}Object.assign(group,patch);res.end('{"status":"ok"}');});return;}
 if(p==='/api/proxy-providers'&&(req.method==='PUT'||req.method==='POST')){let body='';req.on('data',c=>body+=c);req.on('end',()=>{try{lastProviderBody=JSON.parse(body);}catch{}res.end('{"status":"ok"}');});return;}
 res.statusCode=404;res.end('{"error":"unexpected request"}');
});
(async()=>{
 await new Promise(r=>server.listen(0,'127.0.0.1',r));
 let browser;
 try{
 browser=await chromium.launch({headless:true,args:['--no-sandbox']});
 const base='http://127.0.0.1:'+server.address().port;
 const context=await browser.newContext({viewport:{width:1440,height:900},httpCredentials:{username:'miru',password:'test'}});
 const page=await context.newPage();
 const errors=[];const external=[];page.on('pageerror',e=>errors.push(e.message));
 await page.route('**/*',route=>{if(route.request().url().startsWith(base))return route.continue();external.push(route.request().url());return route.abort();});
 await page.goto(base);
 await page.getByRole('heading',{name:'Routes',exact:true}).waitFor();
 await page.locator('tbody').getByText('spotify-domain',{exact:true}).waitFor();
 const text=await page.locator('body').innerText();
 for(const secret of ['fixture-rule-secret','fixture-proxy-secret','fixture-health-secret'])assert.equal(text.includes(secret),false);
 let previewResponse=page.waitForResponse(r=>r.url().endsWith('/api/rules/preview')&&r.request().method()==='POST');
 await page.locator('[data-route-preview="spotify-domain"]').click();
 assert.equal((await previewResponse).status(),200);
 assert.deepEqual(lastPreviewBody,{provider:'spotify-domain'});
 assert.equal(lastPreviewOrigin,base);
 await page.getByText('+.fixture.example').waitFor();
 assert.equal((await page.locator('#preview-rules-pre').textContent()).split('\n').length,500);
 await page.locator('#preview-next').click();
 await page.waitForFunction(()=>document.querySelector('#preview-rules-pre')?.textContent.endsWith('beyond-first-page.example'));
 assert.equal(lastPreviewBody.version,'v'.repeat(64));
 await page.locator('#preview-search').fill('beyond-first-page');
 await page.getByText('beyond-first-page.example',{exact:true}).waitFor();
 assert.equal(lastPreviewBody.search,'beyond-first-page');
 assert.equal(await page.locator('#preview-next').isDisabled(),true);
 await page.evaluate(()=>Object.defineProperty(window,'showSaveFilePicker',{configurable:true,value:undefined}));
 const downloadPromise=page.waitForEvent('download');
 await page.locator('#preview-download-btn').click();
 const download=await downloadPromise;
 assert.ok(download.suggestedFilename().endsWith('.txt'));
 assert.equal(fs.readFileSync(await download.path(),'utf8'),previewRows.join('\n')+'\n');
 assert.equal(lastExportBody.version,'v'.repeat(64));
 assert.equal(Object.hasOwn(lastExportBody,'search'),false);
 // A response which outlives its dialog must not overwrite the next action.
 const abandoned = page.waitForEvent('requestfailed',{predicate:req=>req.url().endsWith('/api/rules/preview')&&req.postDataJSON()?.search==='hold-request',timeout:8000});
 await page.locator('#preview-search').fill('hold-request');
 await Promise.race([heldPreviewStarted,new Promise((_,reject)=>setTimeout(()=>reject(new Error('held search never reached server')),4000).unref())]);
 await page.locator('#modal-preview-close').click();
 await page.getByRole('button',{name:'Remove route',exact:true}).first().click();
 releaseHeldPreview(); await abandoned;
 assert.equal(await page.locator('#preview-rules-pre').count(),0);
 await page.locator('#modal-del-raw-confirm').click();
 await page.locator('#modal-container').waitFor({state:'hidden'});
 await page.locator('#route-domains').click();
 await page.locator('#custom-domains').fill('notexample.org');
 await page.locator('#custom-position').selectOption('6');
 assert.equal(await page.locator('#custom-warning').isVisible(),false);
 await page.locator('#custom-domains').fill('api.example.org');
 assert.equal(await page.locator('#custom-warning').isVisible(),true);
 assert.match(await page.locator('#custom-warning').innerText(),/DOMAIN-SUFFIX,example\.org,DIRECT/);
 const domainResponse=page.waitForResponse(r=>r.url().endsWith('/api/domains')&&r.request().method()==='POST');
 await page.locator('#custom-save').click();
 assert.equal((await domainResponse).status(),200);
 assert.deepEqual(lastDomainBody,{domains:['api.example.org'],proxy_group:'VPN-NON-RU',exact:false,index:6});
 await page.locator('#modal-container').waitFor({state:'hidden'});
 await page.getByRole('button',{name:/^Rulesets/}).click();
 await page.locator('tbody').getByText('Not routed',{exact:true}).waitFor();
 assert.match(await page.locator('tbody tr').filter({hasText:'spotify-domain'}).innerText(),/Cached.*123 B/);
 await page.getByRole('button',{name:'Browse catalog',exact:true}).click();
 await page.locator('#cat-tbody').getByText('Installed · unused',{exact:true}).waitFor();
 assert.match(await page.locator('#cat-tbody').innerText(),/Version unknown/i);
 const refreshResponse=page.waitForResponse(r=>r.url().includes('/api/catalog/refresh')&&r.request().method()==='POST');
 await page.locator('#cat-refresh-btn').click();
 assert.equal((await refreshResponse).status(),200);
 assert.equal(catalogRefreshes,1);
 assert.equal(lastRefreshOrigin,base);
 assert.equal(catalogLegacyFlags,0);
 await page.locator('#cat-tbody').getByText('Installed · unused',{exact:true}).waitFor();
 previewResponse=page.waitForResponse(r=>r.url().endsWith('/api/rules/preview')&&r.request().method()==='POST');
 await page.locator('#cat-tbody').getByRole('button',{name:'View',exact:true}).click();
 assert.equal((await previewResponse).status(),200);
 assert.deepEqual(lastPreviewBody,{catalog:'default',item:'g1.item'});
 assert.equal(lastPreviewOrigin,base);
 await page.getByText('+.fixture.example').waitFor();
 await page.locator('#modal-preview-close').click();
 previewStale=true;
 const staleResponse=page.waitForResponse(r=>r.url().endsWith('/api/rules/preview')&&r.request().method()==='POST');
 await page.locator('#cat-tbody').getByRole('button',{name:'View',exact:true}).click();
 assert.equal((await staleResponse).status(),409);
 await page.getByText('Selection is stale',{exact:true}).waitFor();
 const getsBeforeReload=catalogGets;
 const previewsBeforeReload=previewRequests;
 const reloadResponse=page.waitForResponse(r=>r.url().includes('/api/catalog')&&r.request().method()==='GET');
 await page.locator('#preview-reload-catalog').click();
 assert.equal((await reloadResponse).status(),200);
 assert.equal(catalogGets,getsBeforeReload+1);
 assert.equal(previewRequests,previewsBeforeReload);
 await page.locator('#modal-container').waitFor({state:'hidden'});
 await page.locator('#cat-tbody').getByRole('button',{name:'Route',exact:true}).click();
 assert.equal(await page.locator('#modal-url').count(),0);
 await page.locator('#modal-group').selectOption('VPN-NON-RU');
 await page.locator('#modal-add-position').selectOption('0');
 const addResponse=page.waitForResponse(r=>r.url().endsWith('/api/rules')&&r.request().method()==='POST');
 await page.locator('#modal-submit-btn').click();
 assert.equal((await addResponse).status(),200);
 assert.equal(lastAddBody.catalog,'default');
 assert.equal(lastAddBody.item,'g1.item');
 assert.equal(lastAddBody.index,0);
 assert.equal(Object.prototype.hasOwnProperty.call(lastAddBody,'url'),false);
 assert.equal(Object.prototype.hasOwnProperty.call(lastAddBody,'path'),false);
 await page.locator('#modal-container').waitFor({state:'hidden'});
 await page.locator('#cat-tbody').getByText('Route saved',{exact:true}).waitFor();
 await page.getByRole('button',{name:/^Proxy groups/}).click();
 await page.getByText('All subscription nodes',{exact:true}).waitFor();
 const editGroup=async name=>{
   await page.locator('tr').filter({hasText:name}).getByRole('button',{name:'Edit',exact:true}).click();
   await page.locator('#modal-group-save').waitFor();
 };
 const saveGroup=async()=>{
   const response=page.waitForResponse(r=>r.url().endsWith('/api/proxy-groups')&&r.request().method()==='PUT');
   await page.locator('#modal-group-save').click();
   assert.equal((await response).status(),200);
   await page.locator('#modal-container').waitFor({state:'hidden'});
 };
 const listNames=title=>page.getByRole('list',{name:title}).locator('li span').allTextContents();
 await editGroup(fallback.name);
 assert.deepEqual(await listNames('Proxies (proxies)'),['VPN','DIRECT']);
 assert.deepEqual(await listNames('Proxy providers (use)'),['subscription','offline']);
 await saveGroup();
 assert.deepEqual(lastGroupBody,{old_name:fallback.name});
 await editGroup(fallback.name);
 await page.getByRole('button',{name:'Move offline up',exact:true}).click();
 assert.deepEqual(await listNames('Proxy providers (use)'),['offline','subscription']);
 await saveGroup();
 assert.deepEqual(lastGroupBody,{old_name:fallback.name,use:['offline','subscription']});
 await editGroup(fallback.name);
 await page.getByRole('button',{name:'Remove offline',exact:true}).click();
 await page.getByRole('button',{name:'Remove subscription',exact:true}).click();
 await page.getByRole('button',{name:'Move DIRECT up',exact:true}).click();
 await saveGroup();
 assert.deepEqual(lastGroupBody,{old_name:fallback.name,proxies:['DIRECT','VPN'],use:[]});
 await editGroup(fallback.name);
 await page.getByRole('combobox',{name:'Add to Proxies (proxies)',exact:true}).selectOption('REJECT');
 await page.getByRole('combobox',{name:'Add to Proxy providers (use)',exact:true}).selectOption('subscription');
 await saveGroup();
 assert.deepEqual(lastGroupBody,{old_name:fallback.name,proxies:['DIRECT','VPN','REJECT'],use:['subscription']});
 await editGroup(relay.name);
 assert.equal(await page.locator('#modal-group-type').inputValue(),'relay');
 await page.locator('#modal-group-filter').fill('VPN');
 await saveGroup();
 assert.deepEqual(lastGroupBody,{old_name:relay.name,filter:'VPN'});
 assert.deepEqual(relay.proxies,['VPN','unlisted','DIRECT']);
 assert.equal(relay.type,'relay');
 await page.locator('#btn-add-proxy-group').click();
 assert.equal(await page.locator('#modal-group-type option[value="relay"]').count(),0);
 await page.locator('#modal-group-cancel').click();
 await page.locator('#modal-container').waitFor({state:'hidden'});
 await page.getByRole('button',{name:'Advanced',exact:true}).click();
 await page.locator('#btn-toggle-quic').waitFor();
 const providerRow=page.locator('tbody tr').filter({hasText:weirdName});
 await providerRow.getByText(weirdName,{exact:true}).waitFor();
 await providerRow.getByText('URL configured',{exact:true}).waitFor();
 const providerText=await page.locator('body').innerText();
 for(const secret of ['fixture-proxy-secret','fixture-health-secret'])assert.equal(providerText.includes(secret),false);
 assert.equal(await page.locator('[data-miru-fixture]').count(),0);
 await providerRow.getByRole('button',{name:'Edit',exact:true}).click();
 const statusInput=page.locator('#modal-prov-hc-status');
 await statusInput.waitFor();
 assert.equal(await statusInput.getAttribute('type'),'text');
 assert.equal(await statusInput.inputValue(),'200/204');
 assert.equal(await page.locator('#modal-prov-filter').inputValue(),'HK|SG');
 assert.equal(await page.locator('#modal-prov-url').inputValue(),'');
 assert.equal(await page.locator('#modal-prov-hc-url').inputValue(),'');
 let providerResponse=page.waitForResponse(r=>r.url().endsWith('/api/proxy-providers')&&r.request().method()==='PUT');
 await page.locator('#modal-prov-save').click();
 await providerResponse;
 await page.locator('#modal-container').waitFor({state:'hidden'});
 assert.equal(Object.prototype.hasOwnProperty.call(lastProviderBody,'url'),false);
 assert.equal(Object.prototype.hasOwnProperty.call(lastProviderBody.health_check,'url'),false);
 assert.equal(Object.prototype.hasOwnProperty.call(lastProviderBody.health_check,'expected_status'),false);
 assert.equal(Object.prototype.hasOwnProperty.call(lastProviderBody,'filter'),false);
 await providerRow.getByRole('button',{name:'Edit',exact:true}).click();
 await statusInput.waitFor();
 await page.locator('#modal-prov-url').fill('https://example.org/replacement.mrs');
 await page.locator('#modal-prov-hc-url').fill('https://example.org/replacement-hc');
 await statusInput.fill('');
 await page.locator('#modal-prov-filter').fill('');
 providerResponse=page.waitForResponse(r=>r.url().endsWith('/api/proxy-providers')&&r.request().method()==='PUT');
 await page.locator('#modal-prov-save').click();
 await providerResponse;
 await page.locator('#modal-container').waitFor({state:'hidden'});
 assert.equal(lastProviderBody.url,'https://example.org/replacement.mrs');
 assert.equal(lastProviderBody.health_check.url,'https://example.org/replacement-hc');
 assert.equal(lastProviderBody.health_check.expected_status,'');
 assert.equal(lastProviderBody.filter,'');
 await page.getByRole('button',{name:'Add Proxy Provider',exact:true}).click();
 const pathInput=page.locator('#modal-prov-path');
 await pathInput.waitFor();
 assert.equal(await pathInput.inputValue(),'');
 assert.equal(await page.locator('#modal-prov-url').inputValue(),'');
 assert.equal(await page.locator('#modal-prov-hc-url').inputValue(),'');
 await page.locator('#modal-prov-cancel').click();
 await page.locator('#modal-container').waitFor({state:'hidden'});
 const providerSearch=page.locator('#input-provider-search');
 await providerSearch.fill('no-such-provider');
 await page.getByText('No proxy providers matching filter criteria',{exact:true}).waitFor();
 assert.equal(await page.locator('#btn-toggle-quic').isVisible(),true);
 await providerSearch.fill('');
 await providerRow.getByText(weirdName,{exact:true}).waitFor();
 await page.locator('#btn-toggle-quic').click();
 await page.getByText('Block All QUIC: ON',{exact:true}).waitFor();
 await page.getByRole('button',{name:/^Rulesets/}).click();
 await page.getByRole('button',{name:'Installed',exact:true}).click();
 await page.locator('tbody').getByText('spotify-domain',{exact:true}).waitFor();
 const rulesetText=await page.locator('body').innerText();
 assert.equal(rulesetText.includes('fixture-rule-secret'),false);
 previewResponse=page.waitForResponse(r=>r.url().endsWith('/api/rules/preview')&&r.request().method()==='POST');
 await page.locator('tbody').getByRole('button',{name:'View',exact:true}).first().click();
 assert.equal((await previewResponse).status(),200);
 assert.deepEqual(lastPreviewBody,{provider:'spotify-domain'});
 await page.getByText('+.fixture.example').waitFor();
 await page.locator('#modal-preview-close').click();
 await page.locator('[data-edit-rule="spotify-domain"]').click();
 await page.locator('#modal-edit-save').waitFor();
 assert.equal(await page.locator('#modal-edit-quic').isDisabled(),true);
 assert.equal(await page.locator('#modal-edit-url').inputValue(),'');
 await page.locator('#modal-edit-position').selectOption('2');
 const ruleResponse=page.waitForResponse(r=>r.url().endsWith('/api/rules')&&r.request().method()==='PUT');
 await page.locator('#modal-edit-save').click();
 assert.equal((await ruleResponse).status(),200);
 await page.locator('#modal-container').waitFor({state:'hidden'});
 assert.equal(lastRuleBody.index,2);
 assert.equal(Object.prototype.hasOwnProperty.call(lastRuleBody,'block_quic'),false);
 assert.equal(Object.prototype.hasOwnProperty.call(lastRuleBody,'url'),false);
 assert.equal(Object.prototype.hasOwnProperty.call(lastRuleBody,'behavior'),false);
 assert.equal(Object.prototype.hasOwnProperty.call(lastRuleBody,'format'),false);
 await page.getByRole('button',{name:/^Routes/}).click();
 const visualTab=page.getByRole('button',{name:'Visual Builder'});
 const rawTab=page.getByRole('button',{name:'Raw YAML String'});
 const rawInput=page.getByLabel('Exact Rule String');
 const cancelRaw=()=>page.locator('#modal-rule-cancel').click();
 for (const [i, text] of extraRules.slice(0,4).entries()) {
   await page.locator(`[data-edit-raw-rule="${i+1}"]`).click();
   assert.equal(await rawTab.getAttribute('aria-pressed'),'true');
   assert.equal(await rawInput.inputValue(),text.replace(/\r\n/g,'\n'));
   await visualTab.click();
   assert.equal(await rawTab.getAttribute('aria-pressed'),'true');
   assert.equal(await rawInput.inputValue(),text.replace(/\r\n/g,'\n'));
   if(i===0){
     await page.route('**/api/raw-rules',route=>route.fulfill({json:{status:'ok'}}));
     const request=page.waitForRequest(r=>r.url().endsWith('/api/raw-rules')&&r.method()==='PUT');
     await page.locator('#modal-rule-save').click();
     assert.deepEqual((await request).postDataJSON(),{index:1,rule:text});
     await page.locator('#modal-container').waitFor({state:'hidden'});
     await page.unroute('**/api/raw-rules');
   }else await cancelRaw();
 }
 await page.locator('[data-edit-raw-rule="5"]').click();
 assert.equal(await visualTab.getAttribute('aria-pressed'),'true');
 await rawTab.click();
 await rawInput.fill('DOMAIN,draft.example.org,REJECT,src');
 await visualTab.click();
 assert.equal(await rawTab.getAttribute('aria-pressed'),'true');
 assert.equal(await rawInput.inputValue(),'DOMAIN,draft.example.org,REJECT,src');
 await rawInput.fill('DOMAIN,draft.example.org,REJECT');
 await visualTab.click();
 assert.equal(await visualTab.getAttribute('aria-pressed'),'true');
 await rawTab.click();
 assert.equal(await rawInput.inputValue(),'DOMAIN,draft.example.org,REJECT');
 await cancelRaw();
 await page.locator('[data-delete-raw-rule="1"]').click();
 configRevision='"fixture-2"'; // another client changes the source while the dialog is open
 conflictDelete=true;
 const refreshed=page.waitForResponse(r=>r.url().endsWith('/api/local')&&r.request().method()==='GET');
 await page.locator('#modal-del-raw-confirm').click();
 assert.equal((await refreshed).status(),200);
 await page.getByText('Configuration changed. Review the current rules and repeat your edit.',{exact:true}).waitFor();
 assert.equal(conflictingDeletes,1);
 assert.equal(rejectedRuleRequest.revision,'"fixture-1"');
 assert.equal(decodeURIComponent(rejectedRuleRequest.rule),extraRules[0]);
 assert.equal(await page.locator('#modal-container').isVisible(),false);
 const refreshedRevision=await page.evaluate(()=>state.local.revision);
 assert.equal(refreshedRevision,'"fixture-2"');
 conflictDelete=false;
 reloadFailure=true;
 const failedReload=page.waitForResponse(r=>r.url().endsWith('/api/reload')&&r.request().method()==='POST');
 const liveness=page.waitForResponse(r=>r.url().endsWith('/api/mihomo/status')&&r.request().method()==='GET');
 await page.locator('#btn-reload-mihomo').click();
 assert.equal((await failedReload).status(),502);
 assert.equal((await liveness).status(),200);
 assert.equal(reloads,1);
 await page.getByText(/apply unconfirmed/).waitFor();
 await page.getByText('Controller reachable',{exact:true}).waitFor();
 const reloadToast=await page.locator('#toast-container > div').last().innerText();
 assert.match(reloadToast,/apply unconfirmed/);
 assert.match(await page.locator('#apply-evidence').innerText(),/Candidate saved · Core confirmed · Providers unconfirmed/);
 await page.locator('#apply-diagnostics summary').click();
 await page.locator('#diagnostic-overview').getByText(/fixture-operation.*First failure: providers/).waitFor();
 assert.match(await page.locator('#diagnostic-stages').innerText(),/controller: 3 ms/);
 assert.equal(/restarted|reloaded|applied successfully/i.test(reloadToast),false);
 await require('./route-editor-smoke.cjs')(context,base);
 assert.equal(previewGets,0);
 await require('./catalog-cache-smoke.cjs')(page,base,catalog);
 await require('./provider-refresh-smoke.cjs')(page,base,local);
 await require('./group-forms-smoke.cjs')(page,base,local);
 assert.deepEqual(errors,[]);assert.deepEqual(external,[]);
 console.log('Browser login, POST refresh, selector previews, stale reload, secret-free provider edits, groups and raw rules passed');
 console.log('Unconfirmed apply kept its error through a successful controller liveness poll');
 await require('./mobile-smoke.cjs')(browser);
 }finally{if(browser)await browser.close();server.close();}
})().catch(e=>{console.error(e);process.exitCode=1;});

// Exercise the real compiled stylesheet, not a responsive viewport on unstyled HTML.
const assert = require('node:assert/strict');
const fs = require('node:fs');
const {execFileSync} = require('node:child_process');
const path = require('node:path');
function releasePage() {
  const html = fs.readFileSync(path.join(__dirname,'index.html'),'utf8');
  if (!html.includes('https://cdn.tailwindcss.com')) return html; // already bundled
  const css = execFileSync(process.execPath,[require.resolve('tailwindcss/lib/cli.js'),'-i','web/tailwind.css','--content','web/index.html','--minify'],{cwd:path.join(__dirname,'..'),encoding:'utf8'});
  return html.replace(/<script src="https:\/\/cdn\.tailwindcss\.com"><\/script>\s*<script>[\s\S]*?<\/script>/,()=>'<style>'+css+'</style>')
    .replace(/<link[^>]+(?:fonts\.googleapis\.com|fonts\.gstatic\.com)[^>]*>\s*/g,'');
}
const gates = () => Promise.withResolvers();
// Composite the fixture's CSS solid/alpha backgrounds, then check every visible
// normal text node. Browser AA is tested via styled DOM, not antialiased pixels.
function lowContrastText() {
  const rgba=css=>(css.match(/[.\d]+/g)||[]).map(Number);
  const mix=(bg,fg,alpha=1)=>bg.map((c,i)=>c*(1-alpha)+fg[i]*alpha);
  const luminance=rgb=>rgb.reduce((l,c,i)=>{const s=c/255;return l+[.2126,.7152,.0722][i]*(s<=.04045?s/12.92:((s+.055)/1.055)**2.4);},0);
  const failures=[];
  const nodes=document.createTreeWalker(document.body,NodeFilter.SHOW_TEXT);
  while(nodes.nextNode()) {
    const text=nodes.currentNode.textContent.trim(),el=nodes.currentNode.parentElement;
    if(!text||!el?.getClientRects().length||el.closest('script,style,svg,[hidden],[inert],:disabled,option'))continue;
    let ancestors=[];for(let p=el;p;p=p.parentElement)ancestors.push(getComputedStyle(p));
    if(ancestors.some(s=>s.visibility==='hidden'||s.display==='none'||s.opacity==='0'))continue;
    let bg=[255,255,255];const saved=[];
    for(const style of ancestors.toReversed()) {
      saved.push(bg);const c=rgba(style.backgroundColor);if(c.length>=3)bg=mix(bg,c,c[3]??1);
    }
    const color=rgba(ancestors[0].color);if(color.length<3)continue;
    let fg=mix(bg,color,color[3]??1);
    ancestors.forEach((s,i)=>{const alpha=Number(s.opacity);if(alpha<1){const below=saved.at(-1-i);fg=mix(below,fg,alpha);bg=mix(below,bg,alpha);}});
    const a=luminance(fg),b=luminance(bg),ratio=(Math.max(a,b)+.05)/(Math.min(a,b)+.05);
    if(ratio<4.5)failures.push({text:text.slice(0,35),ratio:ratio.toFixed(2),cls:el.className});
  }
  return failures;
}
module.exports = async function mobileSmoke(browser) {
  const html = releasePage();
  const ctx=await browser.newContext({viewport:{width:320,height:640},hasTouch:true,reducedMotion:'reduce'});
  const page=await ctx.newPage();
  const groups=Array.from({length:28},(_,i)=>({name:'Pool '+i,type:'select',proxies:['DIRECT']}));
  const snap={mode:'standalone',rules:['DOMAIN,example.org,DIRECT','MATCH,DIRECT'],rule_providers:[{name:'list',type:'file',behavior:'domain',path:'./rule/list'}],routing_targets:['DIRECT','REJECT'],proxy_groups:['DIRECT'],discovered_proxies:['DIRECT'],proxy_group_entries:groups,proxy_providers:[{name:'local',type:'file',path:'./fixture'}],disk_files:[]};
  const errors=[];const network=[];page.on('pageerror',err=>errors.push(err.message));
  let localReply=()=>({json:snap});let writes=0,domainReply=async()=>({json:{status:'ok'}});
  let catalogReply=async()=>({json:{catalog_id:'default',items:[{name:'example',category:'test',path:'example.txt',id:'g1.example',format:'text',behavior:'domain'}]}});
  await page.route('**/*',async r=>{
    const u=new URL(r.request().url()),p=u.pathname;
    if(u.origin!=='http://miru.test'){network.push(u.href);return r.abort();}
    if(p==='/')return r.fulfill({contentType:'text/html',body:html});
    if(p==='/api/local')return r.fulfill(await localReply());
    if(p==='/api/catalog')return r.fulfill(await catalogReply());
    if(p==='/api/domains'){writes++;return r.fulfill(await domainReply());}
    if(p==='/api/mihomo/status')return r.fulfill({json:{alive:true,version:'v1.19.32'}});
    if(p==='/favicon.ico')return r.fulfill({status:204});
    throw Error('Unexpected request: '+p);
  });
  try {
    await page.goto('http://miru.test/');
    await page.locator('#input-rules-search').waitFor();
    const tab=async name=>page.locator(`[data-tab="${name}"]`).click();
    async function layout(where) {
      const dims=await page.evaluate(()=>{
        const table=document.querySelector('main table'),box=table?.parentElement;
        return {width:document.documentElement.clientWidth,scroll:document.documentElement.scrollWidth,box:box&&[box.clientWidth,box.scrollWidth,getComputedStyle(box).overflowX]};
      });
      if(dims.scroll>320) console.error(where,await page.evaluate(()=>[...document.querySelectorAll('body *')].filter(el=>el.getBoundingClientRect().right>321&&!el.closest('.miru-scroll,script,style')).map(el=>[el.tagName,el.id,el.className.toString().slice(0,100),el.getBoundingClientRect().right]).slice(-15)));
      assert.equal(dims.width,320);assert.equal(dims.scroll,320,where+' page overflow');
      assert.ok(dims.box[1]>dims.box[0]&&['auto','scroll'].includes(dims.box[2]),where+' needs its own table scroll');
      assert.deepEqual(await page.evaluate(lowContrastText),[],where+' normal text contrast');
    }
    await layout('routes');
    for (const id of ['[data-tab="groups"]','#route-browse','#route-domains','#btn-reload-mihomo']) {
      const box=await page.locator(id).boundingBox();assert.ok(box.width>=44&&box.height>=44,id+' target less than 44px: '+JSON.stringify(box));
    }
    assert.equal(await page.evaluate(()=>{const e=document.createElement('i');e.className='spin';document.body.append(e);const n=getComputedStyle(e).animationName;e.remove();return n;}),'none');
    await page.locator('#route-domains').focus();await page.keyboard.press('Enter');
    const dialog=page.getByRole('dialog',{name:/custom domains/i});await dialog.waitFor();
    assert.deepEqual(await page.evaluate(lowContrastText),[],'custom domains text contrast');
    assert.equal(await dialog.evaluate(el=>el.scrollWidth<=el.clientWidth),true,'dialog horizontally overflows');
    assert.equal(await dialog.evaluate(el=>el.contains(document.activeElement)),true);
    const focusables=dialog.locator('button:visible:not(:disabled), textarea:visible,select:visible,input:visible');
    await focusables.last().focus();await page.keyboard.press('Tab');assert.equal(await focusables.first().evaluate(el=>el===document.activeElement),true);
    await page.keyboard.press('Shift+Tab');assert.equal(await focusables.last().evaluate(el=>el===document.activeElement),true);
    await page.keyboard.press('Escape');await dialog.waitFor({state:'hidden'});
    assert.equal(await page.locator('#route-domains').evaluate(el=>el===document.activeElement),true);
    await tab('groups');await layout('groups');
    // Fire the debounce and switch views in one task so no scheduling speed can hide the race.
    await page.evaluate(()=>{let e=document.querySelector('#input-group-search');e.value='Pool';e.dispatchEvent(new Event('input',{bubbles:true}));document.querySelector('[data-tab="routes"]').click();});
    await page.evaluate(()=>new Promise(r=>setTimeout(r,140)));
    assert.equal(await page.locator('#input-rules-search').count(),1,'detached group timer repainted routes');
    await tab('groups');const group=page.locator('#input-group-search');await group.focus();
    const before=await group.evaluate(e=>{e.value='Pool';e.setSelectionRange(1,3);const box=document.querySelector('.miru-scroll');box.scrollLeft=110;window.scrollTo(0,170);e.dispatchEvent(new Event('input',{bubbles:true}));return [box.scrollLeft,window.scrollY]});
    await page.evaluate(()=>new Promise(r=>setTimeout(r,140)));
    assert.deepEqual(await group.evaluate(e=>[e===document.activeElement,e.selectionStart,e.selectionEnd,document.querySelector('.miru-scroll').scrollLeft,window.scrollY]),[true,1,3,...before]);
    await tab('advanced');await layout('providers');await tab('lists');await layout('installed');
    await page.locator('[data-list-view="catalog"]').click();await page.locator('#cat-tbody tr [data-preview-item]').waitFor();await layout('catalog');
    const nav=page.locator('[data-tab="routes"]');await nav.click();
    // Later catalog responses must not rebuild another tab, or disrupt its focused filter.
    const lookup=gates(),catalogDone=gates();catalogReply=async()=>{lookup.resolve();await catalogDone.promise;return {status:503,json:{error:'departed catalog'}};};
    await page.locator('#route-browse').click();await lookup.promise;await tab('advanced');
    const providerField=page.locator('#input-provider-search');await providerField.focus();
    const response=page.waitForResponse(r=>r.url().includes('/api/catalog?')&&r.status()===503);
    catalogDone.resolve();await response;await page.evaluate(()=>new Promise(requestAnimationFrame));
    assert.equal(await providerField.evaluate(e=>document.activeElement===e),true,'late catalog stole focus');
    assert.equal(await page.getByText('Catalog load error: departed catalog').count(),0,'late catalog error shown in another tab');
    await nav.click();
    // Compare ordered reads against the actual UI header; slow reads cannot overwrite fresh state.
    const first=gates(),resume=gates();let reads=0;
    localReply=async()=>{if(++reads===1){first.resolve();await resume.promise;return {json:{...snap,mode:'nikki'}}}return {json:snap};};
    await page.evaluate(()=>{window.firstRead=fetchLocal()});await first.promise;
    await page.evaluate(()=>fetchLocal());resume.resolve();await page.evaluate(()=>window.firstRead);
    assert.equal(await page.locator('#miru-mode').innerText(),'Standalone','older read replaced newer read');
    // A committed write followed by a failed read keeps the snapshot and exposes a read-only retry.
    localReply=()=>({status:503,json:{error:'fixture temporarily unavailable'}});
    await page.locator('#route-domains').click();await page.locator('#custom-domains').fill('unit.example');await page.locator('#custom-save').click();
    const stale=page.locator('#local-stale');await stale.waitFor();assert.match(await stale.innerText(),/saved.*stale/i);assert.equal(writes,1);
    await page.locator('main tbody').getByText('example.org',{exact:true}).waitFor();
    localReply=()=>({json:snap});await stale.getByRole('button',{name:/retry/i}).click();await stale.waitFor({state:'hidden'});assert.equal(writes,1);
    // Dismiss a pending mutation and open a different dialog. Its eventual success cannot dismiss the new one.
    const submitted=gates(),finish=gates(),reread=gates();domainReply=async()=>{submitted.resolve();await finish.promise;return {json:{status:'ok'}}};
    localReply=async()=>{reread.resolve();return {json:snap}};
    await page.locator('#route-domains').click();await page.locator('#custom-domains').fill('unit.example');await page.locator('#custom-save').click();await submitted.promise;
    await page.keyboard.press('Escape');await tab('groups');await page.locator('#btn-add-proxy-group').click();
    const other=page.getByRole('dialog',{name:/proxy group/i});await other.waitFor();await page.locator('#modal-group-name').fill('Keep draft');
    finish.resolve();await reread.promise;await page.evaluate(()=>new Promise(requestAnimationFrame));
    assert.equal(await page.locator('#modal-group-name').inputValue(),'Keep draft');assert.equal(await other.isVisible(),true);await page.keyboard.press('Escape');
    // MIR-015 conflicts must also not destroy an unrelated editor opened after the write.
    await nav.click();const sent=gates(),fail=gates(),conflictRead=gates();
    domainReply=async()=>{sent.resolve();await fail.promise;return {status:409,headers:{'X-Miru-Conflict':'revision'},json:{error:'fixture revision'}};};
    localReply=async()=>{conflictRead.resolve();return {json:snap}};
    await page.locator('#route-domains').click();await page.locator('#custom-domains').fill('unit.example');await page.locator('#custom-save').click();await sent.promise;
    await page.keyboard.press('Escape');await tab('groups');await page.locator('#btn-add-proxy-group').click();await other.waitFor();
    await page.locator('#modal-group-name').fill('Other revision');fail.resolve();await conflictRead.promise;
    await page.getByText('Configuration changed. Review the current rules and repeat your edit.',{exact:true}).waitFor();
    assert.equal(await page.locator('#modal-group-name').count(),1,'late revision conflict destroyed unrelated editor');
    assert.equal(await page.locator('#modal-group-name').inputValue(),'Other revision');await page.keyboard.press('Escape');
    assert.deepEqual(errors,[]);assert.deepEqual(network,[]);
    console.log('320px bundled UI: local table scroll, 44px targets, AA text, reduced motion, dialog focus, stable filters, ordered reads and stale recovery passed');
  } finally {await ctx.close();}
};
if(require.main===module) (async()=>{const browser=await require('playwright').chromium.launch({headless:true,args:['--no-sandbox']});try{await module.exports(browser)}finally{await browser.close()}})().catch(e=>{console.error(e);process.exitCode=1;});

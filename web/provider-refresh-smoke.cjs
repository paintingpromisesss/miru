const assert = require('node:assert/strict');

module.exports = async function checkManualUpdates(parent, base, local) {
  const page = await parent.context().newPage();
  const common = {type:'http',url_configured:true,refreshable:true,format:'mrs',behavior:'domain'};
  const rules = [{...common,name:'subject'}, {...common,name:'on disk',type:'file',refreshable:false}, {...common,name:'inline only',type:'inline',refreshable:false}];
  const proxies = [{...common,name:'subject'}, {...common,name:'file proxy',type:'file',refreshable:false}];
  const calls = [], writes = [];
  let release;
  const blocked = new Promise(resolve=>{ release=resolve; });
  try {
    await page.route('**/api/local',r=>r.fulfill({json:{...local(),rule_providers:rules,proxy_providers:proxies}}));
    page.on('request',r=>{if(r.method()!=='GET'&&new URL(r.url()).pathname!=='/api/providers/refresh')writes.push(r.url())});
    await page.route('**/api/providers/refresh',async r=>{
      const req=r.request(), body=req.postDataJSON();
      calls.push(body);
      assert.equal(req.method(),'POST');
      assert.equal(await req.headerValue('origin'),base);
      assert.equal(await req.headerValue('if-match'),local().revision);
      if(body.kind==='rules'){
        await blocked;
        return r.fulfill({json:{...body, count:42,updated_at:'2026-01-02T03:04:05Z'}});
      }
      return r.fulfill({status:504,json:{error:'Controller accepted the update, but selected provider status could not be verified (timed out)'}});
    });
    await page.goto(base);
    await page.locator('[data-tab="lists"]').click();
    let b=page.locator('[data-provider-update="rules"]');
    await b.waitFor({timeout:1500});
    assert.equal(await b.count(),1,'offered network refresh to a non-HTTP rule provider');
    const req=page.waitForRequest(r=>r.url().endsWith('/api/providers/refresh'));
    await b.click();await req;
    assert.equal(await b.isDisabled(),true);
    await b.dispatchEvent('click');
    assert.equal(await page.locator('#apply-indicator').innerText(),'');
    await page.locator('[data-tab="advanced"]').click();
    let proxy=page.locator('[data-provider-update="proxies"]');
    await proxy.waitFor();
    assert.equal(await proxy.count(),1);
    release();
    await proxy.click();
    await page.getByText(/could not be verified \(timed out\)/).waitFor();
    assert.doesNotMatch(await page.locator('#tab-content').innerText(),/42 rules/);
    await page.locator('[data-tab="lists"]').click();
    await page.getByText(/42 rules/).waitFor();
    assert.match(await page.locator('#tab-content').innerText(),/2026-01-02T03:04:05Z/);
    assert.deepEqual(calls,[{kind:'rules',name:'subject'},{kind:'proxies',name:'subject'}]);
    assert.deepEqual(writes,[]);
    console.log('Selected HTTP-only refresh, duplicate suppression, timeout and independent row statuses passed');
  } finally {release();await page.close();}
};

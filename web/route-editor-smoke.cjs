const assert = require('node:assert/strict');

// An isolated browser page uses the normal dashboard and records only this
// fixture's writes. The real HTTP/transaction counterpart is exact_route_test.go.
module.exports = async function testExactRoutes(context, base) {
  const page = await context.newPage();
  page.setDefaultTimeout(4500);
  const errors = [];
  page.on('pageerror', e => errors.push(e.message));
  const first = 'RULE-SET,Shared,DIRECT,src';
  const second = '  rUlE-sEt , Shared ,  Office  , SrC , No-ReSoLvE  ';
  const rules = [first, 'IP-CIDR6,2001:db8::/32,DIRECT', 'GEOSITE,example,DIRECT', second, 'MATCH,DIRECT'];
  const doc = { mode: 'standalone', revision: '"route-view-1"', rules_positional:true, rules,
    rule_providers:[{name:'Shared',type:'file',behavior:'classical',format:'text'}],
    routing_targets:['DIRECT','REJECT','Office'], proxy_groups:['Office'], proxy_group_entries:[],
    mihomo_status:{alive:true,version:'v1.19.32'} };
  const writes = [];
  await page.route('**/api/local', route => route.fulfill({json:doc}));
  await page.route('**/api/rules', route => {
    const req = route.request();
    writes.push({method:req.method(), headers:req.headers(), body:req.postDataJSON()});
    return route.fulfill({json:{status:'ok'}});
  });
  const domains = [];
  await page.route('**/api/domains', route => {
    domains.push(route.request().postDataJSON());
    return route.fulfill({json:{status:'ok'}});
  });
  try {
    await page.goto(base);
    await page.getByRole('heading', {name:'Routes',exact:true}).waitFor();
    const filter = page.locator('#select-rules-type');
    for (const [kind,payload] of [['GEOSITE','example'],['IP-CIDR6','2001:db8::/32']]) {
      assert.ok(await filter.locator('option').allTextContents().then(opts => opts.includes(kind)), 'missing filter '+kind);
      await filter.selectOption(kind);
      assert.equal(await page.locator('tbody tr').count(),1);
      assert.match(await page.locator('tbody').innerText(),new RegExp(payload));
    }
    await filter.selectOption('ALL');
    await page.locator('[data-edit-route="3"]').click();
    assert.equal(await page.locator('#modal-edit-group').inputValue(), 'Office');
    assert.equal(await page.locator('#modal-edit-no-resolve').isChecked(), true);
    await page.locator('#modal-edit-position').selectOption('0');
    await page.locator('#modal-edit-group').selectOption('REJECT');
    await page.locator('#modal-edit-no-resolve').uncheck();
    await page.locator('#modal-edit-save').click();
    await page.locator('#modal-container').waitFor({state:'hidden'});
    assert.equal(writes.length,1);
    assert.deepEqual([writes[0].method, writes[0].body.route_index, writes[0].body.index, writes[0].body.proxy_group, writes[0].body.no_resolve],['PUT',3,0,'REJECT',false]);
    assert.equal(writes[0].headers['if-match'],doc.revision);
    assert.equal(decodeURIComponent(writes[0].headers['x-miru-expected-rule']),second);

    await page.getByRole('button',{name:/^Rulesets/}).click();
    await page.locator('[data-edit-rule="Shared"]').click();
    assert.equal(await page.locator('#modal-edit-save').isDisabled(),true, 'ambiguous edit requires a source row');
    await page.locator('#modal-edit-route').selectOption('0');
    assert.equal(await page.locator('#modal-edit-group').inputValue(),'DIRECT');
    assert.equal(await page.locator('#modal-edit-no-resolve').isChecked(),false);
    await page.locator('#modal-edit-route').selectOption('3');
    assert.equal(await page.locator('#modal-edit-group').inputValue(),'Office');
    assert.equal(await page.locator('#modal-edit-no-resolve').isChecked(),true);
    await page.locator('#modal-edit-cancel').click();
    assert.equal(writes.length,1);

    await page.getByRole('button',{name:/^Routes/}).click();
    await page.locator('#route-domains').click();
    assert.equal(await page.locator('#custom-target').inputValue(),'Office');
    await page.locator('#custom-domains').fill(' \n, \t');
    assert.equal(await page.locator('#custom-save').isDisabled(),true);
    await page.locator('#custom-save').evaluate(el=>el.click());
    await page.locator('#custom-domains').fill('example.org');
    await page.locator('#custom-cancel').click();
    await page.locator('#modal-container').waitFor({state:'hidden'});
    assert.equal(domains.length,0);
    await page.locator('#route-domains').click();
    await page.locator('#custom-domains').fill('example.org');
    await page.locator('#custom-save').click();
    await page.locator('#modal-container').waitFor({state:'hidden'});
    assert.deepEqual(domains,[{domains:['example.org'],proxy_group:'Office',exact:false}]);
    await page.getByRole('button',{name:/^Rulesets/}).click();
    await page.locator('#list-custom').click();
    await page.locator('#modal-name').fill('custom-classical');
    await page.locator('#modal-url').fill('https://example.org/classical.txt');
    await page.locator('#modal-behavior').selectOption('classical');
    await page.locator('#modal-format').selectOption('text');
    await page.locator('#modal-add-no-resolve').check();
    await page.locator('#modal-submit-btn').click();
    await page.locator('#modal-container').waitFor({state:'hidden'});
    assert.deepEqual([writes.length,writes.at(-1).method,writes.at(-1).body.no_resolve,writes.at(-1).body.behavior], [2,'POST',true,'classical']);
    assert.deepEqual(errors,[]);
    console.log('Exact route selection, classical flag, IPv6/GEOSITE filters and standalone domain form passed');
  } finally { await page.close(); }
};

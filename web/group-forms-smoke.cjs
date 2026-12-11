const assert = require('node:assert/strict');

// Run through the normal application, with deterministic local responses.
module.exports = async function checkGroupForms(originalPage, base, originalLocal) {
  // Keep this fixture's navigation and request overrides out of sibling smoke cases.
  const page=await originalPage.context().newPage();
  const errors=[], external=[];
  page.on('pageerror',e=>errors.push(e.message));
  await page.route('**/*',r=>{if(new URL(r.request().url()).origin===base)return r.continue();external.push(r.request().url());return r.abort();});
  try { await exercise(page,base,originalLocal); assert.deepEqual(errors,[]);assert.deepEqual(external,[]); }
  finally {await page.close();}
};
async function exercise(page, base, originalLocal) {
  const group = {name:'Balanced', type:'load-balance', strategy:'sticky-sessions',
    include_all:true, include_all_proxies:false, include_all_providers:true,
    filter:'(?i) keep ', exclude_filter:'old'};
  const provider = {name:'Feed', type:'http', url_configured:true, proxy:'DIRECT', filter:' (?i)keep '};
  const writes = [];
  await page.route('**/api/local', r => r.fulfill({json:{...originalLocal(), proxy_group_entries:[group], proxy_providers:[provider]}}));
  for (const endpoint of ['proxy-groups','proxy-providers']) {
    await page.route('**/api/'+endpoint,r=>{
      writes.push(r.request().postDataJSON());
      return r.fulfill({json:{status:'ok'}});
    });
  }
  await page.route('**/api/catalog?*',r=>{
    const source = new URL(r.request().url()).searchParams.get('source');
    const item = (category,n) => ({category,name:'entry-'+n,id:source+'.'+n,behavior:'domain',path:n+'.txt',format:'text'});
    return r.fulfill({json:{catalog_id:source,items:source==='metacubex'?[item('',1),item('news',2)]:[item('listed',3)]}});
  });
  await page.goto(base);
  await page.getByRole('button',{name:/^Proxy groups/}).click();
  async function editGroup() {
    await page.locator('tr').filter({hasText:'Balanced'}).getByRole('button',{name:'Edit',exact:true}).click();
    await page.locator('#modal-group-save').waitFor();
  }
  async function save(id) {
    await page.locator(id).click();
    await page.locator('#modal-container').waitFor({state:'hidden'});
    return writes.at(-1);
  }
  await editGroup();
  assert.equal(await page.locator('#modal-group-strategy').inputValue(),'sticky-sessions');
  assert.equal(await page.locator('#miru-include-all').isChecked(),true);
  assert.equal(await page.locator('#miru-include-all-proxies').isChecked(),false);
  assert.equal(await page.locator('#miru-include-all-providers').isChecked(),true);
  assert.equal(await page.locator('#modal-group-filter').inputValue(),group.filter);
  assert.deepEqual(await save('#modal-group-save'),{old_name:group.name});
  await editGroup();
  await page.locator('#miru-include-all').uncheck();
  await page.locator('#modal-group-filter').fill('');
  assert.deepEqual(await save('#modal-group-save'),{old_name:group.name,include_all:false,filter:''});
  await page.locator('#btn-add-proxy-group').click();
  await page.locator('#modal-group-name').fill('Auto');
  await page.locator('#modal-group-type').selectOption('load-balance');
  await page.locator('#modal-group-strategy').selectOption('sticky-sessions');
  await page.locator('#miru-include-all').check();
  const added=await save('#modal-group-save');
  assert.equal(added.include_all,true); assert.equal(added.strategy,'sticky-sessions');
  await page.getByRole('button',{name:'Advanced',exact:true}).click();
  await page.locator('tr').filter({hasText:'Feed'}).getByRole('button',{name:'Edit',exact:true}).click();
  assert.equal((await page.locator('#modal-prov-proxy option').allTextContents()).filter(v=>v.includes('DIRECT')).length,1);
  const kept=await save('#modal-prov-save');
  for(const key of ['url','proxy','filter']) assert.equal(Object.hasOwn(kept,key),false,key);
  const previous=writes.length;
  await page.getByRole('button',{name:'Add Proxy Provider',exact:true}).click();
  await page.locator('#modal-prov-name').fill('NeedsURL');
  await page.locator('#modal-prov-save').click();
  await page.getByText('An HTTP provider requires a URL.',{exact:true}).waitFor();
  assert.equal(writes.length,previous);
  await page.locator('#modal-prov-cancel').click();
  await page.getByRole('button',{name:/^Rulesets/}).click();
  await page.getByRole('button',{name:'Browse catalog',exact:true}).click();
  await page.locator('#catalog-source').selectOption('metacubex');
  await page.locator('#cat-tbody').getByText('Other',{exact:true}).waitFor();
  await page.locator('#btn-filter-cat').click();
  await page.locator('[data-cat-choice="Other"]').check();
  assert.equal(await page.locator('#cat-tbody tr').count(),1);
  assert.equal(await page.locator('#cat-tbody [data-preview-item]').getAttribute('data-preview-catalog'),'metacubex');
  assert.equal(await page.locator('#cat-tbody [data-add-item]').getAttribute('data-add-item'),'metacubex.1');
  console.log('Advanced group fields, retained secrets, single DIRECT and catalog source/category selection passed');
}
